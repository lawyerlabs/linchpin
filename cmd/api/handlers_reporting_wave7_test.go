package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/internal/auth"

	"github.com/lawyerlabs/linchpin/internal/plugin"
	"github.com/lawyerlabs/linchpin/internal/tenant"
)

func TestWave7PluginHandlersAdditionalBranches(t *testing.T) {
	h, repo := setupPluginTestHandlers(t)
	now := time.Date(2026, 6, 25, 12, 0, 0, 0, time.UTC)
	tenantID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	pluginID := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	userID := "user-1"

	tenantRepo := newMockTenantRepository()
	tenantRepo.addTestTenant(tenantID.String(), "Tenant", "tenant")
	tenantRepo.tenantUsers[tenantID.String()] = []tenant.TenantUser{{
		TenantID: tenantID.String(),
		UserID:   userID,
		Role:     tenant.RoleAdmin,
		IsActive: true,
	}}
	h.tenantService = tenant.NewServiceWithRepository(tenantRepo)

	repo.plugins[pluginID] = &plugin.Plugin{
		ID:                 pluginID,
		Name:               "wave7-plugin",
		DisplayName:        "Wave7 Plugin",
		Version:            "1.0.0",
		RepositoryURL:      "https://github.com/HMB-research/wave7-plugin",
		RepositoryType:     plugin.RepoGitHub,
		State:              plugin.StateEnabled,
		GrantedPermissions: []string{"routes:register"},
		Manifest: json.RawMessage(`{
			"name":"wave7-plugin",
			"display_name":"Wave7 Plugin",
			"version":"1.0.0",
			"permissions":["routes:register"],
			"backend":{
				"runtime":"http",
				"base_url":"http://127.0.0.1:1",
				"routes":[{"method":"GET","path":"/status","handler":"/routes/status"}]
			}
		}`),
		InstalledAt: now,
		UpdatedAt:   now,
	}

	tests := []struct {
		name       string
		handler    func(http.ResponseWriter, *http.Request)
		request    *http.Request
		wantStatus int
		wantBody   string
	}{
		{
			name:       "sync registry service error",
			handler:    h.SyncPluginRegistry,
			request:    withURLParams(httptest.NewRequest(http.MethodPost, "/admin/plugin-registries/"+uuid.NewString()+"/sync", nil), map[string]string{"id": uuid.NewString()}),
			wantStatus: http.StatusBadRequest,
			wantBody:   "registry not found",
		},
		{
			name:       "search maps repository error",
			handler:    h.SearchPlugins,
			request:    httptest.NewRequest(http.MethodGet, "/admin/plugins/search?q=bank", nil),
			wantStatus: http.StatusInternalServerError,
			wantBody:   "registry unavailable",
		},
		{
			name:       "enable rejects invalid JSON",
			handler:    h.EnablePlugin,
			request:    withURLParams(httptest.NewRequest(http.MethodPost, "/admin/plugins/"+pluginID.String()+"/enable", strings.NewReader("{")), map[string]string{"id": pluginID.String()}),
			wantStatus: http.StatusBadRequest,
			wantBody:   "Invalid request body",
		},
		{
			name:       "disable rejects invalid ID",
			handler:    h.DisablePlugin,
			request:    withURLParams(httptest.NewRequest(http.MethodPost, "/admin/plugins/bad/disable", nil), map[string]string{"id": "bad"}),
			wantStatus: http.StatusBadRequest,
			wantBody:   "Invalid plugin ID",
		},
		{
			name:       "runtime status maps missing plugin",
			handler:    h.GetPluginRuntimeStatus,
			request:    withURLParams(httptest.NewRequest(http.MethodGet, "/admin/plugins/"+uuid.NewString()+"/runtime", nil), map[string]string{"id": uuid.NewString()}),
			wantStatus: http.StatusNotFound,
			wantBody:   "plugin not found",
		},
		{
			name:       "restart maps missing plugin",
			handler:    h.RestartPluginRuntime,
			request:    withURLParams(httptest.NewRequest(http.MethodPost, "/admin/plugins/"+uuid.NewString()+"/runtime/restart", nil), map[string]string{"id": uuid.NewString()}),
			wantStatus: http.StatusNotFound,
			wantBody:   "plugin not found",
		},
		{
			name:    "update tenant settings rejects invalid JSON",
			handler: h.UpdateTenantPluginSettings,
			request: withURLParams(
				makeAuthenticatedRequest(http.MethodPut, "/tenants/"+tenantID.String()+"/plugins/"+pluginID.String()+"/settings", nil, &auth.Claims{UserID: userID, TenantID: tenantID.String(), Role: tenant.RoleAdmin}),
				map[string]string{"tenantID": tenantID.String(), "pluginID": pluginID.String()},
			),
			wantStatus: http.StatusBadRequest,
			wantBody:   "Invalid request body",
		},
		{
			name:    "invoke rejects inaccessible tenant",
			handler: h.InvokeTenantPluginRoute,
			request: withURLParams(
				makeAuthenticatedRequest(http.MethodGet, "/tenants/"+tenantID.String()+"/plugins/"+pluginID.String()+"/runtime/status", nil, &auth.Claims{UserID: "missing-user", TenantID: tenantID.String(), Role: tenant.RoleViewer}),
				map[string]string{"tenantID": tenantID.String(), "pluginID": pluginID.String(), "*": "status"},
			),
			wantStatus: http.StatusForbidden,
			wantBody:   "Access denied",
		},
	}

	repo.listRegistriesErr = errors.New("registry unavailable")
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !strings.Contains(tt.name, "search") {
				repo.listRegistriesErr = nil
			} else {
				repo.listRegistriesErr = errors.New("registry unavailable")
			}
			w := httptest.NewRecorder()
			tt.handler(w, tt.request)
			require.Equal(t, tt.wantStatus, w.Code, w.Body.String())
			assert.Contains(t, w.Body.String(), tt.wantBody)
		})
	}

	enableReq := makeAuthenticatedRequest(http.MethodPost, "/tenants/"+tenantID.String()+"/plugins/"+pluginID.String()+"/enable", nil, &auth.Claims{UserID: userID, TenantID: tenantID.String(), Role: tenant.RoleAdmin})
	enableReq = withURLParams(enableReq, map[string]string{"tenantID": tenantID.String(), "pluginID": pluginID.String()})
	enableResp := httptest.NewRecorder()
	h.EnableTenantPlugin(enableResp, enableReq)
	require.Equal(t, http.StatusOK, enableResp.Code, enableResp.Body.String())
	require.JSONEq(t, `{}`, string(repo.tenantPlugins[pluginTenantKey(tenantID, pluginID)].Settings))

	repo.plugins[pluginID].Manifest = json.RawMessage(`{`)
	invokeReq := makeAuthenticatedRequest(http.MethodGet, "/tenants/"+tenantID.String()+"/plugins/"+pluginID.String()+"/runtime/status", nil, &auth.Claims{UserID: userID, TenantID: tenantID.String(), Role: tenant.RoleAdmin})
	invokeReq = withURLParams(invokeReq, map[string]string{"tenantID": tenantID.String(), "pluginID": pluginID.String(), "*": "status"})
	invokeResp := httptest.NewRecorder()
	h.InvokeTenantPluginRoute(invokeResp, invokeReq)
	require.Equal(t, http.StatusBadGateway, invokeResp.Code, invokeResp.Body.String())
	assert.Contains(t, invokeResp.Body.String(), "Plugin runtime request failed")
}
