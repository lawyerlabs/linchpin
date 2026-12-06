package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/internal/auth"
)

func TestAuthSessionCoreMoreBranches(t *testing.T) {
	claims := createTestClaims("user-1", "user@example.com", "", "")

	t.Run("requires authentication", func(t *testing.T) {
		h, _ := setupAuthTestHandlers()
		handlers := []struct {
			name   string
			invoke func(http.ResponseWriter, *http.Request)
			req    *http.Request
		}{
			{name: "list", invoke: h.ListAuthSessions, req: httptest.NewRequest(http.MethodGet, "/auth/sessions", nil)},
			{name: "revoke one", invoke: h.RevokeAuthSession, req: withURLParams(httptest.NewRequest(http.MethodDelete, "/auth/sessions/session-1", nil), map[string]string{"sessionID": "session-1"})},
			{name: "revoke all", invoke: h.RevokeAllAuthSessions, req: httptest.NewRequest(http.MethodDelete, "/auth/sessions", nil)},
		}

		for _, tt := range handlers {
			t.Run(tt.name, func(t *testing.T) {
				rr := httptest.NewRecorder()
				tt.invoke(rr, tt.req)
				require.Equal(t, http.StatusUnauthorized, rr.Code, rr.Body.String())
			})
		}
	})

	t.Run("reports unavailable refresh session service", func(t *testing.T) {
		h, _ := setupAuthTestHandlers()
		h.refreshSessionService = nil
		handlers := []struct {
			name   string
			invoke func(http.ResponseWriter, *http.Request)
			req    *http.Request
		}{
			{name: "list", invoke: h.ListAuthSessions, req: makeAuthenticatedRequest(http.MethodGet, "/auth/sessions", nil, claims)},
			{name: "revoke one", invoke: h.RevokeAuthSession, req: withURLParams(makeAuthenticatedRequest(http.MethodDelete, "/auth/sessions/session-1", nil, claims), map[string]string{"sessionID": "session-1"})},
			{name: "revoke all", invoke: h.RevokeAllAuthSessions, req: makeAuthenticatedRequest(http.MethodDelete, "/auth/sessions", nil, claims)},
		}

		for _, tt := range handlers {
			t.Run(tt.name, func(t *testing.T) {
				rr := httptest.NewRecorder()
				tt.invoke(rr, tt.req)
				require.Equal(t, http.StatusInternalServerError, rr.Code, rr.Body.String())
				assert.Contains(t, rr.Body.String(), "Refresh session service unavailable")
			})
		}
	})

	t.Run("maps refresh service errors", func(t *testing.T) {
		h, _ := setupAuthTestHandlers()
		refreshSvc := &failingRefreshSessionService{
			mockRefreshSessionService: newMockRefreshSessionService(),
			revokeByIDErr:             errors.New("database down"),
			revokeAllErr:              errors.New("database down"),
		}
		refreshSvc.listErr = errors.New("database down")
		h.refreshSessionService = refreshSvc

		listReq := makeAuthenticatedRequest(http.MethodGet, "/auth/sessions", nil, claims)
		rr := httptest.NewRecorder()
		h.ListAuthSessions(rr, listReq)
		require.Equal(t, http.StatusInternalServerError, rr.Code, rr.Body.String())
		assert.Contains(t, rr.Body.String(), "Failed to list refresh sessions")

		missingIDReq := withURLParams(makeAuthenticatedRequest(http.MethodDelete, "/auth/sessions/%20", nil, claims), map[string]string{"sessionID": " "})
		rr = httptest.NewRecorder()
		h.RevokeAuthSession(rr, missingIDReq)
		require.Equal(t, http.StatusBadRequest, rr.Code, rr.Body.String())
		assert.Contains(t, rr.Body.String(), "Session id is required")

		revokeReq := withURLParams(makeAuthenticatedRequest(http.MethodDelete, "/auth/sessions/session-1", nil, claims), map[string]string{"sessionID": "session-1"})
		rr = httptest.NewRecorder()
		h.RevokeAuthSession(rr, revokeReq)
		require.Equal(t, http.StatusInternalServerError, rr.Code, rr.Body.String())
		assert.Contains(t, rr.Body.String(), "Failed to revoke refresh session")

		revokeAllReq := makeAuthenticatedRequest(http.MethodDelete, "/auth/sessions", nil, claims)
		rr = httptest.NewRecorder()
		h.RevokeAllAuthSessions(rr, revokeAllReq)
		require.Equal(t, http.StatusInternalServerError, rr.Code, rr.Body.String())
		assert.Contains(t, rr.Body.String(), "Failed to revoke refresh sessions")
	})
}

func TestAuthResetLogoutAuditCoreMoreBranches(t *testing.T) {
	t.Run("logout validation and service errors", func(t *testing.T) {
		h, _ := setupAuthTestHandlers()
		req := httptest.NewRequest(http.MethodPost, "/auth/logout", strings.NewReader("{"))
		rr := httptest.NewRecorder()
		h.Logout(rr, req)
		require.Equal(t, http.StatusBadRequest, rr.Code, rr.Body.String())

		req = makeAuthenticatedRequest(http.MethodPost, "/auth/logout", map[string]string{"refresh_token": "not-a-token"}, nil)
		rr = httptest.NewRecorder()
		h.Logout(rr, req)
		require.Equal(t, http.StatusUnauthorized, rr.Code, rr.Body.String())

		refreshToken, _, err := h.generateRefreshTokenWithClaims("user-1")
		require.NoError(t, err)
		h.refreshSessionService = nil
		req = makeAuthenticatedRequest(http.MethodPost, "/auth/logout", map[string]string{"refresh_token": refreshToken}, nil)
		rr = httptest.NewRecorder()
		h.Logout(rr, req)
		require.Equal(t, http.StatusInternalServerError, rr.Code, rr.Body.String())
		assert.Contains(t, rr.Body.String(), "Refresh session service unavailable")

		h, _ = setupAuthTestHandlers()
		refreshToken, _, err = h.generateRefreshTokenWithClaims("user-1")
		require.NoError(t, err)
		req = makeAuthenticatedRequest(http.MethodPost, "/auth/logout", map[string]string{"refresh_token": refreshToken}, nil)
		rr = httptest.NewRecorder()
		h.Logout(rr, req)
		require.Equal(t, http.StatusUnauthorized, rr.Code, rr.Body.String())

		h, _ = setupAuthTestHandlers()
		refreshSvc := h.refreshSessionService.(*mockRefreshSessionService)
		refreshSvc.revokeErr = errors.New("revoke failed")
		refreshToken, _, err = h.generateRefreshTokenWithClaims("user-1")
		require.NoError(t, err)
		req = makeAuthenticatedRequest(http.MethodPost, "/auth/logout", map[string]string{"refresh_token": refreshToken}, nil)
		rr = httptest.NewRecorder()
		h.Logout(rr, req)
		require.Equal(t, http.StatusInternalServerError, rr.Code, rr.Body.String())
		assert.Contains(t, rr.Body.String(), "Failed to revoke refresh session")
	})

	t.Run("password reset request branches", func(t *testing.T) {
		h, _ := setupAuthTestHandlers()
		req := httptest.NewRequest(http.MethodPost, "/auth/password-reset/request", strings.NewReader("{"))
		rr := httptest.NewRecorder()
		h.RequestPasswordReset(rr, req)
		require.Equal(t, http.StatusBadRequest, rr.Code, rr.Body.String())

		req = makeAuthenticatedRequest(http.MethodPost, "/auth/password-reset/request", map[string]string{"email": " "}, nil)
		rr = httptest.NewRecorder()
		h.RequestPasswordReset(rr, req)
		require.Equal(t, http.StatusBadRequest, rr.Code, rr.Body.String())
		assert.Contains(t, rr.Body.String(), "Email is required")

		h.passwordResetService = nil
		req = makeAuthenticatedRequest(http.MethodPost, "/auth/password-reset/request", map[string]string{"email": "user@example.com"}, nil)
		rr = httptest.NewRecorder()
		h.RequestPasswordReset(rr, req)
		require.Equal(t, http.StatusInternalServerError, rr.Code, rr.Body.String())

		h, _ = setupAuthTestHandlers()
		h.passwordResetService.(*mockPasswordResetService).requestErr = errors.New("reset request failed")
		req = makeAuthenticatedRequest(http.MethodPost, "/auth/password-reset/request", map[string]string{"email": "user@example.com"}, nil)
		rr = httptest.NewRecorder()
		h.RequestPasswordReset(rr, req)
		require.Equal(t, http.StatusInternalServerError, rr.Code, rr.Body.String())
		assert.Contains(t, rr.Body.String(), "Failed to request password reset")

		h, _ = setupAuthTestHandlers()
		expiresAt := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
		h.passwordResetExposeToken = true
		h.passwordResetService.(*mockPasswordResetService).requestResult = passwordResetRequestResult(&expiresAt)
		req = makeAuthenticatedRequest(http.MethodPost, "/auth/password-reset/request", map[string]string{"email": "user@example.com"}, nil)
		rr = httptest.NewRecorder()
		h.RequestPasswordReset(rr, req)
		require.Equal(t, http.StatusAccepted, rr.Code, rr.Body.String())
		assert.Contains(t, rr.Body.String(), "reset-token")
	})

	t.Run("password reset confirmation branches", func(t *testing.T) {
		h, _ := setupAuthTestHandlers()
		req := httptest.NewRequest(http.MethodPost, "/auth/password-reset/confirm", strings.NewReader("{"))
		rr := httptest.NewRecorder()
		h.ResetPassword(rr, req)
		require.Equal(t, http.StatusBadRequest, rr.Code, rr.Body.String())

		req = makeAuthenticatedRequest(http.MethodPost, "/auth/password-reset/confirm", map[string]string{"token": "", "new_password": ""}, nil)
		rr = httptest.NewRecorder()
		h.ResetPassword(rr, req)
		require.Equal(t, http.StatusBadRequest, rr.Code, rr.Body.String())
		assert.Contains(t, rr.Body.String(), "Token and new password are required")

		h.passwordResetService = nil
		req = makeAuthenticatedRequest(http.MethodPost, "/auth/password-reset/confirm", map[string]string{"token": "token", "new_password": "newpassword123"}, nil)
		rr = httptest.NewRecorder()
		h.ResetPassword(rr, req)
		require.Equal(t, http.StatusInternalServerError, rr.Code, rr.Body.String())
		assert.Contains(t, rr.Body.String(), "Password reset service unavailable")

		h, _ = setupAuthTestHandlers()
		h.refreshSessionService = nil
		req = makeAuthenticatedRequest(http.MethodPost, "/auth/password-reset/confirm", map[string]string{"token": "token", "new_password": "newpassword123"}, nil)
		rr = httptest.NewRecorder()
		h.ResetPassword(rr, req)
		require.Equal(t, http.StatusInternalServerError, rr.Code, rr.Body.String())
		assert.Contains(t, rr.Body.String(), "Refresh session service unavailable")

		h, _ = setupAuthTestHandlers()
		h.passwordResetService.(*mockPasswordResetService).resetErr = auth.ErrPasswordResetTokenInvalid
		req = makeAuthenticatedRequest(http.MethodPost, "/auth/password-reset/confirm", map[string]string{"token": "bad", "new_password": "newpassword123"}, nil)
		rr = httptest.NewRecorder()
		h.ResetPassword(rr, req)
		require.Equal(t, http.StatusUnauthorized, rr.Code, rr.Body.String())

		h, _ = setupAuthTestHandlers()
		h.passwordResetService.(*mockPasswordResetService).resetErr = errors.New("weak password")
		req = makeAuthenticatedRequest(http.MethodPost, "/auth/password-reset/confirm", map[string]string{"token": "token", "new_password": "short"}, nil)
		rr = httptest.NewRecorder()
		h.ResetPassword(rr, req)
		require.Equal(t, http.StatusBadRequest, rr.Code, rr.Body.String())

		h, _ = setupAuthTestHandlers()
		h.passwordResetService.(*mockPasswordResetService).resetTokens["token"] = "user-1"
		h.refreshSessionService = &failingRefreshSessionService{
			mockRefreshSessionService: newMockRefreshSessionService(),
			revokeAllErr:              errors.New("revoke failed"),
		}
		req = makeAuthenticatedRequest(http.MethodPost, "/auth/password-reset/confirm", map[string]string{"token": "token", "new_password": "newpassword123"}, nil)
		rr = httptest.NewRecorder()
		h.ResetPassword(rr, req)
		require.Equal(t, http.StatusInternalServerError, rr.Code, rr.Body.String())
		assert.Contains(t, rr.Body.String(), "Failed to revoke refresh sessions")

		h, _ = setupAuthTestHandlers()
		h.passwordResetService.(*mockPasswordResetService).resetTokens["token"] = "user-1"
		req = makeAuthenticatedRequest(http.MethodPost, "/auth/password-reset/confirm", map[string]string{"token": "token", "new_password": "newpassword123"}, nil)
		rr = httptest.NewRecorder()
		h.ResetPassword(rr, req)
		require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	})

	t.Run("security audit list validation and errors", func(t *testing.T) {
		h, _ := setupAuthTestHandlers()
		req := httptest.NewRequest(http.MethodGet, "/auth/security-events", nil)
		rr := httptest.NewRecorder()
		h.ListSecurityAuditEvents(rr, req)
		require.Equal(t, http.StatusUnauthorized, rr.Code, rr.Body.String())

		claims := createTestClaims("user-1", "user@example.com", "", "")
		h.securityAuditService = nil
		req = makeAuthenticatedRequest(http.MethodGet, "/auth/security-events", nil, claims)
		rr = httptest.NewRecorder()
		h.ListSecurityAuditEvents(rr, req)
		require.Equal(t, http.StatusInternalServerError, rr.Code, rr.Body.String())
		assert.Contains(t, rr.Body.String(), "Security audit service unavailable")

		h, _ = setupAuthTestHandlers()
		req = makeAuthenticatedRequest(http.MethodGet, "/auth/security-events?limit=0", nil, claims)
		rr = httptest.NewRecorder()
		h.ListSecurityAuditEvents(rr, req)
		require.Equal(t, http.StatusBadRequest, rr.Code, rr.Body.String())
		assert.Contains(t, rr.Body.String(), "Invalid limit")

		h, _ = setupAuthTestHandlers()
		h.securityAuditService.(*mockSecurityAuditService).err = errors.New("audit failed")
		req = makeAuthenticatedRequest(http.MethodGet, "/auth/security-events?limit=10", nil, claims)
		rr = httptest.NewRecorder()
		h.ListSecurityAuditEvents(rr, req)
		require.Equal(t, http.StatusInternalServerError, rr.Code, rr.Body.String())
		assert.Contains(t, rr.Body.String(), "Failed to list security audit events")
	})
}

type failingRefreshSessionService struct {
	*mockRefreshSessionService
	revokeByIDErr error
	revokeAllErr  error
}

func (m *failingRefreshSessionService) RevokeRefreshSessionByID(ctx context.Context, userID, tokenID string) error {
	if m.revokeByIDErr != nil {
		return m.revokeByIDErr
	}
	return m.mockRefreshSessionService.RevokeRefreshSessionByID(ctx, userID, tokenID)
}

func (m *failingRefreshSessionService) RevokeAllRefreshSessions(ctx context.Context, userID string) error {
	if m.revokeAllErr != nil {
		return m.revokeAllErr
	}
	return m.mockRefreshSessionService.RevokeAllRefreshSessions(ctx, userID)
}
