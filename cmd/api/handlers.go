package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/lawyerlabs/linchpin/internal/ai"

	"github.com/lawyerlabs/linchpin/internal/apierror"
	"github.com/lawyerlabs/linchpin/internal/apitoken"

	"github.com/lawyerlabs/linchpin/internal/auth"

	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/credentials"

	"github.com/lawyerlabs/linchpin/internal/demo"
	"github.com/lawyerlabs/linchpin/internal/documents"
	"github.com/lawyerlabs/linchpin/internal/email"

	"github.com/lawyerlabs/linchpin/internal/modules"
	"github.com/lawyerlabs/linchpin/internal/passkey"

	"github.com/lawyerlabs/linchpin/internal/plugin"

	"github.com/lawyerlabs/linchpin/internal/tasks"

	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/lawyerlabs/linchpin/internal/webhooks"
	"github.com/rs/zerolog/log"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// Handlers contains all HTTP handlers
type Handlers struct {
	config                   *Config
	agentMembers             *tenant.GORMRepository
	chatHistory              *ai.History
	moduleDB                 *gorm.DB
	licensing                *modules.Licensing
	unlock                   *modules.Unlock
	taskRepo                 *tasks.Repository
	taskSearch               taskSearcher
	tokenService             *auth.TokenService
	refreshSessionService    refreshSessionManager
	passwordResetService     passwordResetManager
	passwordResetExposeToken bool
	passwordResetBaseURL     string
	passwordResetSMTPConfig  *email.SMTPConfig
	passwordResetMailer      email.MailSender
	loginAttemptLimiter      *auth.LoginAttemptLimiter
	clientIP                 *auth.ClientIPResolver
	securityAuditService     securityAuditManager
	apiTokenService          *apitoken.Service
	credentialService        *credentials.Service
	tenantService            *tenant.Service
	// allowedOrigins are the frontend origins the API serves; OpenRouter callbacks must use one.
	allowedOrigins []string
	// openRouterURL replaces https://openrouter.ai in tests.
	openRouterURL string

	contactsService *contacts.Service
	draftCompleter  func(ctx context.Context, tenantID, userID string) (draftCompleter, error)
	// chatLLM resolves the model client for one chat turn; its error is safe to show to users.
	chatLLM            func(ctx context.Context, tenantID, userID, agentID string) (ai.Chatter, string, error)
	agentDocumentStore documents.Store
	workspaceFiles     *documents.WorkspaceFiles

	emailService *email.Service

	pluginService *plugin.Service

	webhookService *webhooks.Service

	demoResetService demoResetter
	demoStatusReader demo.StatusReader
	aiAgent          *ai.Agent
	passkeyService   *passkey.Service
	backupStatus     backupStatusReader
}

type taskSearcher interface {
	List(ctx context.Context, s tasks.Scope, f tasks.Filter) (tasks.Page, error)
}

type refreshSessionManager interface {
	CreateRefreshSession(ctx context.Context, userID, tokenID, tokenHash string, expiresAt time.Time) error
	RotateRefreshSession(ctx context.Context, userID, oldTokenID, oldTokenHash, newTokenID, newTokenHash string, newExpiresAt time.Time) error
	RevokeRefreshSession(ctx context.Context, userID, tokenID, tokenHash string) error
	ListRefreshSessions(ctx context.Context, userID string, includeInactive bool) ([]auth.RefreshSession, error)
	RevokeRefreshSessionByID(ctx context.Context, userID, tokenID string) error
	RevokeAllRefreshSessions(ctx context.Context, userID string) error
}

type passwordResetManager interface {
	RequestPasswordReset(ctx context.Context, email, requestIP, userAgent string) (*auth.PasswordResetRequestResult, error)
	ResetPassword(ctx context.Context, resetToken, newPassword string) (string, error)
}

type securityAuditManager interface {
	RecordEvent(ctx context.Context, event *auth.SecurityAuditEvent) error
	ListUserEvents(ctx context.Context, userID string, limit int) ([]auth.SecurityAuditEvent, error)
}

type demoResetter interface {
	Reset(ctx context.Context, users []demo.ResetUser, userNums []int) error
}

var (
	generateAccessToken = func(tokenService *auth.TokenService, userID, email, tenantID, role string) (string, error) {
		return tokenService.GenerateAccessToken(userID, email, tenantID, role)
	}
	generateRefreshToken = func(tokenService *auth.TokenService, userID string) (string, error) {
		return tokenService.GenerateRefreshToken(userID)
	}
	validateRefreshTokenClaims = func(tokenService *auth.TokenService, refreshToken string) (*auth.RefreshClaims, error) {
		return tokenService.ValidateRefreshTokenClaims(refreshToken)
	}
)

// getSchemaName returns the schema name for a tenant
func (h *Handlers) getSchemaName(ctx context.Context, tenantID string) string {
	if h.tenantService == nil {
		return "tenant_" + tenantID
	}
	t, err := h.tenantService.GetTenant(ctx, tenantID)
	if err != nil {
		return "tenant_" + tenantID
	}
	return t.SchemaName
}

// JSON helper functions
func respondJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if data != nil {
		_ = json.NewEncoder(w).Encode(data)
	}
}

func respondError(w http.ResponseWriter, status int, message string) {
	// Sanitize error messages for 5xx errors to prevent information leakage
	if status >= 500 {
		message = apierror.Sanitize(message)
	}
	respondJSON(w, status, map[string]string{"error": message})
}

func decodeJSON(r *http.Request, v interface{}) error {
	return json.NewDecoder(r.Body).Decode(v)
}

// RequireTenantAdmin restricts a route that has no tenant in its path to callers whose current
// membership in claims.TenantID or X-Tenant-ID is owner or admin.
func (h *Handlers) RequireTenantAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, ok := auth.GetClaims(r.Context())
		if !ok {
			respondError(w, http.StatusUnauthorized, "Authentication required")
			return
		}

		tenantID := strings.TrimSpace(claims.TenantID)
		if tenantID == "" {
			tenantID = strings.TrimSpace(r.Header.Get("X-Tenant-ID"))
		}
		if tenantID == "" || h.tenantService == nil {
			respondError(w, http.StatusForbidden, "Tenant admin context required")
			return
		}

		role, err := h.tenantService.GetUserRole(r.Context(), tenantID, claims.UserID)
		if err != nil {
			respondError(w, http.StatusForbidden, "Access denied")
			return
		}
		if role != tenant.RoleOwner && role != tenant.RoleAdmin {
			respondError(w, http.StatusForbidden, "Insufficient permissions")
			return
		}

		claims.TenantID = tenantID
		claims.Role = role
		next.ServeHTTP(w, r)
	})
}

// parseInstanceOperatorUserIDs reads the comma-separated INSTANCE_OPERATOR_USER_IDS setting.
func parseInstanceOperatorUserIDs(raw string) []string {
	var ids []string
	seen := map[string]bool{}
	for _, part := range strings.Split(raw, ",") {
		id := strings.TrimSpace(part)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids
}

// isInstanceOperator reports whether the caller is a listed, active instance operator.
// Operators come only from configuration: a firm role, even owner of a firm the caller created, never counts.
func (h *Handlers) isInstanceOperator(r *http.Request, cfg *Config, claims *auth.Claims) bool {
	if cfg == nil || claims.Role == auth.RoleAgent {
		return false
	}
	userID := strings.TrimSpace(claims.UserID)
	if userID == "" || !slices.Contains(cfg.InstanceOperatorUserIDs, userID) {
		return false
	}
	if h.tenantService == nil {
		return false
	}
	user, err := h.tenantService.GetUserByID(r.Context(), userID)
	return err == nil && user != nil && user.IsActive
}

// requireInstanceOperator restricts instance-wide administration, such as plugin registries and
// plugin installs, to users named in INSTANCE_OPERATOR_USER_IDS. With no operators configured it denies everyone.
func (h *Handlers) requireInstanceOperator(cfg *Config) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims, ok := auth.GetClaims(r.Context())
			if !ok || strings.TrimSpace(claims.UserID) == "" {
				respondError(w, http.StatusUnauthorized, "Authentication required")
				return
			}
			if !h.isInstanceOperator(r, cfg, claims) {
				if cfg != nil && slices.Contains(cfg.InstanceOperatorUserIDs, strings.TrimSpace(claims.UserID)) {
					respondError(w, http.StatusForbidden, "Access denied")
					return
				}
				respondError(w, http.StatusForbidden, "Instance operator access required")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// requireInstanceOperatorOrTenantAdmin lets read-only reference data reach both instance operators
// and firm owners or admins.
func (h *Handlers) requireInstanceOperatorOrTenantAdmin(cfg *Config) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		tenantAdmin := h.RequireTenantAdmin(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims, ok := auth.GetClaims(r.Context())
			if !ok {
				respondError(w, http.StatusUnauthorized, "Authentication required")
				return
			}
			if claims.Role == auth.RoleAgent {
				respondError(w, http.StatusForbidden, "Access denied")
				return
			}
			if h.isInstanceOperator(r, cfg, claims) {
				next.ServeHTTP(w, r)
				return
			}
			tenantAdmin.ServeHTTP(w, r)
		})
	}
}

// RequireTenantPermission restricts tenant routes using the caller's current tenant membership.
func (h *Handlers) RequireTenantPermission(check func(tenant.RolePermissions) bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims, ok := auth.GetClaims(r.Context())
			if !ok {
				respondError(w, http.StatusUnauthorized, "Authentication required")
				return
			}

			tenantID := strings.TrimSpace(claims.TenantID)
			if tenantID == "" {
				tenantID = strings.TrimSpace(chi.URLParam(r, "tenantID"))
			}
			if tenantID == "" || h.tenantService == nil {
				respondError(w, http.StatusForbidden, "Tenant context required")
				return
			}

			role, err := h.tenantService.GetUserRole(r.Context(), tenantID, claims.UserID)
			if err != nil {
				respondError(w, http.StatusForbidden, "Access denied")
				return
			}

			claims.TenantID = tenantID
			claims.Role = role
			if check == nil || !check(tenant.GetRolePermissions(role)) {
				respondError(w, http.StatusForbidden, "Insufficient permissions")
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// TenantContext middleware ensures user has access to the tenant
func (h *Handlers) TenantContext(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, ok := auth.GetClaims(r.Context())
		if !ok {
			respondError(w, http.StatusUnauthorized, "Authentication required")
			return
		}

		tenantID := chi.URLParam(r, "tenantID")
		if tenantID == "" {
			respondError(w, http.StatusBadRequest, "Tenant ID required")
			return
		}

		if claims.TokenKind == auth.TokenKindAPIToken && claims.TenantID != "" && claims.TenantID != tenantID {
			respondError(w, http.StatusForbidden, "API token is scoped to a different tenant")
			return
		}

		// Verify user has access to this tenant
		role, err := h.tenantService.GetUserRole(r.Context(), tenantID, claims.UserID)
		if err != nil {
			respondError(w, http.StatusForbidden, "Access denied to this tenant")
			return
		}

		if role == auth.RoleAgent {
			respondError(w, http.StatusForbidden, "Agent members require a task-scoped credential")
			return
		}

		// Update claims with tenant context
		claims.TenantID = tenantID
		claims.Role = role

		next.ServeHTTP(w, r)
	})
}

// Register creates a new user account
// @Summary Register new user
// @Description Create a new user account
// @Tags Auth
// @Accept json
// @Produce json
// @Param request body object{email=string,password=string,name=string,firm_name=string} true "Registration details. firm_name is optional and only accepted on first-user-only installs."
// @Success 201 {object} object{id=string,email=string,name=string,tenant=object{id=string,slug=string,onboarding_completed=boolean}}
// @Failure 400 {object} object{error=string}
// @Failure 403 {object} object{error=string}
// @Failure 409 {object} object{error=string}
// @Failure 500 {object} object{error=string}
// @Router /auth/register [post]
func (h *Handlers) Register(w http.ResponseWriter, r *http.Request) {
	if demoPublic() {
		respondError(w, http.StatusForbidden, "Registration is disabled on the public demo")
		return
	}
	var req struct {
		Email    string  `json:"email"`
		Password string  `json:"password"`
		Name     string  `json:"name"`
		FirmName *string `json:"firm_name"`
	}
	if err := decodeJSON(r, &req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	if req.Email == "" || req.Password == "" || req.Name == "" {
		respondError(w, http.StatusBadRequest, "Email, password, and name are required")
		return
	}

	if len(req.Password) < 8 {
		respondError(w, http.StatusBadRequest, "Password must be at least 8 characters")
		return
	}

	createReq := &tenant.CreateUserRequest{
		Email:    req.Email,
		Password: req.Password,
		Name:     req.Name,
	}

	if req.FirmName != nil {
		if !signupFirstUserOnly() {
			respondError(w, http.StatusBadRequest, "firm_name is only accepted on first-user-only installs")
			return
		}
		if strings.TrimSpace(*req.FirmName) == "" {
			respondError(w, http.StatusBadRequest, "firm_name must not be blank")
			return
		}
		user, firm, err := h.tenantService.CreateFirstOwner(r.Context(), &tenant.CreateFirstOwnerRequest{
			CreateUserRequest: *createReq,
			FirmName:          *req.FirmName,
		})
		switch {
		case errors.Is(err, tenant.ErrRegistrationClosed):
			respondError(w, http.StatusForbidden, "Registration is closed. Ask an owner or admin for an invitation.")
			return
		case errors.Is(err, tenant.ErrFirmExists):
			respondError(w, http.StatusConflict, "This installation already has a firm. Ask its owner or an admin for an invitation.")
			return
		case errors.Is(err, tenant.ErrInvalidFirstOwner):
			respondError(w, http.StatusBadRequest, validationMessage(err))
			return
		case err != nil:
			log.Error().Err(err).Msg("First owner registration failed")
			respondError(w, http.StatusInternalServerError, "Failed to create account")
			return
		}
		respondJSON(w, http.StatusCreated, map[string]interface{}{
			"id":    user.ID,
			"email": user.Email,
			"name":  user.Name,
			"tenant": map[string]interface{}{
				"id":                   firm.ID,
				"slug":                 firm.Slug,
				"onboarding_completed": firm.OnboardingCompleted,
			},
		})
		return
	}

	var user *tenant.User
	var err error
	if signupFirstUserOnly() {
		user, err = h.tenantService.CreateFirstUser(r.Context(), createReq)
	} else {
		user, err = h.tenantService.CreateUser(r.Context(), createReq)
	}
	if errors.Is(err, tenant.ErrRegistrationClosed) {
		respondError(w, http.StatusForbidden, "Registration is closed. Ask an owner or admin for an invitation.")
		return
	}
	if err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	respondJSON(w, http.StatusCreated, map[string]interface{}{
		"id":    user.ID,
		"email": user.Email,
		"name":  user.Name,
	})
}

// validationMessage strips the ErrInvalidFirstOwner prefix, leaving the user-facing reason.
func validationMessage(err error) string {
	return strings.TrimPrefix(strings.TrimPrefix(err.Error(), tenant.ErrInvalidFirstOwner.Error()), ": ")
}

// signupFirstUserOnly reports whether self-service sign-up closes once the
// first account exists. Self-hosted installs set SIGNUP_FIRST_USER_ONLY=true.
func signupFirstUserOnly() bool {
	return os.Getenv("SIGNUP_FIRST_USER_ONLY") == "true"
}

// RegistrationStatus reports whether self-service sign-up is available
// @Summary Registration status
// @Description Whether self-service sign-up is open, and whether the next sign-up creates the first (owner) account
// @Tags Auth
// @Produce json
// @Success 200 {object} object{open=bool,first_user=bool}
// @Router /auth/registration [get]
func (h *Handlers) RegistrationStatus(w http.ResponseWriter, r *http.Request) {
	if demoPublic() {
		respondJSON(w, http.StatusOK, map[string]bool{"open": false, "first_user": false})
		return
	}
	if !signupFirstUserOnly() {
		respondJSON(w, http.StatusOK, map[string]bool{"open": true, "first_user": false})
		return
	}
	hasUsers, err := h.tenantService.HasUsers(r.Context())
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to read registration status")
		return
	}
	respondJSON(w, http.StatusOK, map[string]bool{"open": !hasUsers, "first_user": !hasUsers})
}

// Login authenticates a user and returns tokens
// @Summary User login
// @Description Authenticate user and get JWT tokens
// @Tags Auth
// @Accept json
// @Produce json
// @Param request body object{email=string,password=string,tenant_id=string} true "Login credentials"
// @Success 200 {object} object{access_token=string,refresh_token=string,token_type=string,expires_in=int,user=object}
// @Failure 401 {object} object{error=string}
// @Failure 403 {object} object{error=string}
// @Router /auth/login [post]
func (h *Handlers) Login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		TenantID string `json:"tenant_id,omitempty"`
	}
	if err := decodeJSON(r, &req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	clientIP := h.clientIP.Resolve(r)
	email := strings.TrimSpace(req.Email)
	if result := h.checkLoginAttemptLimit(email, clientIP); result.Limited {
		h.recordLoginFailureAudit(r, email, nil, req.TenantID, "rate_limited", result)
		h.respondLoginRateLimited(w, result)
		return
	}

	user, err := h.tenantService.GetUserByEmail(r.Context(), email)
	if err != nil {
		h.handleLoginFailure(w, r, email, nil, req.TenantID, "invalid_credentials", http.StatusUnauthorized, "Invalid credentials", clientIP)
		return
	}

	if !h.tenantService.ValidatePassword(user, req.Password) {
		h.handleLoginFailure(w, r, email, user, req.TenantID, "invalid_credentials", http.StatusUnauthorized, "Invalid credentials", clientIP)
		return
	}

	fail := func(reason string, status int, message string) {
		h.handleLoginFailure(w, r, email, user, req.TenantID, reason, status, message, clientIP)
	}
	if !h.issueLoginSession(w, r, user, req.TenantID, loginMethodPassword, fail) {
		return
	}
	if h.loginAttemptLimiter != nil {
		h.loginAttemptLimiter.Reset(email, clientIP)
	}
}

const (
	loginMethodPassword = "password"
	loginMethodPasskey  = "passkey"
)

// issueLoginSession is the successful-login path shared by every sign-in method. The caller has
// already authenticated user; this applies the account and tenant checks, issues the access and
// refresh tokens, creates the refresh session, audits the login with its method, and writes the
// response. fail reports a refused login; it returns false whenever no session was issued.
func (h *Handlers) issueLoginSession(w http.ResponseWriter, r *http.Request, user *tenant.User, requestedTenantID, method string, fail func(reason string, status int, message string)) bool {
	if !user.IsActive {
		fail("account_disabled", http.StatusForbidden, "Account is disabled")
		return false
	}

	// Get tenant and role if specified
	tenantID := ""
	role := ""
	if requestedTenantID != "" {
		membership, err := h.tenantService.GetTenantUser(r.Context(), requestedTenantID, user.ID)
		if err != nil {
			fail("tenant_access_denied", http.StatusForbidden, "Access denied to tenant")
			return false
		}
		if !membership.IsActive {
			fail("tenant_access_suspended", http.StatusForbidden, "Tenant access is suspended")
			return false
		}
		tenantID = requestedTenantID
		role = membership.Role
	}

	accessToken, err := generateAccessToken(h.tokenService, user.ID, user.Email, tenantID, role)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to generate token")
		return false
	}

	refreshToken, refreshClaims, err := h.generateRefreshTokenWithClaims(user.ID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to generate refresh token")
		return false
	}
	if h.refreshSessionService == nil {
		respondError(w, http.StatusInternalServerError, "Refresh session service unavailable")
		return false
	}
	if err := h.refreshSessionService.CreateRefreshSession(r.Context(), user.ID, refreshClaims.ID, auth.HashRefreshToken(refreshToken), refreshClaims.ExpiresAt.Time); err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to create refresh session")
		return false
	}
	h.recordSecurityAuditEvent(r, &auth.SecurityAuditEvent{
		ActorUserID:  user.ID,
		ActorEmail:   user.Email,
		Action:       auth.SecurityAuditActionLogin,
		TargetUserID: user.ID,
		TargetEmail:  user.Email,
		Metadata: map[string]string{
			"tenant_id":   tenantID,
			"auth_method": method,
		},
	})

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"access_token":  accessToken,
		"refresh_token": refreshToken,
		"token_type":    "Bearer",
		"expires_in":    900, // 15 minutes
		"user": map[string]interface{}{
			"id":    user.ID,
			"email": user.Email,
			"name":  user.Name,
		},
	})
	return true
}

// RefreshToken generates a new access token from a refresh token
// @Summary Refresh access token
// @Description Exchange refresh token for new access token
// @Tags Auth
// @Accept json
// @Produce json
// @Param request body object{refresh_token=string,tenant_id=string} true "Refresh token"
// @Success 200 {object} object{access_token=string,token_type=string,expires_in=int}
// @Failure 401 {object} object{error=string}
// @Router /auth/refresh [post]
func (h *Handlers) RefreshToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RefreshToken string `json:"refresh_token"`
		TenantID     string `json:"tenant_id,omitempty"`
	}
	if err := decodeJSON(r, &req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	refreshClaims, err := h.tokenService.ValidateRefreshTokenClaims(req.RefreshToken)
	if err != nil {
		respondError(w, http.StatusUnauthorized, "Invalid refresh token")
		return
	}
	if h.refreshSessionService == nil {
		respondError(w, http.StatusInternalServerError, "Refresh session service unavailable")
		return
	}

	user, err := h.tenantService.GetUserByID(r.Context(), refreshClaims.Subject)
	if err != nil {
		respondError(w, http.StatusUnauthorized, "User not found")
		return
	}
	if !user.IsActive {
		respondError(w, http.StatusForbidden, "Account is disabled")
		return
	}

	// Get tenant and role if specified
	tenantID := ""
	role := ""
	if req.TenantID != "" {
		membership, err := h.tenantService.GetTenantUser(r.Context(), req.TenantID, user.ID)
		if err != nil {
			respondError(w, http.StatusForbidden, "Access denied to tenant")
			return
		}
		if !membership.IsActive {
			respondError(w, http.StatusForbidden, "Tenant access is suspended")
			return
		}
		tenantID = req.TenantID
		role = membership.Role
	}

	accessToken, err := generateAccessToken(h.tokenService, user.ID, user.Email, tenantID, role)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to generate token")
		return
	}

	newRefreshToken, newRefreshClaims, err := h.generateRefreshTokenWithClaims(user.ID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to generate refresh token")
		return
	}
	if err := h.refreshSessionService.RotateRefreshSession(
		r.Context(),
		user.ID,
		refreshClaims.ID,
		auth.HashRefreshToken(req.RefreshToken),
		newRefreshClaims.ID,
		auth.HashRefreshToken(newRefreshToken),
		newRefreshClaims.ExpiresAt.Time,
	); err != nil {
		if errors.Is(err, auth.ErrRefreshSessionInvalid) {
			respondError(w, http.StatusUnauthorized, "Invalid refresh token")
			return
		}
		respondError(w, http.StatusInternalServerError, "Failed to rotate refresh session")
		return
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"access_token":  accessToken,
		"refresh_token": newRefreshToken,
		"token_type":    "Bearer",
		"expires_in":    900,
	})
}

// Logout revokes a refresh token session
// @Summary Revoke refresh token
// @Description Revoke a refresh token session so it can no longer be used
// @Tags Auth
// @Accept json
// @Produce json
// @Param request body object{refresh_token=string} true "Refresh token"
// @Success 200 {object} object{status=string}
// @Failure 401 {object} object{error=string}
// @Router /auth/logout [post]
func (h *Handlers) Logout(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := decodeJSON(r, &req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	refreshClaims, err := h.tokenService.ValidateRefreshTokenClaims(req.RefreshToken)
	if err != nil {
		respondError(w, http.StatusUnauthorized, "Invalid refresh token")
		return
	}
	if h.refreshSessionService == nil {
		respondError(w, http.StatusInternalServerError, "Refresh session service unavailable")
		return
	}

	err = h.refreshSessionService.RevokeRefreshSession(r.Context(), refreshClaims.Subject, refreshClaims.ID, auth.HashRefreshToken(req.RefreshToken))
	if err != nil {
		if errors.Is(err, auth.ErrRefreshSessionInvalid) {
			respondError(w, http.StatusUnauthorized, "Invalid refresh token")
			return
		}
		respondError(w, http.StatusInternalServerError, "Failed to revoke refresh session")
		return
	}
	targetEmail := h.userEmailForAudit(r.Context(), refreshClaims.Subject)
	h.recordSecurityAuditEvent(r, &auth.SecurityAuditEvent{
		ActorUserID:  refreshClaims.Subject,
		ActorEmail:   targetEmail,
		Action:       auth.SecurityAuditActionLogout,
		TargetUserID: refreshClaims.Subject,
		TargetEmail:  targetEmail,
		Metadata: map[string]string{
			"session_id": refreshClaims.ID,
		},
	})

	respondJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

// RequestPasswordReset prepares a one-time password reset token.
// @Summary Request password reset
// @Description Request a one-time password reset token for an account. The response is intentionally generic to avoid account enumeration.
// @Tags Auth
// @Accept json
// @Produce json
// @Param request body object{email=string} true "Password reset request"
// @Success 202 {object} object{status=string,message=string,reset_token=string,expires_at=string}
// @Failure 400 {object} object{error=string}
// @Router /auth/password-reset/request [post]
func (h *Handlers) RequestPasswordReset(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	if err := decodeJSON(r, &req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if strings.TrimSpace(req.Email) == "" {
		respondError(w, http.StatusBadRequest, "Email is required")
		return
	}
	if h.passwordResetService == nil {
		respondError(w, http.StatusInternalServerError, "Password reset service unavailable")
		return
	}

	result, err := h.passwordResetService.RequestPasswordReset(r.Context(), req.Email, h.clientIP.Resolve(r), r.UserAgent())
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to request password reset")
		return
	}
	if result != nil && result.Issued {
		if err := h.deliverPasswordReset(r.Context(), result); err != nil {
			log.Warn().Err(err).Str("email", result.Email).Msg("Failed to deliver password reset email")
		}
		h.recordSecurityAuditEvent(r, &auth.SecurityAuditEvent{
			Action:       auth.SecurityAuditActionPasswordResetRequested,
			TargetUserID: result.UserID,
			TargetEmail:  result.Email,
		})
	}

	response := map[string]interface{}{
		"status":  "accepted",
		"message": "If the email belongs to an active account, reset instructions have been prepared.",
	}
	if h.passwordResetExposeToken && result != nil && result.Issued && result.Token != "" {
		response["reset_token"] = result.Token
		response["expires_at"] = result.ExpiresAt
	}
	respondJSON(w, http.StatusAccepted, response)
}

// ResetPassword resets an account password with a one-time token.
// @Summary Reset password
// @Description Reset an account password using a one-time password reset token. Active refresh-token sessions are revoked after a successful reset.
// @Tags Auth
// @Accept json
// @Produce json
// @Param request body object{token=string,new_password=string} true "Password reset confirmation"
// @Success 200 {object} object{status=string}
// @Failure 400 {object} object{error=string}
// @Failure 401 {object} object{error=string}
// @Router /auth/password-reset/confirm [post]
func (h *Handlers) ResetPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token       string `json:"token"`
		NewPassword string `json:"new_password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if strings.TrimSpace(req.Token) == "" || req.NewPassword == "" {
		respondError(w, http.StatusBadRequest, "Token and new password are required")
		return
	}
	if h.passwordResetService == nil {
		respondError(w, http.StatusInternalServerError, "Password reset service unavailable")
		return
	}
	if h.refreshSessionService == nil {
		respondError(w, http.StatusInternalServerError, "Refresh session service unavailable")
		return
	}

	userID, err := h.passwordResetService.ResetPassword(r.Context(), req.Token, req.NewPassword)
	if err != nil {
		status := http.StatusBadRequest
		switch {
		case errors.Is(err, auth.ErrPasswordResetTokenInvalid),
			strings.Contains(err.Error(), "account is disabled"):
			status = http.StatusUnauthorized
		}
		respondError(w, status, err.Error())
		return
	}

	if err := h.refreshSessionService.RevokeAllRefreshSessions(r.Context(), userID); err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to revoke refresh sessions")
		return
	}
	targetEmail := h.userEmailForAudit(r.Context(), userID)
	h.recordSecurityAuditEvent(r, &auth.SecurityAuditEvent{
		Action:       auth.SecurityAuditActionPasswordResetCompleted,
		TargetUserID: userID,
		TargetEmail:  targetEmail,
	})

	respondJSON(w, http.StatusOK, map[string]string{"status": "password_reset"})
}

func (h *Handlers) deliverPasswordReset(ctx context.Context, result *auth.PasswordResetRequestResult) error {
	if h.passwordResetMailer == nil || h.passwordResetSMTPConfig == nil || !h.passwordResetSMTPConfig.IsConfigured() || strings.TrimSpace(h.passwordResetBaseURL) == "" {
		return nil
	}
	if strings.TrimSpace(result.Token) == "" || strings.TrimSpace(result.Email) == "" {
		return nil
	}

	resetURL, err := buildPasswordResetURL(h.passwordResetBaseURL, result.Token)
	if err != nil {
		return err
	}

	expiresAt := "one hour"
	if result.ExpiresAt != nil {
		expiresAt = result.ExpiresAt.Format(time.RFC3339)
	}

	msg, err := email.NewMsg(h.passwordResetSMTPConfig, email.Message{
		To:      result.Email,
		Subject: "Linchpin password reset",
		Text: fmt.Sprintf(
			"Use this link to reset your Linchpin password:\n\n%s\n\nThis link expires at %s.\n\nIf you did not request a password reset, you can ignore this email.",
			resetURL,
			expiresAt,
		),
	})
	if err != nil {
		return err
	}

	done := make(chan error, 1)
	go func() {
		done <- h.passwordResetMailer.SendMail(h.passwordResetSMTPConfig, msg)
	}()

	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// buildInvitationURL returns the frontend accept-page link, using only the scheme and host of the configured base URL.
func buildInvitationURL(baseURL, token string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return "", fmt.Errorf("parse invitation base URL: %w", err)
	}
	if parsed.Scheme == "" || parsed.Host == "" {
		return "", fmt.Errorf("invitation base URL must include scheme and host")
	}
	return (&url.URL{Scheme: parsed.Scheme, Host: parsed.Host, Path: "/invite", RawQuery: url.Values{"token": {token}}.Encode()}).String(), nil
}

func buildPasswordResetURL(baseURL, resetToken string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return "", fmt.Errorf("parse password reset base URL: %w", err)
	}
	if parsed.Scheme == "" || parsed.Host == "" {
		return "", fmt.Errorf("password reset base URL must include scheme and host")
	}
	if parsed.Path == "" || parsed.Path == "/" {
		parsed.Path = "/reset-password"
	}
	values := parsed.Query()
	values.Set("token", resetToken)
	parsed.RawQuery = values.Encode()
	return parsed.String(), nil
}

func (h *Handlers) recordSecurityAuditEvent(r *http.Request, event *auth.SecurityAuditEvent) {
	if h.securityAuditService == nil || event == nil {
		return
	}
	if event.RequestIP == "" {
		event.RequestIP = h.clientIP.Resolve(r)
	}
	if event.UserAgent == "" {
		event.UserAgent = r.UserAgent()
	}
	if err := h.securityAuditService.RecordEvent(r.Context(), event); err != nil {
		log.Warn().Err(err).Str("action", event.Action).Msg("Failed to record security audit event")
	}
}

func (h *Handlers) checkLoginAttemptLimit(email, clientIP string) auth.LoginAttemptResult {
	if h.loginAttemptLimiter == nil {
		return auth.LoginAttemptResult{}
	}
	return h.loginAttemptLimiter.Check(email, clientIP)
}

func (h *Handlers) handleLoginFailure(w http.ResponseWriter, r *http.Request, email string, user *tenant.User, tenantID, reason string, status int, message, clientIP string) {
	result := auth.LoginAttemptResult{}
	if h.loginAttemptLimiter != nil {
		result = h.loginAttemptLimiter.RecordFailure(email, clientIP)
	}
	h.recordLoginFailureAudit(r, email, user, tenantID, reason, result)
	if result.Limited {
		h.respondLoginRateLimited(w, result)
		return
	}
	respondError(w, status, message)
}

func (h *Handlers) recordLoginFailureAudit(r *http.Request, email string, user *tenant.User, tenantID, reason string, result auth.LoginAttemptResult) {
	metadata := map[string]string{
		"reason": reason,
	}
	if trimmedTenantID := strings.TrimSpace(tenantID); trimmedTenantID != "" {
		metadata["tenant_id"] = trimmedTenantID
	}
	if result.Limited {
		metadata["rate_limited"] = "true"
		metadata["retry_after_seconds"] = strconv.Itoa(loginRetryAfterSeconds(result.RetryAfter))
	}

	targetEmail := strings.ToLower(strings.TrimSpace(email))
	targetUserID := ""
	if user != nil {
		targetUserID = user.ID
		targetEmail = user.Email
	}
	h.recordSecurityAuditEvent(r, &auth.SecurityAuditEvent{
		Action:       auth.SecurityAuditActionLoginFailed,
		TargetUserID: targetUserID,
		TargetEmail:  targetEmail,
		Metadata:     metadata,
	})
}

func (h *Handlers) respondLoginRateLimited(w http.ResponseWriter, result auth.LoginAttemptResult) {
	w.Header().Set("Retry-After", strconv.Itoa(loginRetryAfterSeconds(result.RetryAfter)))
	respondError(w, http.StatusTooManyRequests, "Too many failed login attempts. Please try again later.")
}

func loginRetryAfterSeconds(retryAfter time.Duration) int {
	seconds := int(retryAfter.Seconds())
	if seconds < 1 {
		seconds = 1
	}
	return seconds
}

func (h *Handlers) userEmailForAudit(ctx context.Context, userID string) string {
	if h.tenantService == nil || strings.TrimSpace(userID) == "" {
		return ""
	}
	user, err := h.tenantService.GetUserByID(ctx, userID)
	if err != nil {
		return ""
	}
	return user.Email
}

// ChangePassword changes the authenticated user's password.
// @Summary Change password
// @Description Change the authenticated user's password after verifying the current password. Active refresh-token sessions are revoked after a successful change.
// @Tags Auth
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body object{current_password=string,new_password=string} true "Password change details"
// @Success 200 {object} object{status=string}
// @Failure 400 {object} object{error=string}
// @Failure 401 {object} object{error=string}
// @Router /auth/password [put]
func (h *Handlers) ChangePassword(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.GetClaims(r.Context())
	if !ok {
		respondError(w, http.StatusUnauthorized, "Authentication required")
		return
	}

	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if h.refreshSessionService == nil {
		respondError(w, http.StatusInternalServerError, "Refresh session service unavailable")
		return
	}

	if err := h.tenantService.ChangeUserPassword(r.Context(), claims.UserID, req.CurrentPassword, req.NewPassword); err != nil {
		status := http.StatusBadRequest
		switch {
		case strings.Contains(err.Error(), "current password is incorrect"),
			strings.Contains(err.Error(), "account is disabled"),
			strings.Contains(err.Error(), "user not found"):
			status = http.StatusUnauthorized
		}
		respondError(w, status, err.Error())
		return
	}

	if err := h.refreshSessionService.RevokeAllRefreshSessions(r.Context(), claims.UserID); err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to revoke refresh sessions")
		return
	}
	h.recordSecurityAuditEvent(r, &auth.SecurityAuditEvent{
		ActorUserID:  claims.UserID,
		ActorEmail:   claims.Email,
		Action:       auth.SecurityAuditActionPasswordChanged,
		TargetUserID: claims.UserID,
		TargetEmail:  claims.Email,
	})

	respondJSON(w, http.StatusOK, map[string]string{"status": "password_changed"})
}

// ListAuthSessions lists refresh sessions for the authenticated user
// @Summary List auth sessions
// @Description List active refresh-token sessions for the authenticated user
// @Tags Auth
// @Produce json
// @Security BearerAuth
// @Param include_inactive query bool false "Include revoked and expired sessions"
// @Success 200 {array} auth.RefreshSession
// @Failure 401 {object} object{error=string}
// @Router /auth/sessions [get]
func (h *Handlers) ListAuthSessions(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.GetClaims(r.Context())
	if !ok {
		respondError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	if h.refreshSessionService == nil {
		respondError(w, http.StatusInternalServerError, "Refresh session service unavailable")
		return
	}

	includeInactive := strings.EqualFold(r.URL.Query().Get("include_inactive"), "true")
	sessions, err := h.refreshSessionService.ListRefreshSessions(r.Context(), claims.UserID, includeInactive)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to list refresh sessions")
		return
	}
	respondJSON(w, http.StatusOK, sessions)
}

// RevokeAuthSession revokes one refresh session for the authenticated user
// @Summary Revoke auth session
// @Description Revoke one refresh-token session for the authenticated user
// @Tags Auth
// @Produce json
// @Security BearerAuth
// @Param sessionID path string true "Refresh session id"
// @Success 200 {object} object{status=string}
// @Failure 401 {object} object{error=string}
// @Failure 404 {object} object{error=string}
// @Router /auth/sessions/{sessionID} [delete]
func (h *Handlers) RevokeAuthSession(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.GetClaims(r.Context())
	if !ok {
		respondError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	if h.refreshSessionService == nil {
		respondError(w, http.StatusInternalServerError, "Refresh session service unavailable")
		return
	}

	sessionID := strings.TrimSpace(chi.URLParam(r, "sessionID"))
	if sessionID == "" {
		respondError(w, http.StatusBadRequest, "Session id is required")
		return
	}
	if err := h.refreshSessionService.RevokeRefreshSessionByID(r.Context(), claims.UserID, sessionID); err != nil {
		if errors.Is(err, auth.ErrRefreshSessionInvalid) {
			respondError(w, http.StatusNotFound, "Refresh session not found")
			return
		}
		respondError(w, http.StatusInternalServerError, "Failed to revoke refresh session")
		return
	}
	h.recordSecurityAuditEvent(r, &auth.SecurityAuditEvent{
		ActorUserID:  claims.UserID,
		ActorEmail:   claims.Email,
		Action:       auth.SecurityAuditActionSessionRevoked,
		TargetUserID: claims.UserID,
		TargetEmail:  claims.Email,
		Metadata: map[string]string{
			"session_id": sessionID,
		},
	})
	respondJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

// RevokeAllAuthSessions revokes all refresh sessions for the authenticated user.
// @Summary Revoke all auth sessions
// @Description Revoke all active refresh-token sessions for the authenticated user
// @Tags Auth
// @Produce json
// @Security BearerAuth
// @Success 200 {object} object{status=string}
// @Failure 401 {object} object{error=string}
// @Router /auth/sessions [delete]
func (h *Handlers) RevokeAllAuthSessions(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.GetClaims(r.Context())
	if !ok {
		respondError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	if h.refreshSessionService == nil {
		respondError(w, http.StatusInternalServerError, "Refresh session service unavailable")
		return
	}

	if err := h.refreshSessionService.RevokeAllRefreshSessions(r.Context(), claims.UserID); err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to revoke refresh sessions")
		return
	}
	h.recordSecurityAuditEvent(r, &auth.SecurityAuditEvent{
		ActorUserID:  claims.UserID,
		ActorEmail:   claims.Email,
		Action:       auth.SecurityAuditActionAllSessionsRevoked,
		TargetUserID: claims.UserID,
		TargetEmail:  claims.Email,
	})
	respondJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

// ListSecurityAuditEvents lists security audit events for the authenticated user.
// @Summary List security audit events
// @Description List recent auth security events where the authenticated user is actor or target
// @Tags Auth
// @Produce json
// @Security BearerAuth
// @Param limit query int false "Maximum number of events to return"
// @Success 200 {array} auth.SecurityAuditEvent
// @Failure 401 {object} object{error=string}
// @Router /auth/security-events [get]
func (h *Handlers) ListSecurityAuditEvents(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.GetClaims(r.Context())
	if !ok {
		respondError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	if h.securityAuditService == nil {
		respondError(w, http.StatusInternalServerError, "Security audit service unavailable")
		return
	}

	limit := 50
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		parsedLimit, err := strconv.Atoi(rawLimit)
		if err != nil || parsedLimit <= 0 {
			respondError(w, http.StatusBadRequest, "Invalid limit")
			return
		}
		limit = parsedLimit
	}

	events, err := h.securityAuditService.ListUserEvents(r.Context(), claims.UserID, limit)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to list security audit events")
		return
	}
	respondJSON(w, http.StatusOK, events)
}

func (h *Handlers) generateRefreshTokenWithClaims(userID string) (string, *auth.RefreshClaims, error) {
	refreshToken, err := generateRefreshToken(h.tokenService, userID)
	if err != nil {
		return "", nil, err
	}
	refreshClaims, err := validateRefreshTokenClaims(h.tokenService, refreshToken)
	if err != nil {
		return "", nil, err
	}
	return refreshToken, refreshClaims, nil
}

// GetCurrentUser returns the current authenticated user
// @Summary Get current user
// @Description Get the currently authenticated user's profile
// @Tags Users
// @Produce json
// @Security BearerAuth
// @Success 200 {object} object{id=string,email=string,name=string,phone=string,jurisdiction=string,license_type=string,license_number=string,is_instance_operator=bool,created_at=string}
// @Failure 401 {object} object{error=string}
// @Router /me [get]
func (h *Handlers) GetCurrentUser(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.GetClaims(r.Context())
	if !ok {
		respondError(w, http.StatusUnauthorized, "Not authenticated")
		return
	}

	user, err := h.tenantService.GetUserByID(r.Context(), claims.UserID)
	if err != nil {
		respondError(w, http.StatusNotFound, "User not found")
		return
	}

	respondJSON(w, http.StatusOK, currentUserJSON(user, h.isInstanceOperator(r, h.config, claims)))
}

func currentUserJSON(user *tenant.User, isInstanceOperator bool) map[string]interface{} {
	return map[string]interface{}{
		"id":                   user.ID,
		"email":                user.Email,
		"name":                 user.Name,
		"phone":                user.Phone,
		"jurisdiction":         user.Jurisdiction,
		"license_type":         user.LicenseType,
		"license_number":       user.LicenseNumber,
		"is_instance_operator": isInstanceOperator,
		"created_at":           user.CreatedAt,
	}
}

// UpdateCurrentUser updates the authenticated user's own profile.
// @Summary Update current user
// @Description Update the authenticated user's name, phone, jurisdiction and license. Omitted fields are unchanged. Setting license_type to none clears license_number.
// @Tags Users
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body tenant.UpdateUserProfileRequest true "Profile fields"
// @Success 200 {object} object{id=string,email=string,name=string,phone=string,jurisdiction=string,license_type=string,license_number=string,is_instance_operator=bool,created_at=string}
// @Failure 400 {object} object{error=string}
// @Failure 401 {object} object{error=string}
// @Router /me [put]
func (h *Handlers) UpdateCurrentUser(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.GetClaims(r.Context())
	if !ok {
		respondError(w, http.StatusUnauthorized, "Not authenticated")
		return
	}
	var req tenant.UpdateUserProfileRequest
	if err := decodeJSON(r, &req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	user, err := h.tenantService.UpdateUserProfile(r.Context(), claims.UserID, &req)
	switch {
	case errors.Is(err, tenant.ErrUserProfile):
		respondError(w, http.StatusBadRequest, err.Error())
		return
	case errors.Is(err, tenant.ErrUserNotFound):
		respondError(w, http.StatusNotFound, "User not found")
		return
	case err != nil:
		respondError(w, http.StatusInternalServerError, "Failed to update profile")
		return
	}
	respondJSON(w, http.StatusOK, currentUserJSON(user, h.isInstanceOperator(r, h.config, claims)))
}

// ListMyTenants returns all tenants the current user belongs to
// @Summary List user's tenants
// @Description Get all tenants the current user is a member of
// @Tags Users
// @Produce json
// @Security BearerAuth
// @Success 200 {array} object{tenant_id=string,tenant_name=string,role=string}
// @Failure 401 {object} object{error=string}
// @Router /me/tenants [get]
func (h *Handlers) ListMyTenants(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.GetClaims(r.Context())
	if !ok {
		respondError(w, http.StatusUnauthorized, "Not authenticated")
		return
	}

	memberships, err := h.tenantService.ListUserTenants(r.Context(), claims.UserID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to list tenants")
		return
	}

	for i := range memberships {
		memberships[i].Tenant = *visibleTenant(&memberships[i].Tenant)
	}
	respondJSON(w, http.StatusOK, memberships)
}

// CreateTenant creates a new tenant
// @Summary Create tenant
// @Description Create a new tenant organization
// @Tags Tenants
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body object{name=string,slug=string,settings=object} true "Tenant details"
// @Success 201 {object} tenant.Tenant
// @Failure 400 {object} object{error=string}
// @Failure 401 {object} object{error=string}
// @Failure 409 {object} object{error=string} "Single-firm install already has a firm"
// @Router /tenants [post]
func (h *Handlers) CreateTenant(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.GetClaims(r.Context())
	if !ok {
		respondError(w, http.StatusUnauthorized, "Not authenticated")
		return
	}
	if claims.TokenKind == auth.TokenKindAPIToken {
		respondError(w, http.StatusForbidden, "API tokens cannot create tenants")
		return
	}

	var req struct {
		Name     string                 `json:"name"`
		Slug     string                 `json:"slug"`
		Vertical *string                `json:"vertical,omitempty"`
		Settings *tenant.TenantSettings `json:"settings,omitempty"`
	}
	if err := decodeJSON(r, &req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	if req.Name == "" || req.Slug == "" {
		respondError(w, http.StatusBadRequest, "Name and slug are required")
		return
	}

	t, err := h.tenantService.CreateTenant(r.Context(), &tenant.CreateTenantRequest{
		Name:     req.Name,
		Slug:     req.Slug,
		Vertical: req.Vertical,
		Settings: req.Settings,
		OwnerID:  claims.UserID,
		OnlyFirm: signupFirstUserOnly(),
	})
	if errors.Is(err, tenant.ErrFirmExists) {
		respondError(w, http.StatusConflict, "This installation already has a firm. Ask its owner or an admin for an invitation.")
		return
	}
	if err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	respondJSON(w, http.StatusCreated, visibleTenant(t))
}

type tenantDetails struct {
	FinanceAssistantProvider bool `json:"finance_assistant_provider"`
	*tenant.Tenant
	ChatAgents []chatAgent `json:"chat_agents"`
	AIEnabled  bool        `json:"ai_enabled"`
}

// visibleTenant hides the chat roster and AI switch, which tenantDetails reports separately.
func visibleTenant(t *tenant.Tenant) *tenant.Tenant {
	visible := *t
	visible.Settings.ChatAgents, visible.Settings.AIEnabled = nil, nil
	return &visible
}

// GetTenant returns a tenant by ID
// @Summary Get tenant
// @Description Get tenant details by ID
// @Tags Tenants
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Success 200 {object} tenantDetails
// @Failure 403 {object} object{error=string}
// @Failure 404 {object} object{error=string}
// @Router /tenants/{tenantID} [get]
func (h *Handlers) GetTenant(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.GetClaims(r.Context())
	if !ok {
		respondError(w, http.StatusUnauthorized, "Not authenticated")
		return
	}

	tenantID := chi.URLParam(r, "tenantID")

	// Verify user has access
	if _, err := h.tenantService.GetUserRole(r.Context(), tenantID, claims.UserID); err != nil {
		respondError(w, http.StatusForbidden, "Access denied")
		return
	}

	t, err := h.tenantService.GetTenant(r.Context(), tenantID)
	if err != nil {
		respondError(w, http.StatusNotFound, "Tenant not found")
		return
	}

	visible := visibleTenant(t)
	if demoPublic() {
		copy := *visible
		copy.ChatRetentionDays = 0
		visible = &copy
	}
	assigned := map[string]bool{}
	if h.credentialService != nil {
		// A failed lookup leaves agents unassigned; the chat turn still checks the assignment itself.
		if rows, err := h.credentialService.Assignments(r.Context(), tenantID); err == nil {
			for _, row := range rows {
				assigned[row.AgentID] = true
			}
		}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	respondJSON(w, http.StatusOK, tenantDetails{Tenant: visible, ChatAgents: h.chatAgents(r.Context(), tenantID, t.Settings, assigned), AIEnabled: t.Settings.AIOn(), FinanceAssistantProvider: t.Settings.FinanceAssistantProvider})
}

// UpdateTenant updates a tenant's name and/or settings.
// @Summary Update tenant
// @Description Update tenant name or settings. Requires permission to manage tenant settings.
// @Tags Tenants
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param request body tenant.UpdateTenantRequest true "Tenant update"
// @Success 200 {object} tenant.Tenant
// @Failure 400 {object} object{error=string}
// @Failure 401 {object} object{error=string}
// @Failure 403 {object} object{error=string}
// @Failure 404 {object} object{error=string}
// @Failure 500 {object} object{error=string}
// @Router /tenants/{tenantID} [put]
func (h *Handlers) UpdateTenant(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.GetClaims(r.Context())
	if !ok {
		respondError(w, http.StatusUnauthorized, "Not authenticated")
		return
	}

	tenantID := chi.URLParam(r, "tenantID")

	// Verify user has admin access
	role, err := h.tenantService.GetUserRole(r.Context(), tenantID, claims.UserID)
	if err != nil {
		respondError(w, http.StatusForbidden, "Access denied")
		return
	}

	// Only owners and admins can update tenant settings
	perms := tenant.GetRolePermissions(role)
	if !perms.CanManageSettings {
		respondError(w, http.StatusForbidden, "Insufficient permissions")
		return
	}

	var req tenant.UpdateTenantRequest
	if err := decodeJSON(r, &req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	var t *tenant.Tenant
	auditMetadata := map[string]string{"role": role}
	if on := req.FinanceAssistantProvider; on != nil {
		if req.AIEnabled != nil || req.ChatAgent != nil || req.ChatRetentionDays != nil || req.Name != nil || req.Settings != nil || req.Vertical != nil {
			respondError(w, http.StatusBadRequest, "Change finance provider sharing as a standalone update")
			return
		}
		if claims.TokenKind != auth.TokenKindAccessToken || demoPublic() {
			respondError(w, http.StatusForbidden, "Sign in to change finance provider sharing")
			return
		}
		t, err := h.tenantService.SetFinanceAssistantProvider(r.Context(), tenantID, claims.UserID, *on)
		switch {
		case errors.Is(err, tenant.ErrUserNotInTenant):
			respondError(w, http.StatusForbidden, "Insufficient permissions")
		case errors.Is(err, tenant.ErrTenantNotFound):
			respondError(w, http.StatusNotFound, "Tenant not found")
		case err != nil:
			respondError(w, http.StatusInternalServerError, "Failed to update finance provider sharing")
		default:
			respondJSON(w, http.StatusOK, visibleTenant(t))
		}
		return
	}
	if on := req.AIEnabled; on != nil {
		if req.ChatAgent != nil || req.ChatRetentionDays != nil || req.Name != nil || req.Settings != nil || req.Vertical != nil {
			respondError(w, http.StatusBadRequest, "Change the AI switch as a standalone update")
			return
		}
		if claims.TokenKind != auth.TokenKindAccessToken {
			respondError(w, http.StatusForbidden, "Sign in to change the AI switch")
			return
		}
		t, err = h.tenantService.SetAIEnabled(r.Context(), tenantID, *on)
		auditMetadata["ai_enabled"] = fmt.Sprintf("%t", *on)
	} else if days := req.ChatRetentionDays; days != nil {
		if req.ChatAgent != nil || req.Name != nil || req.Settings != nil || req.Vertical != nil || *days < 1 || *days > 3650 {
			respondError(w, 400, "Provide a retention period of 1 to 3650 days as a standalone update")
			return
		}
		if claims.TokenKind != auth.TokenKindAccessToken || h.chatHistory == nil || demoPublic() {
			respondError(w, 403, "Private chat history unavailable")
			return
		}
		err = h.chatHistory.SetRetention(r.Context(), tenantID, *days)
		if err == nil {
			t, err = h.tenantService.GetTenant(r.Context(), tenantID)
		}
		auditMetadata["chat_retention_days"] = fmt.Sprint(*days)
	} else if change := req.ChatAgent; change != nil {
		if req.Name != nil || req.Settings != nil || req.Vertical != nil || !ai.KnownProfile(change.ID) || change.Enabled == nil {
			respondError(w, http.StatusBadRequest, "Provide a known chat agent and its enabled state as a standalone update")
			return
		}
		t, err = h.tenantService.SetChatAgent(r.Context(), tenantID, change.ID, *change.Enabled)
		auditMetadata["chat_agent"] = change.ID
		auditMetadata["enabled"] = fmt.Sprintf("%t", *change.Enabled)
	} else {
		t, err = h.tenantService.UpdatePracticeProfile(r.Context(), tenantID, &req)
	}
	if err != nil {
		switch {
		case strings.Contains(err.Error(), "tenant not found"):
			respondError(w, http.StatusNotFound, "Tenant not found")
		case errors.Is(err, tenant.ErrPracticeSettings):
			respondError(w, http.StatusBadRequest, err.Error())
		default:
			respondError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	if !h.recordTenantAuditEvent(w, r, &tenant.TenantAuditEvent{
		TenantID:    tenantID,
		ActorUserID: claims.UserID,
		Action:      tenant.AuditActionTenantUpdated,
		TargetType:  tenant.AuditTargetTenant,
		TargetID:    tenantID,
		Metadata:    auditMetadata,
	}) {
		return
	}

	respondJSON(w, http.StatusOK, visibleTenant(t))
}

// CompleteOnboarding marks the tenant's onboarding as completed
// @Summary Complete onboarding
// @Description Mark the tenant's onboarding wizard as completed
// @Tags Tenants
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Success 200 {object} object{success=bool}
// @Failure 403 {object} object{error=string}
// @Failure 500 {object} object{error=string}
// @Router /tenants/{tenantID}/complete-onboarding [post]
func (h *Handlers) CompleteOnboarding(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.GetClaims(r.Context())
	if !ok {
		respondError(w, http.StatusUnauthorized, "Not authenticated")
		return
	}

	tenantID := chi.URLParam(r, "tenantID")

	// Verify user has access to this tenant
	_, err := h.tenantService.GetUserRole(r.Context(), tenantID, claims.UserID)
	if err != nil {
		respondError(w, http.StatusForbidden, "Access denied")
		return
	}

	if err := h.tenantService.CompleteOnboarding(r.Context(), tenantID); err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	respondJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// Custom JSON marshaling for decimal values
func init() {
	// Register decimal type for proper JSON encoding
	decimal.MarshalJSONWithoutQuotes = true
}
