package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/credentials"
	"github.com/lawyerlabs/linchpin/internal/tenant"
)

// fakeProviderRequest is one chat/completions call a fake provider received.
type fakeProviderRequest struct {
	Authorization string
	Model         string
	Stream        bool
}

// fakeProvider is an OpenAI-compatible endpoint that records calls and answers each with reply.
type fakeProvider struct {
	*httptest.Server
	mu       sync.Mutex
	requests []fakeProviderRequest
	reply    string
	status   int // when non-zero, every call fails with this status
}

func newFakeProvider(t *testing.T, reply string) *fakeProvider {
	t.Helper()
	p := &fakeProvider{reply: reply}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p.status != 0 {
			w.WriteHeader(p.status)
			_, _ = fmt.Fprint(w, `{"error":"upstream rejected key"}`)
			return
		}
		if r.URL.Path == "/v1/models" {
			_, _ = fmt.Fprint(w, `{"data":[{"id":"m1"}]}`)
			return
		}
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Model  string `json:"model"`
			Stream bool   `json:"stream"`
		}
		_ = json.Unmarshal(body, &req)
		p.mu.Lock()
		p.requests = append(p.requests, fakeProviderRequest{Authorization: r.Header.Get("Authorization"), Model: req.Model, Stream: req.Stream})
		p.mu.Unlock()
		if req.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", p.reply)
			_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": p.reply}}}})
	}))
	t.Cleanup(p.Close)
	return p
}

// chatProviderFixture is a configured credential service plus the handlers that use it.
// AI_TRUSTED_PROVIDER_URL is set to the fake provider so its loopback address is admitted.
type chatProviderFixture struct {
	h    *Handlers
	repo *memoryCredentialRepo
}

func newChatProviderFixture(t *testing.T, base *Handlers, provider *fakeProvider) *chatProviderFixture {
	t.Helper()
	t.Setenv("AI_TRUSTED_PROVIDER_URL", provider.URL)
	svc, repo := testCredentialService(t)
	tenantRepo := newMockTenantRepository()
	tenantRepo.addTestTenant("tenant-1", "Workspace One", "workspace-one")
	tenantRepo.addTestTenant("tenant-2", "Workspace Two", "workspace-two")
	h := *base
	h.credentialService = svc
	h.tenantService = tenant.NewServiceWithRepository(tenantRepo)
	return &chatProviderFixture{h: &h, repo: repo}
}

// configureProvider stores a provider entry with its key and acknowledges it, as an admin does.
func (f *chatProviderFixture) configureProvider(t *testing.T, provider, endpoint, key, model string) {
	t.Helper()
	values := map[string]string{credentials.FieldBaseURL: endpoint, credentials.FieldAPIKey: key}
	if provider != credentials.ProviderAI {
		values[credentials.FieldLabel] = "Test " + provider
	}
	if model != "" {
		values[credentials.FieldModel] = model
	}
	require.NoError(t, f.h.credentialService.Put(t.Context(), "tenant-1", "admin-1", provider, values))
	require.NoError(t, f.h.credentialService.Acknowledge(t.Context(), "tenant-1", "admin-1", provider))
}

// signedInClaims are access-token claims, the only kind chat accepts from a user.
func signedInClaims(userID, email, tenantID, role string) *auth.Claims {
	claims := createTestClaims(userID, email, tenantID, role)
	claims.TokenKind = auth.TokenKindAccessToken
	return claims
}
