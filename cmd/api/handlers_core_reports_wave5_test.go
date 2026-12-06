package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/internal/auth"

	"github.com/lawyerlabs/linchpin/internal/tenant"
)

func TestWave5AuthHelperBranches(t *testing.T) {
	assert.Equal(t, 1, loginRetryAfterSeconds(0))
	assert.Equal(t, 1, loginRetryAfterSeconds(500*time.Millisecond))
	assert.Equal(t, 3, loginRetryAfterSeconds(3*time.Second))

	req := httptest.NewRequest(http.MethodPost, "/login", nil)
	req.RemoteAddr = "192.0.2.10:1234"
	req.Header.Set("User-Agent", "wave5-agent")

	h := &Handlers{}
	h.recordSecurityAuditEvent(req, nil)
	h.recordSecurityAuditEvent(req, &auth.SecurityAuditEvent{Action: auth.SecurityAuditActionLogin})

	auditSvc := &mockSecurityAuditService{}
	h.securityAuditService = auditSvc
	event := &auth.SecurityAuditEvent{Action: auth.SecurityAuditActionPasswordChanged}
	h.recordSecurityAuditEvent(req, event)
	require.Len(t, auditSvc.events, 1)
	assert.Equal(t, "192.0.2.10", auditSvc.events[0].RequestIP)
	assert.Equal(t, "wave5-agent", auditSvc.events[0].UserAgent)

	h.securityAuditService = &mockSecurityAuditService{err: errors.New("audit store down")}
	h.recordSecurityAuditEvent(req, &auth.SecurityAuditEvent{
		Action:    auth.SecurityAuditActionLogout,
		RequestIP: "198.51.100.5",
		UserAgent: "already-set",
	})
}

func TestWave5UpdateTenantBranches(t *testing.T) {
	ownerClaims := createTestClaims("user-1", "owner@example.com", "tenant-1", tenant.RoleOwner)

	t.Run("rejects invalid json", func(t *testing.T) {
		h, repo := setupAuthTestHandlers()
		repo.addTestTenant("tenant-1", "Old Name", "tenant-one")
		repo.tenantUsers["tenant-1"] = []tenant.TenantUser{{TenantID: "tenant-1", UserID: "user-1", Role: tenant.RoleOwner, IsActive: true}}

		req := makeAuthenticatedRequest(http.MethodPut, "/tenants/tenant-1", nil, ownerClaims)
		req = httptest.NewRequest(http.MethodPut, "/tenants/tenant-1", strings.NewReader("{")).WithContext(req.Context())
		req = withURLParams(req, map[string]string{"tenantID": "tenant-1"})
		rr := httptest.NewRecorder()

		h.UpdateTenant(rr, req)

		require.Equal(t, http.StatusBadRequest, rr.Code)
		assert.Contains(t, rr.Body.String(), "Invalid request body")
	})

	t.Run("maps service error branches", func(t *testing.T) {
		tests := []struct {
			name       string
			setup      func(*mockTenantRepository)
			body       string
			wantStatus int
			wantBody   string
		}{
			{
				name: "tenant not found",
				setup: func(repo *mockTenantRepository) {
					repo.tenantUsers["tenant-1"] = []tenant.TenantUser{{TenantID: "tenant-1", UserID: "user-1", Role: tenant.RoleOwner, IsActive: true}}
				},
				body:       `{"name":"New Name"}`,
				wantStatus: http.StatusNotFound,
				wantBody:   "Tenant not found",
			},
			{
				name: "repository update error",
				setup: func(repo *mockTenantRepository) {
					repo.addTestTenant("tenant-1", "Old Name", "tenant-one")
					repo.tenantUsers["tenant-1"] = []tenant.TenantUser{{TenantID: "tenant-1", UserID: "user-1", Role: tenant.RoleOwner, IsActive: true}}
					repo.updateTenantErr = errors.New("update failed")
				},
				body:       `{"name":"New Name"}`,
				wantStatus: http.StatusInternalServerError,
				wantBody:   "update failed",
			},
			{
				name: "audit write failure",
				setup: func(repo *mockTenantRepository) {
					repo.addTestTenant("tenant-1", "Old Name", "tenant-one")
					repo.tenantUsers["tenant-1"] = []tenant.TenantUser{{TenantID: "tenant-1", UserID: "user-1", Role: tenant.RoleOwner, IsActive: true}}
					repo.createAuditEventErr = errors.New("audit failed")
				},
				body:       `{"name":"New Name"}`,
				wantStatus: http.StatusInternalServerError,
				wantBody:   "Failed to record tenant audit event",
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				h, repo := setupAuthTestHandlers()
				tt.setup(repo)
				req := makeAuthenticatedRequest(http.MethodPut, "/tenants/tenant-1", json.RawMessage(tt.body), ownerClaims)
				req = withURLParams(req, map[string]string{"tenantID": "tenant-1"})
				rr := httptest.NewRecorder()

				h.UpdateTenant(rr, req)

				require.Equal(t, tt.wantStatus, rr.Code, rr.Body.String())
				assert.Contains(t, rr.Body.String(), tt.wantBody)
			})
		}
	})
}
