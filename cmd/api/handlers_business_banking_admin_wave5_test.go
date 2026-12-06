package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/lawyerlabs/linchpin/internal/auth"

	"github.com/lawyerlabs/linchpin/internal/tenant"
)

func wave5RawRequest(method, path, body string, claims *auth.Claims, params map[string]string) *http.Request {
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	if claims != nil {
		req = req.WithContext(contextWithClaims(req.Context(), claims))
	}
	return withURLParams(req, params)
}

type wave5TenantRepository struct {
	*mockTenantRepository

	listTenantUsersErr      error
	listInvitationsErr      error
	revokeInvitationErr     error
	removeTenantUserErr     error
	updateTenantUserErr     error
	updateTenantUserRoleErr error
}

func newWave5TenantRepository() *wave5TenantRepository {
	return &wave5TenantRepository{mockTenantRepository: newMockTenantRepository()}
}

func (m *wave5TenantRepository) ListTenantUsers(ctx context.Context, tenantID string) ([]tenant.TenantUser, error) {
	if m.listTenantUsersErr != nil {
		return nil, m.listTenantUsersErr
	}
	return m.mockTenantRepository.ListTenantUsers(ctx, tenantID)
}

func (m *wave5TenantRepository) SetTenantUserActive(ctx context.Context, tenantID, userID string, active bool) error {
	if m.updateTenantUserErr != nil {
		return m.updateTenantUserErr
	}
	return m.mockTenantRepository.SetTenantUserActive(ctx, tenantID, userID, active)
}

func (m *wave5TenantRepository) UpdateTenantUserRole(ctx context.Context, tenantID, userID, role string) error {
	if m.updateTenantUserRoleErr != nil {
		return m.updateTenantUserRoleErr
	}
	return m.mockTenantRepository.UpdateTenantUserRole(ctx, tenantID, userID, role)
}

func (m *wave5TenantRepository) RemoveTenantUser(ctx context.Context, tenantID, userID string) error {
	if m.removeTenantUserErr != nil {
		return m.removeTenantUserErr
	}
	return m.mockTenantRepository.RemoveTenantUser(ctx, tenantID, userID)
}

func (m *wave5TenantRepository) ListInvitations(ctx context.Context, tenantID string) ([]tenant.UserInvitation, error) {
	if m.listInvitationsErr != nil {
		return nil, m.listInvitationsErr
	}
	return m.mockTenantRepository.ListInvitations(ctx, tenantID)
}

func (m *wave5TenantRepository) RevokeInvitation(ctx context.Context, tenantID, invitationID string) error {
	if m.revokeInvitationErr != nil {
		return m.revokeInvitationErr
	}
	return m.mockTenantRepository.RevokeInvitation(ctx, tenantID, invitationID)
}

func setupWave5TenantHandlers() (*Handlers, *wave5TenantRepository) {
	repo := newWave5TenantRepository()
	h := &Handlers{
		tenantService:         tenant.NewServiceWithRepository(repo),
		tokenService:          auth.NewTokenService("test-secret-key-for-testing-only", 15*time.Minute, 7*24*time.Hour),
		refreshSessionService: newMockRefreshSessionService(),
		securityAuditService:  &mockSecurityAuditService{},
	}
	return h, repo
}

func wave5AdminClaims() *auth.Claims {
	return &auth.Claims{UserID: "admin-1", Email: "admin@example.com", TenantID: "tenant-1", Role: tenant.RoleOwner}
}

func wave5SeedTenantUsers(repo *wave5TenantRepository) {
	now := time.Now()
	repo.addTestUser("admin-1", "admin@example.com", "Admin User", "password123", true)
	repo.addTestUser("user-2", "target@example.com", "Target User", "password123", true)
	repo.tenantUsers["tenant-1"] = []tenant.TenantUser{
		{TenantID: "tenant-1", UserID: "admin-1", Role: tenant.RoleOwner, IsActive: true, CreatedAt: now},
		{TenantID: "tenant-1", UserID: "user-2", Role: tenant.RoleViewer, IsActive: true, CreatedAt: now},
	}
}

func TestWave5TenantUserAdminListBranches(t *testing.T) {
	t.Run("list tenant users reports service error", func(t *testing.T) {
		h, repo := setupWave5TenantHandlers()
		repo.listTenantUsersErr = errors.New("users unavailable")

		req := makeAuthenticatedRequest(http.MethodGet, "/tenants/tenant-1/users", nil, wave5AdminClaims())
		req = withURLParams(req, map[string]string{"tenantID": "tenant-1"})
		rr := httptest.NewRecorder()

		h.ListTenantUsers(rr, req)

		assert.Equal(t, http.StatusInternalServerError, rr.Code)
		assert.Contains(t, rr.Body.String(), "Failed to list users")
	})

	t.Run("auth session list covers missing target service and list errors", func(t *testing.T) {
		h, repo := setupWave5TenantHandlers()
		wave5SeedTenantUsers(repo)
		h.refreshSessionService = nil

		req := makeAuthenticatedRequest(http.MethodGet, "/tenants/tenant-1/users/user-2/sessions", nil, wave5AdminClaims())
		req = withURLParams(req, map[string]string{"tenantID": "tenant-1", "userID": "user-2"})
		rr := httptest.NewRecorder()
		h.ListTenantUserAuthSessions(rr, req)
		assert.Equal(t, http.StatusInternalServerError, rr.Code)
		assert.Contains(t, rr.Body.String(), "Refresh session service unavailable")

		h.refreshSessionService = newMockRefreshSessionService()
		h.refreshSessionService.(*mockRefreshSessionService).listErr = errors.New("session list failed")
		rr = httptest.NewRecorder()
		h.ListTenantUserAuthSessions(rr, req)
		assert.Equal(t, http.StatusInternalServerError, rr.Code)
		assert.Contains(t, rr.Body.String(), "Failed to list refresh sessions")
	})

	t.Run("security audit list covers invalid limit missing service and service error", func(t *testing.T) {
		h, repo := setupWave5TenantHandlers()
		wave5SeedTenantUsers(repo)

		invalidLimitReq := makeAuthenticatedRequest(http.MethodGet, "/tenants/tenant-1/users/user-2/security-events?limit=0", nil, wave5AdminClaims())
		invalidLimitReq = withURLParams(invalidLimitReq, map[string]string{"tenantID": "tenant-1", "userID": "user-2"})
		invalidLimitRR := httptest.NewRecorder()
		h.ListTenantUserSecurityAuditEvents(invalidLimitRR, invalidLimitReq)
		assert.Equal(t, http.StatusBadRequest, invalidLimitRR.Code)
		assert.Contains(t, invalidLimitRR.Body.String(), "Limit must be between 1 and 200")

		h.securityAuditService = nil
		req := makeAuthenticatedRequest(http.MethodGet, "/tenants/tenant-1/users/user-2/security-events", nil, wave5AdminClaims())
		req = withURLParams(req, map[string]string{"tenantID": "tenant-1", "userID": "user-2"})
		missingSvcRR := httptest.NewRecorder()
		h.ListTenantUserSecurityAuditEvents(missingSvcRR, req)
		assert.Equal(t, http.StatusInternalServerError, missingSvcRR.Code)
		assert.Contains(t, missingSvcRR.Body.String(), "Security audit service unavailable")

		h.securityAuditService = &mockSecurityAuditService{err: errors.New("audit list failed")}
		serviceErrRR := httptest.NewRecorder()
		h.ListTenantUserSecurityAuditEvents(serviceErrRR, req)
		assert.Equal(t, http.StatusInternalServerError, serviceErrRR.Code)
		assert.Contains(t, serviceErrRR.Body.String(), "Failed to list security audit events")
	})

	t.Run("authorize tenant user admin rejects blank user id", func(t *testing.T) {
		h, _ := setupWave5TenantHandlers()

		req := makeAuthenticatedRequest(http.MethodGet, "/tenants/tenant-1/users/%20/sessions", nil, wave5AdminClaims())
		req = withURLParams(req, map[string]string{"tenantID": "tenant-1", "userID": " "})
		rr := httptest.NewRecorder()

		h.ListTenantUserAuthSessions(rr, req)

		assert.Equal(t, http.StatusBadRequest, rr.Code)
		assert.Contains(t, rr.Body.String(), "User id is required")
	})
}

func TestWave5TenantUserStatusAndSessionBranches(t *testing.T) {
	t.Run("update tenant user status rejects malformed and missing body fields", func(t *testing.T) {
		h, repo := setupWave5TenantHandlers()
		wave5SeedTenantUsers(repo)

		badJSONReq := wave5RawRequest(http.MethodPut, "/tenants/tenant-1/users/user-2/status", "{invalid", wave5AdminClaims(), map[string]string{"tenantID": "tenant-1", "userID": "user-2"})
		badJSONRR := httptest.NewRecorder()
		h.UpdateTenantUserStatus(badJSONRR, badJSONReq)
		assert.Equal(t, http.StatusBadRequest, badJSONRR.Code)
		assert.Contains(t, badJSONRR.Body.String(), "Invalid request body")

		missingFieldReq := makeAuthenticatedRequest(http.MethodPut, "/tenants/tenant-1/users/user-2/status", map[string]any{}, wave5AdminClaims())
		missingFieldReq = withURLParams(missingFieldReq, map[string]string{"tenantID": "tenant-1", "userID": "user-2"})
		missingFieldRR := httptest.NewRecorder()
		h.UpdateTenantUserStatus(missingFieldRR, missingFieldReq)
		assert.Equal(t, http.StatusBadRequest, missingFieldRR.Code)
		assert.Contains(t, missingFieldRR.Body.String(), "is_active is required")
	})

	t.Run("update tenant user status handles missing target refresh and audit failures", func(t *testing.T) {
		h, repo := setupWave5TenantHandlers()
		wave5SeedTenantUsers(repo)
		statusReq := func() *http.Request {
			req := makeAuthenticatedRequest(http.MethodPut, "/tenants/tenant-1/users/user-2/status", map[string]bool{"is_active": false}, wave5AdminClaims())
			return withURLParams(req, map[string]string{"tenantID": "tenant-1", "userID": "user-2"})
		}

		missingReq := makeAuthenticatedRequest(http.MethodPut, "/tenants/tenant-1/users/missing/status", map[string]bool{"is_active": false}, wave5AdminClaims())
		missingReq = withURLParams(missingReq, map[string]string{"tenantID": "tenant-1", "userID": "missing"})
		missingRR := httptest.NewRecorder()
		h.UpdateTenantUserStatus(missingRR, missingReq)
		assert.Equal(t, http.StatusNotFound, missingRR.Code)
		assert.Contains(t, missingRR.Body.String(), "User not found in tenant")

		h.refreshSessionService = nil
		noRefreshRR := httptest.NewRecorder()
		h.UpdateTenantUserStatus(noRefreshRR, statusReq())
		assert.Equal(t, http.StatusInternalServerError, noRefreshRR.Code)
		assert.Contains(t, noRefreshRR.Body.String(), "Refresh session service unavailable")

		h.refreshSessionService = &failingRefreshSessionService{mockRefreshSessionService: newMockRefreshSessionService(), revokeAllErr: errors.New("revoke all failed")}
		revokeErrRR := httptest.NewRecorder()
		h.UpdateTenantUserStatus(revokeErrRR, statusReq())
		assert.Equal(t, http.StatusInternalServerError, revokeErrRR.Code)
		assert.Contains(t, revokeErrRR.Body.String(), "Failed to revoke refresh sessions")

		h.refreshSessionService = newMockRefreshSessionService()
		repo.createAuditEventErr = errors.New("audit write failed")
		auditErrRR := httptest.NewRecorder()
		h.UpdateTenantUserStatus(auditErrRR, statusReq())
		assert.Equal(t, http.StatusInternalServerError, auditErrRR.Code)
		assert.Contains(t, auditErrRR.Body.String(), "Failed to record tenant audit event")
	})

	t.Run("revoke one tenant user session covers missing service id not found and generic errors", func(t *testing.T) {
		h, repo := setupWave5TenantHandlers()
		wave5SeedTenantUsers(repo)

		h.refreshSessionService = nil
		req := makeAuthenticatedRequest(http.MethodDelete, "/tenants/tenant-1/users/user-2/sessions/session-1", nil, wave5AdminClaims())
		req = withURLParams(req, map[string]string{"tenantID": "tenant-1", "userID": "user-2", "sessionID": "session-1"})
		rr := httptest.NewRecorder()
		h.RevokeTenantUserAuthSession(rr, req)
		assert.Equal(t, http.StatusInternalServerError, rr.Code)
		assert.Contains(t, rr.Body.String(), "Refresh session service unavailable")

		h.refreshSessionService = newMockRefreshSessionService()
		blankReq := makeAuthenticatedRequest(http.MethodDelete, "/tenants/tenant-1/users/user-2/sessions/%20", nil, wave5AdminClaims())
		blankReq = withURLParams(blankReq, map[string]string{"tenantID": "tenant-1", "userID": "user-2", "sessionID": " "})
		blankRR := httptest.NewRecorder()
		h.RevokeTenantUserAuthSession(blankRR, blankReq)
		assert.Equal(t, http.StatusBadRequest, blankRR.Code)
		assert.Contains(t, blankRR.Body.String(), "Session id is required")

		notFoundRR := httptest.NewRecorder()
		h.RevokeTenantUserAuthSession(notFoundRR, req)
		assert.Equal(t, http.StatusNotFound, notFoundRR.Code)
		assert.Contains(t, notFoundRR.Body.String(), "Refresh session not found")

		h.refreshSessionService = &failingRefreshSessionService{mockRefreshSessionService: newMockRefreshSessionService(), revokeByIDErr: errors.New("store failed")}
		genericErrRR := httptest.NewRecorder()
		h.RevokeTenantUserAuthSession(genericErrRR, req)
		assert.Equal(t, http.StatusInternalServerError, genericErrRR.Code)
		assert.Contains(t, genericErrRR.Body.String(), "Failed to revoke refresh session")
	})

	t.Run("revoke all tenant user sessions covers service and audit failures", func(t *testing.T) {
		h, repo := setupWave5TenantHandlers()
		wave5SeedTenantUsers(repo)

		req := makeAuthenticatedRequest(http.MethodDelete, "/tenants/tenant-1/users/user-2/sessions", nil, wave5AdminClaims())
		req = withURLParams(req, map[string]string{"tenantID": "tenant-1", "userID": "user-2"})

		h.refreshSessionService = nil
		noServiceRR := httptest.NewRecorder()
		h.RevokeTenantUserAuthSessions(noServiceRR, req)
		assert.Equal(t, http.StatusInternalServerError, noServiceRR.Code)

		h.refreshSessionService = &failingRefreshSessionService{mockRefreshSessionService: newMockRefreshSessionService(), revokeAllErr: errors.New("store failed")}
		revokeErrRR := httptest.NewRecorder()
		h.RevokeTenantUserAuthSessions(revokeErrRR, req)
		assert.Equal(t, http.StatusInternalServerError, revokeErrRR.Code)
		assert.Contains(t, revokeErrRR.Body.String(), "Failed to revoke refresh sessions")

		h.refreshSessionService = newMockRefreshSessionService()
		repo.createAuditEventErr = errors.New("audit write failed")
		auditErrRR := httptest.NewRecorder()
		h.RevokeTenantUserAuthSessions(auditErrRR, req)
		assert.Equal(t, http.StatusInternalServerError, auditErrRR.Code)
		assert.Contains(t, auditErrRR.Body.String(), "Failed to record tenant audit event")
	})
}

func TestWave5TenantInvitationAndAuditBranches(t *testing.T) {
	t.Run("list tenant audit events reports repository error", func(t *testing.T) {
		h, repo := setupWave5TenantHandlers()
		repo.listAuditEventsErr = errors.New("audit read failed")

		req := makeAuthenticatedRequest(http.MethodGet, "/tenants/tenant-1/audit-events", nil, wave5AdminClaims())
		req = withURLParams(req, map[string]string{"tenantID": "tenant-1"})
		rr := httptest.NewRecorder()

		h.ListTenantAuditEvents(rr, req)

		assert.Equal(t, http.StatusInternalServerError, rr.Code)
		assert.Contains(t, rr.Body.String(), "Failed to list audit events")
	})

	t.Run("remove and update tenant users cover service and audit failures", func(t *testing.T) {
		h, repo := setupWave5TenantHandlers()
		wave5SeedTenantUsers(repo)
		repo.removeTenantUserErr = errors.New("remove failed")

		removeReq := makeAuthenticatedRequest(http.MethodDelete, "/tenants/tenant-1/users/user-2", nil, wave5AdminClaims())
		removeReq = withURLParams(removeReq, map[string]string{"tenantID": "tenant-1", "userID": "user-2"})
		removeRR := httptest.NewRecorder()
		h.RemoveTenantUser(removeRR, removeReq)
		assert.Equal(t, http.StatusBadRequest, removeRR.Code)
		assert.Contains(t, removeRR.Body.String(), "remove failed")
		repo.removeTenantUserErr = nil

		repo.updateTenantUserRoleErr = errors.New("role update failed")
		roleReq := makeAuthenticatedRequest(http.MethodPut, "/tenants/tenant-1/users/user-2/role", map[string]string{"role": tenant.RoleAccountant}, wave5AdminClaims())
		roleReq = withURLParams(roleReq, map[string]string{"tenantID": "tenant-1", "userID": "user-2"})
		roleRR := httptest.NewRecorder()
		h.UpdateTenantUserRole(roleRR, roleReq)
		assert.Equal(t, http.StatusBadRequest, roleRR.Code)
		assert.Contains(t, roleRR.Body.String(), "role update failed")
		repo.updateTenantUserRoleErr = nil

		badJSONReq := wave5RawRequest(http.MethodPut, "/tenants/tenant-1/users/user-2/role", "{invalid", wave5AdminClaims(), map[string]string{"tenantID": "tenant-1", "userID": "user-2"})
		badJSONRR := httptest.NewRecorder()
		h.UpdateTenantUserRole(badJSONRR, badJSONReq)
		assert.Equal(t, http.StatusBadRequest, badJSONRR.Code)
		assert.Contains(t, badJSONRR.Body.String(), "Invalid request body")

		repo.createAuditEventErr = errors.New("audit write failed")
		auditErrRR := httptest.NewRecorder()
		h.RemoveTenantUser(auditErrRR, removeReq)
		assert.Equal(t, http.StatusInternalServerError, auditErrRR.Code)
		assert.Contains(t, auditErrRR.Body.String(), "Failed to record tenant audit event")
	})

	t.Run("invitation handlers cover malformed service list revoke and audit errors", func(t *testing.T) {
		h, repo := setupWave5TenantHandlers()
		repo.addTestTenant("tenant-1", "Test Tenant", "test-tenant")

		badJSONReq := wave5RawRequest(http.MethodPost, "/tenants/tenant-1/invitations", "{invalid", wave5AdminClaims(), map[string]string{"tenantID": "tenant-1"})
		badJSONRR := httptest.NewRecorder()
		h.CreateInvitation(badJSONRR, badJSONReq)
		assert.Equal(t, http.StatusBadRequest, badJSONRR.Code)
		assert.Contains(t, badJSONRR.Body.String(), "Invalid request body")

		invalidRoleReq := makeAuthenticatedRequest(http.MethodPost, "/tenants/tenant-1/invitations", map[string]string{"email": "new@example.com", "role": tenant.RoleOwner}, wave5AdminClaims())
		invalidRoleReq = withURLParams(invalidRoleReq, map[string]string{"tenantID": "tenant-1"})
		invalidRoleRR := httptest.NewRecorder()
		h.CreateInvitation(invalidRoleRR, invalidRoleReq)
		assert.Equal(t, http.StatusBadRequest, invalidRoleRR.Code)
		assert.Contains(t, invalidRoleRR.Body.String(), "invalid role")

		repo.listInvitationsErr = errors.New("invitation list failed")
		listReq := makeAuthenticatedRequest(http.MethodGet, "/tenants/tenant-1/invitations", nil, wave5AdminClaims())
		listReq = withURLParams(listReq, map[string]string{"tenantID": "tenant-1"})
		listRR := httptest.NewRecorder()
		h.ListInvitations(listRR, listReq)
		assert.Equal(t, http.StatusInternalServerError, listRR.Code)
		assert.Contains(t, listRR.Body.String(), "Failed to list invitations")
		repo.listInvitationsErr = nil

		repo.revokeInvitationErr = errors.New("revoke failed")
		revokeReq := makeAuthenticatedRequest(http.MethodDelete, "/tenants/tenant-1/invitations/inv-1", nil, wave5AdminClaims())
		revokeReq = withURLParams(revokeReq, map[string]string{"tenantID": "tenant-1", "invitationID": "inv-1"})
		revokeRR := httptest.NewRecorder()
		h.RevokeInvitation(revokeRR, revokeReq)
		assert.Equal(t, http.StatusBadRequest, revokeRR.Code)
		assert.Contains(t, revokeRR.Body.String(), "revoke failed")
		repo.revokeInvitationErr = nil

		repo.createAuditEventErr = errors.New("audit write failed")
		auditErrRR := httptest.NewRecorder()
		h.RevokeInvitation(auditErrRR, revokeReq)
		assert.Equal(t, http.StatusInternalServerError, auditErrRR.Code)
		assert.Contains(t, auditErrRR.Body.String(), "Failed to record tenant audit event")
	})
}
