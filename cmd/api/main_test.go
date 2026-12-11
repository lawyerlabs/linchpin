package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/plugin"
	"github.com/lawyerlabs/linchpin/internal/tenant"
)

func TestLoadConfigUsesDefaultsAndEnvOverrides(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://db")
	t.Setenv("PORT", "")
	t.Setenv("JWT_SECRET", "")
	t.Setenv("ALLOWED_ORIGINS", "https://app.example.com, https://admin.example.com")
	t.Setenv("APP_ENV", "")
	t.Setenv("ENV", "")
	t.Setenv("GO_ENV", "")
	t.Setenv("RAILWAY_ENVIRONMENT", "")
	t.Setenv("PASSWORD_RESET_BASE_URL", "")
	t.Setenv("PASSWORD_RESET_EXPOSE_TOKEN", "")
	t.Setenv("PASSWORD_RESET_SMTP_HOST", "")
	t.Setenv("PASSWORD_RESET_SMTP_FROM_EMAIL", "")

	cfg := loadConfig()

	assert.Equal(t, "8080", cfg.Port)
	assert.Equal(t, "postgres://db", cfg.DatabaseURL)
	assert.Equal(t, developmentJWTSecret, cfg.JWTSecret)
	assert.Equal(t, 15*time.Minute, cfg.AccessExpiry)
	assert.Equal(t, 7*24*time.Hour, cfg.RefreshExpiry)
	assert.Contains(t, cfg.AllowedOrigins, "http://localhost:5173")
	assert.Contains(t, cfg.AllowedOrigins, "https://app.example.com")
	assert.Contains(t, cfg.AllowedOrigins, "https://admin.example.com")
	assert.False(t, cfg.PasswordReset.ExposeToken)
	assert.Nil(t, cfg.PasswordReset.SMTPConfig)

	t.Setenv("PORT", "9090")
	t.Setenv("JWT_SECRET", "secret")
	t.Setenv("ALLOWED_ORIGINS", "")
	t.Setenv("PASSWORD_RESET_BASE_URL", "https://app.example.com/reset-password")
	t.Setenv("PASSWORD_RESET_EXPOSE_TOKEN", "true")
	t.Setenv("PASSWORD_RESET_SMTP_HOST", "smtp.example.com")
	t.Setenv("PASSWORD_RESET_SMTP_PORT", "2525")
	t.Setenv("PASSWORD_RESET_SMTP_USERNAME", "mailer")
	t.Setenv("PASSWORD_RESET_SMTP_PASSWORD", "smtp-secret")
	t.Setenv("PASSWORD_RESET_SMTP_FROM_EMAIL", "no-reply@example.com")
	t.Setenv("PASSWORD_RESET_SMTP_FROM_NAME", "Linchpin")
	t.Setenv("PASSWORD_RESET_SMTP_USE_TLS", "true")

	cfg = loadConfig()
	assert.Equal(t, "9090", cfg.Port)
	assert.Equal(t, "secret", cfg.JWTSecret)
	assert.Equal(t, []string{"http://localhost:5173", "http://localhost:3000"}, cfg.AllowedOrigins)
	assert.Equal(t, "https://app.example.com/reset-password", cfg.PasswordReset.BaseURL)
	assert.True(t, cfg.PasswordReset.ExposeToken)
	require.NotNil(t, cfg.PasswordReset.SMTPConfig)
	assert.Equal(t, "smtp.example.com", cfg.PasswordReset.SMTPConfig.Host)
	assert.Equal(t, 2525, cfg.PasswordReset.SMTPConfig.Port)
	assert.Equal(t, "mailer", cfg.PasswordReset.SMTPConfig.Username)
	assert.Equal(t, "smtp-secret", cfg.PasswordReset.SMTPConfig.Password)
	assert.Equal(t, "no-reply@example.com", cfg.PasswordReset.SMTPConfig.FromEmail)
	assert.Equal(t, "Linchpin", cfg.PasswordReset.SMTPConfig.FromName)
	assert.True(t, cfg.PasswordReset.SMTPConfig.UseTLS)
}

func TestPluginHostVersion(t *testing.T) {
	cases := map[string]string{
		"dev":          "",
		"":             "",
		" ":            "",
		"0.1.0":        "0.1.0",
		"v0.1.0":       "0.1.0",
		"1.2.3-rc.1":   "1.2.3-rc.1",
		"not-a-semver": "not-a-semver",
	}
	for in, want := range cases {
		assert.Equal(t, want, pluginHostVersion(in), "input %q", in)
	}
}

func TestResolveHostVersion(t *testing.T) {
	cases := []struct {
		name    string
		build   string
		release string
		want    string
		wantErr bool
	}{
		{name: "unset keeps RC build version", build: "0.2.0-rc.1", release: "", want: "0.2.0-rc.1"},
		{name: "exact RC release matches build", build: "0.2.0-rc.1", release: "0.2.0-rc.1", want: "0.2.0-rc.1"},
		{name: "RC image deployed as stable uses release core", build: "0.2.0-rc.1", release: "0.2.0", want: "0.2.0"},
		{name: "RC image with a different release core falls back", build: "0.2.0-rc.1", release: "0.3.0", want: "0.2.0-rc.1", wantErr: true},
		{name: "RC image with a lower release core falls back", build: "0.2.0-rc.1", release: "0.1.0", want: "0.2.0-rc.1", wantErr: true},
		{name: "other RC of the same core is not a stable release", build: "0.2.0-rc.1", release: "0.2.0-rc.2", want: "0.2.0-rc.1", wantErr: true},
		{name: "latest is not a release number", build: "0.2.0-rc.1", release: "latest", want: "0.2.0-rc.1", wantErr: true},
		{name: "v prefix is not accepted", build: "0.2.0-rc.1", release: "v0.2.0", want: "0.2.0-rc.1", wantErr: true},
		{name: "partial version is malformed", build: "0.2.0-rc.1", release: "0.2", want: "0.2.0-rc.1", wantErr: true},
		{name: "injected text is malformed", build: "0.2.0-rc.1", release: "0.2.0;id", want: "0.2.0-rc.1", wantErr: true},
		{name: "stable build with matching release", build: "0.2.0", release: "0.2.0", want: "0.2.0"},
		{name: "stable build cannot be raised", build: "0.2.0", release: "0.3.0", want: "0.2.0", wantErr: true},
		{name: "dev build cannot take a release", build: "dev", release: "0.2.0", want: "", wantErr: true},
		{name: "non-RC prerelease cannot take a release", build: "0.2.0-beta.1", release: "0.2.0", want: "0.2.0-beta.1", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveHostVersion(tc.build, tc.release)
			assert.Equal(t, tc.want, got)
			if tc.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestApplyPluginHostVersionFallsBackToBuildOnRejectedRelease(t *testing.T) {
	svc := plugin.NewService(nil, "")
	assert.Equal(t, "0.2.0-rc.1", applyPluginHostVersion(svc, "0.2.0-rc.1", "0.3.0"))
	assert.Equal(t, "0.2.0", applyPluginHostVersion(svc, "0.2.0-rc.1", "0.2.0"))
	assert.Equal(t, "", applyPluginHostVersion(svc, "dev", "0.2.0"))
}

func TestProductionConfigValidation(t *testing.T) {
	secret, err := resolveJWTSecret("", true)
	require.Error(t, err)
	assert.Empty(t, secret)

	secret, err = resolveJWTSecret("short", true)
	require.Error(t, err)
	assert.Empty(t, secret)

	secret, err = resolveJWTSecret("01234567890123456789012345678901", true)
	require.NoError(t, err)
	assert.Equal(t, "01234567890123456789012345678901", secret)

	origins, err := resolveAllowedOrigins("", true)
	require.Error(t, err)
	assert.Empty(t, origins)

	origins, err = resolveAllowedOrigins("https://app.example.com, https://admin.example.com", true)
	require.NoError(t, err)
	assert.Equal(t, []string{"https://app.example.com", "https://admin.example.com"}, origins)
	assert.NotContains(t, origins, "http://localhost:5173")
}

func TestSetupRouterRegistersCoreRoutes(t *testing.T) {
	cfg := &Config{
		AllowedOrigins: []string{"http://localhost:5173"},
	}
	tokenService := auth.NewTokenService("secret", time.Minute, time.Hour)

	t.Setenv("CORS_DEBUG", "true")
	t.Setenv("DEMO_MODE", "false")

	router := setupRouter(cfg, &Handlers{}, tokenService)
	require.NotNil(t, router)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)
	assert.Equal(t, "OK", rr.Body.String())

	routes := make(map[string]string)
	err := chi.Walk(router, func(method string, route string, handler http.Handler, middlewares ...func(http.Handler) http.Handler) error {
		routes[method+" "+route] = route
		return nil
	})
	require.NoError(t, err)

	assert.Contains(t, routes, "GET /health")
	assert.Contains(t, routes, "POST /api/v1/auth/login")
	assert.Contains(t, routes, "POST /api/v1/auth/logout")
	assert.Contains(t, routes, "POST /api/v1/auth/password-reset/request")
	assert.Contains(t, routes, "POST /api/v1/auth/password-reset/confirm")
	assert.Contains(t, routes, "GET /api/v1/auth/sessions")
	assert.Contains(t, routes, "DELETE /api/v1/auth/sessions")
	assert.Contains(t, routes, "DELETE /api/v1/auth/sessions/{sessionID}")
	assert.Contains(t, routes, "GET /api/v1/auth/security-events")
	assert.Contains(t, routes, "GET /api/v1/me")
	assert.Contains(t, routes, "POST /api/v1/tenants/{tenantID}/complete-onboarding")
	assert.Contains(t, routes, "GET /api/v1/tenants/{tenantID}/users/{userID}/sessions")
	assert.Contains(t, routes, "DELETE /api/v1/tenants/{tenantID}/users/{userID}/sessions")
	assert.Contains(t, routes, "DELETE /api/v1/tenants/{tenantID}/users/{userID}/sessions/{sessionID}")
	assert.Contains(t, routes, "GET /api/v1/tenants/{tenantID}/users/{userID}/api-tokens")
	assert.Contains(t, routes, "DELETE /api/v1/tenants/{tenantID}/users/{userID}/api-tokens/{tokenID}")
	assert.Contains(t, routes, "GET /api/v1/tenants/{tenantID}/users/{userID}/security-events")
	assert.Contains(t, routes, "PUT /api/v1/tenants/{tenantID}/users/{userID}/status")
	assert.Contains(t, routes, "GET /api/v1/tenants/{tenantID}/settings/smtp")
	assert.Contains(t, routes, "PUT /api/v1/tenants/{tenantID}/settings/smtp")
	assert.Contains(t, routes, "POST /api/v1/tenants/{tenantID}/settings/smtp/test")
	assert.Contains(t, routes, "GET /api/v1/tenants/{tenantID}/email-log")
	assert.Contains(t, routes, "GET /api/v1/tenants/{tenantID}/plugins")
	assert.Contains(t, routes, "POST /api/v1/tenants/{tenantID}/plugins/{pluginID}/runtime/*")
	assert.Contains(t, routes, "GET /api/v1/admin/plugins")
	assert.Contains(t, routes, "GET /api/v1/admin/plugins/{id}/runtime")
	assert.Contains(t, routes, "POST /api/v1/admin/plugins/{id}/runtime/restart")
	assert.Contains(t, routes, "GET /swagger/*")

	for _, tt := range []struct {
		method string
		path   string
	}{
		{method: http.MethodGet, path: "/api/v1/tenants/tenant-1"},
		{method: http.MethodPut, path: "/api/v1/tenants/tenant-1"},
	} {
		req := httptest.NewRequest(tt.method, tt.path, nil)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		assert.Equal(t, http.StatusUnauthorized, rr.Code, "%s %s should be protected, not missing", tt.method, tt.path)
	}
}

func TestSetupRouterDisablesRateLimitInDemoMode(t *testing.T) {
	cfg := &Config{AllowedOrigins: []string{"http://localhost:5173"}}
	tokenService := auth.NewTokenService("secret", time.Minute, time.Hour)

	t.Setenv("DEMO_MODE", "true")
	t.Setenv("CORS_DEBUG", "")

	router := setupRouter(cfg, &Handlers{}, tokenService)
	require.NotNil(t, router)

	req := httptest.NewRequest(http.MethodOptions, "/health", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	req.Header.Set("Access-Control-Request-Method", http.MethodGet)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	assert.NotEqual(t, http.StatusNotFound, rr.Code)
	assert.Equal(t, "http://localhost:5173", rr.Header().Get("Access-Control-Allow-Origin"))
}

func TestAdminRoutesRequireInstanceOperator(t *testing.T) {
	cfg := &Config{AllowedOrigins: []string{"http://localhost:5173"}, InstanceOperatorUserIDs: []string{"operator-1"}}
	tokenService := auth.NewTokenService("secret", time.Minute, time.Hour)
	handlers, _ := setupPluginTestHandlers(t)
	tenantRepo := newMockTenantRepository()
	tenantRepo.addTestTenant("tenant-1", "Tenant One", "tenant-one")
	tenantRepo.addTestUser("operator-1", "operator-1@example.com", "Operator", "password123", true)
	now := time.Now()
	tenantRepo.tenantUsers["tenant-1"] = []tenant.TenantUser{
		{TenantID: "tenant-1", UserID: "owner-1", Role: tenant.RoleOwner, IsActive: true, CreatedAt: now},
		{TenantID: "tenant-1", UserID: "admin-1", Role: tenant.RoleAdmin, IsActive: true, CreatedAt: now},
		{TenantID: "tenant-1", UserID: "accountant-1", Role: tenant.RoleAccountant, IsActive: true, CreatedAt: now},
		{TenantID: "tenant-1", UserID: "viewer-1", Role: tenant.RoleViewer, IsActive: true, CreatedAt: now},
		{TenantID: "tenant-1", UserID: "inactive-owner", Role: tenant.RoleOwner, IsActive: false, CreatedAt: now},
	}
	handlers.tenantService = newTestTenantService(tenantRepo)

	t.Setenv("DEMO_MODE", "true")
	t.Setenv("CORS_DEBUG", "")
	router := setupRouter(cfg, handlers, tokenService)

	tests := []struct {
		name         string
		path         string
		userID       string
		tenantID     string
		claimRole    string
		headerTenant string
		bearerToken  bool
		wantStatus   int
		wantError    string
	}{
		{
			name:       "missing bearer token",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:        "authenticated user without tenant context",
			userID:      "admin-1",
			claimRole:   tenant.RoleAdmin,
			bearerToken: true,
			wantStatus:  http.StatusForbidden,
			wantError:   "Instance operator access required",
		},
		{
			name:         "explicit tenant header rejects current admin membership for instance operator routes",
			userID:       "admin-1",
			claimRole:    tenant.RoleViewer,
			headerTenant: "tenant-1",
			bearerToken:  true,
			wantStatus:   http.StatusForbidden,
			wantError:    "Instance operator access required",
		},
		{
			name:         "explicit tenant header rejects current viewer membership",
			userID:       "viewer-1",
			claimRole:    tenant.RoleAdmin,
			headerTenant: "tenant-1",
			bearerToken:  true,
			wantStatus:   http.StatusForbidden,
			wantError:    "Instance operator access required",
		},
		{
			name:        "stale admin claim with current viewer membership is rejected",
			userID:      "viewer-1",
			tenantID:    "tenant-1",
			claimRole:   tenant.RoleAdmin,
			bearerToken: true,
			wantStatus:  http.StatusForbidden,
			wantError:   "Instance operator access required",
		},
		{
			name:        "accountant membership is rejected",
			userID:      "accountant-1",
			tenantID:    "tenant-1",
			claimRole:   tenant.RoleAccountant,
			bearerToken: true,
			wantStatus:  http.StatusForbidden,
			wantError:   "Instance operator access required",
		},
		{
			name:        "inactive owner membership is rejected",
			userID:      "inactive-owner",
			tenantID:    "tenant-1",
			claimRole:   tenant.RoleOwner,
			bearerToken: true,
			wantStatus:  http.StatusForbidden,
			wantError:   "Instance operator access required",
		},
		{
			name:        "firm owner membership is not an instance operator",
			userID:      "owner-1",
			tenantID:    "tenant-1",
			claimRole:   tenant.RoleOwner,
			bearerToken: true,
			wantStatus:  http.StatusForbidden,
			wantError:   "Instance operator access required",
		},
		{
			name:        "configured instance operator without tenant is accepted",
			userID:      "operator-1",
			claimRole:   tenant.RoleViewer,
			bearerToken: true,
			wantStatus:  http.StatusOK,
		},
		{
			name:         "configured instance operator with tenant header is accepted",
			userID:       "operator-1",
			headerTenant: "tenant-1",
			claimRole:    tenant.RoleViewer,
			bearerToken:  true,
			wantStatus:   http.StatusOK,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := tt.path
			if path == "" {
				path = "/api/v1/admin/plugins"
			}
			req := httptest.NewRequest(http.MethodGet, path, nil)
			if tt.bearerToken {
				token, err := tokenService.GenerateAccessToken(tt.userID, tt.userID+"@example.com", tt.tenantID, tt.claimRole)
				require.NoError(t, err)
				req.Header.Set("Authorization", "Bearer "+token)
			}
			if tt.headerTenant != "" {
				req.Header.Set("X-Tenant-ID", tt.headerTenant)
			}

			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, req)
			assert.Equal(t, tt.wantStatus, rr.Code, "response body: %s", rr.Body.String())
			if tt.wantError != "" {
				assert.Contains(t, rr.Body.String(), tt.wantError)
			}
		})
	}
}

func TestAdminPermissionsPathRequiresOperatorOrTenantOwnerAdmin(t *testing.T) {
	cfg := &Config{AllowedOrigins: []string{"http://localhost:5173"}, InstanceOperatorUserIDs: []string{"operator-1"}}
	tokenService := auth.NewTokenService("secret", time.Minute, time.Hour)
	handlers, _ := setupPluginTestHandlers(t)
	tenantRepo := newMockTenantRepository()
	tenantRepo.addTestTenant("tenant-1", "Tenant One", "tenant-one")
	tenantRepo.addTestUser("operator-1", "operator-1@example.com", "Operator", "password123", true)
	now := time.Now()
	tenantRepo.tenantUsers["tenant-1"] = []tenant.TenantUser{
		{TenantID: "tenant-1", UserID: "owner-1", Role: tenant.RoleOwner, IsActive: true, CreatedAt: now},
		{TenantID: "tenant-1", UserID: "admin-1", Role: tenant.RoleAdmin, IsActive: true, CreatedAt: now},
		{TenantID: "tenant-1", UserID: "accountant-1", Role: tenant.RoleAccountant, IsActive: true, CreatedAt: now},
		{TenantID: "tenant-1", UserID: "viewer-1", Role: tenant.RoleViewer, IsActive: true, CreatedAt: now},
	}
	handlers.tenantService = newTestTenantService(tenantRepo)

	t.Setenv("DEMO_MODE", "true")
	t.Setenv("CORS_DEBUG", "")
	router := setupRouter(cfg, handlers, tokenService)

	tests := []struct {
		name         string
		userID       string
		tenantID     string
		claimRole    string
		headerTenant string
		wantStatus   int
		wantError    string
	}{
		{
			name:       "operator without tenant context",
			userID:     "operator-1",
			claimRole:  tenant.RoleViewer,
			wantStatus: http.StatusOK,
		},
		{
			name:       "owner with tenant claim",
			userID:     "owner-1",
			tenantID:   "tenant-1",
			claimRole:  tenant.RoleViewer,
			wantStatus: http.StatusOK,
		},
		{
			name:         "admin with tenant header",
			userID:       "admin-1",
			claimRole:    tenant.RoleViewer,
			headerTenant: "tenant-1",
			wantStatus:   http.StatusOK,
		},
		{
			name:       "accountant with tenant claim",
			userID:     "accountant-1",
			tenantID:   "tenant-1",
			claimRole:  tenant.RoleAdmin,
			wantStatus: http.StatusForbidden,
			wantError:  "Insufficient permissions",
		},
		{
			name:         "viewer with tenant header",
			userID:       "viewer-1",
			claimRole:    tenant.RoleAdmin,
			headerTenant: "tenant-1",
			wantStatus:   http.StatusForbidden,
			wantError:    "Insufficient permissions",
		},
		{
			name:       "stale admin claim with viewer membership",
			userID:     "viewer-1",
			tenantID:   "tenant-1",
			claimRole:  tenant.RoleAdmin,
			wantStatus: http.StatusForbidden,
			wantError:  "Insufficient permissions",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			token, err := tokenService.GenerateAccessToken(tt.userID, tt.userID+"@example.com", tt.tenantID, tt.claimRole)
			require.NoError(t, err)
			req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/plugins/permissions", nil)
			req.Header.Set("Authorization", "Bearer "+token)
			if tt.headerTenant != "" {
				req.Header.Set("X-Tenant-ID", tt.headerTenant)
			}

			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, req)
			assert.Equal(t, tt.wantStatus, rr.Code, "response body: %s", rr.Body.String())
			if tt.wantError != "" {
				assert.Contains(t, rr.Body.String(), tt.wantError)
			}
		})
	}
}

func TestCreateTenantDoesNotGrantInstanceOperatorAccess(t *testing.T) {
	t.Setenv("SIGNUP_FIRST_USER_ONLY", "false")
	t.Setenv("DEMO_MODE", "true")
	t.Setenv("CORS_DEBUG", "")
	cfg := &Config{AllowedOrigins: []string{"http://localhost:5173"}, InstanceOperatorUserIDs: []string{"operator-1"}}
	tokenService := auth.NewTokenService("secret", time.Minute, time.Hour)
	handlers, _ := setupPluginTestHandlers(t)
	tenantRepo := newMockTenantRepository()
	tenantRepo.addTestUser("regular-1", "regular@example.com", "Regular", "password123", true)
	handlers.tenantService = newTestTenantService(tenantRepo)
	router := setupRouter(cfg, handlers, tokenService)

	userToken, err := tokenService.GenerateAccessToken("regular-1", "regular@example.com", "", "")
	require.NoError(t, err)
	createReq := httptest.NewRequest(http.MethodPost, "/api/v1/tenants", strings.NewReader(`{"name":"Regular Firm","slug":"regular-firm"}`))
	createReq.Header.Set("Authorization", "Bearer "+userToken)
	createReq.Header.Set("Content-Type", "application/json")
	createRR := httptest.NewRecorder()
	router.ServeHTTP(createRR, createReq)
	require.Equal(t, http.StatusCreated, createRR.Code, createRR.Body.String())

	var created map[string]any
	require.NoError(t, json.Unmarshal(createRR.Body.Bytes(), &created))
	tenantID, _ := created["id"].(string)
	require.NotEmpty(t, tenantID)
	role, err := handlers.tenantService.GetUserRole(context.Background(), tenantID, "regular-1")
	require.NoError(t, err)
	assert.Equal(t, tenant.RoleOwner, role)

	const wantError = "Instance operator access required"
	for _, tt := range []struct {
		name         string
		method       string
		path         string
		body         string
		tenantClaim  string
		headerTenant string
	}{
		{name: "owner token tenant reads plugins", method: http.MethodGet, path: "/api/v1/admin/plugins", tenantClaim: tenantID},
		{name: "owner token tenant adds registry", method: http.MethodPost, path: "/api/v1/admin/plugin-registries", body: `{}`, tenantClaim: tenantID},
		{name: "owner token tenant installs plugin", method: http.MethodPost, path: "/api/v1/admin/plugins/install", body: `{}`, tenantClaim: tenantID},
		{name: "owner tenant header reads plugins", method: http.MethodGet, path: "/api/v1/admin/plugins", headerTenant: tenantID},
		{name: "owner tenant header adds registry", method: http.MethodPost, path: "/api/v1/admin/plugin-registries", body: `{}`, headerTenant: tenantID},
		{name: "owner tenant header installs plugin", method: http.MethodPost, path: "/api/v1/admin/plugins/install", body: `{}`, headerTenant: tenantID},
	} {
		t.Run(tt.name, func(t *testing.T) {
			token, err := tokenService.GenerateAccessToken("regular-1", "regular@example.com", tt.tenantClaim, tenant.RoleOwner)
			require.NoError(t, err)
			req := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Content-Type", "application/json")
			if tt.headerTenant != "" {
				req.Header.Set("X-Tenant-ID", tt.headerTenant)
			}
			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, req)
			assert.Equal(t, http.StatusForbidden, rr.Code, "response body: %s", rr.Body.String())
			assert.Contains(t, rr.Body.String(), wantError)
		})
	}
}

// With no configured instance operators every instance-wide admin route denies, even for an active
// tenant owner; the firm-scoped reference routes keep working.
func TestAdminRoutesDenyWithoutConfiguredInstanceOperators(t *testing.T) {
	cfg := &Config{AllowedOrigins: []string{"http://localhost:5173"}}
	tokenService := auth.NewTokenService("secret", time.Minute, time.Hour)
	handlers, _ := setupPluginTestHandlers(t)
	tenantRepo := newMockTenantRepository()
	tenantRepo.addTestTenant("tenant-1", "Tenant One", "tenant-one")
	tenantRepo.addTestUser("owner-1", "owner-1@example.com", "Owner", "password123", true)
	tenantRepo.tenantUsers["tenant-1"] = []tenant.TenantUser{
		{TenantID: "tenant-1", UserID: "owner-1", Role: tenant.RoleOwner, IsActive: true, CreatedAt: time.Now()},
	}
	handlers.tenantService = newTestTenantService(tenantRepo)

	t.Setenv("DEMO_MODE", "true")
	t.Setenv("CORS_DEBUG", "")
	router := setupRouter(cfg, handlers, tokenService)

	token, err := tokenService.GenerateAccessToken("owner-1", "owner-1@example.com", "tenant-1", tenant.RoleOwner)
	require.NoError(t, err)

	for _, tt := range []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{name: "list plugins", method: http.MethodGet, path: "/api/v1/admin/plugins"},
		{name: "list plugin registries", method: http.MethodGet, path: "/api/v1/admin/plugin-registries"},
		{name: "add plugin registry", method: http.MethodPost, path: "/api/v1/admin/plugin-registries", body: `{}`},
		{name: "install plugin", method: http.MethodPost, path: "/api/v1/admin/plugins/install", body: `{}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
			req.Header.Set("Authorization", "Bearer "+token)
			rr := httptest.NewRecorder()

			router.ServeHTTP(rr, req)

			assert.Equal(t, http.StatusForbidden, rr.Code, "response body: %s", rr.Body.String())
			assert.Contains(t, rr.Body.String(), "Instance operator access required")
		})
	}

	for _, tt := range []struct {
		name string
		path string
	}{
		{name: "plugin permissions stay available to a firm owner", path: "/api/v1/admin/plugins/permissions"},
		{name: "backup status stays available to a firm owner", path: "/api/v1/admin/backup-status"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			rr := httptest.NewRecorder()

			router.ServeHTTP(rr, req)

			assert.Equal(t, http.StatusOK, rr.Code, "response body: %s", rr.Body.String())
		})
	}
}

func TestParseInstanceOperatorUserIDs(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want []string
	}{
		{name: "empty", raw: "", want: nil},
		{name: "only separators and spaces", raw: " , ,, ", want: nil},
		{name: "trims whitespace", raw: " op-1 ,\top-2\t", want: []string{"op-1", "op-2"}},
		{name: "drops duplicates keeping first order", raw: "op-2,op-1,op-2, op-1", want: []string{"op-2", "op-1"}},
		{name: "single id", raw: "operator-1", want: []string{"operator-1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, parseInstanceOperatorUserIDs(tt.raw))
		})
	}
}

func TestRequireTenantPermissionUsesCurrentTenantMembership(t *testing.T) {
	tenantRepo := newMockTenantRepository()
	tenantRepo.addTestTenant("tenant-1", "Tenant One", "tenant-one")
	now := time.Now()
	tenantRepo.tenantUsers["tenant-1"] = []tenant.TenantUser{
		{TenantID: "tenant-1", UserID: "accountant-1", Role: tenant.RoleAccountant, IsActive: true, CreatedAt: now},
		{TenantID: "tenant-1", UserID: "viewer-1", Role: tenant.RoleViewer, IsActive: true, CreatedAt: now},
		{TenantID: "tenant-1", UserID: "inactive-admin", Role: tenant.RoleAdmin, IsActive: false, CreatedAt: now},
	}
	handlers := &Handlers{tenantService: newTestTenantService(tenantRepo)}
	requireAccountingWrite := handlers.RequireTenantPermission(func(perms tenant.RolePermissions) bool {
		return perms.CanCreateEntries
	})

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, ok := auth.GetClaims(r.Context())
		require.True(t, ok)
		assert.Equal(t, tenant.RoleAccountant, claims.Role)
		w.WriteHeader(http.StatusNoContent)
	})
	handler := requireAccountingWrite(next)

	tests := []struct {
		name       string
		tenantID   string
		claims     *auth.Claims
		wantStatus int
		wantError  string
	}{
		{
			name:       "missing auth claims",
			tenantID:   "tenant-1",
			wantStatus: http.StatusUnauthorized,
			wantError:  "Authentication required",
		},
		{
			name:       "stale admin claim cannot bypass current viewer role",
			tenantID:   "tenant-1",
			claims:     createTestClaims("viewer-1", "viewer@example.com", "tenant-1", tenant.RoleAdmin),
			wantStatus: http.StatusForbidden,
			wantError:  "Insufficient permissions",
		},
		{
			name:       "inactive admin membership is rejected",
			tenantID:   "tenant-1",
			claims:     createTestClaims("inactive-admin", "inactive@example.com", "tenant-1", tenant.RoleAdmin),
			wantStatus: http.StatusForbidden,
			wantError:  "Access denied",
		},
		{
			name:       "current accountant membership is accepted despite stale viewer claim",
			tenantID:   "tenant-1",
			claims:     createTestClaims("accountant-1", "accountant@example.com", "tenant-1", tenant.RoleViewer),
			wantStatus: http.StatusNoContent,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := makeAuthenticatedRequest(http.MethodPost, "/tenants/"+tt.tenantID+"/protected", nil, tt.claims)
			req = withURLParams(req, map[string]string{"tenantID": tt.tenantID})
			rr := httptest.NewRecorder()

			handler.ServeHTTP(rr, req)

			assert.Equal(t, tt.wantStatus, rr.Code, "response body: %s", rr.Body.String())
			if tt.wantError != "" {
				assert.Contains(t, rr.Body.String(), tt.wantError)
			}
		})
	}
}

func TestSensitiveTenantRoutesRejectViewerMembership(t *testing.T) {
	cfg := &Config{AllowedOrigins: []string{"http://localhost:5173"}}
	tokenService := auth.NewTokenService("secret", time.Minute, time.Hour)
	tenantRepo := newMockTenantRepository()
	tenantRepo.addTestTenant("tenant-1", "Tenant One", "tenant-one")
	tenantRepo.tenantUsers["tenant-1"] = []tenant.TenantUser{
		{TenantID: "tenant-1", UserID: "viewer-1", Role: tenant.RoleViewer, IsActive: true, CreatedAt: time.Now()},
	}
	handlers := &Handlers{tenantService: newTestTenantService(tenantRepo)}

	t.Setenv("DEMO_MODE", "true")
	t.Setenv("CORS_DEBUG", "")
	router := setupRouter(cfg, handlers, tokenService)
	token, err := tokenService.GenerateAccessToken("viewer-1", "viewer@example.com", "tenant-1", tenant.RoleAdmin)
	require.NoError(t, err)

	for _, tt := range []struct {
		name   string
		method string
		path   string
	}{
		{name: "smtp settings", method: http.MethodPut, path: "/api/v1/tenants/tenant-1/settings/smtp"},
		{name: "webhook creation", method: http.MethodPost, path: "/api/v1/tenants/tenant-1/webhooks"},
		{name: "tenant plugin enablement", method: http.MethodPost, path: "/api/v1/tenants/tenant-1/plugins/11111111-1111-1111-1111-111111111111/enable"},
		{name: "migration execution", method: http.MethodPost, path: "/api/v1/tenants/tenant-1/migration/execute"},
		{name: "payroll history import", method: http.MethodPost, path: "/api/v1/tenants/tenant-1/payroll-runs/import-history"},
		{name: "leave balance import", method: http.MethodPost, path: "/api/v1/tenants/tenant-1/leave-balances/import"},
		{name: "TSD history import", method: http.MethodPost, path: "/api/v1/tenants/tenant-1/tsd/import-history"},
		{name: "KMD history import", method: http.MethodPost, path: "/api/v1/tenants/tenant-1/tax/kmd/import-history"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			rr := httptest.NewRecorder()

			router.ServeHTTP(rr, req)

			assert.Equal(t, http.StatusForbidden, rr.Code, "response body: %s", rr.Body.String())
			assert.Contains(t, rr.Body.String(), "Insufficient permissions")
		})
	}
}
