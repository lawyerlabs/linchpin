package main

import (
	"context"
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

	"github.com/lawyerlabs/linchpin/internal/plugin"
	"github.com/lawyerlabs/linchpin/internal/tenant"
)

type wave9PluginRepository struct {
	*pluginHandlerRepository
	getTenantPluginsErr      error
	returnEmptyTenantPlugins bool
}

func (r *wave9PluginRepository) GetTenantPluginsWithAll(ctx context.Context, tenantID uuid.UUID) ([]plugin.TenantPlugin, error) {
	if r.getTenantPluginsErr != nil {
		return nil, r.getTenantPluginsErr
	}
	if r.returnEmptyTenantPlugins {
		return []plugin.TenantPlugin{}, nil
	}
	return r.pluginHandlerRepository.GetTenantPluginsWithAll(ctx, tenantID)
}

func TestWave9PluginTenantValidationAndReloadErrors(t *testing.T) {
	t.Run("admin uninstall maps valid missing plugin id", func(t *testing.T) {
		h, _ := setupPluginTestHandlers(t)
		req := withURLParams(httptest.NewRequest(http.MethodDelete, "/admin/plugins/"+uuid.NewString(), nil), map[string]string{"id": uuid.NewString()})
		rec := httptest.NewRecorder()

		h.UninstallPlugin(rec, req)

		require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		assert.Contains(t, rec.Body.String(), "plugin not found")
	})

	t.Run("tenant plugin validation rejects unauthenticated and malformed route ids", func(t *testing.T) {
		h, repo, tenantID, pluginID, userID := wave9PluginHandlers(t)
		claims := createTestClaims(userID, "user@example.com", tenantID.String(), tenant.RoleAdmin)

		for _, tt := range []struct {
			name       string
			handler    func(http.ResponseWriter, *http.Request)
			request    *http.Request
			wantStatus int
			wantBody   string
		}{
			{
				name:       "settings requires auth",
				handler:    h.GetTenantPluginSettings,
				request:    withURLParams(httptest.NewRequest(http.MethodGet, "/tenants/"+tenantID.String()+"/plugins/"+pluginID.String()+"/settings", nil), map[string]string{"tenantID": tenantID.String(), "pluginID": pluginID.String()}),
				wantStatus: http.StatusUnauthorized,
				wantBody:   "Not authenticated",
			},
			{
				name:       "settings rejects bad tenant id",
				handler:    h.GetTenantPluginSettings,
				request:    withURLParams(makeAuthenticatedRequest(http.MethodGet, "/tenants/bad/plugins/"+pluginID.String()+"/settings", nil, claims), map[string]string{"tenantID": "bad", "pluginID": pluginID.String()}),
				wantStatus: http.StatusBadRequest,
				wantBody:   "Invalid tenant ID",
			},
			{
				name:       "update settings requires auth",
				handler:    h.UpdateTenantPluginSettings,
				request:    withURLParams(httptest.NewRequest(http.MethodPut, "/tenants/"+tenantID.String()+"/plugins/"+pluginID.String()+"/settings", strings.NewReader(`{}`)), map[string]string{"tenantID": tenantID.String(), "pluginID": pluginID.String()}),
				wantStatus: http.StatusUnauthorized,
				wantBody:   "Not authenticated",
			},
			{
				name:       "update settings rejects bad tenant id",
				handler:    h.UpdateTenantPluginSettings,
				request:    withURLParams(makeAuthenticatedRequest(http.MethodPut, "/tenants/bad/plugins/"+pluginID.String()+"/settings", map[string]string{"account": "2000"}, claims), map[string]string{"tenantID": "bad", "pluginID": pluginID.String()}),
				wantStatus: http.StatusBadRequest,
				wantBody:   "Invalid tenant ID",
			},
			{
				name:       "disable rejects bad tenant id",
				handler:    h.DisableTenantPlugin,
				request:    withURLParams(makeAuthenticatedRequest(http.MethodPost, "/tenants/bad/plugins/"+pluginID.String()+"/disable", nil, claims), map[string]string{"tenantID": "bad", "pluginID": pluginID.String()}),
				wantStatus: http.StatusBadRequest,
				wantBody:   "Invalid tenant ID",
			},
			{
				name:       "invoke requires auth",
				handler:    h.InvokeTenantPluginRoute,
				request:    withURLParams(httptest.NewRequest(http.MethodGet, "/tenants/"+tenantID.String()+"/plugins/"+pluginID.String()+"/runtime/status", nil), map[string]string{"tenantID": tenantID.String(), "pluginID": pluginID.String(), "*": "status"}),
				wantStatus: http.StatusUnauthorized,
				wantBody:   "Not authenticated",
			},
			{
				name:       "invoke rejects bad tenant id",
				handler:    h.InvokeTenantPluginRoute,
				request:    withURLParams(makeAuthenticatedRequest(http.MethodGet, "/tenants/bad/plugins/"+pluginID.String()+"/runtime/status", nil, claims), map[string]string{"tenantID": "bad", "pluginID": pluginID.String(), "*": "status"}),
				wantStatus: http.StatusBadRequest,
				wantBody:   "Invalid tenant ID",
			},
			{
				name:       "invoke rejects bad plugin id",
				handler:    h.InvokeTenantPluginRoute,
				request:    withURLParams(makeAuthenticatedRequest(http.MethodGet, "/tenants/"+tenantID.String()+"/plugins/bad/runtime/status", nil, claims), map[string]string{"tenantID": tenantID.String(), "pluginID": "bad", "*": "status"}),
				wantStatus: http.StatusBadRequest,
				wantBody:   "Invalid plugin ID",
			},
		} {
			t.Run(tt.name, func(t *testing.T) {
				rec := httptest.NewRecorder()
				tt.handler(rec, tt.request)
				require.Equal(t, tt.wantStatus, rec.Code, rec.Body.String())
				assert.Contains(t, rec.Body.String(), tt.wantBody)
			})
		}

		repo.getTenantPluginsErr = errors.New("tenant plugin store down")
		enableReq := withURLParams(makeAuthenticatedRequest(http.MethodPost, "/tenants/"+tenantID.String()+"/plugins/"+pluginID.String()+"/enable", map[string]json.RawMessage{
			"settings": json.RawMessage(`{"account":"1000"}`),
		}, claims), map[string]string{"tenantID": tenantID.String(), "pluginID": pluginID.String()})
		enableResp := httptest.NewRecorder()
		h.EnableTenantPlugin(enableResp, enableReq)
		require.Equal(t, http.StatusInternalServerError, enableResp.Code, enableResp.Body.String())
		assert.Contains(t, enableResp.Body.String(), "Failed to load tenant plugin")

		h, repo, tenantID, pluginID, userID = wave9PluginHandlers(t)
		claims = createTestClaims(userID, "user@example.com", tenantID.String(), tenant.RoleAdmin)
		repo.returnEmptyTenantPlugins = true
		enableReq = withURLParams(makeAuthenticatedRequest(http.MethodPost, "/tenants/"+tenantID.String()+"/plugins/"+pluginID.String()+"/enable", map[string]json.RawMessage{
			"settings": json.RawMessage(`{"account":"1000"}`),
		}, claims), map[string]string{"tenantID": tenantID.String(), "pluginID": pluginID.String()})
		enableResp = httptest.NewRecorder()
		h.EnableTenantPlugin(enableResp, enableReq)
		require.Equal(t, http.StatusInternalServerError, enableResp.Code, enableResp.Body.String())
		assert.Contains(t, enableResp.Body.String(), "Failed to load tenant plugin")
	})
}

func wave9PluginHandlers(t *testing.T) (*Handlers, *wave9PluginRepository, uuid.UUID, uuid.UUID, string) {
	t.Helper()

	tenantID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	pluginID := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	userID := "user-1"
	now := time.Date(2026, 6, 25, 12, 0, 0, 0, time.UTC)

	repo := &wave9PluginRepository{pluginHandlerRepository: newPluginHandlerRepository()}
	repo.plugins[pluginID] = &plugin.Plugin{
		ID:                 pluginID,
		Name:               "wave9-plugin",
		DisplayName:        "Wave9 Plugin",
		Version:            "1.0.0",
		RepositoryURL:      "https://github.com/HMB-research/wave9-plugin",
		RepositoryType:     plugin.RepoGitHub,
		State:              plugin.StateEnabled,
		GrantedPermissions: []string{"routes:register"},
		Manifest: json.RawMessage(`{
			"name":"wave9-plugin",
			"display_name":"Wave9 Plugin",
			"version":"1.0.0",
			"permissions":["routes:register"]
		}`),
		InstalledAt: now,
		UpdatedAt:   now,
	}

	tenantRepo := newMockTenantRepository()
	tenantRepo.addTestTenant(tenantID.String(), "Wave9 Tenant", "wave9-tenant")
	tenantRepo.tenantUsers[tenantID.String()] = []tenant.TenantUser{{
		TenantID: tenantID.String(),
		UserID:   userID,
		Role:     tenant.RoleAdmin,
		IsActive: true,
	}}

	return &Handlers{
		pluginService: plugin.NewServiceWithRepository(repo, nil, t.TempDir()),
		tenantService: tenant.NewServiceWithRepository(tenantRepo),
	}, repo, tenantID, pluginID, userID
}
