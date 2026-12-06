package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"

	"github.com/lawyerlabs/linchpin/internal/auth"

	"github.com/lawyerlabs/linchpin/internal/tenant"
)

func TestPluginTenantAdminValidation(t *testing.T) {
	tenantRepo := newMockTenantRepository()
	tenantRecord := tenantRepo.addTestTenant(uuid.New().String(), "Test Tenant", "test-tenant")
	tenantRepo.tenantUsers[tenantRecord.ID] = []tenant.TenantUser{{TenantID: tenantRecord.ID, UserID: "user-1", Role: tenant.RoleViewer}}
	h := &Handlers{tenantService: tenant.NewServiceWithRepository(tenantRepo)}
	claims := &auth.Claims{UserID: "user-1", TenantID: tenantRecord.ID, Role: tenant.RoleViewer}

	req := makeAuthenticatedRequest(http.MethodPost, "/tenants/"+tenantRecord.ID+"/plugins/"+uuid.New().String()+"/enable", nil, claims)
	req = withURLParams(req, map[string]string{"tenantID": tenantRecord.ID, "pluginID": uuid.New().String()})
	rr := httptest.NewRecorder()
	h.EnableTenantPlugin(rr, req)
	assert.Equal(t, http.StatusForbidden, rr.Code)

	req = makeAuthenticatedRequest(http.MethodPut, "/tenants/"+tenantRecord.ID+"/plugins/"+uuid.New().String()+"/settings", json.RawMessage(`{`), claims)
	req = withURLParams(req, map[string]string{"tenantID": tenantRecord.ID, "pluginID": uuid.New().String()})
	rr = httptest.NewRecorder()
	h.UpdateTenantPluginSettings(rr, req)
	assert.Equal(t, http.StatusForbidden, rr.Code)
}
