package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/internal/plugin"
	"github.com/lawyerlabs/linchpin/internal/tenant"
)

func TestHighGapWave8CoreAuthTenantRefreshBranches(t *testing.T) {
	t.Run("login records tenant access denial and suspension before token issue", func(t *testing.T) {
		h, repo := setupAuthTestHandlers()
		repo.addTestUser("user-1", "user@example.com", "User One", "password123", true)

		req := makeAuthenticatedRequest(http.MethodPost, "/auth/login", map[string]string{
			"email":     "user@example.com",
			"password":  "password123",
			"tenant_id": "missing-tenant",
		}, nil)
		rr := httptest.NewRecorder()
		h.Login(rr, req)
		require.Equal(t, http.StatusForbidden, rr.Code, rr.Body.String())
		assert.Contains(t, rr.Body.String(), "Access denied to tenant")

		repo.addTestTenant("tenant-1", "Tenant One", "tenant-one")
		repo.tenantUsers["tenant-1"] = []tenant.TenantUser{{
			TenantID:  "tenant-1",
			UserID:    "user-1",
			Role:      tenant.RoleAdmin,
			IsActive:  false,
			CreatedAt: time.Now(),
		}}
		req = makeAuthenticatedRequest(http.MethodPost, "/auth/login", map[string]string{
			"email":     "user@example.com",
			"password":  "password123",
			"tenant_id": "tenant-1",
		}, nil)
		rr = httptest.NewRecorder()
		h.Login(rr, req)
		require.Equal(t, http.StatusForbidden, rr.Code, rr.Body.String())
		assert.Contains(t, rr.Body.String(), "Tenant access is suspended")
	})

	t.Run("refresh maps tenant access denial", func(t *testing.T) {
		h, repo := setupAuthTestHandlers()
		repo.addTestUser("user-1", "user@example.com", "User One", "password123", true)
		refreshToken := createMockRefreshSession(t, h, "user-1")

		req := makeAuthenticatedRequest(http.MethodPost, "/auth/refresh", map[string]string{
			"refresh_token": refreshToken,
			"tenant_id":     "missing-tenant",
		}, nil)
		rr := httptest.NewRecorder()
		h.RefreshToken(rr, req)

		require.Equal(t, http.StatusForbidden, rr.Code, rr.Body.String())
		assert.Contains(t, rr.Body.String(), "Access denied to tenant")
	})
}

type wave8PluginRepository struct {
	*pluginHandlerRepository
	getTenantPluginsErr error
	getSettingsErr      error
	updateSettingsErr   error
	getPluginCalls      int
	failGetPluginAtCall int
}

func (r *wave8PluginRepository) GetTenantPluginsWithAll(ctx context.Context, tenantID uuid.UUID) ([]plugin.TenantPlugin, error) {
	if r.getTenantPluginsErr != nil {
		return nil, r.getTenantPluginsErr
	}
	return r.pluginHandlerRepository.GetTenantPluginsWithAll(ctx, tenantID)
}

func (r *wave8PluginRepository) GetTenantPluginSettings(ctx context.Context, tenantID, pluginID uuid.UUID) (json.RawMessage, error) {
	if r.getSettingsErr != nil {
		return nil, r.getSettingsErr
	}
	return r.pluginHandlerRepository.GetTenantPluginSettings(ctx, tenantID, pluginID)
}

func (r *wave8PluginRepository) UpdateTenantPluginSettings(ctx context.Context, tenantID, pluginID uuid.UUID, settings json.RawMessage) error {
	if r.updateSettingsErr != nil {
		return r.updateSettingsErr
	}
	return r.pluginHandlerRepository.UpdateTenantPluginSettings(ctx, tenantID, pluginID, settings)
}

func (r *wave8PluginRepository) GetPlugin(ctx context.Context, id uuid.UUID) (*plugin.Plugin, error) {
	r.getPluginCalls++
	if r.failGetPluginAtCall > 0 && r.getPluginCalls >= r.failGetPluginAtCall {
		return nil, errors.New("plugin reload failed")
	}
	return r.pluginHandlerRepository.GetPlugin(ctx, id)
}

func wave8PluginHandlers(t *testing.T) (*Handlers, *wave8PluginRepository, uuid.UUID, uuid.UUID, string) {
	t.Helper()

	tenantID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	pluginID := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	userID := "user-1"
	now := time.Date(2026, 6, 25, 12, 0, 0, 0, time.UTC)

	repo := &wave8PluginRepository{pluginHandlerRepository: newPluginHandlerRepository()}
	repo.plugins[pluginID] = &plugin.Plugin{
		ID:                 pluginID,
		Name:               "wave8-plugin",
		DisplayName:        "Wave8 Plugin",
		Version:            "1.0.0",
		RepositoryURL:      "https://github.com/HMB-research/wave8-plugin",
		RepositoryType:     plugin.RepoGitHub,
		State:              plugin.StateEnabled,
		GrantedPermissions: []string{"routes:register"},
		Manifest: json.RawMessage(`{
			"name":"wave8-plugin",
			"display_name":"Wave8 Plugin",
			"version":"1.0.0",
			"permissions":["routes:register"]
		}`),
		InstalledAt: now,
		UpdatedAt:   now,
	}

	tenantRepo := newMockTenantRepository()
	tenantRepo.addTestTenant(tenantID.String(), "Wave8 Tenant", "wave8-tenant")
	tenantRepo.tenantUsers[tenantID.String()] = []tenant.TenantUser{{
		TenantID: tenantID.String(),
		UserID:   userID,
		Role:     tenant.RoleAdmin,
		IsActive: true,
	}}

	h := &Handlers{
		pluginService: plugin.NewServiceWithRepository(repo, nil, t.TempDir()),
		tenantService: tenant.NewServiceWithRepository(tenantRepo),
	}
	return h, repo, tenantID, pluginID, userID
}

func TestHighGapWave8PluginHandlerBranches(t *testing.T) {
	t.Run("registry success paths", func(t *testing.T) {
		h, repo := setupPluginTestHandlers(t)

		addReq := makeAuthenticatedRequest(http.MethodPost, "/admin/plugin-registries", plugin.CreateRegistryRequest{
			Name:        "Community",
			URL:         "https://github.com/HMB-research/community-plugins",
			Description: "Community-maintained plugins",
		}, nil)
		addResp := httptest.NewRecorder()
		h.AddPluginRegistry(addResp, addReq)
		require.Equal(t, http.StatusCreated, addResp.Code, addResp.Body.String())

		var created plugin.Registry
		require.NoError(t, json.NewDecoder(addResp.Body).Decode(&created))
		require.NotEqual(t, uuid.Nil, created.ID)

		require.Equal(t, "Community", repo.registries[created.ID].Name)
	})

	t.Run("admin plugin reload failures after state mutation", func(t *testing.T) {
		h, repo, _, pluginID, _ := wave8PluginHandlers(t)
		repo.plugins[pluginID].State = plugin.StateInstalled
		repo.plugins[pluginID].GrantedPermissions = nil
		repo.failGetPluginAtCall = 2

		enableReq := withURLParams(makeAuthenticatedRequest(http.MethodPost, "/admin/plugins/"+pluginID.String()+"/enable", plugin.EnablePluginRequest{
			GrantedPermissions: []string{"routes:register"},
		}, nil), map[string]string{"id": pluginID.String()})
		enableResp := httptest.NewRecorder()
		h.EnablePlugin(enableResp, enableReq)
		require.Equal(t, http.StatusInternalServerError, enableResp.Code, enableResp.Body.String())
		assert.Contains(t, enableResp.Body.String(), "Failed to load plugin")

		h, repo, _, pluginID, _ = wave8PluginHandlers(t)
		repo.failGetPluginAtCall = 2
		disableReq := withURLParams(httptest.NewRequest(http.MethodPost, "/admin/plugins/"+pluginID.String()+"/disable", nil), map[string]string{"id": pluginID.String()})
		disableResp := httptest.NewRecorder()
		h.DisablePlugin(disableResp, disableReq)
		require.Equal(t, http.StatusInternalServerError, disableResp.Code, disableResp.Body.String())
		assert.Contains(t, disableResp.Body.String(), "Failed to load plugin")
	})

	t.Run("tenant plugin repository errors and validation", func(t *testing.T) {
		h, repo, tenantID, pluginID, userID := wave8PluginHandlers(t)
		claims := createTestClaims(userID, "user@example.com", tenantID.String(), tenant.RoleAdmin)

		repo.getTenantPluginsErr = errors.New("tenant plugin store down")
		listReq := withURLParams(makeAuthenticatedRequest(http.MethodGet, "/tenants/"+tenantID.String()+"/plugins", nil, claims), map[string]string{"tenantID": tenantID.String()})
		listResp := httptest.NewRecorder()
		h.ListTenantPlugins(listResp, listReq)
		require.Equal(t, http.StatusInternalServerError, listResp.Code, listResp.Body.String())
		assert.Contains(t, listResp.Body.String(), "Failed to list plugins")

		enableReq := withURLParams(makeAuthenticatedRequest(http.MethodPost, "/tenants/"+tenantID.String()+"/plugins/"+pluginID.String()+"/enable", map[string]json.RawMessage{
			"settings": json.RawMessage(`{"account":"1000"}`),
		}, claims), map[string]string{"tenantID": tenantID.String(), "pluginID": pluginID.String()})
		enableResp := httptest.NewRecorder()
		h.EnableTenantPlugin(enableResp, enableReq)
		require.Equal(t, http.StatusInternalServerError, enableResp.Code, enableResp.Body.String())
		assert.Contains(t, enableResp.Body.String(), "Failed to load tenant plugin")

		repo.getTenantPluginsErr = nil
		disableReq := withURLParams(makeAuthenticatedRequest(http.MethodPost, "/tenants/"+tenantID.String()+"/plugins/"+pluginID.String()+"/disable", nil, claims), map[string]string{"tenantID": tenantID.String(), "pluginID": pluginID.String()})
		disableResp := httptest.NewRecorder()
		h.DisableTenantPlugin(disableResp, disableReq)
		require.Equal(t, http.StatusOK, disableResp.Code, disableResp.Body.String())

		delete(repo.tenantPlugins, pluginTenantKey(tenantID, pluginID))
		disableResp = httptest.NewRecorder()
		h.DisableTenantPlugin(disableResp, disableReq)
		require.Equal(t, http.StatusBadRequest, disableResp.Code, disableResp.Body.String())
		assert.Contains(t, disableResp.Body.String(), "plugin not found for tenant")

		repo.getSettingsErr = errors.New("settings unavailable")
		settingsReq := withURLParams(makeAuthenticatedRequest(http.MethodGet, "/tenants/"+tenantID.String()+"/plugins/"+pluginID.String()+"/settings", nil, claims), map[string]string{"tenantID": tenantID.String(), "pluginID": pluginID.String()})
		settingsResp := httptest.NewRecorder()
		h.GetTenantPluginSettings(settingsResp, settingsReq)
		require.Equal(t, http.StatusNotFound, settingsResp.Code, settingsResp.Body.String())
		assert.Contains(t, settingsResp.Body.String(), "settings unavailable")

		repo.getSettingsErr = nil
		repo.updateSettingsErr = errors.New("settings write failed")
		updateReq := withURLParams(makeAuthenticatedRequest(http.MethodPut, "/tenants/"+tenantID.String()+"/plugins/"+pluginID.String()+"/settings", map[string]string{"account": "2000"}, claims), map[string]string{"tenantID": tenantID.String(), "pluginID": pluginID.String()})
		updateResp := httptest.NewRecorder()
		h.UpdateTenantPluginSettings(updateResp, updateReq)
		require.Equal(t, http.StatusBadRequest, updateResp.Code, updateResp.Body.String())
		assert.Contains(t, updateResp.Body.String(), "settings write failed")
	})
}
