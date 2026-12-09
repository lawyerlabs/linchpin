package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/internal/ai"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/tenant"
)

func putTenant(h *Handlers, user, body string) *httptest.ResponseRecorder {
	return putTenantAs(h, user, auth.TokenKindAccessToken, body)
}

func putTenantAs(h *Handlers, user, kind, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPut, "/tenants/t1", strings.NewReader(body))
	req = withURLParams(req, map[string]string{"tenantID": "t1"})
	req = req.WithContext(context.WithValue(req.Context(), auth.ClaimsContextKey, &auth.Claims{UserID: user, TokenKind: kind}))
	rec := httptest.NewRecorder()
	h.UpdateTenant(rec, req)
	return rec
}

func TestAISwitchBlocksAIRoutes(t *testing.T) {
	repo := newMockTenantRepository()
	repo.addTestTenant("t1", "Workspace", "workspace")
	repo.tenantUsers["t1"] = []tenant.TenantUser{
		{TenantID: "t1", UserID: "admin", Role: tenant.RoleAdmin, IsActive: true},
		{TenantID: "t1", UserID: "viewer", Role: tenant.RoleViewer, IsActive: true},
	}
	llm := &countingChatter{}
	h := &Handlers{aiAgent: ai.NewAgent(llm), chatLLM: fixedChatLLM(llm), tenantService: newTestTenantService(repo)}
	guarded := h.requireAIEnabled(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))

	call := func() int {
		rec := httptest.NewRecorder()
		guarded.ServeHTTP(rec, withURLParams(httptest.NewRequest(http.MethodPost, "/tenants/t1/ai/chat", nil), map[string]string{"tenantID": "t1"}))
		return rec.Code
	}
	require.Equal(t, http.StatusNoContent, call(), "unset switch means on")

	require.Equal(t, http.StatusForbidden, putTenant(h, "viewer", `{"ai_enabled":false}`).Code)
	require.Equal(t, http.StatusBadRequest, putTenant(h, "admin", `{"ai_enabled":false,"name":"x"}`).Code)
	require.Equal(t, http.StatusForbidden, putTenantAs(h, "admin", "", `{"ai_enabled":false}`).Code, "API tokens cannot change the switch")
	require.Nil(t, repo.tenants["t1"].Settings.AIEnabled)

	rec := putTenant(h, "admin", `{"ai_enabled":false}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.False(t, repo.tenants["t1"].Settings.AIOn())
	require.Equal(t, http.StatusForbidden, call())

	require.Equal(t, http.StatusOK, putTenant(h, "admin", `{"ai_enabled":true}`).Code)
	require.Equal(t, http.StatusNoContent, call())
	require.Zero(t, llm.calls)
}

func TestAISwitchFailsClosedForUnknownWorkspace(t *testing.T) {
	h := &Handlers{tenantService: newTestTenantService(newMockTenantRepository())}
	require.False(t, h.aiAllowed(context.Background(), "missing"))
}

func TestFinanceAssistantSharingRequiresStandaloneAdminSession(t *testing.T) {
	repo := newMockTenantRepository()
	repo.addTestTenant("t1", "Workspace", "workspace")
	repo.tenantUsers["t1"] = []tenant.TenantUser{
		{TenantID: "t1", UserID: "admin", Role: tenant.RoleAdmin, IsActive: true},
		{TenantID: "t1", UserID: "viewer", Role: tenant.RoleViewer, IsActive: true},
	}
	h := &Handlers{tenantService: newTestTenantService(repo)}
	require.False(t, repo.tenants["t1"].Settings.FinanceAssistantProvider)
	require.Equal(t, http.StatusForbidden, putTenant(h, "viewer", `{"finance_assistant_provider":true}`).Code)
	require.Equal(t, http.StatusForbidden, putTenantAs(h, "admin", "", `{"finance_assistant_provider":true}`).Code)
	require.Equal(t, http.StatusBadRequest, putTenant(h, "admin", `{"finance_assistant_provider":true,"ai_enabled":false,"name":"new name"}`).Code)
	require.False(t, repo.tenants["t1"].Settings.FinanceAssistantProvider)
	require.True(t, repo.tenants["t1"].Settings.AIOn())
	require.Equal(t, "Workspace", repo.tenants["t1"].Name)
	require.Empty(t, repo.auditEvents["t1"])
	require.Equal(t, http.StatusOK, putTenant(h, "admin", `{"finance_assistant_provider":true}`).Code)
	require.True(t, repo.tenants["t1"].Settings.FinanceAssistantProvider)
	require.Equal(t, http.StatusOK, putTenant(h, "admin", `{"finance_assistant_provider":false}`).Code)
	require.False(t, repo.tenants["t1"].Settings.FinanceAssistantProvider)
}
