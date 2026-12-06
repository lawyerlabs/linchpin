package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/plugin"
	"github.com/lawyerlabs/linchpin/internal/tenant"
)

func TestPluginWave4AdminHandlerBranches(t *testing.T) {
	t.Run("admin management maps service errors", func(t *testing.T) {
		h, repo := setupPluginTestHandlers(t)
		now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
		registryID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
		pluginID := uuid.MustParse("22222222-2222-2222-2222-222222222222")
		repo.registries[registryID] = &plugin.Registry{
			ID:         registryID,
			Name:       "Official",
			URL:        "https://github.com/lawyerlabs/linchpin-plugins",
			IsOfficial: true,
			IsActive:   true,
			CreatedAt:  now,
			UpdatedAt:  now,
		}
		repo.plugins[pluginID] = &plugin.Plugin{
			ID:             pluginID,
			Name:           "managed-plugin",
			DisplayName:    "Managed Plugin",
			Version:        "1.0.0",
			RepositoryURL:  "https://github.com/HMB-research/managed-plugin",
			RepositoryType: plugin.RepoGitHub,
			State:          plugin.StateInstalled,
			Manifest:       json.RawMessage(`{"name":"managed-plugin","version":"1.0.0"}`),
			InstalledAt:    now,
			UpdatedAt:      now,
		}

		tests := []struct {
			name       string
			handler    func(http.ResponseWriter, *http.Request)
			req        *http.Request
			wantStatus int
			wantBody   string
		}{
			{
				name:       "remove official registry",
				handler:    h.RemovePluginRegistry,
				req:        withURLParams(httptest.NewRequest(http.MethodDelete, "/admin/plugin-registries/"+registryID.String(), nil), map[string]string{"id": registryID.String()}),
				wantStatus: http.StatusBadRequest,
				wantBody:   "cannot be removed",
			},
			{
				name:       "sync missing registry",
				handler:    h.SyncPluginRegistry,
				req:        withURLParams(httptest.NewRequest(http.MethodPost, "/admin/plugin-registries/"+uuid.NewString()+"/sync", nil), map[string]string{"id": uuid.NewString()}),
				wantStatus: http.StatusBadRequest,
				wantBody:   "registry not found",
			},
			{
				name:       "enable rejects invalid JSON",
				handler:    h.EnablePlugin,
				req:        withURLParams(httptest.NewRequest(http.MethodPost, "/admin/plugins/"+pluginID.String()+"/enable", strings.NewReader("{")), map[string]string{"id": pluginID.String()}),
				wantStatus: http.StatusBadRequest,
				wantBody:   "Invalid request body",
			},
			{
				name:       "enable missing plugin",
				handler:    h.EnablePlugin,
				req:        withURLParams(httptest.NewRequest(http.MethodPost, "/admin/plugins/"+uuid.NewString()+"/enable", strings.NewReader(`{"granted_permissions":[]}`)), map[string]string{"id": uuid.NewString()}),
				wantStatus: http.StatusBadRequest,
				wantBody:   "plugin not found",
			},
			{
				name:       "disable missing plugin",
				handler:    h.DisablePlugin,
				req:        withURLParams(httptest.NewRequest(http.MethodPost, "/admin/plugins/"+uuid.NewString()+"/disable", nil), map[string]string{"id": uuid.NewString()}),
				wantStatus: http.StatusBadRequest,
				wantBody:   "plugin not found",
			},
			{
				name:       "get missing plugin",
				handler:    h.GetPlugin,
				req:        withURLParams(httptest.NewRequest(http.MethodGet, "/admin/plugins/"+uuid.NewString(), nil), map[string]string{"id": uuid.NewString()}),
				wantStatus: http.StatusNotFound,
				wantBody:   "plugin not found",
			},
			{
				name:       "runtime status missing plugin",
				handler:    h.GetPluginRuntimeStatus,
				req:        withURLParams(httptest.NewRequest(http.MethodGet, "/admin/plugins/"+uuid.NewString()+"/runtime", nil), map[string]string{"id": uuid.NewString()}),
				wantStatus: http.StatusNotFound,
				wantBody:   "plugin not found",
			},
			{
				name:       "restart missing plugin",
				handler:    h.RestartPluginRuntime,
				req:        withURLParams(httptest.NewRequest(http.MethodPost, "/admin/plugins/"+uuid.NewString()+"/runtime/restart", nil), map[string]string{"id": uuid.NewString()}),
				wantStatus: http.StatusNotFound,
				wantBody:   "plugin not found",
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				resp := httptest.NewRecorder()
				tt.handler(resp, tt.req)
				require.Equal(t, tt.wantStatus, resp.Code, resp.Body.String())
				require.Contains(t, resp.Body.String(), tt.wantBody)
			})
		}
	})

	t.Run("restart maps disabled plugin runtime error", func(t *testing.T) {
		h, repo := setupPluginTestHandlers(t)
		pluginID := uuid.MustParse("33333333-3333-3333-3333-333333333333")
		repo.plugins[pluginID] = &plugin.Plugin{
			ID:             pluginID,
			Name:           "disabled-plugin",
			DisplayName:    "Disabled Plugin",
			Version:        "1.0.0",
			RepositoryURL:  "https://github.com/HMB-research/disabled-plugin",
			RepositoryType: plugin.RepoGitHub,
			State:          plugin.StateDisabled,
			Manifest:       json.RawMessage(`{"name":"disabled-plugin","version":"1.0.0","backend":{"runtime":"http","base_url":"http://127.0.0.1:1"}}`),
			InstalledAt:    time.Now(),
			UpdatedAt:      time.Now(),
		}

		req := withURLParams(httptest.NewRequest(http.MethodPost, "/admin/plugins/"+pluginID.String()+"/runtime/restart", nil), map[string]string{"id": pluginID.String()})
		resp := httptest.NewRecorder()
		h.RestartPluginRuntime(resp, req)

		require.Equal(t, http.StatusBadRequest, resp.Code, resp.Body.String())
		require.Contains(t, resp.Body.String(), "plugin is not enabled")
	})
}

func TestPluginWave4TenantHandlerBranches(t *testing.T) {
	h, repo := setupPluginTestHandlers(t)
	tenantID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	pluginID := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	userID := "user-1"
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	tenantRepo := newMockTenantRepository()
	tenantRepo.addTestTenant(tenantID.String(), "Plugin Tenant", "plugin-tenant")
	tenantRepo.tenantUsers[tenantID.String()] = []tenant.TenantUser{{
		TenantID: tenantID.String(),
		UserID:   userID,
		Role:     tenant.RoleAdmin,
		IsActive: true,
	}}
	h.tenantService = tenant.NewServiceWithRepository(tenantRepo)
	repo.plugins[pluginID] = &plugin.Plugin{
		ID:                 pluginID,
		Name:               "tenant-plugin",
		DisplayName:        "Tenant Plugin",
		Version:            "1.0.0",
		RepositoryURL:      "https://github.com/HMB-research/tenant-plugin",
		RepositoryType:     plugin.RepoGitHub,
		State:              plugin.StateEnabled,
		GrantedPermissions: []string{"routes:register"},
		Manifest: json.RawMessage(`{
			"name":"tenant-plugin",
			"version":"1.0.0",
			"permissions":["routes:register"],
			"backend":{"runtime":"http","base_url":"http://127.0.0.1:1","routes":[{"method":"GET","path":"/status","handler":"/status"}]}
		}`),
		InstalledAt: now,
		UpdatedAt:   now,
	}

	claims := &auth.Claims{UserID: userID, TenantID: tenantID.String(), Role: tenant.RoleAdmin}
	viewerClaims := &auth.Claims{UserID: "viewer-1", TenantID: tenantID.String(), Role: tenant.RoleViewer}

	tests := []struct {
		name       string
		handler    func(http.ResponseWriter, *http.Request)
		req        *http.Request
		wantStatus int
		wantBody   string
	}{
		{
			name:       "enable requires authentication",
			handler:    h.EnableTenantPlugin,
			req:        withURLParams(httptest.NewRequest(http.MethodPost, "/tenants/"+tenantID.String()+"/plugins/"+pluginID.String()+"/enable", nil), map[string]string{"tenantID": tenantID.String(), "pluginID": pluginID.String()}),
			wantStatus: http.StatusUnauthorized,
			wantBody:   "Not authenticated",
		},
		{
			name:       "enable rejects invalid tenant id",
			handler:    h.EnableTenantPlugin,
			req:        withURLParams(makeAuthenticatedRequest(http.MethodPost, "/tenants/bad/plugins/"+pluginID.String()+"/enable", nil, claims), map[string]string{"tenantID": "bad", "pluginID": pluginID.String()}),
			wantStatus: http.StatusBadRequest,
			wantBody:   "Invalid tenant ID",
		},
		{
			name:       "enable rejects invalid plugin id",
			handler:    h.EnableTenantPlugin,
			req:        withURLParams(makeAuthenticatedRequest(http.MethodPost, "/tenants/"+tenantID.String()+"/plugins/bad/enable", nil, claims), map[string]string{"tenantID": tenantID.String(), "pluginID": "bad"}),
			wantStatus: http.StatusBadRequest,
			wantBody:   "Invalid plugin ID",
		},
		{
			name:       "enable requires admin role",
			handler:    h.EnableTenantPlugin,
			req:        withURLParams(makeAuthenticatedRequest(http.MethodPost, "/tenants/"+tenantID.String()+"/plugins/"+pluginID.String()+"/enable", nil, viewerClaims), map[string]string{"tenantID": tenantID.String(), "pluginID": pluginID.String()}),
			wantStatus: http.StatusForbidden,
			wantBody:   "Admin access required",
		},
		{
			name:       "settings requires access",
			handler:    h.GetTenantPluginSettings,
			req:        withURLParams(makeAuthenticatedRequest(http.MethodGet, "/tenants/"+tenantID.String()+"/plugins/"+pluginID.String()+"/settings", nil, &auth.Claims{UserID: "other", TenantID: tenantID.String()}), map[string]string{"tenantID": tenantID.String(), "pluginID": pluginID.String()}),
			wantStatus: http.StatusForbidden,
			wantBody:   "Access denied",
		},
		{
			name:       "update settings rejects invalid json",
			handler:    h.UpdateTenantPluginSettings,
			req:        withURLParams(httptest.NewRequest(http.MethodPut, "/tenants/"+tenantID.String()+"/plugins/"+pluginID.String()+"/settings", strings.NewReader("{")).WithContext(contextWithClaims(context.Background(), claims)), map[string]string{"tenantID": tenantID.String(), "pluginID": pluginID.String()}),
			wantStatus: http.StatusBadRequest,
			wantBody:   "Invalid request body",
		},
		{
			name:       "invoke rejects invalid tenant id",
			handler:    h.InvokeTenantPluginRoute,
			req:        withURLParams(makeAuthenticatedRequest(http.MethodGet, "/tenants/bad/plugins/"+pluginID.String()+"/runtime/status", nil, claims), map[string]string{"tenantID": "bad", "pluginID": pluginID.String(), "*": "status"}),
			wantStatus: http.StatusBadRequest,
			wantBody:   "Invalid tenant ID",
		},
		{
			name:       "invoke requires access",
			handler:    h.InvokeTenantPluginRoute,
			req:        withURLParams(makeAuthenticatedRequest(http.MethodGet, "/tenants/"+tenantID.String()+"/plugins/"+pluginID.String()+"/runtime/status", nil, &auth.Claims{UserID: "other", TenantID: tenantID.String()}), map[string]string{"tenantID": tenantID.String(), "pluginID": pluginID.String(), "*": "status"}),
			wantStatus: http.StatusForbidden,
			wantBody:   "Access denied",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := httptest.NewRecorder()
			tt.handler(resp, tt.req)
			require.Equal(t, tt.wantStatus, resp.Code, resp.Body.String())
			require.Contains(t, resp.Body.String(), tt.wantBody)
		})
	}

	enableReq := withURLParams(makeAuthenticatedRequest(http.MethodPost, "/tenants/"+tenantID.String()+"/plugins/"+pluginID.String()+"/enable", nil, claims), map[string]string{"tenantID": tenantID.String(), "pluginID": pluginID.String()})
	enableResp := httptest.NewRecorder()
	h.EnableTenantPlugin(enableResp, enableReq)
	require.Equal(t, http.StatusOK, enableResp.Code, enableResp.Body.String())

	repo.plugins[pluginID].Manifest = json.RawMessage(`{"name":"tenant-plugin","version":"1.0.0","permissions":["routes:register"],"backend":{"runtime":"http","base_url":"http://127.0.0.1:1","routes":[{"method":"POST","path":"/status","handler":"/status"}]}}`)
	routeReq := withURLParams(makeAuthenticatedRequest(http.MethodGet, "/tenants/"+tenantID.String()+"/plugins/"+pluginID.String()+"/runtime/status", nil, claims), map[string]string{"tenantID": tenantID.String(), "pluginID": pluginID.String(), "*": "status"})
	routeResp := httptest.NewRecorder()
	h.InvokeTenantPluginRoute(routeResp, routeReq)
	require.Equal(t, http.StatusNotFound, routeResp.Code, routeResp.Body.String())
	require.Contains(t, routeResp.Body.String(), "Plugin route is not registered")
}
