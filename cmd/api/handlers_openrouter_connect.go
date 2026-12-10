package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog/log"

	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/credentials"
	"github.com/lawyerlabs/linchpin/internal/tenant"
)

// OpenRouter provider entry saved by the connect flow. The values are a shared contract with
// the AI client, so they must not change.
const (
	openRouterProviderID = credentials.ProviderAIPrefix + "openrouter"
	openRouterLabel      = "OpenRouter"
	openRouterBaseURL    = "https://openrouter.ai/api"
)

const (
	// openRouterSite hosts both the authorization page and the key exchange.
	openRouterSite = "https://openrouter.ai"
	// openRouterCallbackPath is the frontend route OpenRouter sends the user back to.
	openRouterCallbackPath = "/settings/api-access/openrouter/callback"
	openRouterConnectTTL   = 10 * time.Minute
	openRouterExchangeWait = 15 * time.Second
	openRouterCookieName   = "linchpin_openrouter_connect"
	// openRouterResponseLimit bounds the exchange reply; a key is far smaller.
	openRouterResponseLimit = 16 << 10
)

// errOpenRouterRejected means OpenRouter refused the code; errOpenRouterUnavailable covers
// network failures and server errors. Neither carries the upstream reply.
var (
	errOpenRouterRejected    = errors.New("openrouter rejected the authorization code")
	errOpenRouterUnavailable = errors.New("openrouter is unavailable")
)

// openRouterConnectState is what the sign-in cookie carries between start and complete.
type openRouterConnectState struct {
	TenantID  string `json:"t"`
	UserID    string `json:"u"`
	Verifier  string `json:"v"`
	ExpiresAt int64  `json:"e"`
	// Acknowledged records that the admin agreed to data sharing before leaving for OpenRouter.
	Acknowledged bool `json:"a"`
}

// openRouterCookiePath scopes the sign-in cookie to the connect routes of one workspace.
func openRouterCookiePath(tenantID string) string {
	return "/api/v1/tenants/" + tenantID + "/credentials/openrouter/connect"
}

// openRouterSealPurpose binds the sealed cookie to the user who started the sign-in. The tenant
// is bound by the tenant data key and its additional data.
func openRouterSealPurpose(userID string) string { return "openrouter-connect|" + userID }

// openRouterCallbackURL returns the frontend callback for the browser that called start. The
// origin must be one the API already serves, so the code cannot be sent to another site.
func (h *Handlers) openRouterCallbackURL(r *http.Request) (string, bool) {
	origin := strings.TrimRight(strings.TrimSpace(r.Header.Get("Origin")), "/")
	parsed, err := url.Parse(origin)
	if origin == "" || err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" ||
		parsed.Path != "" || parsed.RawQuery != "" || parsed.User != nil {
		return "", false
	}
	if !slices.Contains(h.allowedOrigins, origin) && !slices.Contains(h.allowedOrigins, "*") {
		return "", false
	}
	return origin + openRouterCallbackPath, true
}

// StartOpenRouterConnect begins the OpenRouter sign-in (OAuth PKCE).
// @Summary Start connecting OpenRouter
// @Description Returns the openrouter.ai authorization URL and sets a short-lived, encrypted sign-in cookie that holds the PKCE verifier. The admin must agree to send workspace data to OpenRouter (acknowledge_data_sharing); the agreement is recorded when the key is saved. The callback is the calling browser's Linchpin origin, which must be an allowed origin. Requires owner or admin on an interactive session.
// @Tags Provider keys
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param request body object{acknowledge_data_sharing=bool} true "Must be true: the admin agrees to send workspace data to OpenRouter"
// @Success 200 {object} object{authorization_url=string}
// @Failure 400 {object} object{error=string}
// @Failure 403 {object} object{error=string}
// @Failure 503 {object} object{error=string}
// @Router /tenants/{tenantID}/credentials/openrouter/connect/start [post]
func (h *Handlers) StartOpenRouterConnect(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.authorizeCredentialAdmin(w, r)
	if !ok {
		return
	}
	var req struct {
		AcknowledgeDataSharing bool `json:"acknowledge_data_sharing"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxCredentialRequestBytes)
	if !decodeJSONRequest(w, r, &req) {
		return
	}
	if !req.AcknowledgeDataSharing {
		respondError(w, http.StatusBadRequest, "Agree to data sharing with OpenRouter before connecting")
		return
	}
	callback, ok := h.openRouterCallbackURL(r)
	if !ok {
		respondError(w, http.StatusBadRequest, "Open Linchpin from its usual address in a browser to connect OpenRouter")
		return
	}
	tenantID := chi.URLParam(r, "tenantID")
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to start the OpenRouter sign-in")
		return
	}
	verifier := base64.RawURLEncoding.EncodeToString(random)
	expires := time.Now().Add(openRouterConnectTTL)
	payload, err := json.Marshal(openRouterConnectState{TenantID: tenantID, UserID: claims.UserID, Verifier: verifier, ExpiresAt: expires.Unix(), Acknowledged: true})
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to start the OpenRouter sign-in")
		return
	}
	ciphertext, nonce, err := h.credentialService.Seal(r.Context(), tenantID, openRouterSealPurpose(claims.UserID), string(payload))
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to start the OpenRouter sign-in")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     openRouterCookieName,
		Value:    base64.RawURLEncoding.EncodeToString(append(nonce, ciphertext...)),
		Path:     openRouterCookiePath(tenantID),
		Expires:  expires,
		MaxAge:   int(openRouterConnectTTL.Seconds()),
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	})
	challenge := sha256.Sum256([]byte(verifier))
	query := url.Values{
		"callback_url":          {callback},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(challenge[:])},
		"code_challenge_method": {"S256"},
	}
	respondJSON(w, http.StatusOK, map[string]string{"authorization_url": openRouterSite + "/auth?" + query.Encode()})
}

// openOpenRouterState reads and verifies the sign-in cookie for this tenant and user.
func (h *Handlers) openOpenRouterState(r *http.Request, tenantID, userID string) (*openRouterConnectState, bool) {
	cookie, err := r.Cookie(openRouterCookieName)
	if err != nil {
		return nil, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	const nonceSize = 12 // AES-GCM standard nonce, as sealed by the credential service
	if err != nil || len(raw) <= nonceSize {
		return nil, false
	}
	// A different tenant or user cannot open the cookie: the key and additional data differ.
	plaintext, err := h.credentialService.Open(r.Context(), tenantID, openRouterSealPurpose(userID), raw[nonceSize:], raw[:nonceSize])
	if err != nil {
		return nil, false
	}
	var state openRouterConnectState
	if err := json.Unmarshal([]byte(plaintext), &state); err != nil {
		return nil, false
	}
	// A sign-in without the agreement (started before it was required) must start again.
	if state.TenantID != tenantID || state.UserID != userID || state.Verifier == "" || !state.Acknowledged || time.Now().Unix() >= state.ExpiresAt {
		return nil, false
	}
	return &state, true
}

// CompleteOpenRouterConnect exchanges the authorization code for a key and saves it.
// @Summary Finish connecting OpenRouter
// @Description Verifies the sign-in cookie from start (same workspace and user, not expired), exchanges the code with OpenRouter, saves the key as the ai.openrouter provider entry and records the data-sharing agreement given at start. The key is never returned. Requires owner or admin on an interactive session.
// @Tags Provider keys
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param request body object{code=string} true "Authorization code from the OpenRouter callback"
// @Success 200 {object} credentials.ProviderStatus
// @Failure 400 {object} object{error=string}
// @Failure 403 {object} object{error=string}
// @Failure 502 {object} object{error=string}
// @Router /tenants/{tenantID}/credentials/openrouter/connect/complete [post]
func (h *Handlers) CompleteOpenRouterConnect(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.authorizeCredentialAdmin(w, r)
	if !ok {
		return
	}
	tenantID := chi.URLParam(r, "tenantID")
	var req struct {
		Code string `json:"code"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxCredentialRequestBytes)
	if !decodeJSONRequest(w, r, &req) {
		return
	}
	state, ok := h.openOpenRouterState(r, tenantID, claims.UserID)
	// The cookie is single use: clear it whatever happens next.
	http.SetCookie(w, &http.Cookie{
		Name: openRouterCookieName, Value: "", Path: openRouterCookiePath(tenantID), MaxAge: -1,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
	})
	if !ok {
		respondError(w, http.StatusBadRequest, "The OpenRouter sign-in expired or was started from another session. Start again.")
		return
	}
	code := strings.TrimSpace(req.Code)
	if code == "" || len(code) > 1024 {
		respondError(w, http.StatusBadRequest, "OpenRouter did not return an authorization code. Start again.")
		return
	}
	key, err := h.exchangeOpenRouterCode(r.Context(), code, state.Verifier)
	switch {
	case errors.Is(err, errOpenRouterRejected):
		respondError(w, http.StatusBadRequest, "OpenRouter did not accept the sign-in. Start again.")
		return
	case err != nil:
		log.Warn().Str("tenant_id", tenantID).Msg("OpenRouter key exchange failed")
		respondError(w, http.StatusBadGateway, "OpenRouter is unavailable. Try again in a few minutes.")
		return
	}
	values := map[string]string{
		credentials.FieldLabel:   openRouterLabel,
		credentials.FieldBaseURL: openRouterBaseURL,
		credentials.FieldAPIKey:  key,
	}
	// The key and the agreement given at start are saved together, so a cancelled sign-in leaves no
	// agreement behind and a connected key is never left unacknowledged.
	if err := h.credentialService.InTransaction(r.Context(), func(ctx context.Context) error {
		if err := h.credentialService.Put(ctx, tenantID, claims.UserID, openRouterProviderID, values); err != nil {
			return err
		}
		if err := h.recordProviderAudit(ctx, tenantID, claims, tenant.AuditActionProviderKeysUpdated,
			map[string]string{"fields": "api_key,base_url,label", "source": "openrouter_oauth"}); err != nil {
			return err
		}
		if err := h.credentialService.Acknowledge(ctx, tenantID, claims.UserID, openRouterProviderID); err != nil {
			return err
		}
		return h.recordProviderAudit(ctx, tenantID, claims, tenant.AuditActionProviderAcknowledged,
			map[string]string{"source": "openrouter_oauth"})
	}); err != nil {
		respondCredentialError(w, err, "Failed to save the OpenRouter key")
		return
	}
	statuses, err := h.credentialService.List(r.Context(), tenantID)
	if err != nil {
		respondCredentialError(w, err, "Failed to list provider keys")
		return
	}
	for _, status := range statuses {
		if status.ID == openRouterProviderID {
			respondJSON(w, http.StatusOK, status)
			return
		}
	}
	respondError(w, http.StatusInternalServerError, "Failed to list provider keys")
}

// recordProviderAudit records an audit event for the OpenRouter entry inside the caller's transaction.
func (h *Handlers) recordProviderAudit(ctx context.Context, tenantID string, claims *auth.Claims, action string, metadata map[string]string) error {
	return h.tenantService.RecordTenantAuditEvent(ctx, &tenant.TenantAuditEvent{
		TenantID: tenantID, ActorUserID: claims.UserID, Action: action,
		TargetType: tenant.AuditTargetProvider, TargetID: openRouterProviderID, Metadata: metadata,
	})
}

// openRouterHTTPClient never follows redirects, so the code and verifier only reach openrouter.ai.
func newOpenRouterHTTPClient() *http.Client {
	return &http.Client{
		Timeout:       openRouterExchangeWait,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// exchangeOpenRouterCode trades an authorization code and its PKCE verifier for an API key.
func (h *Handlers) exchangeOpenRouterCode(ctx context.Context, code, verifier string) (string, error) {
	site := openRouterSite
	if h.openRouterURL != "" {
		site = h.openRouterURL
	}
	body, err := json.Marshal(map[string]string{"code": code, "code_verifier": verifier, "code_challenge_method": "S256"})
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, openRouterExchangeWait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, site+"/api/v1/auth/keys", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := newOpenRouterHTTPClient().Do(req)
	if err != nil {
		return "", errOpenRouterUnavailable
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusForbidden:
		return "", errOpenRouterRejected
	case resp.StatusCode != http.StatusOK:
		return "", errOpenRouterUnavailable
	}
	var reply struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, openRouterResponseLimit)).Decode(&reply); err != nil || strings.TrimSpace(reply.Key) == "" {
		return "", errOpenRouterUnavailable
	}
	return strings.TrimSpace(reply.Key), nil
}
