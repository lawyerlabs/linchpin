package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/internal/ai"
	"github.com/lawyerlabs/linchpin/internal/credentials"
	"github.com/lawyerlabs/linchpin/internal/tenant"
)

const providerTestKey = "sk-provider-test-key-987654"

// newRoutedFixture wires the real workspace chat resolver over a fake credential store.
func newRoutedFixture(t *testing.T, provider *fakeProvider) *chatProviderFixture {
	t.Helper()
	f := newChatProviderFixture(t, &Handlers{aiAgent: ai.NewAgent(nil, ai.Services{})}, provider)
	f.h.chatLLM = workspaceChatResolver(f.h.credentialService)
	return f
}

func TestAgentModelUnknownAgentIsNotFound(t *testing.T) {
	provider := newFakeProvider(t, "ok")
	f := newRoutedFixture(t, provider)
	admin := signedInClaims("admin-1", "admin@example.com", "tenant-1", tenant.RoleAdmin)
	req := withURLParams(makeAuthenticatedRequest(http.MethodPut, "/tenants/tenant-1/agent-models/nope", map[string]string{"provider": "ai", "model": "m"}, admin), map[string]string{"tenantID": "tenant-1", "agentID": "nope"})
	rec := httptest.NewRecorder()
	f.h.PutAgentModel(rec, req)
	require.Equal(t, http.StatusNotFound, rec.Code)
}

func TestProviderTestEndpointDoesNotEchoUpstream(t *testing.T) {
	provider := newFakeProvider(t, "ok")
	provider.status = http.StatusUnauthorized
	f := newRoutedFixture(t, provider)
	f.configureProvider(t, credentials.ProviderAI, provider.URL, providerTestKey, "m1")
	admin := signedInClaims("admin-1", "admin@example.com", "tenant-1", tenant.RoleAdmin)
	req := withURLParams(makeAuthenticatedRequest(http.MethodPost, "/tenants/tenant-1/credentials/ai/test", nil, admin), map[string]string{"tenantID": "tenant-1", "provider": "ai"})
	rec := httptest.NewRecorder()
	f.h.TestCredentials(rec, req)
	require.Equal(t, http.StatusBadGateway, rec.Code, rec.Body.String())
	require.NotContains(t, rec.Body.String(), providerTestKey)
}
