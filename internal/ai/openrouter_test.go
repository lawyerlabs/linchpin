package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/stretchr/testify/require"
)

const fakeOpenRouterKey = "synthetic-openrouter-key"

// fakeOpenRouter serves OpenRouter's API under /api/v1 and records every request.
type fakeOpenRouter struct {
	t        *testing.T
	srv      *httptest.Server
	mu       sync.Mutex
	bodies   []map[string]any
	headers  []http.Header
	paths    []string
	chat     func(w http.ResponseWriter, body map[string]any)
	modelsFn func(w http.ResponseWriter)
}

func newFakeOpenRouter(t *testing.T) *fakeOpenRouter {
	f := &fakeOpenRouter{t: t}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.headers = append(f.headers, r.Header.Clone())
		f.paths = append(f.paths, r.URL.Path+"?"+r.URL.RawQuery)
		f.mu.Unlock()
		switch r.URL.Path {
		case "/api/v1/chat/completions":
			var body map[string]any
			raw, _ := io.ReadAll(r.Body)
			require.NoError(t, json.Unmarshal(raw, &body))
			f.mu.Lock()
			f.bodies = append(f.bodies, body)
			f.mu.Unlock()
			f.chat(w, body)
		case "/api/v1/models":
			f.modelsFn(w)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeOpenRouter) provider(appURL string) WorkspaceProvider {
	base := f.srv.URL + "/api"
	return WorkspaceProvider{BaseURL: base, APIKey: fakeOpenRouterKey, Model: "vendor/model", TrustedEndpoint: base, AppURL: appURL}
}

func (f *fakeOpenRouter) client(appURL string) *openRouterClient {
	c, err := newOpenRouter(f.provider(appURL), 0, 0)
	require.NoError(f.t, err)
	return c
}

// checkEveryRequest asserts the privacy routing, key and attribution headers on every recorded request.
func (f *fakeOpenRouter) checkEveryRequest(referer string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	require.NotEmpty(f.t, f.headers)
	for _, h := range f.headers {
		require.Equal(f.t, "Bearer "+fakeOpenRouterKey, h.Get("Authorization"))
		require.Equal(f.t, "Linchpin", h.Get("X-Title"))
		require.Equal(f.t, referer, h.Get("HTTP-Referer"))
	}
	for _, body := range f.bodies {
		provider, ok := body["provider"].(map[string]any)
		require.True(f.t, ok, "provider preferences missing: %v", body)
		require.Equal(f.t, "deny", provider["data_collection"])
		require.Equal(f.t, true, provider["zdr"])
	}
}

func sse(w http.ResponseWriter, events ...string) {
	w.Header().Set("Content-Type", "text/event-stream")
	for _, e := range events {
		_, _ = fmt.Fprintf(w, "data: %s\n\n", e)
	}
}

func jsonReply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func TestOpenRouterChatPlainReply(t *testing.T) {
	f := newFakeOpenRouter(t)
	f.chat = func(w http.ResponseWriter, body map[string]any) {
		require.Equal(t, "override/model", body["model"])
		require.Equal(t, false, body["stream"])
		require.Equal(t, "auto", body["tool_choice"])
		tools := body["tools"].([]any)
		require.Len(t, tools, 1)
		msgs := body["messages"].([]any)
		require.Len(t, msgs, 4)
		assistant := msgs[2].(map[string]any)
		require.Equal(t, "call_0", assistant["tool_calls"].([]any)[0].(map[string]any)["id"])
		require.Equal(t, "call_0", msgs[3].(map[string]any)["tool_call_id"])
		jsonReply(w, http.StatusOK, map[string]any{"id": "gen-1", "object": "chat.completion", "created": 1, "model": "override/model",
			"choices": []any{map[string]any{"index": 0, "finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": "Hello"}}}})
	}
	c := f.client("")
	out, err := c.Chat(context.Background(), []Message{
		{Role: "system", Content: "Be brief"},
		{Role: "user", Content: "hi"},
		{Role: "assistant", ToolCalls: []ToolCall{{ID: "call_0", Type: "function", Function: FunctionCall{Name: "lookup", Arguments: `{}`}}}},
		{Role: "tool", ToolCallID: "call_0", Content: `{"ok":true}`},
	}, []ToolDef{{Type: "function", Function: FunctionSpec{Name: "lookup", Description: "Look up", Parameters: map[string]any{"type": "object"}}}}, "override/model")
	require.NoError(t, err)
	require.Equal(t, "Hello", out.Content)
	require.Empty(t, out.ToolCalls)
	f.checkEveryRequest(defaultAppReferer)
}

func TestOpenRouterChatStreamReply(t *testing.T) {
	f := newFakeOpenRouter(t)
	f.chat = func(w http.ResponseWriter, body map[string]any) {
		require.Equal(t, true, body["stream"])
		require.Equal(t, "vendor/model", body["model"])
		sse(w,
			`{"id":"g","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":"Hel"},"finish_reason":null}]}`,
			`{"id":"g","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"content":"lo"},"finish_reason":"stop"}]}`,
			`[DONE]`)
	}
	var deltas []string
	out, err := f.client("https://app.example.com/reset-password").ChatStream(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, "", func(s string) error {
		deltas = append(deltas, s)
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, "Hello", out.Content)
	require.Equal(t, []string{"Hel", "lo"}, deltas)
	f.checkEveryRequest("https://app.example.com")
}

func TestOpenRouterChatStreamToolCallsSplitAcrossChunks(t *testing.T) {
	f := newFakeOpenRouter(t)
	f.chat = func(w http.ResponseWriter, _ map[string]any) {
		chunk := func(delta string, finish string) string {
			fr := "null"
			if finish != "" {
				fr = `"` + finish + `"`
			}
			return `{"id":"g","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":` + delta + `,"finish_reason":` + fr + `}]}`
		}
		sse(w,
			chunk(`{"tool_calls":[{"index":1,"id":"call_b","type":"function","function":{"name":"second","arguments":"{\"b\":"}}]}`, ""),
			chunk(`{"tool_calls":[{"index":0,"id":"call_a","type":"function","function":{"name":"first","arguments":""}}]}`, ""),
			chunk(`{"tool_calls":[{"index":0,"function":{"arguments":"{\"a\":1}"}}]}`, ""),
			chunk(`{"tool_calls":[{"index":1,"function":{"arguments":"2}"}}]}`, "tool_calls"),
			`[DONE]`)
	}
	out, err := f.client("").ChatStream(context.Background(), []Message{{Role: "user", Content: "go"}}, nil, "", nil)
	require.NoError(t, err)
	require.Equal(t, []ToolCall{
		{ID: "call_a", Type: "function", Function: FunctionCall{Name: "first", Arguments: `{"a":1}`}},
		{ID: "call_b", Type: "function", Function: FunctionCall{Name: "second", Arguments: `{"b":2}`}},
	}, out.ToolCalls)
	f.checkEveryRequest(defaultAppReferer)
}

func TestOpenRouterStreamCompletion(t *testing.T) {
	const partial = `{"id":"g","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"content":"Half an"},"finish_reason":null}]}`
	const finish = `{"id":"g","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"content":" answer"},"finish_reason":"stop"}]}`

	t.Run("cut off before finish", func(t *testing.T) {
		f := newFakeOpenRouter(t)
		f.chat = func(w http.ResponseWriter, _ map[string]any) { sse(w, partial) }
		_, err := f.client("").ChatStream(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, "", nil)
		require.EqualError(t, err, "stream ended before the reply was complete")
	})
	t.Run("finish_reason without DONE", func(t *testing.T) {
		f := newFakeOpenRouter(t)
		f.chat = func(w http.ResponseWriter, _ map[string]any) { sse(w, partial, finish) }
		out, err := f.client("").ChatStream(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, "", nil)
		require.NoError(t, err)
		require.Equal(t, "Half an answer", out.Content)
	})
	t.Run("plain JSON reply to a stream request", func(t *testing.T) {
		f := newFakeOpenRouter(t)
		f.chat = func(w http.ResponseWriter, _ map[string]any) {
			jsonReply(w, http.StatusOK, map[string]any{"id": "g", "object": "chat.completion", "created": 1, "model": "m",
				"choices": []any{map[string]any{"index": 0, "finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": "Whole"}}}})
		}
		var deltas []string
		out, err := f.client("").ChatStream(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, "", func(s string) error {
			deltas = append(deltas, s)
			return nil
		})
		require.NoError(t, err)
		require.Equal(t, "Whole", out.Content)
		require.Equal(t, []string{"Whole"}, deltas)
	})
}

func TestOpenRouterErrorStatus(t *testing.T) {
	t.Run("upstream error is not retried", func(t *testing.T) {
		f := newFakeOpenRouter(t)
		f.chat = func(w http.ResponseWriter, _ map[string]any) {
			jsonReply(w, http.StatusInternalServerError, map[string]any{"error": map[string]any{"code": 500, "message": "boom"}})
		}
		_, err := f.client("").Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, "")
		require.Error(t, err)
		require.NotErrorIs(t, err, ErrNoPrivateProvider)
		require.Len(t, f.bodies, 1, "a failed call must not be retried")
		_, err = f.client("").ChatStream(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, "", nil)
		require.Error(t, err)
		require.Len(t, f.bodies, 2)
	})
	t.Run("unauthorized", func(t *testing.T) {
		f := newFakeOpenRouter(t)
		f.chat = func(w http.ResponseWriter, _ map[string]any) {
			jsonReply(w, http.StatusUnauthorized, map[string]any{"error": map[string]any{"code": 401, "message": "No auth credentials found"}})
		}
		_, err := f.client("").Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, "")
		require.Error(t, err)
		require.NotContains(t, err.Error(), fakeOpenRouterKey)
	})
	t.Run("no provider meets the privacy settings", func(t *testing.T) {
		f := newFakeOpenRouter(t)
		f.chat = func(w http.ResponseWriter, _ map[string]any) {
			jsonReply(w, http.StatusNotFound, map[string]any{"error": map[string]any{"code": 404,
				"message": "No endpoints found matching your data policy (Zero data retention). Configure: https://openrouter.ai/settings/privacy"}})
		}
		_, err := f.client("").Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, "")
		require.ErrorIs(t, err, ErrNoPrivateProvider)
		require.Equal(t, "No provider for this model meets the privacy settings; choose another model", err.Error())
		_, err = f.client("").ChatStream(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, "", nil)
		require.ErrorIs(t, err, ErrNoPrivateProvider)
		_, err = f.client("").Complete(context.Background(), "system", []moduleapi.ContentPart{{Text: "draft"}})
		require.ErrorIs(t, err, ErrNoPrivateProvider)
		require.ErrorIs(t, err, ErrProviderCall)
		f.checkEveryRequest(defaultAppReferer)
	})
}

func TestOpenRouterModelsOnlyToolCapable(t *testing.T) {
	f := newFakeOpenRouter(t)
	model := func(id string, params ...string) map[string]any {
		return map[string]any{"id": id, "canonical_slug": id, "name": id, "created": 1, "context_length": 1000,
			"architecture": map[string]any{"modality": "text->text", "input_modalities": []string{"text"}, "output_modalities": []string{"text"}, "tokenizer": "Other", "instruct_type": nil},
			"pricing":      map[string]any{"prompt": "0", "completion": "0"},
			"top_provider": map[string]any{"is_moderated": false}, "per_request_limits": nil, "default_parameters": nil,
			"endpoints": []string{}, "supported_voices": []string{}, "links": map[string]any{"details": "x"},
			"supported_parameters": params}
	}
	f.modelsFn = func(w http.ResponseWriter) {
		data := []any{model("with/tools", "tools", "temperature"), model("no/tools", "temperature")}
		for i := range maxModelIDs + 5 {
			data = append(data, model(fmt.Sprintf("bulk/m%d", i), "tools"))
		}
		jsonReply(w, http.StatusOK, map[string]any{"data": data, "links": map[string]any{}, "total_count": len(data)})
	}
	ids, err := f.client("").Models(context.Background())
	require.NoError(t, err)
	require.Len(t, ids, maxModelIDs)
	require.Equal(t, "with/tools", ids[0])
	require.NotContains(t, ids, "no/tools")
	require.Contains(t, f.paths[0], "supported_parameters=tools")
	f.checkEveryRequest(defaultAppReferer)
}

func TestOpenRouterComplete(t *testing.T) {
	f := newFakeOpenRouter(t)
	f.chat = func(w http.ResponseWriter, body map[string]any) {
		require.Equal(t, "vendor/model", body["model"])
		require.NotContains(t, body, "tools")
		raw, _ := json.Marshal(body["messages"])
		input := string(raw)
		require.NotContains(t, input, fakeOpenRouterKey)
		for _, want := range []string{"System prompt", "Work instructions", "case excerpt", "evidence.pdf", "data:application/pdf;base64,Ynl0ZXM=", `"image_url"`, "data:image/png;base64,"} {
			require.Contains(t, input, want)
		}
		jsonReply(w, http.StatusOK, map[string]any{"id": "g", "object": "chat.completion", "created": 1, "model": "m",
			"choices": []any{map[string]any{"index": 0, "finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": "Draft to review"}}}})
	}
	c, err := newOpenRouter(f.provider(""), 0, maxCompletionReply)
	require.NoError(t, err)
	draft, err := c.Complete(context.Background(), "System prompt", []moduleapi.ContentPart{
		{Text: "Work instructions"},
		{File: &moduleapi.DraftFile{ID: "text-id", Name: "evidence.txt", ContentType: "text/plain", Data: []byte("case excerpt")}},
		{File: &moduleapi.DraftFile{ID: "pdf-id", Name: "evidence.pdf", ContentType: "application/pdf", Data: []byte("bytes")}},
		{File: &moduleapi.DraftFile{ID: "image-id", Name: "page.png", ContentType: "image/png", Data: []byte("image")}},
	})
	require.NoError(t, err)
	require.Equal(t, "Draft to review", draft)
	f.checkEveryRequest(defaultAppReferer)

	f.chat = func(w http.ResponseWriter, _ map[string]any) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"` + strings.Repeat("x", maxCompletionReply) + `"}}]}`))
	}
	_, err = c.Complete(context.Background(), "System prompt", []moduleapi.ContentPart{{Text: "x"}})
	require.ErrorIs(t, err, ErrProviderCall, "an oversized reply is refused")
}

func TestOpenRouterIgnoresSDKEnvironment(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "env-key")
	t.Setenv("OPENROUTER_HTTP_REFERER", "https://env.example")
	t.Setenv("OPENROUTER_X_TITLE", "Env title")
	f := newFakeOpenRouter(t)
	f.chat = func(w http.ResponseWriter, _ map[string]any) {
		jsonReply(w, http.StatusOK, map[string]any{"id": "g", "object": "chat.completion", "created": 1, "model": "m",
			"choices": []any{map[string]any{"index": 0, "finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": "ok"}}}})
	}
	_, err := f.client("").Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, "")
	require.NoError(t, err)
	f.checkEveryRequest(defaultAppReferer)
}

func TestWorkspaceProviderSelection(t *testing.T) {
	for url, want := range map[string]bool{
		"https://openrouter.ai/api":         true,
		"https://openrouter.ai/api/v1/":     true,
		"https://OpenRouter.ai/api":         true,
		"http://openrouter.ai/api":          false,
		"https://openrouter.ai:8443/api":    false,
		"https://api.openrouter.ai/api":     false,
		"https://openrouter.ai.example/api": false,
		"https://llm.example/v1":            false,
	} {
		require.Equal(t, want, IsOpenRouter(url), url)
	}

	chat, err := NewWorkspaceChat(WorkspaceProvider{BaseURL: "https://openrouter.ai/api", APIKey: "key", Model: "vendor/model"})
	require.NoError(t, err)
	require.IsType(t, &openRouterClient{}, chat)
	chat, err = NewWorkspaceChat(WorkspaceProvider{BaseURL: "https://llm.example", APIKey: "key"})
	require.NoError(t, err)
	require.IsType(t, &Client{}, chat)
	_, err = NewWorkspaceChat(WorkspaceProvider{BaseURL: "http://llm.example", APIKey: "key"})
	require.ErrorIs(t, err, ErrProviderDestination)

	completer, err := NewWorkspaceCompleterFor(WorkspaceProvider{BaseURL: "https://openrouter.ai/api", APIKey: "key", Model: "vendor/model"})
	require.NoError(t, err)
	require.IsType(t, &openRouterClient{}, completer)
	completer, err = NewWorkspaceCompleterFor(WorkspaceProvider{BaseURL: "https://llm.example", APIKey: "key", Model: "m"})
	require.NoError(t, err)
	require.IsType(t, &WorkspaceCompleter{}, completer)
	_, err = NewWorkspaceCompleterFor(WorkspaceProvider{BaseURL: "https://openrouter.ai/api", APIKey: "key"})
	require.ErrorIs(t, err, moduleapi.ErrProviderUnavailable)
	_, err = NewWorkspaceCompleterFor(WorkspaceProvider{BaseURL: "https://openrouter.ai/api", Model: "m"})
	require.ErrorIs(t, err, moduleapi.ErrProviderUnavailable)
}

func TestNonOpenRouterProviderKeepsStdlibClient(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/chat/completions", r.URL.Path)
		require.Empty(t, r.Header.Get("X-Title"))
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		jsonReply(w, http.StatusOK, map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": "plain"}}}})
	}))
	defer srv.Close()
	chat, err := NewWorkspaceChat(WorkspaceProvider{BaseURL: srv.URL, APIKey: "key", Model: "m", TrustedEndpoint: srv.URL})
	require.NoError(t, err)
	require.IsType(t, &Client{}, chat)
	out, err := chat.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, "")
	require.NoError(t, err)
	require.Equal(t, "plain", out.Content)
	require.NotContains(t, body, "provider", "privacy routing is OpenRouter-only")
}
