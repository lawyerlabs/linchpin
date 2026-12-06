package main

import (
	"context"
	"errors"
	"testing"

	"github.com/lawyerlabs/linchpin/internal/ai"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/stretchr/testify/require"
)

type aiMatterRepo struct {
	contacts.Repository
	search []contacts.MatterSearchResult
	get    *contacts.Matter
}

func (r aiMatterRepo) SearchMatters(context.Context, string, string, string, string) ([]contacts.MatterSearchResult, error) {
	return r.search, nil
}

func (r aiMatterRepo) GetVisibleMatter(context.Context, string, string, string, string) (*contacts.Matter, error) {
	return r.get, nil
}

// streamOnlyLLM records what the adapter passed through and streams one fragment.
type streamOnlyLLM struct {
	gotMessages []ai.Message
	gotTools    []ai.ToolDef
	gotModel    string
}

func (s *streamOnlyLLM) Chat(context.Context, []ai.Message, []ai.ToolDef, string) (*ai.Response, error) {
	return &ai.Response{Content: "plain"}, nil
}

func (s *streamOnlyLLM) ChatStream(_ context.Context, msgs []ai.Message, tools []ai.ToolDef, model string, onDelta ai.DeltaFunc) (*ai.Response, error) {
	s.gotMessages, s.gotTools, s.gotModel = msgs, tools, model
	if err := onDelta("hi"); err != nil {
		return nil, err
	}
	return &ai.Response{Content: "hi", ToolCalls: []ai.ToolCall{{ID: "c1", Type: "function", Function: ai.FunctionCall{Name: "f", Arguments: "{}"}}}}, nil
}

func TestModuleHostAIRequiresAuthenticatedWorkspace(t *testing.T) {
	host := moduleHost{h: &Handlers{}, id: "assistant"}
	ctx := t.Context()

	_, err := host.Matters().Search(ctx, "x")
	require.ErrorIs(t, err, errWorkspaceRequired)
	_, err = host.Matters().Get(ctx, "m")
	require.ErrorIs(t, err, errWorkspaceRequired)
	_, err = host.ChatHistory().List(ctx, nil)
	require.ErrorIs(t, err, errWorkspaceRequired)
	_, err = host.ChatHistory().Messages(ctx, "c", nil)
	require.ErrorIs(t, err, errWorkspaceRequired)
	require.ErrorIs(t, host.ChatHistory().Delete(ctx, "c"), errWorkspaceRequired)
	_, err = host.ChatModel().ChatStream(ctx, "matter", nil, nil, nil)
	require.ErrorIs(t, err, errWorkspaceRequired)
}

func TestModuleHostMattersConvertsTypes(t *testing.T) {
	repo := aiMatterRepo{search: []contacts.MatterSearchResult{{ID: "m1", Name: "Lease", ContactID: "c1", ClientName: "Acme"}}, get: &contacts.Matter{ID: "m2", Name: "Sale", ContactID: "c2"}}
	h := &Handlers{contactsService: contacts.NewServiceWithRepository(repo)}
	host := moduleHost{h: h, id: "assistant"}
	ctx := contextWithClaims(t.Context(), createTestClaims("u1", "", "t1", "owner"))

	found, err := host.Matters().Search(ctx, "lease")
	require.NoError(t, err)
	require.Equal(t, []moduleapi.MatterSummary{{ID: "m1", Name: "Lease", ContactID: "c1", ClientName: "Acme"}}, found)

	got, err := host.Matters().Get(ctx, "m2")
	require.NoError(t, err)
	require.Equal(t, &moduleapi.MatterSummary{ID: "m2", Name: "Sale", ContactID: "c2"}, got)
}

func TestModuleHostChatModelStreamsAndConverts(t *testing.T) {
	llm := &streamOnlyLLM{}
	h := &Handlers{chatLLM: fixedChatLLM(llm), tenantService: aiTenants(t, true)}
	host := moduleHost{h: h, id: "assistant"}
	ctx := contextWithClaims(t.Context(), createTestClaims("u1", "", "t1", "owner"))

	var deltas []string
	resp, err := host.ChatModel().ChatStream(ctx, ai.MatterAssistant,
		[]moduleapi.ModelMessage{{Role: "user", Content: "q", Attachments: []moduleapi.Attachment{{Type: "matter", ID: "m1"}}}},
		[]moduleapi.ToolDef{{Type: "function", Function: moduleapi.ToolFunction{Name: "f", Parameters: map[string]any{}}}},
		func(text string) error { deltas = append(deltas, text); return nil })
	require.NoError(t, err)
	require.Equal(t, []string{"hi"}, deltas)
	require.Equal(t, "hi", resp.Content)
	require.Equal(t, []moduleapi.ToolCall{{ID: "c1", Type: "function", Function: moduleapi.ToolCallFunction{Name: "f", Arguments: "{}"}}}, resp.ToolCalls)
	require.Equal(t, []ai.Attachment{{Type: "matter", ID: "m1"}}, llm.gotMessages[0].Attachments)
	require.Equal(t, "f", llm.gotTools[0].Function.Name)
	require.Equal(t, "test-model", llm.gotModel)
}

func TestModuleHostChatModelPropagatesDeltaError(t *testing.T) {
	stop := errors.New("stop")
	h := &Handlers{chatLLM: fixedChatLLM(&streamOnlyLLM{}), tenantService: aiTenants(t, true)}
	host := moduleHost{h: h, id: "assistant"}
	ctx := contextWithClaims(t.Context(), createTestClaims("u1", "", "t1", "owner"))

	_, err := host.ChatModel().ChatStream(ctx, ai.MatterAssistant, nil, nil, func(string) error { return stop })
	require.ErrorIs(t, err, stop)
}

// aiTenants is a tenant service holding workspace t1 with the AI switch set to on.
func aiTenants(t *testing.T, on bool) *tenant.Service {
	t.Helper()
	repo := newMockTenantRepository()
	repo.addTestTenant("t1", "Workspace", "workspace")
	repo.tenants["t1"].Settings.AIEnabled = &on
	return newTestTenantService(repo)
}

type failingLLM struct{ t *testing.T }

func (f failingLLM) Chat(context.Context, []ai.Message, []ai.ToolDef, string) (*ai.Response, error) {
	f.t.Fatal("provider called while AI is off")
	return nil, nil
}

func TestModuleHostAIRespectsSwitchAndSessionKind(t *testing.T) {
	h := &Handlers{chatLLM: fixedChatLLM(failingLLM{t}), tenantService: aiTenants(t, false), chatHistory: &ai.History{}}
	host := moduleHost{h: h, id: "assistant"}
	session := createTestClaims("u1", "", "t1", "owner")
	session.TokenKind = auth.TokenKindAccessToken
	ctx := contextWithClaims(t.Context(), session)

	_, err := host.ChatModel().ChatStream(ctx, ai.MatterAssistant, nil, nil, func(string) error { return nil })
	require.ErrorIs(t, err, errAIOff)
	_, err = host.ChatHistory().List(ctx, nil)
	require.ErrorIs(t, err, errAIOff)

	apiToken := createTestClaims("u1", "", "t1", "owner")
	tokenCtx := contextWithClaims(t.Context(), apiToken)
	_, err = host.ChatHistory().Messages(tokenCtx, "c", nil)
	require.ErrorIs(t, err, errInteractiveRequired)
	require.ErrorIs(t, host.ChatHistory().Delete(tokenCtx, "c"), errInteractiveRequired)
}
