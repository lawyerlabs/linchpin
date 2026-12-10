package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/tenant"
)

const tenantRoutePrefix = "/api/v1/tenants/{tenantID}/"

func isWriteMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}

// Every state-changing tenant route must either be classified to a permission that a
// viewer lacks or be an explicitly exempt route whose
// handler enforces its own checks. A new route that falls through fails this test.
func TestEveryTenantWriteRouteIsPermissionClassified(t *testing.T) {
	t.Setenv("DEMO_MODE", "false")
	cfg := &Config{AllowedOrigins: []string{"http://localhost:5173"}}
	router := setupRouter(cfg, &Handlers{}, auth.NewTokenService("secret", time.Minute, time.Hour))

	viewer := tenant.GetRolePermissions(tenant.RoleViewer)
	accountant := tenant.GetRolePermissions(tenant.RoleAccountant)
	admin := tenant.GetRolePermissions(tenant.RoleAdmin)

	checked := 0
	err := chi.Walk(router, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if !isWriteMethod(method) || !strings.HasPrefix(route, tenantRoutePrefix) {
			return nil
		}
		sub := strings.TrimPrefix(route, tenantRoutePrefix)
		rule := tenantWriteRule(method, sub)
		checked++
		if rule.exempt {
			return nil
		}
		if assert.NotNil(t, rule.check, "%s %s has no permission rule", method, route) {
			assert.True(t, rule.check(accountant), "%s %s must allow accountant", method, route)
			assert.True(t, rule.check(admin), "%s %s must allow admin", method, route)
			assert.False(t, rule.check(viewer), "%s %s must deny viewer", method, route)
		}
		return nil
	})
	require.NoError(t, err)
	assert.Greater(t, checked, 50, "route walk should find the tenant write routes")
}

func TestTenantWriteRuleClassification(t *testing.T) {
	tests := []struct {
		method, sub string
		exempt      bool
		viewerOK    bool
	}{
		{http.MethodPost, "ai/chat", true, true},
		{http.MethodDelete, "ai/conversations/c1", false, false},
		{http.MethodPost, "modules/assistant/chat", true, true},
		{http.MethodDelete, "modules/assistant/conversations/c1", true, true},
		{http.MethodDelete, "modules/assistant/conversations/c1/x", false, false},
		{http.MethodPost, "modules/assistant/conversations", false, false},
		{http.MethodPost, "modules/other/chat", false, false},
		{http.MethodPost, "modules/finance/activate", true, true},
		{http.MethodPut, "modules/finance/activate", false, false},
		{http.MethodPost, "modules/finance/x/activate", false, false},
		{http.MethodPost, "contacts", false, false},
		{http.MethodPut, "contacts/abc", false, false},
		{http.MethodPost, "matters/abc/tasks", false, false},
		{http.MethodPut, "tasks/abc/pin", true, true},
		{http.MethodPost, "files", false, false},
		// exempt: user self-service or handler-level checks
		{http.MethodDelete, "users/u1/sessions", true, true},
		{http.MethodPost, "api-tokens", true, true},
		{http.MethodPost, "invitations", true, true},
		{http.MethodPost, "complete-onboarding", true, true},
		{http.MethodPut, "", true, true},
	}
	viewer := tenant.GetRolePermissions(tenant.RoleViewer)
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.sub, func(t *testing.T) {
			rule := tenantWriteRule(tt.method, tt.sub)
			assert.Equal(t, tt.exempt, rule.exempt)
			if !rule.exempt {
				require.NotNil(t, rule.check)
				assert.Equal(t, tt.viewerOK, rule.check(viewer))
			}
		})
	}
}

func TestRequireTenantWritePermissionMiddleware(t *testing.T) {
	tenantRepo := newMockTenantRepository()
	tenantRepo.addTestTenant("tenant-1", "Tenant One", "tenant-one")
	now := time.Now()
	tenantRepo.tenantUsers["tenant-1"] = []tenant.TenantUser{
		{TenantID: "tenant-1", UserID: "viewer-1", Role: tenant.RoleViewer, IsActive: true, CreatedAt: now},
		{TenantID: "tenant-1", UserID: "accountant-1", Role: tenant.RoleAccountant, IsActive: true, CreatedAt: now},
		{TenantID: "tenant-1", UserID: "admin-1", Role: tenant.RoleAdmin, IsActive: true, CreatedAt: now},
	}
	h := &Handlers{tenantService: newTestTenantService(tenantRepo)}

	r := chi.NewRouter()
	r.Route("/tenants/{tenantID}", func(r chi.Router) {
		r.Use(h.TenantContext)
		r.Use(h.RequireTenantWritePermission)
		r.HandleFunc("/*", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	})

	tests := []struct {
		name       string
		user       string
		staleRole  string
		method     string
		path       string
		wantStatus int
	}{
		{"viewer cannot create contact", "viewer-1", tenant.RoleViewer, http.MethodPost, "/tenants/tenant-1/contacts", http.StatusForbidden},
		{"viewer cannot delete contact", "viewer-1", tenant.RoleViewer, http.MethodDelete, "/tenants/tenant-1/contacts/c1", http.StatusForbidden},
		{"viewer can pin a task", "viewer-1", tenant.RoleViewer, http.MethodPut, "/tenants/tenant-1/tasks/t1/pin", http.StatusNoContent},
		{"viewer cannot flag a task", "viewer-1", tenant.RoleViewer, http.MethodPatch, "/tenants/tenant-1/tasks/t1", http.StatusForbidden},
		{"viewer can read contacts", "viewer-1", tenant.RoleViewer, http.MethodGet, "/tenants/tenant-1/contacts", http.StatusNoContent},
		{"viewer can manage own sessions", "viewer-1", tenant.RoleViewer, http.MethodDelete, "/tenants/tenant-1/users/viewer-1/sessions", http.StatusNoContent},
		{"stale admin claim cannot bypass viewer role", "viewer-1", tenant.RoleAdmin, http.MethodPost, "/tenants/tenant-1/matters/m1/tasks", http.StatusForbidden},
		{"accountant can create contact", "accountant-1", tenant.RoleViewer, http.MethodPost, "/tenants/tenant-1/contacts", http.StatusNoContent},
		{"accountant can create task", "accountant-1", tenant.RoleViewer, http.MethodPost, "/tenants/tenant-1/matters/m1/tasks", http.StatusNoContent},
		{"admin can upload file", "admin-1", tenant.RoleViewer, http.MethodPost, "/tenants/tenant-1/files", http.StatusNoContent},
		{"unclassified write defaults to deny for viewer", "viewer-1", tenant.RoleViewer, http.MethodPost, "/tenants/tenant-1/some-future-resource", http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			claims := createTestClaims(tt.user, tt.user+"@example.com", "tenant-1", tt.staleRole)
			req := makeAuthenticatedRequest(tt.method, tt.path, nil, claims)
			rr := httptest.NewRecorder()
			r.ServeHTTP(rr, req)
			assert.Equal(t, tt.wantStatus, rr.Code, "body: %s", rr.Body.String())
		})
	}
}
