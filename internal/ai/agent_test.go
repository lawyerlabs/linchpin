package ai_test

import (
	"context"
	"testing"

	"github.com/lawyerlabs/linchpin/internal/ai"
	"github.com/stretchr/testify/require"
)

// stubChatter stubs the LLM for agent tests.
type stubChatter struct {
	calls     int
	responses []*ai.Response
	tools     [][]ai.ToolDef // tools offered on each call
}

func (s *stubChatter) Chat(_ context.Context, _ []ai.Message, tools []ai.ToolDef, _ string) (*ai.Response, error) {
	s.tools = append(s.tools, tools)
	r := s.responses[s.calls]
	s.calls++
	return r, nil
}

func TestAgent_directReply(t *testing.T) {
	stub := &stubChatter{responses: []*ai.Response{
		{Content: "You have 3 invoices."},
	}}
	agent := ai.NewAgent(stub)

	reply, err := agent.Chat(context.Background(), &ai.ChatRequest{
		Message: "how many invoices do I have?",
	})
	require.NoError(t, err)
	require.Equal(t, "You have 3 invoices.", reply.Text)
	require.Nil(t, reply.Navigate)
}

func TestAgent_navigateTool(t *testing.T) {
	stub := &stubChatter{responses: []*ai.Response{
		// First call: model returns a navigate tool call
		{ToolCalls: []ai.ToolCall{{
			ID:   "call_nav",
			Type: "function",
			Function: ai.FunctionCall{
				Name:      "navigate",
				Arguments: `{"path":"/settings/users","label":"Users"}`,
			},
		}}},
		// Second call after tool result: model returns text
		{Content: "Taking you to your matters."},
	}}
	agent := ai.NewAgent(stub)

	reply, err := agent.Chat(context.Background(), &ai.ChatRequest{
		Agent:   ai.WorkspaceGuide,
		Message: "where do I invite a teammate?",
	})
	require.NoError(t, err)
	require.Equal(t, "Taking you to your matters.", reply.Text)
	require.NotNil(t, reply.Navigate)
	require.Equal(t, "/settings/users", reply.Navigate.Path)
}

func TestAgent_pageContextInjected(t *testing.T) {
	var capturedMessages []ai.Message
	stub := &stubChatter{responses: []*ai.Response{{Content: "ok"}}}
	// wrap to capture
	capturing := &capturingChatter{inner: stub, captured: &capturedMessages}
	agent := ai.NewAgent(capturing)

	_, err := agent.Chat(context.Background(), &ai.ChatRequest{
		Message:     "hello",
		PageContext: "invoices",
	})
	require.NoError(t, err)
	// Should have: system, page-context system, user
	require.GreaterOrEqual(t, len(capturedMessages), 3)
	require.Contains(t, capturedMessages[1].Content, "invoices")
}

type capturingChatter struct {
	inner    ai.Chatter
	captured *[]ai.Message
}

func (c *capturingChatter) Chat(ctx context.Context, messages []ai.Message, tools []ai.ToolDef, model string) (*ai.Response, error) {
	*c.captured = messages
	return c.inner.Chat(ctx, messages, tools, model)
}

func navCall(path string) *ai.Response {
	return &ai.Response{ToolCalls: []ai.ToolCall{{
		ID: "call_" + path, Type: "function",
		Function: ai.FunctionCall{Name: "navigate", Arguments: `{"path":"` + path + `","label":"x"}`},
	}}}
}

func TestAgent_stopsAtToolRoundLimit(t *testing.T) {
	// The model keeps asking for tools; the agent must stop after 4 rounds
	// and force a text answer with one final tool-less call.
	stub := &stubChatter{responses: []*ai.Response{
		navCall("/dashboard"), navCall("/settings"), navCall("/settings/company"), navCall("/settings/users"),
		{Content: "I looked around but could not finish."},
	}}
	agent := ai.NewAgent(stub)

	reply, err := agent.Chat(context.Background(), &ai.ChatRequest{Agent: ai.WorkspaceGuide, Message: "do everything"})

	require.NoError(t, err)
	require.Equal(t, 5, stub.calls)
	for i := 0; i < 4; i++ {
		require.NotEmpty(t, stub.tools[i], "round %d should offer tools", i+1)
	}
	require.Nil(t, stub.tools[4], "final call must not offer tools")
	require.Contains(t, reply.Text, "I looked around but could not finish.")
	require.Contains(t, reply.Text, "more steps than I can take in one turn")
	require.NotNil(t, reply.Navigate)
	require.Equal(t, "/settings/users", reply.Navigate.Path, "last navigate wins")
}

func TestAgent_toolRoundLimitWithEmptyFinalText(t *testing.T) {
	stub := &stubChatter{responses: []*ai.Response{
		navCall("/dashboard"), navCall("/settings"), navCall("/settings/company"), navCall("/settings/users"), {},
	}}

	reply, err := ai.NewAgent(stub).Chat(context.Background(), &ai.ChatRequest{Message: "loop"})

	require.NoError(t, err)
	require.Equal(t, 5, stub.calls)
	require.Contains(t, reply.Text, "more steps than I can take in one turn")
}

func TestAgentRejectsOtherTools(t *testing.T) {
	stub := &stubChatter{responses: []*ai.Response{
		{ToolCalls: []ai.ToolCall{{ID: "c1", Type: "function", Function: ai.FunctionCall{Name: "search_matters", Arguments: `{"query":"x"}`}}}},
		{Content: "done"},
	}}
	var messages []ai.Message
	_, err := ai.NewAgent(&capturingChatter{inner: stub, captured: &messages}).Chat(context.Background(), &ai.ChatRequest{Agent: ai.WorkspaceGuide, Message: "find a matter"})
	require.NoError(t, err)
	require.Len(t, stub.tools[0], 1)
	require.Equal(t, "navigate", stub.tools[0][0].Function.Name)
	require.Equal(t, "error: tool unavailable", messages[len(messages)-1].Content)
}

func TestAgentRejectsHistoryAttachments(t *testing.T) {
	err := ai.NewAgent(nil).Validate(&ai.ChatRequest{Agent: ai.WorkspaceGuide, Message: "hi", History: []ai.Message{
		{Role: "user", Content: "q", Attachments: []ai.Attachment{{Type: "matter", ID: "8a3c2e8e-4f0e-4c1e-9d55-1d3c0d4b6a01"}}},
	}})
	require.ErrorIs(t, err, ai.ErrInvalidRequest)
}
