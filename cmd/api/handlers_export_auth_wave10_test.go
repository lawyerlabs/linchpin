package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/internal/auth"
)

var errWave10 = errors.New("wave10 forced error")

func TestWave10TokenGenerationSeams(t *testing.T) {
	t.Run("login maps access token generation errors", func(t *testing.T) {
		h, repo := setupAuthTestHandlers()
		repo.addTestUser("user-1", "user@example.com", "User", "secret", true)
		original := generateAccessToken
		generateAccessToken = func(*auth.TokenService, string, string, string, string) (string, error) {
			return "", errWave10
		}
		t.Cleanup(func() {
			generateAccessToken = original
		})

		req := makeAuthenticatedRequest(http.MethodPost, "/auth/login", map[string]string{
			"email":    "user@example.com",
			"password": "secret",
		}, nil)
		rr := httptest.NewRecorder()
		h.Login(rr, req)

		require.Equal(t, http.StatusInternalServerError, rr.Code, rr.Body.String())
		assert.Contains(t, rr.Body.String(), "Failed to generate token")
	})

	t.Run("login maps refresh token generation errors", func(t *testing.T) {
		h, repo := setupAuthTestHandlers()
		repo.addTestUser("user-1", "user@example.com", "User", "secret", true)
		original := generateRefreshToken
		generateRefreshToken = func(*auth.TokenService, string) (string, error) {
			return "", errWave10
		}
		t.Cleanup(func() {
			generateRefreshToken = original
		})

		req := makeAuthenticatedRequest(http.MethodPost, "/auth/login", map[string]string{
			"email":    "user@example.com",
			"password": "secret",
		}, nil)
		rr := httptest.NewRecorder()
		h.Login(rr, req)

		require.Equal(t, http.StatusInternalServerError, rr.Code, rr.Body.String())
		assert.Contains(t, rr.Body.String(), "Failed to generate refresh token")
	})

	t.Run("refresh maps access and refresh token generation errors", func(t *testing.T) {
		h, repo := setupAuthTestHandlers()
		repo.addTestUser("user-1", "user@example.com", "User", "secret", true)
		refreshToken := createMockRefreshSession(t, h, "user-1")

		originalAccess := generateAccessToken
		generateAccessToken = func(*auth.TokenService, string, string, string, string) (string, error) {
			return "", errWave10
		}
		req := makeAuthenticatedRequest(http.MethodPost, "/auth/refresh", map[string]string{"refresh_token": refreshToken}, nil)
		rr := httptest.NewRecorder()
		h.RefreshToken(rr, req)
		require.Equal(t, http.StatusInternalServerError, rr.Code, rr.Body.String())
		assert.Contains(t, rr.Body.String(), "Failed to generate token")
		generateAccessToken = originalAccess

		h, repo = setupAuthTestHandlers()
		repo.addTestUser("user-1", "user@example.com", "User", "secret", true)
		refreshToken = createMockRefreshSession(t, h, "user-1")
		originalRefresh := generateRefreshToken
		generateRefreshToken = func(*auth.TokenService, string) (string, error) {
			return "", errWave10
		}
		t.Cleanup(func() {
			generateAccessToken = originalAccess
			generateRefreshToken = originalRefresh
		})

		req = makeAuthenticatedRequest(http.MethodPost, "/auth/refresh", map[string]string{"refresh_token": refreshToken}, nil)
		rr = httptest.NewRecorder()
		h.RefreshToken(rr, req)
		require.Equal(t, http.StatusInternalServerError, rr.Code, rr.Body.String())
		assert.Contains(t, rr.Body.String(), "Failed to generate refresh token")
	})

	t.Run("helper maps refresh claim validation errors", func(t *testing.T) {
		h, _ := setupAuthTestHandlers()
		original := validateRefreshTokenClaims
		validateRefreshTokenClaims = func(*auth.TokenService, string) (*auth.RefreshClaims, error) {
			return nil, errWave10
		}
		t.Cleanup(func() {
			validateRefreshTokenClaims = original
		})

		token, claims, err := h.generateRefreshTokenWithClaims("user-1")
		require.ErrorIs(t, err, errWave10)
		assert.Empty(t, token)
		assert.Nil(t, claims)
	})
}
