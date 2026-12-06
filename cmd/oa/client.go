package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/lawyerlabs/linchpin/internal/apitoken"

	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/backupstatus"

	"github.com/lawyerlabs/linchpin/internal/contacts"

	"github.com/lawyerlabs/linchpin/internal/email"

	"github.com/lawyerlabs/linchpin/internal/plugin"

	"github.com/lawyerlabs/linchpin/internal/tenant"
)

type apiClient struct {
	baseURL    string
	apiToken   string
	httpClient *http.Client
}

type loginResponse struct {
	AccessToken  string       `json:"access_token"`
	RefreshToken string       `json:"refresh_token,omitempty"`
	TokenType    string       `json:"token_type,omitempty"`
	ExpiresIn    int          `json:"expires_in,omitempty"`
	User         *currentUser `json:"user,omitempty"`
}

type currentUser struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	Name  string `json:"name"`
}

type refreshSession struct {
	ID         string     `json:"id"`
	UserID     string     `json:"user_id"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	ExpiresAt  time.Time  `json:"expires_at"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
}

type passwordResetRequestResponse struct {
	Status     string     `json:"status"`
	Message    string     `json:"message,omitempty"`
	ResetToken string     `json:"reset_token,omitempty"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
}

func newAPIClient(baseURL, apiToken string) *apiClient {
	return &apiClient{
		baseURL:  normalizeBaseURL(baseURL),
		apiToken: apiToken,
		httpClient: &http.Client{
			Timeout:   30 * time.Second,
			Transport: http.DefaultTransport.(*http.Transport).Clone(), //nolint:errcheck // net/http defines DefaultTransport as *http.Transport.
		},
	}
}

func (c *apiClient) login(ctx context.Context, email, password, tenantID string) (*loginResponse, error) {
	var resp loginResponse
	req := map[string]string{
		"email":    email,
		"password": password,
	}
	if strings.TrimSpace(tenantID) != "" {
		req["tenant_id"] = strings.TrimSpace(tenantID)
	}
	err := c.request(ctx, http.MethodPost, "/api/v1/auth/login", req, "", &resp)
	if err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) register(ctx context.Context, email, password, name string) (*currentUser, error) {
	var resp currentUser
	err := c.request(ctx, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email":    email,
		"password": password,
		"name":     name,
	}, "", &resp)
	if err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) refreshAccessToken(ctx context.Context, refreshToken, tenantID string) (*loginResponse, error) {
	req := map[string]string{"refresh_token": refreshToken}
	if strings.TrimSpace(tenantID) != "" {
		req["tenant_id"] = strings.TrimSpace(tenantID)
	}
	var resp loginResponse
	if err := c.request(ctx, http.MethodPost, "/api/v1/auth/refresh", req, "", &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) logout(ctx context.Context, refreshToken string) error {
	return c.request(ctx, http.MethodPost, "/api/v1/auth/logout", map[string]string{
		"refresh_token": refreshToken,
	}, "", nil)
}

func (c *apiClient) requestPasswordReset(ctx context.Context, email string) (*passwordResetRequestResponse, error) {
	var resp passwordResetRequestResponse
	if err := c.request(ctx, http.MethodPost, "/api/v1/auth/password-reset/request", map[string]string{
		"email": email,
	}, "", &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) resetPassword(ctx context.Context, token, newPassword string) error {
	return c.request(ctx, http.MethodPost, "/api/v1/auth/password-reset/confirm", map[string]string{
		"token":        token,
		"new_password": newPassword,
	}, "", nil)
}

// registrationStatus mirrors GET /auth/registration: whether self-service sign-up is open and
// whether the next sign-up creates the first (owner) account.
type registrationStatus struct {
	Open      bool `json:"open"`
	FirstUser bool `json:"first_user"`
}

func (c *apiClient) registrationStatus(ctx context.Context) (registrationStatus, error) {
	var status registrationStatus
	err := c.request(ctx, http.MethodGet, "/api/v1/auth/registration", nil, "", &status)
	return status, err
}

func (c *apiClient) listSecurityAuditEvents(ctx context.Context, limit int, accessToken string) ([]auth.SecurityAuditEvent, error) {
	apiPath := "/api/v1/auth/security-events"
	if limit > 0 {
		apiPath += "?limit=" + strconv.Itoa(limit)
	}
	bearerToken := strings.TrimSpace(accessToken)
	if bearerToken == "" {
		bearerToken = c.apiToken
	}
	var events []auth.SecurityAuditEvent
	if err := c.request(ctx, http.MethodGet, apiPath, nil, bearerToken, &events); err != nil {
		return nil, err
	}
	return events, nil
}

func (c *apiClient) listAuthSessions(ctx context.Context, includeInactive bool, accessToken string) ([]refreshSession, error) {
	path := "/api/v1/auth/sessions"
	if includeInactive {
		path += "?include_inactive=true"
	}
	bearerToken := strings.TrimSpace(accessToken)
	if bearerToken == "" {
		bearerToken = c.apiToken
	}
	var sessions []refreshSession
	if err := c.request(ctx, http.MethodGet, path, nil, bearerToken, &sessions); err != nil {
		return nil, err
	}
	return sessions, nil
}

func (c *apiClient) revokeAuthSession(ctx context.Context, sessionID, accessToken string) error {
	bearerToken := strings.TrimSpace(accessToken)
	if bearerToken == "" {
		bearerToken = c.apiToken
	}
	return c.request(ctx, http.MethodDelete, "/api/v1/auth/sessions/"+url.PathEscape(sessionID), nil, bearerToken, nil)
}

func (c *apiClient) revokeAllAuthSessions(ctx context.Context, accessToken string) error {
	bearerToken := strings.TrimSpace(accessToken)
	if bearerToken == "" {
		bearerToken = c.apiToken
	}
	return c.request(ctx, http.MethodDelete, "/api/v1/auth/sessions", nil, bearerToken, nil)
}

func (c *apiClient) changePassword(ctx context.Context, currentPassword, newPassword, accessToken string) error {
	bearerToken := strings.TrimSpace(accessToken)
	if bearerToken == "" {
		bearerToken = c.apiToken
	}
	return c.request(ctx, http.MethodPut, "/api/v1/auth/password", map[string]string{
		"current_password": currentPassword,
		"new_password":     newPassword,
	}, bearerToken, nil)
}

func (c *apiClient) health(ctx context.Context) (string, error) {
	payload, err := c.requestRaw(ctx, http.MethodGet, "/health", nil, "")
	if err != nil {
		return "", err
	}
	return string(payload), nil
}

func (c *apiClient) demoStatus(ctx context.Context, user int, secret string) (json.RawMessage, error) {
	return c.demoRequest(ctx, http.MethodGet, "/api/demo/status?user="+strconv.Itoa(user), secret)
}

func (c *apiClient) demoReset(ctx context.Context, user int, secret string) (json.RawMessage, error) {
	apiPath := "/api/demo/reset"
	if user > 0 {
		apiPath += "?user=" + strconv.Itoa(user)
	}
	return c.demoRequest(ctx, http.MethodPost, apiPath, secret)
}

func (c *apiClient) demoRequest(ctx context.Context, method, apiPath, secret string) (json.RawMessage, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+apiPath, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if strings.TrimSpace(secret) != "" {
		req.Header.Set("X-Demo-Secret", strings.TrimSpace(secret))
	}

	//nolint:gosec // The CLI intentionally talks to a user-configured Linchpin base URL.
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request %s %s: %w", method, apiPath, err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, decodeAPIError(resp)
	}
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read demo response: %w", err)
	}
	return json.RawMessage(payload), nil
}

func (c *apiClient) getCurrentUser(ctx context.Context) (*currentUser, error) {
	var resp currentUser
	if err := c.request(ctx, http.MethodGet, "/api/v1/me", nil, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) listMyTenants(ctx context.Context, bearerToken string) ([]tenant.TenantMembership, error) {
	var resp []tenant.TenantMembership
	if err := c.request(ctx, http.MethodGet, "/api/v1/me/tenants", nil, bearerToken, &resp); err != nil {
		return nil, err
	}
	return resp, nil
}

func (c *apiClient) createTenant(ctx context.Context, req *tenant.CreateTenantRequest) (*tenant.Tenant, error) {
	var resp tenant.Tenant
	if err := c.request(ctx, http.MethodPost, "/api/v1/tenants", req, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) getTenant(ctx context.Context, tenantID string) (*tenant.Tenant, error) {
	var resp tenant.Tenant
	if err := c.request(ctx, http.MethodGet, path.Join("/api/v1/tenants", tenantID), nil, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) updateTenant(ctx context.Context, tenantID string, req *tenant.UpdateTenantRequest) (*tenant.Tenant, error) {
	var resp tenant.Tenant
	if err := c.request(ctx, http.MethodPut, path.Join("/api/v1/tenants", tenantID), req, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) completeTenantOnboarding(ctx context.Context, tenantID string) error {
	return c.request(ctx, http.MethodPost, path.Join("/api/v1/tenants", tenantID, "complete-onboarding"), nil, c.apiToken, nil)
}

func (c *apiClient) listTenantAuditEvents(ctx context.Context, tenantID string, limit int) ([]tenant.TenantAuditEvent, error) {
	values := url.Values{}
	if limit > 0 {
		values.Set("limit", strconv.Itoa(limit))
	}

	var resp []tenant.TenantAuditEvent
	if err := c.request(ctx, http.MethodGet, withQuery(path.Join("/api/v1/tenants", tenantID, "audit-events"), values), nil, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return resp, nil
}

func (c *apiClient) listTenantUsers(ctx context.Context, tenantID string) ([]tenant.TenantUser, error) {
	var resp []tenant.TenantUser
	if err := c.request(ctx, http.MethodGet, path.Join("/api/v1/tenants", tenantID, "users"), nil, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return resp, nil
}

func (c *apiClient) removeTenantUser(ctx context.Context, tenantID, userID string) error {
	return c.request(ctx, http.MethodDelete, path.Join("/api/v1/tenants", tenantID, "users", userID), nil, c.apiToken, nil)
}

func (c *apiClient) updateTenantUserRole(ctx context.Context, tenantID, userID, role string) error {
	return c.request(ctx, http.MethodPut, path.Join("/api/v1/tenants", tenantID, "users", userID, "role"), map[string]string{"role": role}, c.apiToken, nil)
}

func (c *apiClient) updateTenantUserStatus(ctx context.Context, tenantID, userID string, active bool) error {
	return c.request(ctx, http.MethodPut, path.Join("/api/v1/tenants", tenantID, "users", userID, "status"), map[string]bool{"is_active": active}, c.apiToken, nil)
}

func (c *apiClient) listTenantUserAuthSessions(ctx context.Context, tenantID, userID string, includeInactive bool) ([]refreshSession, error) {
	values := url.Values{}
	if includeInactive {
		values.Set("include_inactive", "true")
	}

	var resp []refreshSession
	if err := c.request(ctx, http.MethodGet, withQuery(path.Join("/api/v1/tenants", tenantID, "users", userID, "sessions"), values), nil, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return resp, nil
}

func (c *apiClient) listTenantUserAPITokens(ctx context.Context, tenantID, userID string) ([]apitoken.APIToken, error) {
	var resp []apitoken.APIToken
	if err := c.request(ctx, http.MethodGet, path.Join("/api/v1/tenants", tenantID, "users", userID, "api-tokens"), nil, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return resp, nil
}

func (c *apiClient) revokeTenantUserAPIToken(ctx context.Context, tenantID, userID, tokenID string) error {
	return c.request(ctx, http.MethodDelete, path.Join("/api/v1/tenants", tenantID, "users", userID, "api-tokens", tokenID), nil, c.apiToken, nil)
}

func (c *apiClient) revokeTenantUserAuthSession(ctx context.Context, tenantID, userID, sessionID string) error {
	return c.request(ctx, http.MethodDelete, path.Join("/api/v1/tenants", tenantID, "users", userID, "sessions", sessionID), nil, c.apiToken, nil)
}

func (c *apiClient) revokeTenantUserAuthSessions(ctx context.Context, tenantID, userID string) error {
	return c.request(ctx, http.MethodDelete, path.Join("/api/v1/tenants", tenantID, "users", userID, "sessions"), nil, c.apiToken, nil)
}

func (c *apiClient) listTenantUserSecurityAuditEvents(ctx context.Context, tenantID, userID string, limit int) ([]auth.SecurityAuditEvent, error) {
	values := url.Values{}
	if limit > 0 {
		values.Set("limit", strconv.Itoa(limit))
	}

	var resp []auth.SecurityAuditEvent
	if err := c.request(ctx, http.MethodGet, withQuery(path.Join("/api/v1/tenants", tenantID, "users", userID, "security-events"), values), nil, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return resp, nil
}

func (c *apiClient) listInvitations(ctx context.Context, tenantID string) ([]tenant.UserInvitation, error) {
	var resp []tenant.UserInvitation
	if err := c.request(ctx, http.MethodGet, path.Join("/api/v1/tenants", tenantID, "invitations"), nil, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return resp, nil
}

func (c *apiClient) createInvitation(ctx context.Context, tenantID string, req *tenant.CreateInvitationRequest) (*tenant.UserInvitation, error) {
	var resp tenant.UserInvitation
	if err := c.request(ctx, http.MethodPost, path.Join("/api/v1/tenants", tenantID, "invitations"), req, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) revokeInvitation(ctx context.Context, tenantID, invitationID string) error {
	return c.request(ctx, http.MethodDelete, path.Join("/api/v1/tenants", tenantID, "invitations", invitationID), nil, c.apiToken, nil)
}

func (c *apiClient) getInvitationByToken(ctx context.Context, token string) (*tenant.UserInvitation, error) {
	var resp tenant.UserInvitation
	if err := c.request(ctx, http.MethodGet, path.Join("/api/v1/invitations", token), nil, "", &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) acceptInvitation(ctx context.Context, req *tenant.AcceptInvitationRequest) (*tenant.TenantMembership, error) {
	var resp tenant.TenantMembership
	if err := c.request(ctx, http.MethodPost, "/api/v1/invitations/accept", req, "", &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) getAdminBackupStatus(ctx context.Context) (*backupstatus.Status, error) {
	var resp backupstatus.Status
	if err := c.request(ctx, http.MethodGet, "/api/v1/admin/backup-status", nil, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) listPluginRegistries(ctx context.Context) ([]plugin.Registry, error) {
	var resp []plugin.Registry
	if err := c.request(ctx, http.MethodGet, "/api/v1/admin/plugin-registries", nil, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return resp, nil
}

func (c *apiClient) addPluginRegistry(ctx context.Context, req *plugin.CreateRegistryRequest) (*plugin.Registry, error) {
	var resp plugin.Registry
	if err := c.request(ctx, http.MethodPost, "/api/v1/admin/plugin-registries", req, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) removePluginRegistry(ctx context.Context, registryID string) error {
	return c.request(ctx, http.MethodDelete, path.Join("/api/v1/admin/plugin-registries", registryID), nil, c.apiToken, nil)
}

func (c *apiClient) syncPluginRegistry(ctx context.Context, registryID string) error {
	return c.request(ctx, http.MethodPost, path.Join("/api/v1/admin/plugin-registries", registryID, "sync"), nil, c.apiToken, nil)
}

func (c *apiClient) listAdminPlugins(ctx context.Context) ([]plugin.Plugin, error) {
	var resp []plugin.Plugin
	if err := c.request(ctx, http.MethodGet, "/api/v1/admin/plugins", nil, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return resp, nil
}

func (c *apiClient) searchAdminPlugins(ctx context.Context, query string) ([]plugin.PluginSearchResult, error) {
	var resp []plugin.PluginSearchResult
	if err := c.request(ctx, http.MethodGet, "/api/v1/admin/plugins/search?q="+url.QueryEscape(query), nil, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return resp, nil
}

func (c *apiClient) getAdminPlugin(ctx context.Context, pluginID string) (*plugin.Plugin, error) {
	var resp plugin.Plugin
	if err := c.request(ctx, http.MethodGet, path.Join("/api/v1/admin/plugins", pluginID), nil, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) installAdminPlugin(ctx context.Context, req *plugin.InstallPluginRequest) (*plugin.Plugin, error) {
	var resp plugin.Plugin
	if err := c.request(ctx, http.MethodPost, "/api/v1/admin/plugins/install", req, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) enableAdminPlugin(ctx context.Context, pluginID string, permissions []string) error {
	return c.request(ctx, http.MethodPost, path.Join("/api/v1/admin/plugins", pluginID, "enable"), &plugin.EnablePluginRequest{GrantedPermissions: permissions}, c.apiToken, nil)
}

func (c *apiClient) disableAdminPlugin(ctx context.Context, pluginID string) error {
	return c.request(ctx, http.MethodPost, path.Join("/api/v1/admin/plugins", pluginID, "disable"), nil, c.apiToken, nil)
}

func (c *apiClient) getAdminPluginRuntimeStatus(ctx context.Context, pluginID string) (*plugin.PluginRuntimeStatus, error) {
	var resp plugin.PluginRuntimeStatus
	if err := c.request(ctx, http.MethodGet, path.Join("/api/v1/admin/plugins", pluginID, "runtime"), nil, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) restartAdminPluginRuntime(ctx context.Context, pluginID string) (*plugin.PluginRuntimeStatus, error) {
	var resp plugin.PluginRuntimeStatus
	if err := c.request(ctx, http.MethodPost, path.Join("/api/v1/admin/plugins", pluginID, "runtime", "restart"), nil, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) uninstallAdminPlugin(ctx context.Context, pluginID string) error {
	return c.request(ctx, http.MethodDelete, path.Join("/api/v1/admin/plugins", pluginID), nil, c.apiToken, nil)
}

func (c *apiClient) listPluginPermissions(ctx context.Context) (map[string]plugin.Permission, error) {
	var resp map[string]plugin.Permission
	if err := c.request(ctx, http.MethodGet, "/api/v1/admin/plugins/permissions", nil, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return resp, nil
}

func (c *apiClient) listTenantPlugins(ctx context.Context, tenantID string) ([]plugin.TenantPlugin, error) {
	var resp []plugin.TenantPlugin
	if err := c.request(ctx, http.MethodGet, path.Join("/api/v1/tenants", tenantID, "plugins"), nil, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return resp, nil
}

func (c *apiClient) enableTenantPlugin(ctx context.Context, tenantID, pluginID string, settings json.RawMessage) error {
	return c.request(ctx, http.MethodPost, path.Join("/api/v1/tenants", tenantID, "plugins", pluginID, "enable"), &plugin.TenantPluginSettingsRequest{Settings: settings}, c.apiToken, nil)
}

func (c *apiClient) disableTenantPlugin(ctx context.Context, tenantID, pluginID string) error {
	return c.request(ctx, http.MethodPost, path.Join("/api/v1/tenants", tenantID, "plugins", pluginID, "disable"), nil, c.apiToken, nil)
}

func (c *apiClient) getTenantPluginSettings(ctx context.Context, tenantID, pluginID string) (json.RawMessage, error) {
	payload, err := c.requestRaw(ctx, http.MethodGet, path.Join("/api/v1/tenants", tenantID, "plugins", pluginID, "settings"), nil, c.apiToken)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(payload), nil
}

func (c *apiClient) updateTenantPluginSettings(ctx context.Context, tenantID, pluginID string, settings json.RawMessage) error {
	return c.request(ctx, http.MethodPut, path.Join("/api/v1/tenants", tenantID, "plugins", pluginID, "settings"), settings, c.apiToken, nil)
}

func (c *apiClient) invokeTenantPluginRuntime(ctx context.Context, tenantID, pluginID, method, routePath, rawQuery string, body json.RawMessage) ([]byte, error) {
	apiPath := path.Join("/api/v1/tenants", tenantID, "plugins", pluginID, "runtime")
	if trimmedPath := strings.TrimLeft(strings.TrimSpace(routePath), "/"); trimmedPath != "" {
		apiPath += "/" + trimmedPath
	}
	if trimmedQuery := strings.TrimPrefix(strings.TrimSpace(rawQuery), "?"); trimmedQuery != "" {
		apiPath += "?" + trimmedQuery
	}

	var reqBody any
	if len(body) > 0 {
		reqBody = body
	}
	return c.requestRaw(ctx, method, apiPath, reqBody, c.apiToken)
}

func (c *apiClient) createAPIToken(ctx context.Context, tenantID string, req *apitoken.CreateRequest, bearerToken string) (*apitoken.CreateResult, error) {
	var resp apitoken.CreateResult
	if err := c.request(ctx, http.MethodPost, path.Join("/api/v1/tenants", tenantID, "api-tokens"), req, bearerToken, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) listAPITokens(ctx context.Context, tenantID string) ([]apitoken.APIToken, error) {
	var resp []apitoken.APIToken
	if err := c.request(ctx, http.MethodGet, path.Join("/api/v1/tenants", tenantID, "api-tokens"), nil, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return resp, nil
}

func (c *apiClient) revokeAPIToken(ctx context.Context, tenantID, tokenID string) error {
	return c.request(ctx, http.MethodDelete, path.Join("/api/v1/tenants", tenantID, "api-tokens", tokenID), nil, c.apiToken, nil)
}

func (c *apiClient) listContacts(ctx context.Context, tenantID string, filter contacts.ContactFilter) ([]contacts.Contact, error) {
	values := url.Values{}
	if filter.ContactType != "" {
		values.Set("type", string(filter.ContactType))
	}
	if filter.ActiveOnly {
		values.Set("active_only", "true")
	}
	if filter.Search != "" {
		values.Set("search", filter.Search)
	}

	urlPath := path.Join("/api/v1/tenants", tenantID, "contacts")
	if encoded := values.Encode(); encoded != "" {
		urlPath += "?" + encoded
	}

	var resp []contacts.Contact
	if err := c.request(ctx, http.MethodGet, urlPath, nil, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return resp, nil
}

func (c *apiClient) createContact(ctx context.Context, tenantID string, req *contacts.CreateContactRequest) (*contacts.Contact, error) {
	var resp contacts.Contact
	if err := c.request(ctx, http.MethodPost, path.Join("/api/v1/tenants", tenantID, "contacts"), req, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) getContact(ctx context.Context, tenantID, contactID string) (*contacts.Contact, error) {
	var resp contacts.Contact
	if err := c.request(ctx, http.MethodGet, path.Join("/api/v1/tenants", tenantID, "contacts", contactID), nil, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) updateContact(ctx context.Context, tenantID, contactID string, req *contacts.UpdateContactRequest) (*contacts.Contact, error) {
	var resp contacts.Contact
	if err := c.request(ctx, http.MethodPut, path.Join("/api/v1/tenants", tenantID, "contacts", contactID), req, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) deleteContact(ctx context.Context, tenantID, contactID string) (map[string]string, error) {
	var resp map[string]string
	if err := c.request(ctx, http.MethodDelete, path.Join("/api/v1/tenants", tenantID, "contacts", contactID), nil, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return resp, nil
}

func (c *apiClient) importContacts(ctx context.Context, tenantID string, req *contacts.ImportContactsRequest) (*contacts.ImportContactsResult, error) {
	var resp contacts.ImportContactsResult
	if err := c.request(ctx, http.MethodPost, path.Join("/api/v1/tenants", tenantID, "contacts", "import"), req, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) getSMTPConfig(ctx context.Context, tenantID string) (*email.SMTPConfig, error) {
	var resp email.SMTPConfig
	if err := c.request(ctx, http.MethodGet, path.Join("/api/v1/tenants", tenantID, "settings", "smtp"), nil, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) updateSMTPConfig(ctx context.Context, tenantID string, req *email.UpdateSMTPConfigRequest) error {
	var resp map[string]string
	return c.request(ctx, http.MethodPut, path.Join("/api/v1/tenants", tenantID, "settings", "smtp"), req, c.apiToken, &resp)
}

func (c *apiClient) testSMTP(ctx context.Context, tenantID string, req *email.TestSMTPRequest) (*email.TestSMTPResponse, error) {
	var resp email.TestSMTPResponse
	if err := c.request(ctx, http.MethodPost, path.Join("/api/v1/tenants", tenantID, "settings", "smtp", "test"), req, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) listEmailLog(ctx context.Context, tenantID string, limit int) ([]email.EmailLog, error) {
	values := url.Values{}
	if limit > 0 {
		values.Set("limit", strconv.Itoa(limit))
	}
	pathValue := path.Join("/api/v1/tenants", tenantID, "email-log")
	if encoded := values.Encode(); encoded != "" {
		pathValue += "?" + encoded
	}

	var resp []email.EmailLog
	if err := c.request(ctx, http.MethodGet, pathValue, nil, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return resp, nil
}

func (c *apiClient) sendMultipart(ctx context.Context, apiPath, contentType string, body io.Reader, out any) error {
	fullURL := c.baseURL + apiPath
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, fullURL, body)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("Content-Type", contentType)
	if strings.TrimSpace(c.apiToken) != "" {
		httpReq.Header.Set("Authorization", "Bearer "+strings.TrimSpace(c.apiToken))
	}

	//nolint:gosec // The CLI intentionally talks to a user-configured Linchpin base URL.
	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return fmt.Errorf("request POST %s: %w", apiPath, err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return decodeAPIError(resp)
	}

	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

func (c *apiClient) request(ctx context.Context, method, apiPath string, body any, bearerToken string, out any) error {
	return c.requestWithHeaders(ctx, method, apiPath, body, bearerToken, nil, out)
}

func (c *apiClient) requestWithHeaders(ctx context.Context, method, apiPath string, body any, bearerToken string, headers map[string]string, out any) error {
	fullURL := c.baseURL + apiPath

	var bodyReader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode request body: %w", err)
		}
		bodyReader = bytes.NewReader(payload)
	}

	//nolint:gosec // The CLI intentionally talks to a user-configured Linchpin base URL.
	req, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if strings.TrimSpace(bearerToken) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(bearerToken))
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}

	//nolint:gosec // The CLI intentionally talks to a user-configured Linchpin base URL.
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("request %s %s: %w", method, apiPath, err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &apiStatusError{error: decodeAPIError(resp), code: resp.StatusCode}
	}

	if out == nil || resp.StatusCode == http.StatusNoContent {
		return nil
	}

	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

func (c *apiClient) requestRaw(ctx context.Context, method, apiPath string, body any, bearerToken string) ([]byte, error) {
	fullURL := c.baseURL + apiPath

	var bodyReader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("encode request body: %w", err)
		}
		bodyReader = bytes.NewReader(payload)
	}

	req, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Accept", "*/*")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if strings.TrimSpace(bearerToken) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(bearerToken))
	}

	//nolint:gosec // The CLI intentionally talks to a user-configured Linchpin base URL.
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request %s %s: %w", method, apiPath, err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, decodeAPIError(resp)
	}

	content, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	return content, nil
}

type apiStatusError struct {
	error
	code int
}

func decodeAPIError(resp *http.Response) error {
	var payload map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&payload); err == nil {
		if message, ok := payload["error"].(string); ok && strings.TrimSpace(message) != "" {
			return fmt.Errorf("%s", message)
		}
	}
	return fmt.Errorf("request failed with status %s", resp.Status)
}

func parseDaysToExpiry(days int) *time.Time {
	if days <= 0 {
		return nil
	}
	expiresAt := time.Now().Add(time.Duration(days) * 24 * time.Hour)
	return &expiresAt
}

func withQuery(apiPath string, values url.Values) string {
	if encoded := values.Encode(); encoded != "" {
		return apiPath + "?" + encoded
	}
	return apiPath
}
