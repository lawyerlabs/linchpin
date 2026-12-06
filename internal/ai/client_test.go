package ai_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lawyerlabs/linchpin/internal/ai"
	"github.com/stretchr/testify/require"
)

func TestClientChat_textReply(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/chat/completions", r.URL.Path)
		require.Equal(t, "Bearer test-key", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"role": "assistant", "content": "Hello"}},
			},
		})
	}))
	defer srv.Close()

	c := ai.NewClient(srv.URL, "test-key", "test-model", 10)
	resp, err := c.Chat(context.Background(), []ai.Message{{Role: "user", Content: "hi"}}, nil, "")
	require.NoError(t, err)
	require.Equal(t, "Hello", resp.Content)
	require.Empty(t, resp.ToolCalls)
}

func TestClientChat_toolCallReply(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{
					"role":    "assistant",
					"content": nil,
					"tool_calls": []map[string]any{
						{
							"id":   "call_1",
							"type": "function",
							"function": map[string]any{
								"name":      "list_invoices",
								"arguments": `{"limit":5}`,
							},
						},
					},
				}},
			},
		})
	}))
	defer srv.Close()

	c := ai.NewClient(srv.URL, "", "test-model", 10)
	resp, err := c.Chat(context.Background(), []ai.Message{{Role: "user", Content: "show invoices"}}, nil, "")
	require.NoError(t, err)
	require.Len(t, resp.ToolCalls, 1)
	require.Equal(t, "list_invoices", resp.ToolCalls[0].Function.Name)
}

func TestClientChat_httpError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
	}))
	defer srv.Close()

	c := ai.NewClient(srv.URL, "bad-key", "model", 10)
	_, err := c.Chat(context.Background(), []ai.Message{{Role: "user", Content: "hi"}}, nil, "")
	require.Error(t, err)
	require.Contains(t, err.Error(), "401")
}

func TestClientChat_trailingSlashV1(t *testing.T) {
	// Ensure /v1 suffix on baseURL doesn't double up
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"role": "assistant", "content": "ok"}},
			},
		})
	}))
	defer srv.Close()

	c := ai.NewClient(srv.URL+"/v1/", "", "m", 10)
	_, err := c.Chat(context.Background(), []ai.Message{{Role: "user", Content: "x"}}, nil, "")
	require.NoError(t, err)
	require.Equal(t, "/v1/chat/completions", gotPath)
}
