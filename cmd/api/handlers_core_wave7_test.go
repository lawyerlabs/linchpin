package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/tenant"
)

func TestWave7CoreAuthPermissionAndRefreshBranches(t *testing.T) {
	t.Run("permission helper rejects missing tenant context", func(t *testing.T) {
		h := &Handlers{}
		req := makeAuthenticatedRequest(http.MethodGet, "/tenants/current", nil, createTestClaims("user-1", "user@example.com", "", ""))
		rr := httptest.NewRecorder()

		h.RequireTenantPermission(func(perms tenant.RolePermissions) bool { return true })(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			t.Fatal("next handler should not be called")
		})).ServeHTTP(rr, req)

		require.Equal(t, http.StatusForbidden, rr.Code, rr.Body.String())
		assert.Contains(t, rr.Body.String(), "Tenant context required")
	})

	t.Run("login rejects missing refresh session service after issuing tokens", func(t *testing.T) {
		h, repo := setupAuthTestHandlers()
		repo.addTestUser("user-1", "user@example.com", "User One", "password123", true)
		h.refreshSessionService = nil

		req := makeAuthenticatedRequest(http.MethodPost, "/auth/login", map[string]string{
			"email":    " user@example.com ",
			"password": "password123",
		}, nil)
		rr := httptest.NewRecorder()

		h.Login(rr, req)

		require.Equal(t, http.StatusInternalServerError, rr.Code, rr.Body.String())
		assert.Contains(t, rr.Body.String(), "Refresh session service unavailable")
	})

	t.Run("successful login resets configured failed-attempt limiter", func(t *testing.T) {
		h, repo := setupAuthTestHandlers()
		repo.addTestUser("user-1", "user@example.com", "User One", "password123", true)
		h.loginAttemptLimiter = auth.NewLoginAttemptLimiter(5, time.Minute, time.Minute)

		req := makeAuthenticatedRequest(http.MethodPost, "/auth/login", map[string]string{
			"email":    "user@example.com",
			"password": "password123",
		}, nil)
		req.RemoteAddr = "203.0.113.10:54321"
		clientIP := (*auth.ClientIPResolver)(nil).Resolve(req)
		h.loginAttemptLimiter.RecordFailure("user@example.com", clientIP)
		require.Equal(t, 4, h.loginAttemptLimiter.Check("user@example.com", clientIP).Remaining)

		rr := httptest.NewRecorder()
		h.Login(rr, req)

		require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
		assert.Equal(t, 5, h.loginAttemptLimiter.Check("user@example.com", clientIP).Remaining)
	})

	t.Run("refresh maps suspended tenant memberships", func(t *testing.T) {
		h, repo := setupAuthTestHandlers()
		repo.addTestUser("user-1", "user@example.com", "User One", "password123", true)
		repo.addTestTenant("tenant-1", "Tenant One", "tenant-one")
		repo.tenantUsers["tenant-1"] = []tenant.TenantUser{{
			TenantID:  "tenant-1",
			UserID:    "user-1",
			Role:      tenant.RoleAdmin,
			IsActive:  false,
			CreatedAt: time.Now(),
		}}
		refreshToken := createMockRefreshSession(t, h, "user-1")

		req := makeAuthenticatedRequest(http.MethodPost, "/auth/refresh", map[string]string{
			"refresh_token": refreshToken,
			"tenant_id":     "tenant-1",
		}, nil)
		rr := httptest.NewRecorder()

		h.RefreshToken(rr, req)

		require.Equal(t, http.StatusForbidden, rr.Code, rr.Body.String())
		assert.Contains(t, rr.Body.String(), "Tenant access is suspended")
	})

	t.Run("password reset delivery failures still return accepted", func(t *testing.T) {
		h, _ := setupAuthTestHandlers()
		expiresAt := time.Date(2026, 6, 25, 12, 0, 0, 0, time.UTC)
		h.passwordResetService.(*mockPasswordResetService).requestResult = &auth.PasswordResetRequestResult{
			Email:     "user@example.com",
			UserID:    "user-1",
			Issued:    true,
			Token:     "reset-token",
			ExpiresAt: &expiresAt,
		}
		h.passwordResetMailer = &passwordResetDeliveryMailer{err: errors.New("smtp down")}
		h.passwordResetSMTPConfig = passwordResetSMTPConfig()
		h.passwordResetBaseURL = "https://app.example.com"

		req := makeAuthenticatedRequest(http.MethodPost, "/auth/password-reset/request", map[string]string{
			"email": "user@example.com",
		}, nil)
		rr := httptest.NewRecorder()

		h.RequestPasswordReset(rr, req)

		require.Equal(t, http.StatusAccepted, rr.Code, rr.Body.String())
		assert.Contains(t, rr.Body.String(), "accepted")
	})
}
