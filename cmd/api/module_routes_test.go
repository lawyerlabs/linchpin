package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/go-chi/chi/v5"
	"github.com/lawyerlabs/linchpin/internal/modules"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/stretchr/testify/require"
)

// This module uses only the public extension contract.
func registerSample(host moduleapi.Host) {
	status := func(moduleapi.Services) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }
	}
	host.Register(moduleapi.Module{
		ID: "sample", Version: "1", Capabilities: []string{"sample"}, Navigation: []moduleapi.NavigationEntry{{Label: "Sample", Path: "/modules/sample"}}, Permissions: []string{"read"},
		Migrations: fstest.MapFS{"001.sql": {Data: []byte("SELECT 1")}},
		Routes:     []moduleapi.Route{{Method: http.MethodGet, Path: "/status", Handler: status}},
	})
}

func TestInstalledModuleRoute(t *testing.T) {
	registerSample(modules.Installed)
	defer delete(modules.Installed, "sample")
	r := chi.NewRouter()
	registerModuleRoutes(r, &Handlers{})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/modules/sample/status", nil))
	require.Equal(t, http.StatusNoContent, w.Code)
}

func TestModuleRoutesServeOnlyInstalledModules(t *testing.T) {
	registerSample(modules.Installed)
	defer delete(modules.Installed, "sample")

	h := &Handlers{}
	r := chi.NewRouter()
	registerModuleRoutes(r, h)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/modules/sample/status", nil))
	require.Equal(t, http.StatusNoContent, w.Code)

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/modules/unknown-module/status", nil))
	require.Equal(t, http.StatusNotFound, w.Code)

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/modules", nil))
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), `"id":"sample"`)
	if editionFinanceRegistered {
		require.Contains(t, w.Body.String(), `"id":"finance"`)
	} else {
		require.NotContains(t, w.Body.String(), `"id":"finance"`)
	}
}

func TestModuleRoutePermission(t *testing.T) {
	ok := func(moduleapi.Services) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }
	}
	modules.Installed.Register(moduleapi.Module{
		ID: "gated", Version: "1", Migrations: fstest.MapFS{},
		Routes: []moduleapi.Route{{Method: http.MethodGet, Path: "/settings", Permission: moduleapi.PermManageSettings, Handler: ok}},
	})
	defer delete(modules.Installed, "gated")
	repo := newMockTenantRepository()
	repo.addTestTenant("t1", "Workspace", "workspace")
	repo.tenantUsers["t1"] = []tenant.TenantUser{
		{TenantID: "t1", UserID: "owner", Role: tenant.RoleOwner, IsActive: true},
		{TenantID: "t1", UserID: "member", Role: tenant.RoleViewer, IsActive: true},
	}
	r := chi.NewRouter()
	registerModuleRoutes(r, &Handlers{tenantService: newTestTenantService(repo)})

	for user, want := range map[string]int{"member": http.StatusForbidden, "owner": http.StatusNoContent} {
		req := httptest.NewRequest("GET", "/modules/gated/settings", nil)
		req = req.WithContext(contextWithClaims(req.Context(), createTestClaims(user, "", "t1", "")))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, want, w.Code, user)
	}
}

func TestModuleRouteUnknownPermissionPanics(t *testing.T) {
	modules.Installed.Register(moduleapi.Module{
		ID: "typo", Version: "1", Migrations: fstest.MapFS{},
		Routes: []moduleapi.Route{{Method: http.MethodGet, Path: "/x", Permission: "admin", Handler: func(moduleapi.Services) http.HandlerFunc { return nil }}},
	})
	defer delete(modules.Installed, "typo")
	require.Panics(t, func() { registerModuleRoutes(chi.NewRouter(), &Handlers{}) })
}

// approve_entries is a registered route permission held by owners and admins, not accountants.
func TestModuleRouteApproveEntriesPermission(t *testing.T) {
	ok := func(moduleapi.Services) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }
	}
	modules.Installed.Register(moduleapi.Module{
		ID: "approving", Version: "1", Migrations: fstest.MapFS{},
		Routes: []moduleapi.Route{{Method: http.MethodGet, Path: "/post", Permission: moduleapi.PermApproveEntries, Handler: ok}},
	})
	defer delete(modules.Installed, "approving")
	repo := newMockTenantRepository()
	repo.addTestTenant("t1", "Workspace", "workspace")
	repo.tenantUsers["t1"] = []tenant.TenantUser{
		{TenantID: "t1", UserID: "owner", Role: tenant.RoleOwner, IsActive: true},
		{TenantID: "t1", UserID: "admin", Role: tenant.RoleAdmin, IsActive: true},
		{TenantID: "t1", UserID: "accountant", Role: tenant.RoleAccountant, IsActive: true},
		{TenantID: "t1", UserID: "viewer", Role: tenant.RoleViewer, IsActive: true},
	}
	r := chi.NewRouter()
	require.NotPanics(t, func() { registerModuleRoutes(r, &Handlers{tenantService: newTestTenantService(repo)}) })

	for user, want := range map[string]int{"owner": http.StatusNoContent, "admin": http.StatusNoContent, "accountant": http.StatusForbidden, "viewer": http.StatusForbidden} {
		req := httptest.NewRequest("GET", "/modules/approving/post", nil)
		req = req.WithContext(contextWithClaims(req.Context(), createTestClaims(user, "", "t1", "")))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, want, w.Code, user)
	}
}
