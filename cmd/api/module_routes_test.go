package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/go-chi/chi/v5"
	"github.com/lawyerlabs/linchpin/internal/modules"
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
	r.ServeHTTP(w, httptest.NewRequest("GET", "/modules/finance/permissions", nil))
	require.Equal(t, http.StatusNotFound, w.Code)

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/modules", nil))
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), `"id":"sample"`)
	require.NotContains(t, w.Body.String(), `"id":"finance"`)
}
