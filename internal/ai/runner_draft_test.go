package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWorkspaceDraftProvider(t *testing.T) {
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
		for _, want := range []string{"Work instructions", "Source document:text-id", "case excerpt", "evidence.pdf", "data:application/pdf;base64,Ynl0ZXM=", "image_url"} {
			require.Contains(t, input, want)
		}
		require.NotContains(t, input, key)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Draft to review"}}]}`))
	}))
	defer srv.Close()
	p, err := NewWorkspaceDraftProvider(srv.URL+"/v1", key, "workspace-model", srv.URL+"/v1")
	require.NoError(t, err)

	draft, err := p.Generate(context.Background(), DraftInput{Instructions: "Work instructions", Files: []DraftFile{
		{"text-id", "evidence.txt", "text/plain", []byte("case excerpt")}, {"pdf-id", "evidence.pdf", "application/pdf", []byte("bytes")}, {"image-id", "page.png", "image/png", []byte("image")},
	}})
	require.NoError(t, err)
	require.Equal(t, "Draft to review", draft)
	for _, addr := range []string{"localhost:443", "127.0.0.1:443", "169.254.169.254:443", "10.2.3.4:443", "100.64.1.2:443", "[::1]:443", "[fd00::1]:443"} {
		require.Error(t, publicProviderAddress("tcp", addr, nil))
	}
	require.NoError(t, publicProviderAddress("tcp", "8.8.8.8:443", nil))
	for _, endpoint := range []string{"http://example.com", "https://user@example.com", "https://example.com?token=secret"} {
		_, err := NewWorkspaceDraftProvider(endpoint, key, "model", "")
		require.Error(t, err)
	}
}

func TestDraftProviderRequiresModelButChatClientDoesNot(t *testing.T) {
	_, err := NewWorkspaceDraftProvider("https://llm.example", "key", "", "")
	require.ErrorIs(t, err, ErrDraftProvider)
	_, err = NewWorkspaceClient("https://llm.example", "key", "", "")
	require.NoError(t, err, "listing models must not need a chat model")
}
