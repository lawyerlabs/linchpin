package ai_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/internal/ai"
)

// sseServer serves the given raw lines as an OpenAI-style event stream,
// flushing after each one so the client sees separate network reads.
func sseServer(t *testing.T, lines ...string) (*httptest.Server, *map[string]any) {
	t.Helper()
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, json.NewDecoder(r.Body).Decode(&gotBody))
		assert.Equal(t, "text/event-stream", r.Header.Get("Accept"))
		w.Header().Set("Content-Type", "text/event-stream")
		for _, l := range lines {
			_, _ = fmt.Fprint(w, l)
			w.(http.Flusher).Flush()
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &gotBody
}

func collect(out *[]string) ai.DeltaFunc {
	return func(s string) error { *out = append(*out, s); return nil }
}

func TestClientChatStream_textDeltas(t *testing.T) {
	srv, body := sseServer(t,
		"data: {\"choices\":[{\"delta\":{\"role\":\"assistant\"}}]}\n\n",
		": keep-alive comment\n\n",
		"data: {\"choices\":[{\"delta\":{\"content\":\"Hel\"}}]}\n\n",
		// one event split across two writes
		"data: {\"choices\":[{\"delta\":{\"con",
		"tent\":\"lo\"}}]}\n\n",
		"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n",
		"data: [DONE]\n\n",
	)

	var deltas []string
	resp, err := ai.NewClient(srv.URL, "", "m", 10).ChatStream(context.Background(),
		[]ai.Message{{Role: "user", Content: "hi"}}, nil, "", collect(&deltas))

	require.NoError(t, err)
	assert.Equal(t, []string{"Hel", "lo"}, deltas)
	assert.Equal(t, "Hello", resp.Content)
	assert.Empty(t, resp.ToolCalls)
	assert.Equal(t, true, (*body)["stream"])
}

func TestClientChatStream_truncatedStreamIsAnError(t *testing.T) {
	srv, _ := sseServer(t, `data: {"choices":[{"delta":{"content":"partial"}}]}`+"\n\n")

	_, err := ai.NewClient(srv.URL, "", "m", 10).ChatStream(context.Background(),
		[]ai.Message{{Role: "user", Content: "hi"}}, nil, "", nil)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "before the reply was complete")
}

func TestClientChatStream_errorChunk(t *testing.T) {
	srv, _ := sseServer(t, `data: {"error":{"message":"model overloaded"}}`+"\n\n")

	_, err := ai.NewClient(srv.URL, "", "m", 10).ChatStream(context.Background(),
		[]ai.Message{{Role: "user", Content: "hi"}}, nil, "", nil)

	require.ErrorContains(t, err, "model overloaded")
}

func TestClientChatStream_plainJSONFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": "whole reply"}}},
		})
	}))
	defer srv.Close()

	var deltas []string
	resp, err := ai.NewClient(srv.URL, "", "m", 10).ChatStream(context.Background(),
		[]ai.Message{{Role: "user", Content: "hi"}}, nil, "", collect(&deltas))

	require.NoError(t, err)
	assert.Equal(t, []string{"whole reply"}, deltas)
	assert.Equal(t, "whole reply", resp.Content)
}

func TestClientChatStream_contextCancelStopsRequest(t *testing.T) {
	serverDone := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(serverDone)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"slow"}}]}`+"\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done() // upstream sees the disconnect
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	_, err := ai.NewClient(srv.URL, "", "m", 30).ChatStream(ctx,
		[]ai.Message{{Role: "user", Content: "hi"}}, nil, "", func(string) error { cancel(); return nil })

	require.ErrorIs(t, err, context.Canceled)
	select {
	case <-serverDone:
	case <-time.After(2 * time.Second):
		t.Fatal("upstream request was not canceled")
	}
}

// streamingStub is a StreamChatter that replays scripted responses, sending
// each text reply as word-sized deltas.
type streamingStub struct {
	responses []*ai.Response
	calls     int
	streamed  int // calls that went through ChatStream
}

func (s *streamingStub) Chat(_ context.Context, _ []ai.Message, _ []ai.ToolDef, _ string) (*ai.Response, error) {
	r := s.responses[s.calls]
	s.calls++
	return r, nil
}

func (s *streamingStub) ChatStream(ctx context.Context, m []ai.Message, tools []ai.ToolDef, model string, onDelta ai.DeltaFunc) (*ai.Response, error) {
	s.streamed++
	r, _ := s.Chat(ctx, m, tools, model)
	for _, w := range strings.SplitAfter(r.Content, " ") {
		if w != "" {
			if err := onDelta(w); err != nil {
				return nil, err
			}
		}
	}
	return r, nil
}

func TestAgentChatStream_forwardsDeltasThroughToolLoop(t *testing.T) {
	stub := &streamingStub{responses: []*ai.Response{
		navCall("/settings/users"),
		{Content: "Taking you there now."},
	}}
	var deltas []string

	reply, err := ai.NewAgent(stub, ai.Services{}).ChatStream(context.Background(),
		&ai.ChatRequest{Agent: ai.WorkspaceGuide, Message: "where do I invite a teammate?"}, collect(&deltas))

	require.NoError(t, err)
	assert.Equal(t, 2, stub.streamed, "every model call streams")
	assert.Equal(t, []string{"Taking ", "you ", "there ", "now."}, deltas)
	assert.Equal(t, "Taking you there now.", reply.Text)
	require.NotNil(t, reply.Navigate)
	assert.Equal(t, "/settings/users", reply.Navigate.Path)
}

func TestAgentChatStream_roundLimitNoteIsStreamed(t *testing.T) {
	stub := &streamingStub{responses: []*ai.Response{
		navCall("/dashboard"), navCall("/settings"), navCall("/settings/company"), navCall("/settings/users"), {Content: "Partial."},
	}}
	var deltas []string

	reply, err := ai.NewAgent(stub, ai.Services{}).ChatStream(context.Background(),
		&ai.ChatRequest{Message: "loop"}, collect(&deltas))

	require.NoError(t, err)
	assert.Equal(t, reply.Text, strings.Join(deltas, ""), "streamed text matches the final reply")
	assert.Contains(t, reply.Text, "more steps than I can take in one turn")
}

func TestAgentChatStream_plainChatterSendsWholeReply(t *testing.T) {
	stub := &stubChatter{responses: []*ai.Response{navCall("/x"), {Content: "Done."}}}
	var deltas []string

	reply, err := ai.NewAgent(stub, ai.Services{}).ChatStream(context.Background(),
		&ai.ChatRequest{Message: "go"}, collect(&deltas))

	require.NoError(t, err)
	assert.Equal(t, []string{"Done."}, deltas)
	assert.Equal(t, "Done.", reply.Text)
}

func TestAgentChatStream_deltaErrorAbortsTurn(t *testing.T) {
	stub := &streamingStub{responses: []*ai.Response{{Content: "a b c"}}}
	stop := errors.New("client gone")

	_, err := ai.NewAgent(stub, ai.Services{}).ChatStream(context.Background(),
		&ai.ChatRequest{Message: "hi"}, func(string) error { return stop })

	require.ErrorIs(t, err, stop)
}

func TestAgentChatStream_contextCancelStopsModelCall(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	blocking := chatterFunc(func(ctx context.Context) (*ai.Response, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})

	_, err := ai.NewAgent(blocking, ai.Services{}).ChatStream(ctx, &ai.ChatRequest{Message: "hi"}, nil)

	require.ErrorIs(t, err, context.Canceled)
}

func TestAgentValidateRejectsBeforeAnyCall(t *testing.T) {
	stub := &streamingStub{}
	err := ai.NewAgent(stub, ai.Services{}).Validate(&ai.ChatRequest{Message: ""})
	require.ErrorIs(t, err, ai.ErrInvalidRequest)
	assert.Zero(t, stub.calls)
}

type chatterFunc func(ctx context.Context) (*ai.Response, error)

func (f chatterFunc) Chat(ctx context.Context, _ []ai.Message, _ []ai.ToolDef, _ string) (*ai.Response, error) {
	return f(ctx)
}
