package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/stretchr/testify/require"
)

func TestAgentManagementChecksWorkspaceRole(t *testing.T) {
	h, repo := setupAuthTestHandlers()
	const workspace = "tenant-1"
	for _, role := range []string{tenant.RoleOwner, tenant.RoleAdmin, tenant.RoleAccountant, tenant.RoleViewer, auth.RoleAgent} {
		repo.tenantUsers[workspace] = append(repo.tenantUsers[workspace], tenant.TenantUser{UserID: role, Role: role, IsActive: true})
	}
	r := chi.NewRouter()
	r.Route("/tenants/{tenantID}", func(r chi.Router) {
		r.Use(h.TenantContext, h.RequireTenantWritePermission)
		registerAgentMemberRoutes(r, h)
	})
	for _, tt := range []struct {
		role, method, path string
		code               int
	}{
		{tenant.RoleViewer, "GET", "/agent-members", 403},
		{tenant.RoleAccountant, "GET", "/agent-members", 403},
		{tenant.RoleAccountant, "POST", "/agent-members", 403},
		{tenant.RoleAccountant, "PATCH", "/agent-members/invalid", 403},
		{tenant.RoleAccountant, "DELETE", "/agent-members/invalid", 403},
		{auth.RoleAgent, "GET", "/agent-members", 403},
		{tenant.RoleAdmin, "PUT", "/agent-members/pause", 403},
		{tenant.RoleOwner, "PUT", "/agent-members/pause", 400},
		{tenant.RoleAdmin, "PATCH", "/agent-members/invalid", 400},
	} {
		t.Run(tt.role+tt.method+tt.path, func(t *testing.T) {
			claims := &auth.Claims{UserID: tt.role, TenantID: workspace, Role: tenant.RoleOwner, TokenKind: auth.TokenKindAccessToken}
			req := makeAuthenticatedRequest(tt.method, "/tenants/"+workspace+tt.path, map[string]string{}, claims)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			require.Equal(t, tt.code, w.Code)
		})
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/tenants/"+workspace+"/agent-members", nil))
	require.Equal(t, http.StatusUnauthorized, w.Code)
}
