package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/tenant"
)

func TestCoreWave4AdminAndTenantPermissionMiddleware(t *testing.T) {
	h, repo := setupTenantTestHandlers()
	repo.addTestTenant("tenant-1", "Tenant One", "tenant-one")
	repo.addTestUser("operator-1", "operator@example.com", "Operator", "password123", true)
	repo.addTestUser("inactive-operator", "inactive@example.com", "Inactive", "password123", false)
	repo.tenantUsers["tenant-1"] = []tenant.TenantUser{
		{TenantID: "tenant-1", UserID: "owner-1", Role: tenant.RoleOwner, IsActive: true},
		{TenantID: "tenant-1", UserID: "viewer-1", Role: tenant.RoleViewer, IsActive: true},
	}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	tests := []struct {
		name       string
		handler    http.Handler
		request    *http.Request
		wantStatus int
		wantBody   string
	}{
		{
			name:       "instance admin requires auth claims",
			handler:    h.RequireTenantAdmin(next),
			request:    httptest.NewRequest(http.MethodGet, "/admin/plugins", nil),
			wantStatus: http.StatusUnauthorized,
			wantBody:   "Authentication required",
		},
		{
			name:       "instance admin requires tenant context",
			handler:    h.RequireTenantAdmin(next),
			request:    makeAuthenticatedRequest(http.MethodGet, "/admin/plugins", nil, createTestClaims("owner-1", "owner@example.com", "", "")),
			wantStatus: http.StatusForbidden,
			wantBody:   "Tenant admin context required",
		},
		{
			name:    "instance admin accepts tenant header",
			handler: h.RequireTenantAdmin(next),
			request: func() *http.Request {
				req := makeAuthenticatedRequest(http.MethodGet, "/admin/plugins", nil, createTestClaims("owner-1", "owner@example.com", "", ""))
				req.Header.Set("X-Tenant-ID", "tenant-1")
				return req
			}(),
			wantStatus: http.StatusNoContent,
		},

		{
			name:       "instance operator requires auth claims",
			handler:    h.requireInstanceOperator(&Config{InstanceOperatorUserIDs: []string{"operator-1"}})(next),
			request:    httptest.NewRequest(http.MethodGet, "/admin/plugins", nil),
			wantStatus: http.StatusUnauthorized,
			wantBody:   "Authentication required",
		},
		{
			name:    "instance operator rejects unlisted owner",
			handler: h.requireInstanceOperator(&Config{InstanceOperatorUserIDs: []string{"operator-1"}})(next),
			request: func() *http.Request {
				req := makeAuthenticatedRequest(http.MethodGet, "/admin/plugins", nil, createTestClaims("owner-1", "owner@example.com", "", ""))
				req.Header.Set("X-Tenant-ID", "tenant-1")
				return req
			}(),
			wantStatus: http.StatusForbidden,
			wantBody:   "Instance operator access required",
		},
		{
			name:       "listed instance operator without tenant service is rejected",
			handler:    (&Handlers{}).requireInstanceOperator(&Config{InstanceOperatorUserIDs: []string{"operator-1"}})(next),
			request:    makeAuthenticatedRequest(http.MethodGet, "/admin/plugins", nil, createTestClaims("operator-1", "operator@example.com", "", "")),
			wantStatus: http.StatusForbidden,
			wantBody:   "Access denied",
		},
		{
			name:    "empty operator list denies listed user id",
			handler: h.requireInstanceOperator(&Config{InstanceOperatorUserIDs: nil})(next),
			request: func() *http.Request {
				req := makeAuthenticatedRequest(http.MethodGet, "/admin/plugins", nil, createTestClaims("owner-1", "owner@example.com", "", ""))
				req.Header.Set("X-Tenant-ID", "tenant-1")
				return req
			}(),
			wantStatus: http.StatusForbidden,
			wantBody:   "Instance operator access required",
		},
		{
			name:       "active listed instance operator is accepted",
			handler:    h.requireInstanceOperator(&Config{InstanceOperatorUserIDs: []string{"operator-1"}})(next),
			request:    makeAuthenticatedRequest(http.MethodGet, "/admin/plugins", nil, createTestClaims("operator-1", "operator@example.com", "", "")),
			wantStatus: http.StatusNoContent,
		},
		{
			name:       "inactive listed instance operator is rejected",
			handler:    h.requireInstanceOperator(&Config{InstanceOperatorUserIDs: []string{"inactive-operator"}})(next),
			request:    makeAuthenticatedRequest(http.MethodGet, "/admin/plugins", nil, createTestClaims("inactive-operator", "inactive@example.com", "", "")),
			wantStatus: http.StatusForbidden,
			wantBody:   "Access denied",
		},
		{
			name:       "agent instance operator is rejected",
			handler:    h.requireInstanceOperator(&Config{InstanceOperatorUserIDs: []string{"agent-1"}})(next),
			request:    makeAuthenticatedRequest(http.MethodGet, "/admin/plugins", nil, createTestClaims("agent-1", "agent@example.com", "", auth.RoleAgent)),
			wantStatus: http.StatusForbidden,
			wantBody:   "Access denied",
		},
		{
			name:       "tenant permission requires auth claims",
			handler:    h.RequireTenantPermission(func(tenant.RolePermissions) bool { return true })(next),
			request:    withURLParams(httptest.NewRequest(http.MethodGet, "/tenants/tenant-1", nil), map[string]string{"tenantID": "tenant-1"}),
			wantStatus: http.StatusUnauthorized,
			wantBody:   "Authentication required",
		},
		{
			name:       "tenant permission rejects nil check",
			handler:    h.RequireTenantPermission(nil)(next),
			request:    withURLParams(makeAuthenticatedRequest(http.MethodGet, "/tenants/tenant-1", nil, createTestClaims("owner-1", "owner@example.com", "", "")), map[string]string{"tenantID": "tenant-1"}),
			wantStatus: http.StatusForbidden,
			wantBody:   "Insufficient permissions",
		},
		{
			name:       "tenant permission rejects insufficient role",
			handler:    h.RequireTenantPermission(func(perms tenant.RolePermissions) bool { return perms.CanManageSettings })(next),
			request:    withURLParams(makeAuthenticatedRequest(http.MethodGet, "/tenants/tenant-1", nil, createTestClaims("viewer-1", "viewer@example.com", "", "")), map[string]string{"tenantID": "tenant-1"}),
			wantStatus: http.StatusForbidden,
			wantBody:   "Insufficient permissions",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := httptest.NewRecorder()
			tt.handler.ServeHTTP(resp, tt.request)
			require.Equal(t, tt.wantStatus, resp.Code, resp.Body.String())
			if tt.wantBody != "" {
				require.Contains(t, resp.Body.String(), tt.wantBody)
			}
		})
	}
}

func TestCoreWave4AuthLoginRefreshAndPasswordBranches(t *testing.T) {
	t.Run("login rejects suspended tenant membership", func(t *testing.T) {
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

		req := makeAuthenticatedRequest(http.MethodPost, "/login", map[string]string{
			"email":     "user@example.com",
			"password":  "password123",
			"tenant_id": "tenant-1",
		}, nil)
		resp := httptest.NewRecorder()

		h.Login(resp, req)

		require.Equal(t, http.StatusForbidden, resp.Code, resp.Body.String())
		require.Contains(t, resp.Body.String(), "Tenant access is suspended")
	})

	t.Run("login reports refresh session creation failures", func(t *testing.T) {
		h, repo := setupAuthTestHandlers()
		repo.addTestUser("user-1", "user@example.com", "User One", "password123", true)
		h.refreshSessionService.(*mockRefreshSessionService).createErr = errors.New("store unavailable")

		req := makeAuthenticatedRequest(http.MethodPost, "/login", map[string]string{
			"email":    "user@example.com",
			"password": "password123",
		}, nil)
		resp := httptest.NewRecorder()

		h.Login(resp, req)

		require.Equal(t, http.StatusInternalServerError, resp.Code, resp.Body.String())
		require.Contains(t, resp.Body.String(), "Failed to create refresh session")
	})

	t.Run("refresh token maps user and session failures", func(t *testing.T) {
		t.Run("service unavailable", func(t *testing.T) {
			h, repo := setupAuthTestHandlers()
			repo.addTestUser("user-1", "user@example.com", "User One", "password123", true)
			refreshToken, _, err := h.generateRefreshTokenWithClaims("user-1")
			require.NoError(t, err)
			h.refreshSessionService = nil

			req := makeAuthenticatedRequest(http.MethodPost, "/refresh", map[string]string{"refresh_token": refreshToken}, nil)
			resp := httptest.NewRecorder()
			h.RefreshToken(resp, req)

			require.Equal(t, http.StatusInternalServerError, resp.Code, resp.Body.String())
			require.Contains(t, resp.Body.String(), "Refresh session service unavailable")
		})

		t.Run("user missing", func(t *testing.T) {
			h, _ := setupAuthTestHandlers()
			refreshToken, _, err := h.generateRefreshTokenWithClaims("missing-user")
			require.NoError(t, err)

			req := makeAuthenticatedRequest(http.MethodPost, "/refresh", map[string]string{"refresh_token": refreshToken}, nil)
			resp := httptest.NewRecorder()
			h.RefreshToken(resp, req)

			require.Equal(t, http.StatusUnauthorized, resp.Code, resp.Body.String())
			require.Contains(t, resp.Body.String(), "User not found")
		})

		t.Run("tenant membership suspended", func(t *testing.T) {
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
			refreshToken, _, err := h.generateRefreshTokenWithClaims("user-1")
			require.NoError(t, err)

			req := makeAuthenticatedRequest(http.MethodPost, "/refresh", map[string]string{
				"refresh_token": refreshToken,
				"tenant_id":     "tenant-1",
			}, nil)
			resp := httptest.NewRecorder()
			h.RefreshToken(resp, req)

			require.Equal(t, http.StatusForbidden, resp.Code, resp.Body.String())
			require.Contains(t, resp.Body.String(), "Tenant access is suspended")
		})

		t.Run("invalid old session", func(t *testing.T) {
			h, repo := setupAuthTestHandlers()
			repo.addTestUser("user-1", "user@example.com", "User One", "password123", true)
			refreshToken, _, err := h.generateRefreshTokenWithClaims("user-1")
			require.NoError(t, err)

			req := makeAuthenticatedRequest(http.MethodPost, "/refresh", map[string]string{"refresh_token": refreshToken}, nil)
			resp := httptest.NewRecorder()
			h.RefreshToken(resp, req)

			require.Equal(t, http.StatusUnauthorized, resp.Code, resp.Body.String())
			require.Contains(t, resp.Body.String(), "Invalid refresh token")
		})

		t.Run("rotation storage error", func(t *testing.T) {
			h, repo := setupAuthTestHandlers()
			repo.addTestUser("user-1", "user@example.com", "User One", "password123", true)
			refreshToken, _, err := h.generateRefreshTokenWithClaims("user-1")
			require.NoError(t, err)
			h.refreshSessionService.(*mockRefreshSessionService).rotateErr = errors.New("rotate failed")

			req := makeAuthenticatedRequest(http.MethodPost, "/refresh", map[string]string{"refresh_token": refreshToken}, nil)
			resp := httptest.NewRecorder()
			h.RefreshToken(resp, req)

			require.Equal(t, http.StatusInternalServerError, resp.Code, resp.Body.String())
			require.Contains(t, resp.Body.String(), "Failed to rotate refresh session")
		})
	})

	t.Run("change password validation and revoke failures", func(t *testing.T) {
		tests := []struct {
			name       string
			handler    func() *Handlers
			request    func(*Handlers) *http.Request
			wantStatus int
			wantBody   string
		}{
			{
				name: "requires auth claims",
				handler: func() *Handlers {
					h, _ := setupAuthTestHandlers()
					return h
				},
				request: func(*Handlers) *http.Request {
					return httptest.NewRequest(http.MethodPost, "/auth/password", nil)
				},
				wantStatus: http.StatusUnauthorized,
				wantBody:   "Authentication required",
			},
			{
				name: "rejects invalid json",
				handler: func() *Handlers {
					h, _ := setupAuthTestHandlers()
					return h
				},
				request: func(*Handlers) *http.Request {
					return httptest.NewRequest(http.MethodPost, "/auth/password", strings.NewReader("{")).WithContext(contextWithClaims(context.Background(), createTestClaims("user-1", "user@example.com", "", "")))
				},
				wantStatus: http.StatusBadRequest,
				wantBody:   "Invalid request body",
			},
			{
				name: "requires refresh session service",
				handler: func() *Handlers {
					h, _ := setupAuthTestHandlers()
					h.refreshSessionService = nil
					return h
				},
				request: func(*Handlers) *http.Request {
					return makeAuthenticatedRequest(http.MethodPost, "/auth/password", map[string]string{
						"current_password": "password123",
						"new_password":     "newpassword123",
					}, createTestClaims("user-1", "user@example.com", "", ""))
				},
				wantStatus: http.StatusInternalServerError,
				wantBody:   "Refresh session service unavailable",
			},
			{
				name: "maps current password failure to unauthorized",
				handler: func() *Handlers {
					h, repo := setupAuthTestHandlers()
					repo.addTestUser("user-1", "user@example.com", "User One", "password123", true)
					return h
				},
				request: func(*Handlers) *http.Request {
					return makeAuthenticatedRequest(http.MethodPost, "/auth/password", map[string]string{
						"current_password": "wrongpassword",
						"new_password":     "newpassword123",
					}, createTestClaims("user-1", "user@example.com", "", ""))
				},
				wantStatus: http.StatusUnauthorized,
				wantBody:   "current password is incorrect",
			},
			{
				name: "reports revoke all failure after password change",
				handler: func() *Handlers {
					h, repo := setupAuthTestHandlers()
					repo.addTestUser("user-1", "user@example.com", "User One", "password123", true)
					h.refreshSessionService = &failingRefreshSessionService{
						mockRefreshSessionService: newMockRefreshSessionService(),
						revokeAllErr:              errors.New("revoke failed"),
					}
					return h
				},
				request: func(*Handlers) *http.Request {
					return makeAuthenticatedRequest(http.MethodPost, "/auth/password", map[string]string{
						"current_password": "password123",
						"new_password":     "newpassword123",
					}, createTestClaims("user-1", "user@example.com", "", ""))
				},
				wantStatus: http.StatusInternalServerError,
				wantBody:   "Failed to revoke refresh sessions",
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				h := tt.handler()
				resp := httptest.NewRecorder()
				h.ChangePassword(resp, tt.request(h))
				require.Equal(t, tt.wantStatus, resp.Code, resp.Body.String())
				require.Contains(t, resp.Body.String(), tt.wantBody)
			})
		}
	})
}
