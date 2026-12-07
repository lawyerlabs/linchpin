package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/stretchr/testify/require"
)

func TestWorkspaceCompleter(t *testing.T) {
	const key = "synthetic-provider-key"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer "+key, r.Header.Get("Authorization"))
		require.Equal(t, "/v1/chat/completions", r.URL.Path)
		var body struct {
			Model    string
			Messages []struct {
				Role    string
				Content json.RawMessage
			}
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		require.Equal(t, "workspace-model", body.Model)
		require.Len(t, body.Messages, 2)
		input := string(body.Messages[1].Content)
		require.Contains(t, string(body.Messages[0].Content), "System prompt")
		for _, want := range []string{"Work instructions", "Source document:text-id", "case excerpt", "evidence.pdf", "data:application/pdf;base64,Ynl0ZXM=", "image_url"} {
			require.Contains(t, input, want)
		}
		require.NotContains(t, input, key)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Draft to review"}}]}`))
	}))
	defer srv.Close()
	p, err := NewWorkspaceCompleter(srv.URL+"/v1", key, "workspace-model", srv.URL+"/v1")
	require.NoError(t, err)

	draft, err := p.Complete(context.Background(), "System prompt", []moduleapi.ContentPart{
		{Text: "Work instructions"}, {Text: "Source document:text-id (evidence.txt)"},
		{File: &moduleapi.DraftFile{ID: "text-id", Name: "evidence.txt", ContentType: "text/plain", Data: []byte("case excerpt")}},
		{File: &moduleapi.DraftFile{ID: "pdf-id", Name: "evidence.pdf", ContentType: "application/pdf", Data: []byte("bytes")}},
		{File: &moduleapi.DraftFile{ID: "image-id", Name: "page.png", ContentType: "image/png", Data: []byte("image")}},
	})
	require.NoError(t, err)
	require.Equal(t, "Draft to review", draft)
	for _, addr := range []string{"localhost:443", "127.0.0.1:443", "169.254.169.254:443", "10.2.3.4:443", "100.64.1.2:443", "[::1]:443", "[fd00::1]:443"} {
		require.Error(t, publicProviderAddress("tcp", addr, nil))
	}
	require.NoError(t, publicProviderAddress("tcp", "8.8.8.8:443", nil))
	for _, endpoint := range []string{"http://example.com", "https://user@example.com", "https://example.com?token=secret"} {
		_, err := NewWorkspaceCompleter(endpoint, key, "model", "")
		require.Error(t, err)
	}
}

func TestCompleterRequiresModelButChatClientDoesNot(t *testing.T) {
	_, err := NewWorkspaceCompleter("https://llm.example", "key", "", "")
	require.ErrorIs(t, err, moduleapi.ErrProviderUnavailable)
	_, err = NewWorkspaceClient("https://llm.example", "key", "", "")
	require.NoError(t, err, "listing models must not need a chat model")
}
