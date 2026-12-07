package main

import (
	"bytes"
	"encoding/json"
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

// =============================================================================
// Test Setup Helpers (reuse mock from handlers_auth_test.go)
// =============================================================================

// setupTenantTestHandlers creates handlers with mock services for tenant testing
func setupTenantTestHandlers() (*Handlers, *mockTenantRepository) {
	repo := newMockTenantRepository()
	tenantSvc := tenant.NewServiceWithRepository(repo)
	tokenSvc := auth.NewTokenService("test-secret-key-for-testing-only", 15*time.Minute, 7*24*time.Hour)

	h := &Handlers{
		tenantService:         tenantSvc,
		tokenService:          tokenSvc,
		refreshSessionService: newMockRefreshSessionService(),
		securityAuditService:  &mockSecurityAuditService{},
	}

	return h, repo
}

// =============================================================================
// ListMyTenants Handler Tests
// =============================================================================

func TestListMyTenants(t *testing.T) {
	tests := []struct {
		name           string
		claims         *auth.Claims
		setupMock      func(*mockTenantRepository)
		wantStatus     int
		wantErrContain string
		checkResponse  func(*testing.T, []map[string]interface{})
	}{
		{
			name: "user with multiple tenants",
			claims: &auth.Claims{
				UserID: "user-1",
				Email:  "user@example.com",
			},
			setupMock: func(m *mockTenantRepository) {
				m.addTestTenant("tenant-1", "Tenant One", "tenant-one")
				m.addTestTenant("tenant-2", "Tenant Two", "tenant-two")
				m.tenantUsers["tenant-1"] = []tenant.TenantUser{
					{TenantID: "tenant-1", UserID: "user-1", Role: tenant.RoleOwner, IsDefault: true},
				}
				m.tenantUsers["tenant-2"] = []tenant.TenantUser{
					{TenantID: "tenant-2", UserID: "user-1", Role: tenant.RoleAdmin},
				}
			},
			wantStatus: http.StatusOK,
			checkResponse: func(t *testing.T, resp []map[string]interface{}) {
				assert.Len(t, resp, 2)
			},
		},
		{
			name: "user with no tenants",
			claims: &auth.Claims{
				UserID: "user-1",
				Email:  "user@example.com",
			},
			wantStatus: http.StatusOK,
			checkResponse: func(t *testing.T, resp []map[string]interface{}) {
				assert.Empty(t, resp)
			},
		},
		{
			name:           "unauthenticated request",
			claims:         nil,
			wantStatus:     http.StatusUnauthorized,
			wantErrContain: "Not authenticated",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, repo := setupTenantTestHandlers()

			if tt.setupMock != nil {
				tt.setupMock(repo)
			}

			req := makeAuthenticatedRequest(http.MethodGet, "/tenants", nil, tt.claims)
			w := httptest.NewRecorder()

			h.ListMyTenants(w, req)

			assert.Equal(t, tt.wantStatus, w.Code, "response body: %s", w.Body.String())

			if tt.wantErrContain != "" {
				var resp map[string]string
				err := json.NewDecoder(w.Body).Decode(&resp)
				require.NoError(t, err)
				assert.Contains(t, resp["error"], tt.wantErrContain)
			}

			if tt.checkResponse != nil {
				var resp []map[string]interface{}
				err := json.NewDecoder(w.Body).Decode(&resp)
				require.NoError(t, err)
				tt.checkResponse(t, resp)
			}
		})
	}
}

func TestTenantContextRejectsAPITokenForDifferentTenant(t *testing.T) {
	h, repo := setupTenantTestHandlers()
	repo.addTestTenant("tenant-1", "Tenant One", "tenant-one")
	repo.addTestTenant("tenant-2", "Tenant Two", "tenant-two")
	repo.tenantUsers["tenant-1"] = []tenant.TenantUser{
		{TenantID: "tenant-1", UserID: "user-1", Role: tenant.RoleOwner, IsDefault: true},
	}
	repo.tenantUsers["tenant-2"] = []tenant.TenantUser{
		{TenantID: "tenant-2", UserID: "user-1", Role: tenant.RoleOwner},
	}

	claims := &auth.Claims{
		UserID:    "user-1",
		Email:     "user@example.com",
		TenantID:  "tenant-1",
		Role:      tenant.RoleOwner,
		TokenKind: auth.TokenKindAPIToken,
	}

	req := makeAuthenticatedRequest(http.MethodGet, "/tenants/tenant-2/accounts", nil, claims)
	req = withURLParams(req, map[string]string{"tenantID": "tenant-2"})
	w := httptest.NewRecorder()

	handler := h.TenantContext(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	handler.ServeHTTP(w, req)

	assert.Equal(t, http.StatusForbidden, w.Code)
	var resp map[string]string
	err := json.NewDecoder(w.Body).Decode(&resp)
	require.NoError(t, err)
	assert.Contains(t, resp["error"], "scoped to a different tenant")
}

func TestCompleteOnboarding(t *testing.T) {
	tests := []struct {
		name           string
		claims         *auth.Claims
		setupMock      func(*mockTenantRepository)
		wantStatus     int
		wantErrContain string
		checkResponse  func(*testing.T, *mockTenantRepository, map[string]interface{})
	}{
		{
			name:   "completes onboarding for tenant member",
			claims: &auth.Claims{UserID: "user-1", Email: "user@example.com"},
			setupMock: func(m *mockTenantRepository) {
				m.addTestTenant("tenant-1", "Tenant One", "tenant-one")
				m.tenantUsers["tenant-1"] = []tenant.TenantUser{{
					TenantID: "tenant-1",
					UserID:   "user-1",
					Role:     tenant.RoleOwner,
				}}
			},
			wantStatus: http.StatusOK,
			checkResponse: func(t *testing.T, m *mockTenantRepository, resp map[string]interface{}) {
				assert.Equal(t, true, resp["success"])
				assert.Equal(t, []string{"tenant-1"}, m.completedOnboardings)
				assert.True(t, m.tenants["tenant-1"].OnboardingCompleted)
			},
		},
		{
			name:           "requires authentication",
			claims:         nil,
			wantStatus:     http.StatusUnauthorized,
			wantErrContain: "Not authenticated",
		},
		{
			name:   "rejects users without tenant access",
			claims: &auth.Claims{UserID: "user-2", Email: "user2@example.com"},
			setupMock: func(m *mockTenantRepository) {
				m.addTestTenant("tenant-1", "Tenant One", "tenant-one")
			},
			wantStatus:     http.StatusForbidden,
			wantErrContain: "Access denied",
		},
		{
			name:   "returns internal error when completion fails",
			claims: &auth.Claims{UserID: "user-1", Email: "user@example.com"},
			setupMock: func(m *mockTenantRepository) {
				m.addTestTenant("tenant-1", "Tenant One", "tenant-one")
				m.tenantUsers["tenant-1"] = []tenant.TenantUser{{
					TenantID: "tenant-1",
					UserID:   "user-1",
					Role:     tenant.RoleOwner,
				}}
				m.completeOnboardingErr = errors.New("onboarding storage failure")
			},
			wantStatus:     http.StatusInternalServerError,
			wantErrContain: "onboarding storage failure",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, repo := setupTenantTestHandlers()
			if tt.setupMock != nil {
				tt.setupMock(repo)
			}

			req := makeAuthenticatedRequest(http.MethodPost, "/tenants/tenant-1/complete-onboarding", nil, tt.claims)
			req = withURLParams(req, map[string]string{"tenantID": "tenant-1"})
			w := httptest.NewRecorder()

			h.CompleteOnboarding(w, req)

			assert.Equal(t, tt.wantStatus, w.Code, "response body: %s", w.Body.String())

			if tt.wantErrContain != "" {
				var resp map[string]string
				err := json.NewDecoder(w.Body).Decode(&resp)
				require.NoError(t, err)
				assert.Contains(t, resp["error"], tt.wantErrContain)
				return
			}

			if tt.checkResponse != nil {
				var resp map[string]interface{}
				err := json.NewDecoder(w.Body).Decode(&resp)
				require.NoError(t, err)
				tt.checkResponse(t, repo, resp)
			}
		})
	}
}

// =============================================================================
// CreateTenant Handler Tests
// =============================================================================

func TestCreateTenant(t *testing.T) {
	tests := []struct {
		name           string
		claims         *auth.Claims
		body           map[string]interface{}
		setupMock      func(*mockTenantRepository)
		wantStatus     int
		wantErrContain string
		checkResponse  func(*testing.T, map[string]interface{})
	}{
		{
			name: "valid tenant creation",
			claims: &auth.Claims{
				UserID: "user-1",
				Email:  "user@example.com",
			},
			body: map[string]interface{}{
				"name": "My Company",
				"slug": "my-company",
			},
			wantStatus: http.StatusCreated,
			checkResponse: func(t *testing.T, resp map[string]interface{}) {
				assert.NotEmpty(t, resp["id"])
				assert.Equal(t, "My Company", resp["name"])
				assert.Equal(t, "my-company", resp["slug"])
			},
		},
		{
			name: "tenant with infrastructure profile",
			claims: &auth.Claims{
				UserID: "user-1",
				Email:  "user@example.com",
			},
			body: map[string]interface{}{
				"name":     "Consulting Company",
				"slug":     "consulting-company",
				"vertical": "professional-services",
			},
			wantStatus: http.StatusCreated,
			checkResponse: func(t *testing.T, resp map[string]interface{}) {
				assert.Equal(t, "professional-services", resp["vertical"])
			},
		},
		{
			name: "missing name",
			claims: &auth.Claims{
				UserID: "user-1",
				Email:  "user@example.com",
			},
			body: map[string]interface{}{
				"slug": "my-company",
			},
			wantStatus:     http.StatusBadRequest,
			wantErrContain: "required",
		},
		{
			name: "missing slug",
			claims: &auth.Claims{
				UserID: "user-1",
				Email:  "user@example.com",
			},
			body: map[string]interface{}{
				"name": "My Company",
			},
			wantStatus:     http.StatusBadRequest,
			wantErrContain: "required",
		},
		{
			name: "invalid slug format",
			claims: &auth.Claims{
				UserID: "user-1",
				Email:  "user@example.com",
			},
			body: map[string]interface{}{
				"name": "My Company",
				"slug": "My Company!", // Invalid characters
			},
			wantStatus:     http.StatusBadRequest,
			wantErrContain: "slug",
		},
		{
			name: "slug too short",
			claims: &auth.Claims{
				UserID: "user-1",
				Email:  "user@example.com",
			},
			body: map[string]interface{}{
				"name": "My Company",
				"slug": "ab", // Too short
			},
			wantStatus:     http.StatusBadRequest,
			wantErrContain: "slug",
		},
		{
			name:           "unauthenticated request",
			claims:         nil,
			body:           map[string]interface{}{"name": "Test", "slug": "test"},
			wantStatus:     http.StatusUnauthorized,
			wantErrContain: "Not authenticated",
		},
		{
			name: "api token cannot create tenants",
			claims: &auth.Claims{
				UserID:    "user-1",
				Email:     "user@example.com",
				TenantID:  "tenant-1",
				TokenKind: auth.TokenKindAPIToken,
			},
			body:           map[string]interface{}{"name": "Automation Tenant", "slug": "automation-tenant"},
			wantStatus:     http.StatusForbidden,
			wantErrContain: "API tokens cannot create tenants",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, repo := setupTenantTestHandlers()

			if tt.setupMock != nil {
				tt.setupMock(repo)
			}

			req := makeAuthenticatedRequest(http.MethodPost, "/tenants", tt.body, tt.claims)
			w := httptest.NewRecorder()

			h.CreateTenant(w, req)

			assert.Equal(t, tt.wantStatus, w.Code, "response body: %s", w.Body.String())

			if tt.wantErrContain != "" {
				var resp map[string]string
				err := json.NewDecoder(w.Body).Decode(&resp)
				require.NoError(t, err)
				assert.Contains(t, resp["error"], tt.wantErrContain)
			}

			if tt.checkResponse != nil {
				var resp map[string]interface{}
				err := json.NewDecoder(w.Body).Decode(&resp)
				require.NoError(t, err)
				tt.checkResponse(t, resp)
			}
		})
	}
}

func TestCreateTenantSingleFirmInstall(t *testing.T) {
	t.Setenv("SIGNUP_FIRST_USER_ONLY", "true")
	h, _ := setupTenantTestHandlers()
	create := func(slug string) int {
		claims := &auth.Claims{UserID: "user-1", Email: "user@example.com"}
		w := httptest.NewRecorder()
		h.CreateTenant(w, makeAuthenticatedRequest(http.MethodPost, "/tenants", map[string]string{"name": "Firm", "slug": slug}, claims))
		return w.Code
	}
	assert.Equal(t, http.StatusCreated, create("first-firm"))
	assert.Equal(t, http.StatusConflict, create("second-firm"))
}

func TestCreateTenantInvalidJSON(t *testing.T) {
	h, _ := setupTenantTestHandlers()

	claims := &auth.Claims{UserID: "user-1", Email: "user@example.com"}
	req := makeAuthenticatedRequest(http.MethodPost, "/tenants", nil, claims)
	req.Body = http.NoBody

	w := httptest.NewRecorder()
	h.CreateTenant(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

// =============================================================================
// GetTenant Handler Tests
// =============================================================================

func TestGetTenant(t *testing.T) {
	tests := []struct {
		name           string
		tenantID       string
		claims         *auth.Claims
		setupMock      func(*mockTenantRepository)
		wantStatus     int
		wantErrContain string
		checkResponse  func(*testing.T, map[string]interface{})
	}{
		{
			name:     "owner can get tenant",
			tenantID: "tenant-1",
			claims: &auth.Claims{
				UserID: "user-1",
				Email:  "user@example.com",
			},
			setupMock: func(m *mockTenantRepository) {
				m.addTestTenant("tenant-1", "Test Tenant", "test-tenant")
				m.tenantUsers["tenant-1"] = []tenant.TenantUser{
					{TenantID: "tenant-1", UserID: "user-1", Role: tenant.RoleOwner},
				}
			},
			wantStatus: http.StatusOK,
			checkResponse: func(t *testing.T, resp map[string]interface{}) {
				assert.Equal(t, "tenant-1", resp["id"])
				assert.Equal(t, "Test Tenant", resp["name"])
			},
		},
		{
			name:     "member can get tenant",
			tenantID: "tenant-1",
			claims: &auth.Claims{
				UserID: "user-1",
				Email:  "user@example.com",
			},
			setupMock: func(m *mockTenantRepository) {
				m.addTestTenant("tenant-1", "Test Tenant", "test-tenant")
				m.tenantUsers["tenant-1"] = []tenant.TenantUser{
					{TenantID: "tenant-1", UserID: "user-1", Role: tenant.RoleViewer},
				}
			},
			wantStatus: http.StatusOK,
		},
		{
			name:     "non-member denied",
			tenantID: "tenant-1",
			claims: &auth.Claims{
				UserID: "user-1",
				Email:  "user@example.com",
			},
			setupMock: func(m *mockTenantRepository) {
				m.addTestTenant("tenant-1", "Test Tenant", "test-tenant")
				// User is NOT a member
			},
			wantStatus:     http.StatusForbidden,
			wantErrContain: "denied",
		},
		{
			name:     "tenant not found",
			tenantID: "nonexistent",
			claims: &auth.Claims{
				UserID: "user-1",
				Email:  "user@example.com",
			},
			wantStatus:     http.StatusForbidden,
			wantErrContain: "denied",
		},
		{
			name:           "unauthenticated request",
			tenantID:       "tenant-1",
			claims:         nil,
			wantStatus:     http.StatusUnauthorized,
			wantErrContain: "Not authenticated",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, repo := setupTenantTestHandlers()

			if tt.setupMock != nil {
				tt.setupMock(repo)
			}

			req := makeAuthenticatedRequest(http.MethodGet, "/tenants/"+tt.tenantID, nil, tt.claims)
			req = withURLParams(req, map[string]string{"tenantID": tt.tenantID})
			w := httptest.NewRecorder()

			h.GetTenant(w, req)

			assert.Equal(t, tt.wantStatus, w.Code, "response body: %s", w.Body.String())

			if tt.wantErrContain != "" {
				var resp map[string]string
				err := json.NewDecoder(w.Body).Decode(&resp)
				require.NoError(t, err)
				assert.Contains(t, resp["error"], tt.wantErrContain)
			}

			if tt.checkResponse != nil {
				var resp map[string]interface{}
				err := json.NewDecoder(w.Body).Decode(&resp)
				require.NoError(t, err)
				tt.checkResponse(t, resp)
			}
		})
	}
}

// =============================================================================
// UpdateTenant Handler Tests
// =============================================================================

func TestUpdateTenant(t *testing.T) {
	tests := []struct {
		name           string
		tenantID       string
		claims         *auth.Claims
		body           map[string]interface{}
		setupMock      func(*mockTenantRepository)
		wantStatus     int
		wantErrContain string
	}{
		{
			name:     "owner can update",
			tenantID: "tenant-1",
			claims: &auth.Claims{
				UserID: "user-1",
				Email:  "user@example.com",
			},
			body: map[string]interface{}{
				"name": "Updated Name",
			},
			setupMock: func(m *mockTenantRepository) {
				m.addTestTenant("tenant-1", "Old Name", "test-tenant")
				m.tenantUsers["tenant-1"] = []tenant.TenantUser{
					{TenantID: "tenant-1", UserID: "user-1", Role: tenant.RoleOwner},
				}
			},
			wantStatus: http.StatusOK,
		},
		{
			name:     "admin can update",
			tenantID: "tenant-1",
			claims: &auth.Claims{
				UserID: "user-1",
				Email:  "user@example.com",
			},
			body: map[string]interface{}{
				"name": "Updated Name",
			},
			setupMock: func(m *mockTenantRepository) {
				m.addTestTenant("tenant-1", "Old Name", "test-tenant")
				m.tenantUsers["tenant-1"] = []tenant.TenantUser{
					{TenantID: "tenant-1", UserID: "user-1", Role: tenant.RoleAdmin},
				}
			},
			wantStatus: http.StatusOK,
		},
		{
			name:     "viewer cannot update",
			tenantID: "tenant-1",
			claims: &auth.Claims{
				UserID: "user-1",
				Email:  "user@example.com",
			},
			body: map[string]interface{}{
				"name": "Updated Name",
			},
			setupMock: func(m *mockTenantRepository) {
				m.addTestTenant("tenant-1", "Old Name", "test-tenant")
				m.tenantUsers["tenant-1"] = []tenant.TenantUser{
					{TenantID: "tenant-1", UserID: "user-1", Role: tenant.RoleViewer},
				}
			},
			wantStatus:     http.StatusForbidden,
			wantErrContain: "Insufficient permissions",
		},
		{
			name:     "non-member denied",
			tenantID: "tenant-1",
			claims: &auth.Claims{
				UserID: "user-1",
				Email:  "user@example.com",
			},
			body: map[string]interface{}{
				"name": "Updated Name",
			},
			setupMock: func(m *mockTenantRepository) {
				m.addTestTenant("tenant-1", "Old Name", "test-tenant")
			},
			wantStatus:     http.StatusForbidden,
			wantErrContain: "denied",
		},
		{
			name:           "unauthenticated request",
			tenantID:       "tenant-1",
			claims:         nil,
			body:           map[string]interface{}{"name": "Test"},
			wantStatus:     http.StatusUnauthorized,
			wantErrContain: "Not authenticated",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, repo := setupTenantTestHandlers()

			if tt.setupMock != nil {
				tt.setupMock(repo)
			}

			req := makeAuthenticatedRequest(http.MethodPut, "/tenants/"+tt.tenantID, tt.body, tt.claims)
			req = withURLParams(req, map[string]string{"tenantID": tt.tenantID})
			w := httptest.NewRecorder()

			h.UpdateTenant(w, req)

			assert.Equal(t, tt.wantStatus, w.Code, "response body: %s", w.Body.String())

			if tt.wantErrContain != "" {
				var resp map[string]string
				err := json.NewDecoder(w.Body).Decode(&resp)
				require.NoError(t, err)
				assert.Contains(t, resp["error"], tt.wantErrContain)
			}
		})
	}
}

func TestUpdateTenantRecordsAuditEvent(t *testing.T) {
	h, repo := setupTenantTestHandlers()
	repo.addTestTenant("tenant-1", "Old Name", "test-tenant")
	repo.tenantUsers["tenant-1"] = []tenant.TenantUser{
		{TenantID: "tenant-1", UserID: "user-1", Role: tenant.RoleAdmin},
	}

	req := makeAuthenticatedRequest(http.MethodPut, "/tenants/tenant-1", map[string]interface{}{
		"name": "Updated Name",
	}, &auth.Claims{
		UserID: "user-1",
		Email:  "user@example.com",
	})
	req = withURLParams(req, map[string]string{"tenantID": "tenant-1"})

	w := httptest.NewRecorder()
	h.UpdateTenant(w, req)

	require.Equal(t, http.StatusOK, w.Code, "response body: %s", w.Body.String())
	require.Len(t, repo.auditEvents["tenant-1"], 1)
	event := repo.auditEvents["tenant-1"][0]
	assert.Equal(t, tenant.AuditActionTenantUpdated, event.Action)
	assert.Equal(t, tenant.AuditTargetTenant, event.TargetType)
	assert.Equal(t, "tenant-1", event.TargetID)
	assert.Equal(t, "user-1", event.ActorUserID)
	assert.Equal(t, tenant.RoleAdmin, event.Metadata["role"])
}

// =============================================================================
// ListTenantUsers Handler Tests
// =============================================================================

func TestListTenantUsers(t *testing.T) {
	tests := []struct {
		name           string
		tenantID       string
		claims         *auth.Claims
		setupMock      func(*mockTenantRepository)
		wantStatus     int
		wantErrContain string
		checkResponse  func(*testing.T, []map[string]interface{})
	}{
		{
			name:     "list tenant users",
			tenantID: "tenant-1",
			claims: &auth.Claims{
				UserID:   "user-1",
				Email:    "user@example.com",
				TenantID: "tenant-1",
				Role:     tenant.RoleOwner,
			},
			setupMock: func(m *mockTenantRepository) {
				m.addTestTenant("tenant-1", "Test Tenant", "test-tenant")
				m.addTestUser("user-1", "owner@example.com", "Owner", "password", true)
				m.addTestUser("user-2", "admin@example.com", "Admin", "password", true)
				m.tenantUsers["tenant-1"] = []tenant.TenantUser{
					{TenantID: "tenant-1", UserID: "user-1", Role: tenant.RoleOwner},
					{TenantID: "tenant-1", UserID: "user-2", Role: tenant.RoleAdmin},
				}
			},
			wantStatus: http.StatusOK,
			checkResponse: func(t *testing.T, resp []map[string]interface{}) {
				assert.Len(t, resp, 2)
			},
		},
		{
			name:     "viewer cannot list users",
			tenantID: "tenant-1",
			claims: &auth.Claims{
				UserID:   "user-1",
				Email:    "user@example.com",
				TenantID: "tenant-1",
				Role:     tenant.RoleViewer,
			},
			setupMock: func(m *mockTenantRepository) {
				m.addTestTenant("tenant-1", "Test Tenant", "test-tenant")
			},
			wantStatus:     http.StatusForbidden,
			wantErrContain: "Permission denied",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, repo := setupTenantTestHandlers()

			if tt.setupMock != nil {
				tt.setupMock(repo)
			}

			req := makeAuthenticatedRequest(http.MethodGet, "/tenants/"+tt.tenantID+"/users", nil, tt.claims)
			req = withURLParams(req, map[string]string{"tenantID": tt.tenantID})
			w := httptest.NewRecorder()

			h.ListTenantUsers(w, req)

			assert.Equal(t, tt.wantStatus, w.Code, "response body: %s", w.Body.String())

			if tt.wantErrContain != "" {
				var resp map[string]string
				err := json.NewDecoder(w.Body).Decode(&resp)
				require.NoError(t, err)
				assert.Contains(t, resp["error"], tt.wantErrContain)
			}

			if tt.checkResponse != nil {
				var resp []map[string]interface{}
				err := json.NewDecoder(w.Body).Decode(&resp)
				require.NoError(t, err)
				tt.checkResponse(t, resp)
			}
		})
	}
}

func TestListTenantAuditEvents(t *testing.T) {
	now := time.Date(2026, 3, 12, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name           string
		tenantID       string
		path           string
		claims         *auth.Claims
		setupMock      func(*mockTenantRepository)
		wantStatus     int
		wantErrContain string
		checkResponse  func(*testing.T, []tenant.TenantAuditEvent)
	}{
		{
			name:     "owner can list tenant audit events",
			tenantID: "tenant-1",
			path:     "/tenants/tenant-1/audit-events?limit=1",
			claims: &auth.Claims{
				UserID:   "user-1",
				Email:    "owner@example.com",
				TenantID: "tenant-1",
				Role:     tenant.RoleOwner,
			},
			setupMock: func(m *mockTenantRepository) {
				m.auditEvents["tenant-1"] = []tenant.TenantAuditEvent{
					{
						ID:          "audit-2",
						TenantID:    "tenant-1",
						ActorUserID: "user-1",
						Action:      tenant.AuditActionUserRoleUpdated,
						TargetType:  tenant.AuditTargetUser,
						TargetID:    "user-2",
						Metadata:    map[string]string{"new_role": tenant.RoleAccountant},
						CreatedAt:   now,
					},
					{
						ID:        "audit-1",
						TenantID:  "tenant-1",
						Action:    tenant.AuditActionInvitationCreated,
						TargetID:  "inv-1",
						CreatedAt: now.Add(-time.Hour),
					},
				}
			},
			wantStatus: http.StatusOK,
			checkResponse: func(t *testing.T, resp []tenant.TenantAuditEvent) {
				require.Len(t, resp, 1)
				assert.Equal(t, tenant.AuditActionUserRoleUpdated, resp[0].Action)
				assert.Equal(t, "user-2", resp[0].TargetID)
			},
		},
		{
			name:     "viewer cannot list audit events",
			tenantID: "tenant-1",
			path:     "/tenants/tenant-1/audit-events",
			claims: &auth.Claims{
				UserID:   "user-1",
				Email:    "viewer@example.com",
				TenantID: "tenant-1",
				Role:     tenant.RoleViewer,
			},
			wantStatus:     http.StatusForbidden,
			wantErrContain: "Permission denied",
		},
		{
			name:     "invalid limit rejected",
			tenantID: "tenant-1",
			path:     "/tenants/tenant-1/audit-events?limit=201",
			claims: &auth.Claims{
				UserID:   "user-1",
				Email:    "owner@example.com",
				TenantID: "tenant-1",
				Role:     tenant.RoleOwner,
			},
			wantStatus:     http.StatusBadRequest,
			wantErrContain: "Limit must be between 1 and 200",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, repo := setupTenantTestHandlers()
			if tt.setupMock != nil {
				tt.setupMock(repo)
			}

			req := makeAuthenticatedRequest(http.MethodGet, tt.path, nil, tt.claims)
			req = withURLParams(req, map[string]string{"tenantID": tt.tenantID})
			w := httptest.NewRecorder()

			h.ListTenantAuditEvents(w, req)

			assert.Equal(t, tt.wantStatus, w.Code, "response body: %s", w.Body.String())

			if tt.wantErrContain != "" {
				var resp map[string]string
				err := json.NewDecoder(w.Body).Decode(&resp)
				require.NoError(t, err)
				assert.Contains(t, resp["error"], tt.wantErrContain)
			}

			if tt.checkResponse != nil {
				var resp []tenant.TenantAuditEvent
				err := json.NewDecoder(w.Body).Decode(&resp)
				require.NoError(t, err)
				tt.checkResponse(t, resp)
			}
		})
	}
}

func TestTenantUserAuthSessions(t *testing.T) {
	adminClaims := &auth.Claims{
		UserID:   "user-1",
		Email:    "owner@example.com",
		TenantID: "tenant-1",
		Role:     tenant.RoleOwner,
	}

	t.Run("admin can list member sessions", func(t *testing.T) {
		h, repo := setupTenantTestHandlers()
		repo.tenantUsers["tenant-1"] = []tenant.TenantUser{
			{TenantID: "tenant-1", UserID: "user-1", Role: tenant.RoleOwner},
			{TenantID: "tenant-1", UserID: "user-2", Role: tenant.RoleViewer},
		}
		sessions := h.refreshSessionService.(*mockRefreshSessionService)
		sessions.sessions["session-1"] = mockRefreshSession{userID: "user-2", expiresAt: time.Now().Add(time.Hour)}
		sessions.sessions["session-2"] = mockRefreshSession{userID: "user-2", expiresAt: time.Now().Add(time.Hour), revoked: true}
		sessions.sessions["session-3"] = mockRefreshSession{userID: "other-user", expiresAt: time.Now().Add(time.Hour)}

		req := makeAuthenticatedRequest(http.MethodGet, "/tenants/tenant-1/users/user-2/sessions", nil, adminClaims)
		req = withURLParams(req, map[string]string{"tenantID": "tenant-1", "userID": "user-2"})
		w := httptest.NewRecorder()

		h.ListTenantUserAuthSessions(w, req)

		require.Equal(t, http.StatusOK, w.Code, "response body: %s", w.Body.String())
		var resp []auth.RefreshSession
		require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
		require.Len(t, resp, 1)
		assert.Equal(t, "session-1", resp[0].ID)
		assert.Equal(t, "user-2", resp[0].UserID)
	})

	t.Run("viewer cannot list member sessions", func(t *testing.T) {
		h, _ := setupTenantTestHandlers()
		req := makeAuthenticatedRequest(http.MethodGet, "/tenants/tenant-1/users/user-2/sessions", nil, &auth.Claims{
			UserID:   "user-3",
			Email:    "viewer@example.com",
			TenantID: "tenant-1",
			Role:     tenant.RoleViewer,
		})
		req = withURLParams(req, map[string]string{"tenantID": "tenant-1", "userID": "user-2"})
		w := httptest.NewRecorder()

		h.ListTenantUserAuthSessions(w, req)

		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("target user must belong to tenant", func(t *testing.T) {
		h, repo := setupTenantTestHandlers()
		repo.tenantUsers["tenant-1"] = []tenant.TenantUser{
			{TenantID: "tenant-1", UserID: "user-1", Role: tenant.RoleOwner},
		}
		req := makeAuthenticatedRequest(http.MethodGet, "/tenants/tenant-1/users/user-2/sessions", nil, adminClaims)
		req = withURLParams(req, map[string]string{"tenantID": "tenant-1", "userID": "user-2"})
		w := httptest.NewRecorder()

		h.ListTenantUserAuthSessions(w, req)

		require.Equal(t, http.StatusNotFound, w.Code, "response body: %s", w.Body.String())
		assert.Contains(t, w.Body.String(), "User not found in tenant")
	})
}

func TestTenantUserSecurityAuditEvents(t *testing.T) {
	h, repo := setupTenantTestHandlers()
	repo.tenantUsers["tenant-1"] = []tenant.TenantUser{
		{TenantID: "tenant-1", UserID: "user-1", Role: tenant.RoleOwner},
		{TenantID: "tenant-1", UserID: "user-2", Role: tenant.RoleViewer},
	}
	h.securityAuditService.(*mockSecurityAuditService).events = []auth.SecurityAuditEvent{
		{
			ID:           "event-1",
			ActorUserID:  "user-2",
			ActorEmail:   "target@example.com",
			Action:       auth.SecurityAuditActionLogin,
			TargetUserID: "user-2",
			TargetEmail:  "target@example.com",
			CreatedAt:    time.Now(),
		},
		{
			ID:           "event-other",
			ActorUserID:  "other-user",
			Action:       auth.SecurityAuditActionLogin,
			TargetUserID: "other-user",
			CreatedAt:    time.Now(),
		},
	}

	claims := &auth.Claims{UserID: "user-1", Email: "owner@example.com", TenantID: "tenant-1", Role: tenant.RoleOwner}
	req := makeAuthenticatedRequest(http.MethodGet, "/tenants/tenant-1/users/user-2/security-events?limit=5", nil, claims)
	req = withURLParams(req, map[string]string{"tenantID": "tenant-1", "userID": "user-2"})
	w := httptest.NewRecorder()

	h.ListTenantUserSecurityAuditEvents(w, req)

	require.Equal(t, http.StatusOK, w.Code, "response body: %s", w.Body.String())
	var resp []auth.SecurityAuditEvent
	require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
	require.Len(t, resp, 1)
	assert.Equal(t, "event-1", resp[0].ID)
	assert.Equal(t, auth.SecurityAuditActionLogin, resp[0].Action)
}

func TestUpdateTenantUserStatusSuspendsAccess(t *testing.T) {
	h, repo := setupTenantTestHandlers()
	repo.addTestUser("user-1", "owner@example.com", "Owner", "password", true)
	repo.addTestUser("user-2", "target@example.com", "Target", "password", true)
	repo.tenantUsers["tenant-1"] = []tenant.TenantUser{
		{TenantID: "tenant-1", UserID: "user-1", Role: tenant.RoleOwner, IsActive: true, CreatedAt: time.Now()},
		{TenantID: "tenant-1", UserID: "user-2", Role: tenant.RoleViewer, IsActive: true, CreatedAt: time.Now()},
	}
	refreshSvc := h.refreshSessionService.(*mockRefreshSessionService)
	refreshSvc.sessions["session-1"] = mockRefreshSession{
		userID:    "user-2",
		tokenHash: "hash",
		expiresAt: time.Now().Add(time.Hour),
	}

	claims := &auth.Claims{UserID: "user-1", Email: "owner@example.com", TenantID: "tenant-1", Role: tenant.RoleOwner}
	req := makeAuthenticatedRequest(http.MethodPut, "/tenants/tenant-1/users/user-2/status", map[string]bool{"is_active": false}, claims)
	req = withURLParams(req, map[string]string{"tenantID": "tenant-1", "userID": "user-2"})
	w := httptest.NewRecorder()

	h.UpdateTenantUserStatus(w, req)

	require.Equal(t, http.StatusOK, w.Code, "response body: %s", w.Body.String())
	membership, err := repo.GetTenantUser(req.Context(), "tenant-1", "user-2")
	require.NoError(t, err)
	assert.False(t, membership.IsActive)
	assert.True(t, refreshSvc.sessions["session-1"].revoked)

	require.NotEmpty(t, repo.auditEvents["tenant-1"])
	assert.Equal(t, tenant.AuditActionUserStatusUpdated, repo.auditEvents["tenant-1"][0].Action)
	assert.Equal(t, "false", repo.auditEvents["tenant-1"][0].Metadata["new_active"])

	auditEvents := h.securityAuditService.(*mockSecurityAuditService).events
	require.NotEmpty(t, auditEvents)
	assert.Equal(t, auth.SecurityAuditActionTenantAccessSuspended, auditEvents[0].Action)
	assert.Equal(t, "target@example.com", auditEvents[0].TargetEmail)
}

func TestUpdateTenantUserStatusRestoresInactiveMembership(t *testing.T) {
	h, repo := setupTenantTestHandlers()
	repo.addTestUser("user-1", "owner@example.com", "Owner", "password", true)
	repo.addTestUser("user-2", "target@example.com", "Target", "password", true)
	repo.tenantUsers["tenant-1"] = []tenant.TenantUser{
		{TenantID: "tenant-1", UserID: "user-1", Role: tenant.RoleOwner, IsActive: true, CreatedAt: time.Now()},
		{TenantID: "tenant-1", UserID: "user-2", Role: tenant.RoleViewer, IsActive: false, CreatedAt: time.Now()},
	}

	claims := &auth.Claims{UserID: "user-1", Email: "owner@example.com", TenantID: "tenant-1", Role: tenant.RoleOwner}
	req := makeAuthenticatedRequest(http.MethodPut, "/tenants/tenant-1/users/user-2/status", map[string]bool{"is_active": true}, claims)
	req = withURLParams(req, map[string]string{"tenantID": "tenant-1", "userID": "user-2"})
	w := httptest.NewRecorder()

	h.UpdateTenantUserStatus(w, req)

	require.Equal(t, http.StatusOK, w.Code, "response body: %s", w.Body.String())
	membership, err := repo.GetTenantUser(req.Context(), "tenant-1", "user-2")
	require.NoError(t, err)
	assert.True(t, membership.IsActive)

	auditEvents := h.securityAuditService.(*mockSecurityAuditService).events
	require.NotEmpty(t, auditEvents)
	assert.Equal(t, auth.SecurityAuditActionTenantAccessRestored, auditEvents[0].Action)
}

func TestUpdateTenantUserStatusRejectsSelfAndOwner(t *testing.T) {
	tests := []struct {
		name           string
		targetUserID   string
		setupMock      func(*mockTenantRepository)
		wantErrContain string
	}{
		{
			name:           "cannot suspend yourself",
			targetUserID:   "user-1",
			wantErrContain: "Cannot update your own tenant access status",
		},
		{
			name:         "cannot suspend owner",
			targetUserID: "user-owner",
			setupMock: func(m *mockTenantRepository) {
				m.tenantUsers["tenant-1"] = append(m.tenantUsers["tenant-1"], tenant.TenantUser{
					TenantID: "tenant-1", UserID: "user-owner", Role: tenant.RoleOwner, IsActive: true,
				})
			},
			wantErrContain: "cannot change owner membership status",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, repo := setupTenantTestHandlers()
			repo.tenantUsers["tenant-1"] = []tenant.TenantUser{
				{TenantID: "tenant-1", UserID: "user-1", Role: tenant.RoleOwner, IsActive: true},
			}
			if tt.setupMock != nil {
				tt.setupMock(repo)
			}
			claims := &auth.Claims{UserID: "user-1", Email: "owner@example.com", TenantID: "tenant-1", Role: tenant.RoleOwner}
			req := makeAuthenticatedRequest(http.MethodPut, "/tenants/tenant-1/users/"+tt.targetUserID+"/status", map[string]bool{"is_active": false}, claims)
			req = withURLParams(req, map[string]string{"tenantID": "tenant-1", "userID": tt.targetUserID})
			w := httptest.NewRecorder()

			h.UpdateTenantUserStatus(w, req)

			assert.Equal(t, http.StatusBadRequest, w.Code, "response body: %s", w.Body.String())
			var resp map[string]string
			require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
			assert.Contains(t, resp["error"], tt.wantErrContain)
		})
	}
}

func TestTenantUserAuthSessionRevocationAuditsActions(t *testing.T) {
	adminClaims := &auth.Claims{
		UserID:   "user-1",
		Email:    "owner@example.com",
		TenantID: "tenant-1",
		Role:     tenant.RoleOwner,
	}

	t.Run("revoke one session", func(t *testing.T) {
		h, repo := setupTenantTestHandlers()
		repo.addTestUser("user-2", "target@example.com", "Target User", "password123", true)
		repo.tenantUsers["tenant-1"] = []tenant.TenantUser{
			{TenantID: "tenant-1", UserID: "user-1", Role: tenant.RoleOwner},
			{TenantID: "tenant-1", UserID: "user-2", Role: tenant.RoleViewer},
		}
		sessions := h.refreshSessionService.(*mockRefreshSessionService)
		sessions.sessions["session-1"] = mockRefreshSession{userID: "user-2", expiresAt: time.Now().Add(time.Hour)}

		req := makeAuthenticatedRequest(http.MethodDelete, "/tenants/tenant-1/users/user-2/sessions/session-1", nil, adminClaims)
		req = withURLParams(req, map[string]string{"tenantID": "tenant-1", "userID": "user-2", "sessionID": "session-1"})
		w := httptest.NewRecorder()

		h.RevokeTenantUserAuthSession(w, req)

		require.Equal(t, http.StatusOK, w.Code, "response body: %s", w.Body.String())
		assert.True(t, sessions.sessions["session-1"].revoked)
		require.Len(t, repo.auditEvents["tenant-1"], 1)
		event := repo.auditEvents["tenant-1"][0]
		assert.Equal(t, tenant.AuditActionUserSessionRevoked, event.Action)
		assert.Equal(t, tenant.AuditTargetUser, event.TargetType)
		assert.Equal(t, "user-2", event.TargetID)
		assert.Equal(t, "target@example.com", event.TargetEmail)
		assert.Equal(t, "session-1", event.Metadata["session_id"])

		securityEvents := h.securityAuditService.(*mockSecurityAuditService).events
		require.Len(t, securityEvents, 1)
		assert.Equal(t, auth.SecurityAuditActionSessionRevoked, securityEvents[0].Action)
		assert.Equal(t, "user-1", securityEvents[0].ActorUserID)
		assert.Equal(t, "user-2", securityEvents[0].TargetUserID)
		assert.Equal(t, "tenant-1", securityEvents[0].Metadata["tenant_id"])
	})

	t.Run("revoke all sessions", func(t *testing.T) {
		h, repo := setupTenantTestHandlers()
		repo.addTestUser("user-2", "target@example.com", "Target User", "password123", true)
		repo.tenantUsers["tenant-1"] = []tenant.TenantUser{
			{TenantID: "tenant-1", UserID: "user-1", Role: tenant.RoleOwner},
			{TenantID: "tenant-1", UserID: "user-2", Role: tenant.RoleAdmin},
		}
		sessions := h.refreshSessionService.(*mockRefreshSessionService)
		sessions.sessions["session-1"] = mockRefreshSession{userID: "user-2", expiresAt: time.Now().Add(time.Hour)}
		sessions.sessions["session-2"] = mockRefreshSession{userID: "user-2", expiresAt: time.Now().Add(time.Hour)}

		req := makeAuthenticatedRequest(http.MethodDelete, "/tenants/tenant-1/users/user-2/sessions", nil, adminClaims)
		req = withURLParams(req, map[string]string{"tenantID": "tenant-1", "userID": "user-2"})
		w := httptest.NewRecorder()

		h.RevokeTenantUserAuthSessions(w, req)

		require.Equal(t, http.StatusOK, w.Code, "response body: %s", w.Body.String())
		assert.True(t, sessions.sessions["session-1"].revoked)
		assert.True(t, sessions.sessions["session-2"].revoked)
		require.Len(t, repo.auditEvents["tenant-1"], 1)
		event := repo.auditEvents["tenant-1"][0]
		assert.Equal(t, tenant.AuditActionUserSessionsRevoked, event.Action)
		assert.Equal(t, "user-2", event.TargetID)
		assert.Equal(t, tenant.RoleAdmin, event.Metadata["role"])

		securityEvents := h.securityAuditService.(*mockSecurityAuditService).events
		require.Len(t, securityEvents, 1)
		assert.Equal(t, auth.SecurityAuditActionAllSessionsRevoked, securityEvents[0].Action)
		assert.Equal(t, "user-2", securityEvents[0].TargetUserID)
	})
}

func TestTenantAdministrationAuditEventsRecorded(t *testing.T) {
	claims := &auth.Claims{
		UserID:   "user-1",
		Email:    "owner@example.com",
		TenantID: "tenant-1",
		Role:     tenant.RoleOwner,
	}

	t.Run("remove user", func(t *testing.T) {
		h, repo := setupTenantTestHandlers()
		repo.tenantUsers["tenant-1"] = []tenant.TenantUser{
			{TenantID: "tenant-1", UserID: "user-1", Role: tenant.RoleOwner},
			{TenantID: "tenant-1", UserID: "user-2", Role: tenant.RoleViewer},
		}

		req := makeAuthenticatedRequest(http.MethodDelete, "/tenants/tenant-1/users/user-2", nil, claims)
		req = withURLParams(req, map[string]string{"tenantID": "tenant-1", "userID": "user-2"})
		w := httptest.NewRecorder()

		h.RemoveTenantUser(w, req)

		require.Equal(t, http.StatusOK, w.Code, "response body: %s", w.Body.String())
		require.Len(t, repo.auditEvents["tenant-1"], 1)
		event := repo.auditEvents["tenant-1"][0]
		assert.Equal(t, tenant.AuditActionUserRemoved, event.Action)
		assert.Equal(t, "user-1", event.ActorUserID)
		assert.Equal(t, "user-2", event.TargetID)
		assert.Equal(t, tenant.RoleViewer, event.Metadata["previous_role"])
	})

	t.Run("update user role", func(t *testing.T) {
		h, repo := setupTenantTestHandlers()
		repo.tenantUsers["tenant-1"] = []tenant.TenantUser{
			{TenantID: "tenant-1", UserID: "user-1", Role: tenant.RoleOwner},
			{TenantID: "tenant-1", UserID: "user-2", Role: tenant.RoleViewer},
		}

		req := makeAuthenticatedRequest(http.MethodPut, "/tenants/tenant-1/users/user-2/role", map[string]string{"role": tenant.RoleAccountant}, claims)
		req = withURLParams(req, map[string]string{"tenantID": "tenant-1", "userID": "user-2"})
		w := httptest.NewRecorder()

		h.UpdateTenantUserRole(w, req)

		require.Equal(t, http.StatusOK, w.Code, "response body: %s", w.Body.String())
		require.Len(t, repo.auditEvents["tenant-1"], 1)
		event := repo.auditEvents["tenant-1"][0]
		assert.Equal(t, tenant.AuditActionUserRoleUpdated, event.Action)
		assert.Equal(t, "user-2", event.TargetID)
		assert.Equal(t, tenant.RoleViewer, event.Metadata["previous_role"])
		assert.Equal(t, tenant.RoleAccountant, event.Metadata["new_role"])
	})

	t.Run("create invitation", func(t *testing.T) {
		h, repo := setupTenantTestHandlers()
		repo.addTestTenant("tenant-1", "Test Tenant", "test-tenant")

		req := makeAuthenticatedRequest(http.MethodPost, "/tenants/tenant-1/invitations", map[string]string{
			"email": "newuser@example.com",
			"role":  tenant.RoleViewer,
		}, claims)
		req = withURLParams(req, map[string]string{"tenantID": "tenant-1"})
		w := httptest.NewRecorder()

		h.CreateInvitation(w, req)

		require.Equal(t, http.StatusCreated, w.Code, "response body: %s", w.Body.String())
		require.Len(t, repo.auditEvents["tenant-1"], 1)
		event := repo.auditEvents["tenant-1"][0]
		assert.Equal(t, tenant.AuditActionInvitationCreated, event.Action)
		assert.Equal(t, tenant.AuditTargetInvitation, event.TargetType)
		assert.Equal(t, "newuser@example.com", event.TargetEmail)
		assert.Equal(t, tenant.RoleViewer, event.Metadata["role"])
	})

	t.Run("revoke invitation", func(t *testing.T) {
		h, repo := setupTenantTestHandlers()
		repo.invitations["token-1"] = &tenant.UserInvitation{
			ID:       "inv-1",
			TenantID: "tenant-1",
			Token:    "token-1",
		}

		req := makeAuthenticatedRequest(http.MethodDelete, "/tenants/tenant-1/invitations/inv-1", nil, claims)
		req = withURLParams(req, map[string]string{"tenantID": "tenant-1", "invitationID": "inv-1"})
		w := httptest.NewRecorder()

		h.RevokeInvitation(w, req)

		require.Equal(t, http.StatusOK, w.Code, "response body: %s", w.Body.String())
		require.Len(t, repo.auditEvents["tenant-1"], 1)
		event := repo.auditEvents["tenant-1"][0]
		assert.Equal(t, tenant.AuditActionInvitationRevoked, event.Action)
		assert.Equal(t, tenant.AuditTargetInvitation, event.TargetType)
		assert.Equal(t, "inv-1", event.TargetID)
	})
}

func TestRemoveTenantUser(t *testing.T) {
	tests := []struct {
		name           string
		tenantID       string
		userID         string
		claims         *auth.Claims
		setupMock      func(*mockTenantRepository)
		wantStatus     int
		wantErrContain string
	}{
		{
			name:     "owner can remove non-owner",
			tenantID: "tenant-1",
			userID:   "user-2",
			claims: &auth.Claims{
				UserID:   "user-1",
				TenantID: "tenant-1",
				Role:     tenant.RoleOwner,
			},
			setupMock: func(m *mockTenantRepository) {
				m.tenantUsers["tenant-1"] = []tenant.TenantUser{
					{TenantID: "tenant-1", UserID: "user-1", Role: tenant.RoleOwner},
					{TenantID: "tenant-1", UserID: "user-2", Role: tenant.RoleViewer},
				}
			},
			wantStatus: http.StatusOK,
		},
		{
			name:     "viewer cannot remove users",
			tenantID: "tenant-1",
			userID:   "user-2",
			claims: &auth.Claims{
				UserID:   "user-1",
				TenantID: "tenant-1",
				Role:     tenant.RoleViewer,
			},
			wantStatus:     http.StatusForbidden,
			wantErrContain: "Permission denied",
		},
		{
			name:     "cannot remove yourself",
			tenantID: "tenant-1",
			userID:   "user-1",
			claims: &auth.Claims{
				UserID:   "user-1",
				TenantID: "tenant-1",
				Role:     tenant.RoleAdmin,
			},
			wantStatus:     http.StatusBadRequest,
			wantErrContain: "Cannot remove yourself",
		},
		{
			name:     "cannot remove owner",
			tenantID: "tenant-1",
			userID:   "user-owner",
			claims: &auth.Claims{
				UserID:   "user-admin",
				TenantID: "tenant-1",
				Role:     tenant.RoleAdmin,
			},
			setupMock: func(m *mockTenantRepository) {
				m.tenantUsers["tenant-1"] = []tenant.TenantUser{
					{TenantID: "tenant-1", UserID: "user-admin", Role: tenant.RoleAdmin},
					{TenantID: "tenant-1", UserID: "user-owner", Role: tenant.RoleOwner},
				}
			},
			wantStatus:     http.StatusBadRequest,
			wantErrContain: "cannot remove owner",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, repo := setupTenantTestHandlers()
			if tt.setupMock != nil {
				tt.setupMock(repo)
			}

			req := makeAuthenticatedRequest(http.MethodDelete, "/tenants/"+tt.tenantID+"/users/"+tt.userID, nil, tt.claims)
			req = withURLParams(req, map[string]string{"tenantID": tt.tenantID, "userID": tt.userID})
			w := httptest.NewRecorder()

			h.RemoveTenantUser(w, req)

			assert.Equal(t, tt.wantStatus, w.Code, "response body: %s", w.Body.String())

			if tt.wantErrContain != "" {
				var resp map[string]string
				err := json.NewDecoder(w.Body).Decode(&resp)
				require.NoError(t, err)
				assert.Contains(t, resp["error"], tt.wantErrContain)
			}
		})
	}
}

func TestUpdateTenantUserRole(t *testing.T) {
	tests := []struct {
		name           string
		tenantID       string
		userID         string
		claims         *auth.Claims
		body           map[string]string
		setupMock      func(*mockTenantRepository)
		wantStatus     int
		wantErrContain string
	}{
		{
			name:     "owner can update non-owner role",
			tenantID: "tenant-1",
			userID:   "user-2",
			claims: &auth.Claims{
				UserID:   "user-1",
				TenantID: "tenant-1",
				Role:     tenant.RoleOwner,
			},
			body: map[string]string{"role": tenant.RoleAccountant},
			setupMock: func(m *mockTenantRepository) {
				m.tenantUsers["tenant-1"] = []tenant.TenantUser{
					{TenantID: "tenant-1", UserID: "user-1", Role: tenant.RoleOwner},
					{TenantID: "tenant-1", UserID: "user-2", Role: tenant.RoleViewer},
				}
			},
			wantStatus: http.StatusOK,
		},
		{
			name:     "viewer cannot update roles",
			tenantID: "tenant-1",
			userID:   "user-2",
			claims: &auth.Claims{
				UserID:   "user-1",
				TenantID: "tenant-1",
				Role:     tenant.RoleViewer,
			},
			body:           map[string]string{"role": tenant.RoleAccountant},
			wantStatus:     http.StatusForbidden,
			wantErrContain: "Permission denied",
		},
		{
			name:     "cannot update own role",
			tenantID: "tenant-1",
			userID:   "user-1",
			claims: &auth.Claims{
				UserID:   "user-1",
				TenantID: "tenant-1",
				Role:     tenant.RoleAdmin,
			},
			body:           map[string]string{"role": tenant.RoleViewer},
			wantStatus:     http.StatusBadRequest,
			wantErrContain: "Cannot update your own role",
		},
		{
			name:     "owner role cannot be assigned",
			tenantID: "tenant-1",
			userID:   "user-2",
			claims: &auth.Claims{
				UserID:   "user-1",
				TenantID: "tenant-1",
				Role:     tenant.RoleOwner,
			},
			body: map[string]string{"role": tenant.RoleOwner},
			setupMock: func(m *mockTenantRepository) {
				m.tenantUsers["tenant-1"] = []tenant.TenantUser{
					{TenantID: "tenant-1", UserID: "user-1", Role: tenant.RoleOwner},
					{TenantID: "tenant-1", UserID: "user-2", Role: tenant.RoleViewer},
				}
			},
			wantStatus:     http.StatusBadRequest,
			wantErrContain: "invalid role",
		},
		{
			name:     "role is required",
			tenantID: "tenant-1",
			userID:   "user-2",
			claims: &auth.Claims{
				UserID:   "user-1",
				TenantID: "tenant-1",
				Role:     tenant.RoleOwner,
			},
			body:           map[string]string{},
			wantStatus:     http.StatusBadRequest,
			wantErrContain: "Role is required",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, repo := setupTenantTestHandlers()
			if tt.setupMock != nil {
				tt.setupMock(repo)
			}

			req := makeAuthenticatedRequest(http.MethodPut, "/tenants/"+tt.tenantID+"/users/"+tt.userID+"/role", tt.body, tt.claims)
			req = withURLParams(req, map[string]string{"tenantID": tt.tenantID, "userID": tt.userID})
			w := httptest.NewRecorder()

			h.UpdateTenantUserRole(w, req)

			assert.Equal(t, tt.wantStatus, w.Code, "response body: %s", w.Body.String())

			if tt.wantErrContain != "" {
				var resp map[string]string
				err := json.NewDecoder(w.Body).Decode(&resp)
				require.NoError(t, err)
				assert.Contains(t, resp["error"], tt.wantErrContain)
			}
		})
	}
}

// =============================================================================
// CreateInvitation Handler Tests
// =============================================================================

func TestCreateInvitation(t *testing.T) {
	tests := []struct {
		name           string
		tenantID       string
		claims         *auth.Claims
		body           map[string]string
		setupMock      func(*mockTenantRepository)
		wantStatus     int
		wantErrContain string
	}{
		{
			name:     "owner can invite",
			tenantID: "tenant-1",
			claims: &auth.Claims{
				UserID:   "user-1",
				Email:    "owner@example.com",
				TenantID: "tenant-1",
				Role:     tenant.RoleOwner,
			},
			body: map[string]string{
				"email": "newuser@example.com",
				"role":  tenant.RoleAdmin,
			},
			setupMock: func(m *mockTenantRepository) {
				m.addTestTenant("tenant-1", "Test Tenant", "test-tenant")
				m.addTestUser("user-1", "owner@example.com", "Owner", "password", true)
			},
			wantStatus: http.StatusCreated,
		},
		{
			name:     "admin can invite",
			tenantID: "tenant-1",
			claims: &auth.Claims{
				UserID:   "user-1",
				Email:    "admin@example.com",
				TenantID: "tenant-1",
				Role:     tenant.RoleAdmin,
			},
			body: map[string]string{
				"email": "newuser@example.com",
				"role":  tenant.RoleAccountant,
			},
			setupMock: func(m *mockTenantRepository) {
				m.addTestTenant("tenant-1", "Test Tenant", "test-tenant")
			},
			wantStatus: http.StatusCreated,
		},
		{
			name:     "viewer cannot invite",
			tenantID: "tenant-1",
			claims: &auth.Claims{
				UserID:   "user-1",
				Email:    "viewer@example.com",
				TenantID: "tenant-1",
				Role:     tenant.RoleViewer,
			},
			body: map[string]string{
				"email": "newuser@example.com",
				"role":  tenant.RoleViewer,
			},
			wantStatus:     http.StatusForbidden,
			wantErrContain: "Permission denied",
		},
		{
			name:     "missing email",
			tenantID: "tenant-1",
			claims: &auth.Claims{
				UserID:   "user-1",
				TenantID: "tenant-1",
				Role:     tenant.RoleOwner,
			},
			body: map[string]string{
				"role": tenant.RoleAdmin,
			},
			wantStatus:     http.StatusBadRequest,
			wantErrContain: "required",
		},
		{
			name:     "missing role",
			tenantID: "tenant-1",
			claims: &auth.Claims{
				UserID:   "user-1",
				TenantID: "tenant-1",
				Role:     tenant.RoleOwner,
			},
			body: map[string]string{
				"email": "newuser@example.com",
			},
			wantStatus:     http.StatusBadRequest,
			wantErrContain: "required",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, repo := setupTenantTestHandlers()

			if tt.setupMock != nil {
				tt.setupMock(repo)
			}

			req := makeAuthenticatedRequest(http.MethodPost, "/tenants/"+tt.tenantID+"/invitations", tt.body, tt.claims)
			req = withURLParams(req, map[string]string{"tenantID": tt.tenantID})
			w := httptest.NewRecorder()

			h.CreateInvitation(w, req)

			assert.Equal(t, tt.wantStatus, w.Code, "response body: %s", w.Body.String())

			if tt.wantErrContain != "" {
				var resp map[string]string
				err := json.NewDecoder(w.Body).Decode(&resp)
				require.NoError(t, err)
				assert.Contains(t, resp["error"], tt.wantErrContain)
			}
		})
	}
}

// =============================================================================
// AcceptInvitation Handler Tests
// =============================================================================

func TestAcceptInvitation(t *testing.T) {
	tests := []struct {
		name           string
		body           map[string]string
		setupMock      func(*mockTenantRepository)
		wantStatus     int
		wantErrContain string
	}{
		{
			name: "valid token acceptance",
			body: map[string]string{
				"token":    "valid-token",
				"password": "newpassword123",
				"name":     "New User",
			},
			setupMock: func(m *mockTenantRepository) {
				m.addTestTenant("tenant-1", "Test Tenant", "test-tenant")
				m.invitations["valid-token"] = &tenant.UserInvitation{
					ID:        "inv-1",
					TenantID:  "tenant-1",
					Email:     "newuser@example.com",
					Role:      tenant.RoleAdmin,
					Token:     "valid-token",
					ExpiresAt: time.Now().Add(24 * time.Hour),
				}
			},
			wantStatus: http.StatusOK,
		},
		{
			name: "missing token",
			body: map[string]string{
				"password": "newpassword123",
			},
			wantStatus:     http.StatusBadRequest,
			wantErrContain: "Token is required",
		},
		{
			name: "invalid token",
			body: map[string]string{
				"token": "invalid-token",
			},
			wantStatus:     http.StatusBadRequest,
			wantErrContain: "not found",
		},
		{
			name: "expired token",
			body: map[string]string{
				"token":    "expired-token",
				"password": "newpassword123",
				"name":     "New User",
			},
			setupMock: func(m *mockTenantRepository) {
				m.addTestTenant("tenant-1", "Test Tenant", "test-tenant")
				m.invitations["expired-token"] = &tenant.UserInvitation{
					ID:        "inv-1",
					TenantID:  "tenant-1",
					Email:     "newuser@example.com",
					Role:      tenant.RoleAdmin,
					Token:     "expired-token",
					ExpiresAt: time.Now().Add(-24 * time.Hour), // Expired
				}
			},
			wantStatus:     http.StatusBadRequest,
			wantErrContain: "expired",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, repo := setupTenantTestHandlers()

			if tt.setupMock != nil {
				tt.setupMock(repo)
			}

			req := makeAuthenticatedRequest(http.MethodPost, "/invitations/accept", tt.body, nil)
			w := httptest.NewRecorder()

			h.AcceptInvitation(w, req)

			assert.Equal(t, tt.wantStatus, w.Code, "response body: %s", w.Body.String())

			if tt.wantErrContain != "" {
				var resp map[string]string
				err := json.NewDecoder(w.Body).Decode(&resp)
				require.NoError(t, err)
				assert.Contains(t, resp["error"], tt.wantErrContain)
			}
		})
	}
}

func TestAcceptInvitationInvalidJSON(t *testing.T) {
	h, _ := setupTenantTestHandlers()

	req := makeAuthenticatedRequest(http.MethodPost, "/invitations/accept", nil, nil)
	req.Body = http.NoBody

	w := httptest.NewRecorder()
	h.AcceptInvitation(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

// =============================================================================
// GetInvitationByToken Handler Tests
// =============================================================================

func TestGetInvitationByToken(t *testing.T) {
	tests := []struct {
		name           string
		token          string
		setupMock      func(*mockTenantRepository)
		wantStatus     int
		wantErrContain string
		checkResponse  func(*testing.T, map[string]interface{})
	}{
		{
			name:  "valid token",
			token: "valid-token",
			setupMock: func(m *mockTenantRepository) {
				m.addTestTenant("tenant-1", "Test Tenant", "test-tenant")
				m.invitations["valid-token"] = &tenant.UserInvitation{
					ID:         "inv-1",
					TenantID:   "tenant-1",
					TenantName: "Test Tenant",
					Email:      "newuser@example.com",
					Role:       tenant.RoleAdmin,
					Token:      "valid-token",
					ExpiresAt:  time.Now().Add(24 * time.Hour),
				}
			},
			wantStatus: http.StatusOK,
			checkResponse: func(t *testing.T, resp map[string]interface{}) {
				assert.Equal(t, "newuser@example.com", resp["email"])
				assert.Equal(t, "Test Tenant", resp["tenant_name"])
			},
		},
		{
			name:           "invalid token",
			token:          "invalid-token",
			wantStatus:     http.StatusBadRequest,
			wantErrContain: "not found",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, repo := setupTenantTestHandlers()

			if tt.setupMock != nil {
				tt.setupMock(repo)
			}

			req := makeAuthenticatedRequest(http.MethodGet, "/invitations/"+tt.token, nil, nil)
			req = withURLParams(req, map[string]string{"token": tt.token})
			w := httptest.NewRecorder()

			h.GetInvitationByToken(w, req)

			assert.Equal(t, tt.wantStatus, w.Code, "response body: %s", w.Body.String())

			if tt.wantErrContain != "" {
				var resp map[string]string
				err := json.NewDecoder(w.Body).Decode(&resp)
				require.NoError(t, err)
				assert.Contains(t, resp["error"], tt.wantErrContain)
			}

			if tt.checkResponse != nil {
				var resp map[string]interface{}
				err := json.NewDecoder(w.Body).Decode(&resp)
				require.NoError(t, err)
				tt.checkResponse(t, resp)
			}
		})
	}
}

// =============================================================================
// ListInvitations Handler Tests
// =============================================================================

func TestListInvitations(t *testing.T) {
	tests := []struct {
		name           string
		tenantID       string
		claims         *auth.Claims
		setupMock      func(*mockTenantRepository)
		wantStatus     int
		wantErrContain string
	}{
		{
			name:     "owner can list invitations",
			tenantID: "tenant-1",
			claims: &auth.Claims{
				UserID:   "user-1",
				TenantID: "tenant-1",
				Role:     tenant.RoleOwner,
			},
			setupMock: func(m *mockTenantRepository) {
				m.addTestTenant("tenant-1", "Test Tenant", "test-tenant")
			},
			wantStatus: http.StatusOK,
		},
		{
			name:     "admin can list invitations",
			tenantID: "tenant-1",
			claims: &auth.Claims{
				UserID:   "user-1",
				TenantID: "tenant-1",
				Role:     tenant.RoleAdmin,
			},
			setupMock: func(m *mockTenantRepository) {
				m.addTestTenant("tenant-1", "Test Tenant", "test-tenant")
			},
			wantStatus: http.StatusOK,
		},
		{
			name:     "viewer cannot list invitations",
			tenantID: "tenant-1",
			claims: &auth.Claims{
				UserID:   "user-1",
				TenantID: "tenant-1",
				Role:     tenant.RoleViewer,
			},
			wantStatus:     http.StatusForbidden,
			wantErrContain: "Permission denied",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, repo := setupTenantTestHandlers()

			if tt.setupMock != nil {
				tt.setupMock(repo)
			}

			req := makeAuthenticatedRequest(http.MethodGet, "/tenants/"+tt.tenantID+"/invitations", nil, tt.claims)
			req = withURLParams(req, map[string]string{"tenantID": tt.tenantID})
			w := httptest.NewRecorder()

			h.ListInvitations(w, req)

			assert.Equal(t, tt.wantStatus, w.Code, "response body: %s", w.Body.String())

			if tt.wantErrContain != "" {
				var resp map[string]string
				err := json.NewDecoder(w.Body).Decode(&resp)
				require.NoError(t, err)
				assert.Contains(t, resp["error"], tt.wantErrContain)
			}
		})
	}
}

// =============================================================================
// RevokeInvitation Handler Tests
// =============================================================================

func TestRevokeInvitation(t *testing.T) {
	tests := []struct {
		name           string
		tenantID       string
		invitationID   string
		claims         *auth.Claims
		setupMock      func(*mockTenantRepository)
		wantStatus     int
		wantErrContain string
	}{
		{
			name:         "owner can revoke",
			tenantID:     "tenant-1",
			invitationID: "inv-1",
			claims: &auth.Claims{
				UserID:   "user-1",
				TenantID: "tenant-1",
				Role:     tenant.RoleOwner,
			},
			setupMock: func(m *mockTenantRepository) {
				m.addTestTenant("tenant-1", "Test Tenant", "test-tenant")
				m.invitations["token-1"] = &tenant.UserInvitation{
					ID:       "inv-1",
					TenantID: "tenant-1",
					Token:    "token-1",
				}
			},
			wantStatus: http.StatusOK,
		},
		{
			name:         "viewer cannot revoke",
			tenantID:     "tenant-1",
			invitationID: "inv-1",
			claims: &auth.Claims{
				UserID:   "user-1",
				TenantID: "tenant-1",
				Role:     tenant.RoleViewer,
			},
			wantStatus:     http.StatusForbidden,
			wantErrContain: "Permission denied",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, repo := setupTenantTestHandlers()

			if tt.setupMock != nil {
				tt.setupMock(repo)
			}

			req := makeAuthenticatedRequest(http.MethodDelete, "/tenants/"+tt.tenantID+"/invitations/"+tt.invitationID, nil, tt.claims)
			req = withURLParams(req, map[string]string{"tenantID": tt.tenantID, "invitationID": tt.invitationID})
			w := httptest.NewRecorder()

			h.RevokeInvitation(w, req)

			assert.Equal(t, tt.wantStatus, w.Code, "response body: %s", w.Body.String())

			if tt.wantErrContain != "" {
				var resp map[string]string
				err := json.NewDecoder(w.Body).Decode(&resp)
				require.NoError(t, err)
				assert.Contains(t, resp["error"], tt.wantErrContain)
			}
		})
	}
}

func TestUpdateTenantPracticeSettings(t *testing.T) {
	h, repo := setupTenantTestHandlers()
	repo.addTestTenant("tenant-1", "Firm", "firm")
	repo.tenantUsers["tenant-1"] = []tenant.TenantUser{{TenantID: "tenant-1", UserID: "user-1", Role: tenant.RoleOwner}}
	claims := &auth.Claims{UserID: "user-1", Email: "user@example.com"}
	put := func(settings map[string]any) *httptest.ResponseRecorder {
		req := makeAuthenticatedRequest(http.MethodPut, "/tenants/tenant-1", map[string]any{"settings": settings}, claims)
		w := httptest.NewRecorder()
		h.UpdateTenant(w, withURLParams(req, map[string]string{"tenantID": "tenant-1"}))
		return w
	}

	w := put(map[string]any{"firm_type": "law", "practice_areas": []map[string]string{{"code": "10", "name": "Corporate"}},
		"primary_practice_area": "10", "matter_label": "File"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var got tenant.Tenant
	require.NoError(t, json.NewDecoder(w.Body).Decode(&got))
	assert.Equal(t, "law", got.Settings.FirmType)
	assert.Equal(t, "File", got.Settings.MatterLabel)
	assert.Equal(t, []tenant.PracticeArea{{Code: "10", Name: "Corporate"}}, got.Settings.PracticeAreas)

	w = put(map[string]any{"firm_type": "bank"})
	assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
}

// makeRawRequest creates a request with a pre-encoded JSON body, so the exact bytes are sent.
func makeRawRequest(method, path string, body []byte, claims *auth.Claims) *http.Request {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if claims != nil {
		ctx := contextWithClaims(req.Context(), claims)
		req = req.WithContext(ctx)
	}
	return req
}

func TestUpdateTenantClearablePracticeFields(t *testing.T) {
	h, repo := setupTenantTestHandlers()
	repo.addTestTenant("tenant-1", "Firm", "firm")
	repo.tenantUsers["tenant-1"] = []tenant.TenantUser{{TenantID: "tenant-1", UserID: "user-1", Role: tenant.RoleOwner}}
	claims := &auth.Claims{UserID: "user-1", Email: "user@example.com"}

	put := func(rawBody string) *httptest.ResponseRecorder {
		req := makeRawRequest(http.MethodPut, "/tenants/tenant-1", []byte(rawBody), claims)
		w := httptest.NewRecorder()
		h.UpdateTenant(w, withURLParams(req, map[string]string{"tenantID": "tenant-1"}))
		return w
	}

	// Set the three fields.
	w := put(`{"settings":{"matter_label":"File","matter_label_plural":"Files","practice_description":"Corp"}}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	// Omit: they stay unchanged.
	w = put(`{"settings":{}}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var got tenant.Tenant
	require.NoError(t, json.NewDecoder(w.Body).Decode(&got))
	assert.Equal(t, "File", got.Settings.MatterLabel, "omit keeps value")
	assert.Equal(t, "Corp", got.Settings.PracticeDescription, "omit keeps value")

	// Clear by sending empty strings.
	w = put(`{"settings":{"matter_label":"","matter_label_plural":"","practice_description":""}}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	got = tenant.Tenant{} // reset before decode so omitempty fields read as zero
	require.NoError(t, json.NewDecoder(w.Body).Decode(&got))
	assert.Empty(t, got.Settings.MatterLabel, "empty string clears field")
	assert.Empty(t, got.Settings.MatterLabelPlural, "empty string clears field")
	assert.Empty(t, got.Settings.PracticeDescription, "empty string clears field")
}
