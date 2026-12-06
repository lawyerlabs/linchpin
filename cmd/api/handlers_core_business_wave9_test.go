package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/lawyerlabs/linchpin/internal/tenant"
)

func TestCoreBusinessWave9TenantAdminBranches(t *testing.T) {
	t.Run("tenant user admin handlers return after authorization failure", func(t *testing.T) {
		handlers := []struct {
			name    string
			handler func(*Handlers, http.ResponseWriter, *http.Request)
			method  string
			path    string
			body    any
			params  map[string]string
		}{
			{
				name:    "security events",
				handler: hListTenantUserSecurityAuditEvents,
				method:  http.MethodGet,
				path:    "/tenants/tenant-1/users/user-2/security-events",
				params:  map[string]string{"tenantID": "tenant-1", "userID": "user-2"},
			},
			{
				name:    "status",
				handler: hUpdateTenantUserStatus,
				method:  http.MethodPut,
				path:    "/tenants/tenant-1/users/user-2/status",
				body:    map[string]bool{"is_active": true},
				params:  map[string]string{"tenantID": "tenant-1", "userID": "user-2"},
			},
			{
				name:    "single session revoke",
				handler: hRevokeTenantUserAuthSession,
				method:  http.MethodDelete,
				path:    "/tenants/tenant-1/users/user-2/sessions/session-1",
				params:  map[string]string{"tenantID": "tenant-1", "userID": "user-2", "sessionID": "session-1"},
			},
			{
				name:    "all sessions revoke",
				handler: hRevokeTenantUserAuthSessions,
				method:  http.MethodDelete,
				path:    "/tenants/tenant-1/users/user-2/sessions",
				params:  map[string]string{"tenantID": "tenant-1", "userID": "user-2"},
			},
		}

		for _, tt := range handlers {
			t.Run(tt.name, func(t *testing.T) {
				h, repo := setupWave5TenantHandlers()
				wave5SeedTenantUsers(repo)
				claims := createTestClaims("viewer-1", "viewer@example.com", "tenant-1", tenant.RoleViewer)
				req := makeAuthenticatedRequest(tt.method, tt.path, tt.body, claims)
				req = withURLParams(req, tt.params)
				rr := httptest.NewRecorder()

				tt.handler(h, rr, req)

				assert.Equal(t, http.StatusForbidden, rr.Code)
				assert.Contains(t, rr.Body.String(), "Permission denied")
			})
		}
	})

	t.Run("single session revoke returns tenant audit failure", func(t *testing.T) {
		h, repo := setupWave5TenantHandlers()
		wave5SeedTenantUsers(repo)
		h.refreshSessionService.(*mockRefreshSessionService).sessions["session-1"] = mockRefreshSession{
			userID:    "user-2",
			expiresAt: time.Now().Add(time.Hour),
		}
		repo.createAuditEventErr = errors.New("audit write failed")
		req := makeAuthenticatedRequest(http.MethodDelete, "/tenants/tenant-1/users/user-2/sessions/session-1", nil, wave5AdminClaims())
		req = withURLParams(req, map[string]string{"tenantID": "tenant-1", "userID": "user-2", "sessionID": "session-1"})
		rr := httptest.NewRecorder()

		h.RevokeTenantUserAuthSession(rr, req)

		assert.Equal(t, http.StatusInternalServerError, rr.Code)
		assert.Contains(t, rr.Body.String(), "Failed to record tenant audit event")
	})

	t.Run("role update returns tenant audit failure", func(t *testing.T) {
		h, repo := setupWave5TenantHandlers()
		wave5SeedTenantUsers(repo)
		repo.createAuditEventErr = errors.New("audit write failed")
		req := makeAuthenticatedRequest(http.MethodPut, "/tenants/tenant-1/users/user-2/role", map[string]string{
			"role": tenant.RoleAdmin,
		}, wave5AdminClaims())
		req = withURLParams(req, map[string]string{"tenantID": "tenant-1", "userID": "user-2"})
		rr := httptest.NewRecorder()

		h.UpdateTenantUserRole(rr, req)

		assert.Equal(t, http.StatusInternalServerError, rr.Code)
		assert.Contains(t, rr.Body.String(), "Failed to record tenant audit event")
	})

	t.Run("create invitation returns tenant audit failure", func(t *testing.T) {
		h, repo := setupWave5TenantHandlers()
		wave5SeedTenantUsers(repo)
		repo.createAuditEventErr = errors.New("audit write failed")
		req := makeAuthenticatedRequest(http.MethodPost, "/tenants/tenant-1/invitations", map[string]string{
			"email": "new@example.com",
			"role":  tenant.RoleViewer,
		}, wave5AdminClaims())
		req = withURLParams(req, map[string]string{"tenantID": "tenant-1"})
		rr := httptest.NewRecorder()

		h.CreateInvitation(rr, req)

		assert.Equal(t, http.StatusInternalServerError, rr.Code)
		assert.Contains(t, rr.Body.String(), "Failed to record tenant audit event")
	})
}

func hListTenantUserSecurityAuditEvents(h *Handlers, w http.ResponseWriter, r *http.Request) {
	h.ListTenantUserSecurityAuditEvents(w, r)
}

func hUpdateTenantUserStatus(h *Handlers, w http.ResponseWriter, r *http.Request) {
	h.UpdateTenantUserStatus(w, r)
}

func hRevokeTenantUserAuthSession(h *Handlers, w http.ResponseWriter, r *http.Request) {
	h.RevokeTenantUserAuthSession(w, r)
}

func hRevokeTenantUserAuthSessions(h *Handlers, w http.ResponseWriter, r *http.Request) {
	h.RevokeTenantUserAuthSessions(w, r)
}
