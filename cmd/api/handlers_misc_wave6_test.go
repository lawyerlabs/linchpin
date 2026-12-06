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

	"github.com/lawyerlabs/linchpin/internal/apitoken"
	"github.com/lawyerlabs/linchpin/internal/auth"

	"github.com/lawyerlabs/linchpin/internal/plugin"

	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/lawyerlabs/linchpin/internal/webhooks"
)

func TestWave6TenantPluginHandlerBranches(t *testing.T) {
	h, repo := setupPluginTestHandlers(t)
	tenantID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	pluginID := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	tenantRepo := newMockTenantRepository()
	tenantRepo.addTestTenant(tenantID.String(), "Wave 6 Tenant", "wave-6-tenant")
	tenantRepo.tenantUsers[tenantID.String()] = []tenant.TenantUser{
		{TenantID: tenantID.String(), UserID: "admin-1", Role: tenant.RoleAdmin, IsActive: true},
		{TenantID: tenantID.String(), UserID: "viewer-1", Role: tenant.RoleViewer, IsActive: true},
	}
	h.tenantService = tenant.NewServiceWithRepository(tenantRepo)
	repo.plugins[pluginID] = &plugin.Plugin{
		ID:                 pluginID,
		Name:               "wave6-plugin",
		DisplayName:        "Wave 6 Plugin",
		Version:            "1.0.0",
		RepositoryURL:      "https://github.com/HMB-research/wave6-plugin",
		RepositoryType:     plugin.RepoGitHub,
		State:              plugin.StateEnabled,
		GrantedPermissions: []string{"routes:register"},
		Manifest: json.RawMessage(`{
			"name":"wave6-plugin",
			"display_name":"Wave 6 Plugin",
			"version":"1.0.0",
			"permissions":["routes:register"],
			"backend":{
				"runtime":"http",
				"base_url":"http://127.0.0.1:1",
				"routes":[{"method":"GET","path":"/status","handler":"/status"}]
			}
		}`),
		InstalledAt: now,
		UpdatedAt:   now,
	}
	repo.tenantPlugins[pluginTenantKey(tenantID, pluginID)] = &plugin.TenantPlugin{
		ID:        uuid.New(),
		TenantID:  tenantID,
		PluginID:  pluginID,
		IsEnabled: true,
		Settings:  json.RawMessage(`{"account":"1000"}`),
		EnabledAt: &now,
		CreatedAt: now,
		UpdatedAt: now,
	}
	adminClaims := &auth.Claims{UserID: "admin-1", TenantID: tenantID.String(), Role: tenant.RoleAdmin}

	req := makeAuthenticatedRequest(http.MethodGet, "/tenants/"+tenantID.String()+"/plugins", nil, adminClaims)
	req = withURLParams(req, map[string]string{"tenantID": tenantID.String()})
	rec := httptest.NewRecorder()
	h.ListTenantPlugins(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var tenantPlugins []plugin.TenantPlugin
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &tenantPlugins))
	require.Len(t, tenantPlugins, 1)
	assert.True(t, tenantPlugins[0].IsEnabled)

	req = makeAuthenticatedRequest(http.MethodGet, "/tenants/"+tenantID.String()+"/plugins", nil, &auth.Claims{UserID: "missing-user"})
	req = withURLParams(req, map[string]string{"tenantID": tenantID.String()})
	rec = httptest.NewRecorder()
	h.ListTenantPlugins(rec, req)
	require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())

	req = makeAuthenticatedRequest(http.MethodPost, "/tenants/"+tenantID.String()+"/plugins/"+uuid.NewString()+"/enable", nil, adminClaims)
	req = withURLParams(req, map[string]string{"tenantID": tenantID.String(), "pluginID": uuid.NewString()})
	rec = httptest.NewRecorder()
	h.EnableTenantPlugin(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())

	req = withURLParams(httptest.NewRequest(http.MethodPost, "/tenants/"+tenantID.String()+"/plugins/"+pluginID.String()+"/disable", nil), map[string]string{
		"tenantID": tenantID.String(),
		"pluginID": pluginID.String(),
	})
	rec = httptest.NewRecorder()
	h.DisableTenantPlugin(rec, req)
	require.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())

	req = makeAuthenticatedRequest(http.MethodPut, "/tenants/"+tenantID.String()+"/plugins/"+pluginID.String()+"/settings", map[string]string{"account": "2000"}, &auth.Claims{UserID: "viewer-1", TenantID: tenantID.String(), Role: tenant.RoleViewer})
	req = withURLParams(req, map[string]string{"tenantID": tenantID.String(), "pluginID": pluginID.String()})
	rec = httptest.NewRecorder()
	h.UpdateTenantPluginSettings(rec, req)
	require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())

	req = httptest.NewRequest(http.MethodPut, "/tenants/"+tenantID.String()+"/plugins/"+pluginID.String()+"/settings", strings.NewReader("{"))
	req = req.WithContext(contextWithClaims(req.Context(), adminClaims))
	req = withURLParams(req, map[string]string{"tenantID": tenantID.String(), "pluginID": pluginID.String()})
	rec = httptest.NewRecorder()
	h.UpdateTenantPluginSettings(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())

	req = makeAuthenticatedRequest(http.MethodGet, "/tenants/bad/plugins/"+pluginID.String()+"/runtime/status", nil, adminClaims)
	req = withURLParams(req, map[string]string{"tenantID": "bad", "pluginID": pluginID.String(), "*": "status"})
	rec = httptest.NewRecorder()
	h.InvokeTenantPluginRoute(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
}

type wave6WebhookRepository struct {
	*memoryWebhookRepository
	listErr           error
	updateErr         error
	listDeliveriesErr error
}

func (r *wave6WebhookRepository) ListEndpoints(ctx context.Context, tenantID string, activeOnly bool) ([]webhooks.Endpoint, error) {
	if r.listErr != nil {
		return nil, r.listErr
	}
	return r.memoryWebhookRepository.ListEndpoints(ctx, tenantID, activeOnly)
}

func (r *wave6WebhookRepository) UpdateEndpoint(ctx context.Context, endpoint *webhooks.Endpoint) error {
	if r.updateErr != nil {
		return r.updateErr
	}
	return r.memoryWebhookRepository.UpdateEndpoint(ctx, endpoint)
}

func (r *wave6WebhookRepository) ListDeliveries(ctx context.Context, tenantID, endpointID string, limit int) ([]webhooks.Delivery, error) {
	if r.listDeliveriesErr != nil {
		return nil, r.listDeliveriesErr
	}
	return r.memoryWebhookRepository.ListDeliveries(ctx, tenantID, endpointID, limit)
}

func TestWave6WebhookHandlerErrorAndEmitBranches(t *testing.T) {
	repo := &wave6WebhookRepository{memoryWebhookRepository: newMemoryWebhookRepository()}
	h := &Handlers{webhookService: webhooks.NewServiceWithRepository(repo, nil)}

	repo.listErr = errors.New("list failed")
	req := withURLParams(makeAuthenticatedRequest(http.MethodGet, "/tenants/tenant-1/webhooks", nil, nil), map[string]string{"tenantID": "tenant-1"})
	rec := httptest.NewRecorder()
	h.ListWebhookEndpoints(rec, req)
	require.Equal(t, http.StatusInternalServerError, rec.Code, rec.Body.String())
	repo.listErr = nil

	req = withURLParams(httptest.NewRequest(http.MethodPost, "/tenants/tenant-1/webhooks", strings.NewReader("{")), map[string]string{"tenantID": "tenant-1"})
	rec = httptest.NewRecorder()
	h.CreateWebhookEndpoint(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())

	active := true
	endpoint, err := h.webhookService.CreateEndpoint(context.Background(), "tenant-1", &webhooks.CreateEndpointRequest{
		Name:     "Wave 6",
		URL:      "http://127.0.0.1:1",
		Events:   []string{plugin.EventContactDeleted},
		IsActive: &active,
	})
	require.NoError(t, err)

	repo.updateErr = errors.New("update failed")
	name := "Renamed"
	req = withURLParams(makeAuthenticatedRequest(http.MethodPut, "/tenants/tenant-1/webhooks/"+endpoint.ID, webhooks.UpdateEndpointRequest{Name: &name}, nil), map[string]string{"tenantID": "tenant-1", "webhookID": endpoint.ID})
	rec = httptest.NewRecorder()
	h.UpdateWebhookEndpoint(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	repo.updateErr = nil

	req = withURLParams(makeAuthenticatedRequest(http.MethodDelete, "/tenants/tenant-1/webhooks/missing", nil, nil), map[string]string{"tenantID": "tenant-1", "webhookID": "missing"})
	rec = httptest.NewRecorder()
	h.DeleteWebhookEndpoint(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())

	req = withURLParams(makeAuthenticatedRequest(http.MethodGet, "/tenants/tenant-1/webhooks/"+endpoint.ID+"/deliveries?limit=0", nil, nil), map[string]string{"tenantID": "tenant-1", "webhookID": endpoint.ID})
	rec = httptest.NewRecorder()
	h.ListWebhookDeliveries(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())

	repo.listDeliveriesErr = errors.New("deliveries failed")
	req = withURLParams(makeAuthenticatedRequest(http.MethodGet, "/tenants/tenant-1/webhooks/"+endpoint.ID+"/deliveries", nil, nil), map[string]string{"tenantID": "tenant-1", "webhookID": endpoint.ID})
	rec = httptest.NewRecorder()
	h.ListWebhookDeliveries(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())

	req = withURLParams(httptest.NewRequest(http.MethodPost, "/tenants/tenant-1/webhooks/"+endpoint.ID+"/test", strings.NewReader("{")), map[string]string{"tenantID": "tenant-1", "webhookID": endpoint.ID})
	rec = httptest.NewRecorder()
	h.TestWebhookEndpoint(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
}

func TestWave6APITokenAdditionalBranches(t *testing.T) {
	h, repo := setupAPITokenHandlers()
	expiresAt := time.Now().Add(time.Hour)
	claims := &auth.Claims{UserID: "user-1", Email: "user@example.com", TenantID: "tenant-1", Role: tenant.RoleOwner}

	req := withURLParams(makeAuthenticatedRequest(http.MethodPost, "/tenants/tenant-1/api-tokens", map[string]any{
		"name":       "expiring token",
		"expires_at": expiresAt,
	}, claims), map[string]string{"tenantID": "tenant-1"})
	rec := httptest.NewRecorder()
	h.CreateAPIToken(rec, req)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	require.Len(t, repo.tokens, 1)
	auditEvents := h.securityAuditService.(*mockSecurityAuditService).events
	require.NotEmpty(t, auditEvents)
	require.NotEmpty(t, auditEvents[0].Metadata["expires_at"])

	hTenant, tenantRepo, apiTokenRepo := setupTenantUserAPITokenHandlers()
	tenantRepo.addTestTenant("tenant-1", "Tenant One", "tenant-one")
	tenantRepo.addTestUser("user-2", "target@example.com", "Target", "password", true)
	tenantRepo.tenantUsers["tenant-1"] = []tenant.TenantUser{
		{TenantID: "tenant-1", UserID: "admin-1", Role: tenant.RoleAdmin, IsActive: true, CreatedAt: time.Now()},
		{TenantID: "tenant-1", UserID: "user-2", Role: tenant.RoleViewer, IsActive: true, CreatedAt: time.Now()},
	}
	adminClaims := &auth.Claims{UserID: "admin-1", Email: "admin@example.com", TenantID: "tenant-1", Role: tenant.RoleAdmin}

	hTenant.apiTokenService = apitoken.NewServiceWithRepository(nil)
	req = withURLParams(makeAuthenticatedRequest(http.MethodGet, "/tenants/tenant-1/users/user-2/api-tokens", nil, adminClaims), map[string]string{"tenantID": "tenant-1", "userID": "user-2"})
	rec = httptest.NewRecorder()
	hTenant.ListTenantUserAPITokens(rec, req)
	require.Equal(t, http.StatusInternalServerError, rec.Code, rec.Body.String())

	hTenant.apiTokenService = nil
	req = withURLParams(makeAuthenticatedRequest(http.MethodDelete, "/tenants/tenant-1/users/user-2/api-tokens/token-1", nil, adminClaims), map[string]string{"tenantID": "tenant-1", "userID": "user-2", "tokenID": "token-1"})
	rec = httptest.NewRecorder()
	hTenant.RevokeTenantUserAPIToken(rec, req)
	require.Equal(t, http.StatusInternalServerError, rec.Code, rec.Body.String())

	hTenant.apiTokenService = apitoken.NewServiceWithRepository(apiTokenRepo)
	apiTokenRepo.tokens["token-1"] = &apitoken.APIToken{ID: "token-1", UserID: "user-2", TenantID: "tenant-1", Name: "Target token", TokenPrefix: "oa_target", CreatedAt: time.Now()}
	tenantRepo.createAuditEventErr = errors.New("audit write failed")
	req = withURLParams(makeAuthenticatedRequest(http.MethodDelete, "/tenants/tenant-1/users/user-2/api-tokens/token-1", nil, adminClaims), map[string]string{"tenantID": "tenant-1", "userID": "user-2", "tokenID": "token-1"})
	rec = httptest.NewRecorder()
	hTenant.RevokeTenantUserAPIToken(rec, req)
	require.Equal(t, http.StatusInternalServerError, rec.Code, rec.Body.String())
}
