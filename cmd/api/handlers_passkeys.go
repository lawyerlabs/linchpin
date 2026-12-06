package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog/log"

	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/passkey"
	"github.com/lawyerlabs/linchpin/internal/tenant"
)

// passkeyBeginResponse carries WebAuthn options and the opaque ceremony token. The token holds a
// secret known only to the browser that began the ceremony; it must be returned with finish.
type passkeyBeginResponse struct {
	Ceremony string `json:"ceremony"`
	Options  any    `json:"options"`
}

type passkeyFinishRequest struct {
	Ceremony   string          `json:"ceremony"`
	Credential json.RawMessage `json:"credential"`
}

// BeginPasskeyLogin starts a username-less passkey sign-in.
// @Summary Begin passkey sign-in
// @Description Returns WebAuthn request options for a discoverable passkey and an opaque single-use ceremony token. Rate limited per client IP. Returns 503 when passkeys are not configured.
// @Tags Auth
// @Produce json
// @Success 200 {object} object{ceremony=string,options=object}
// @Failure 429 {object} object{error=string}
// @Failure 503 {object} object{error=string}
// @Router /auth/passkeys/login/begin [post]
func (h *Handlers) BeginPasskeyLogin(w http.ResponseWriter, r *http.Request) {
	if !h.passkeysEnabled(w) {
		return
	}
	options, token, err := h.passkeyService.BeginLogin(r.Context())
	if err != nil {
		h.respondPasskeyError(w, err)
		return
	}
	respondJSON(w, http.StatusOK, passkeyBeginResponse{Ceremony: token, Options: options})
}

// FinishPasskeyLogin verifies a passkey assertion and issues a normal Linchpin session.
// @Summary Finish passkey sign-in
// @Description Verifies the WebAuthn assertion against the ceremony and returns the same token response as password login. Tenant membership and suspension are checked when tenant_id is given.
// @Tags Auth
// @Accept json
// @Produce json
// @Param request body object{ceremony=string,credential=object,tenant_id=string} true "Ceremony token and the browser's PublicKeyCredential JSON"
// @Success 200 {object} object{access_token=string,refresh_token=string,token_type=string,expires_in=int,user=object}
// @Failure 400 {object} object{error=string}
// @Failure 401 {object} object{error=string}
// @Failure 403 {object} object{error=string}
// @Failure 503 {object} object{error=string}
// @Router /auth/passkeys/login/finish [post]
func (h *Handlers) FinishPasskeyLogin(w http.ResponseWriter, r *http.Request) {
	if !h.passkeysEnabled(w) {
		return
	}
	var req struct {
		passkeyFinishRequest
		TenantID string `json:"tenant_id,omitempty"`
	}
	if !decodeJSONRequest(w, r, &req) {
		return
	}

	userID, err := h.passkeyService.FinishLogin(r.Context(), req.Ceremony, req.Credential)
	if err != nil {
		if errors.Is(err, passkey.ErrVerification) {
			h.recordPasskeyLoginFailure(r, nil, req.TenantID, "invalid_passkey")
		}
		h.respondPasskeyError(w, err)
		return
	}
	user, err := h.tenantService.GetUserByID(r.Context(), userID)
	if err != nil {
		respondError(w, http.StatusUnauthorized, "Passkey sign-in failed")
		return
	}
	h.issueLoginSession(w, r, user, req.TenantID, loginMethodPasskey, func(reason string, status int, message string) {
		h.recordPasskeyLoginFailure(r, user, req.TenantID, reason)
		respondError(w, status, message)
	})
}

// BeginPasskeyRegistration starts enrolling a passkey for the signed-in user.
// @Summary Begin passkey enrollment
// @Description Requires a personal sign-in session (not an API token) and the current password. Returns WebAuthn creation options and an opaque single-use ceremony token.
// @Tags Auth
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body object{password=string} true "Current password"
// @Success 200 {object} object{ceremony=string,options=object}
// @Failure 401 {object} object{error=string}
// @Failure 403 {object} object{error=string}
// @Failure 409 {object} object{error=string}
// @Failure 429 {object} object{error=string}
// @Failure 503 {object} object{error=string}
// @Router /me/passkeys/register/begin [post]
func (h *Handlers) BeginPasskeyRegistration(w http.ResponseWriter, r *http.Request) {
	user, ok := h.passkeyOwner(w, r)
	if !ok {
		return
	}
	options, token, err := h.passkeyService.BeginRegistration(r.Context(), passkey.User{ID: user.ID, Email: user.Email, Name: user.Name})
	if err != nil {
		h.respondPasskeyError(w, err)
		return
	}
	respondJSON(w, http.StatusOK, passkeyBeginResponse{Ceremony: token, Options: options})
}

// FinishPasskeyRegistration verifies the new credential and stores it.
// @Summary Finish passkey enrollment
// @Description Verifies the WebAuthn attestation for the ceremony started by the same user and stores the passkey.
// @Tags Auth
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body object{ceremony=string,credential=object,label=string} true "Ceremony token, the browser's PublicKeyCredential JSON and an optional name"
// @Success 201 {object} passkey.Summary
// @Failure 400 {object} object{error=string}
// @Failure 401 {object} object{error=string}
// @Failure 403 {object} object{error=string}
// @Failure 409 {object} object{error=string}
// @Failure 503 {object} object{error=string}
// @Router /me/passkeys/register/finish [post]
func (h *Handlers) FinishPasskeyRegistration(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.personalPasskeyClaims(w, r)
	if !ok {
		return
	}
	var req struct {
		passkeyFinishRequest
		Label string `json:"label"`
	}
	if !decodeJSONRequest(w, r, &req) {
		return
	}
	user, err := h.tenantService.GetUserByID(r.Context(), claims.UserID)
	if err != nil || !user.IsActive {
		respondError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	summary, err := h.passkeyService.FinishRegistration(r.Context(), passkey.User{ID: user.ID, Email: user.Email, Name: user.Name}, req.Ceremony, req.Credential, req.Label)
	if errors.Is(err, passkey.ErrVerification) {
		// The session is still valid, so this is not a 401.
		respondError(w, http.StatusBadRequest, "Passkey verification failed")
		return
	}
	if err != nil {
		h.respondPasskeyError(w, err)
		return
	}
	h.recordSecurityAuditEvent(r, &auth.SecurityAuditEvent{
		ActorUserID:  user.ID,
		ActorEmail:   user.Email,
		Action:       auth.SecurityAuditActionPasskeyRegistered,
		TargetUserID: user.ID,
		TargetEmail:  user.Email,
		Metadata:     map[string]string{"passkey_id": summary.ID},
	})
	respondJSON(w, http.StatusCreated, summary)
}

// ListPasskeys lists the signed-in user's passkeys.
// @Summary List my passkeys
// @Description Lists display metadata (name, created, last used) for the caller's own passkeys. No credential material is returned.
// @Tags Auth
// @Produce json
// @Security BearerAuth
// @Success 200 {array} passkey.Summary
// @Failure 401 {object} object{error=string}
// @Failure 403 {object} object{error=string}
// @Failure 503 {object} object{error=string}
// @Router /me/passkeys [get]
func (h *Handlers) ListPasskeys(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.personalPasskeyClaims(w, r)
	if !ok {
		return
	}
	list, err := h.passkeyService.List(r.Context(), claims.UserID)
	if err != nil {
		h.respondPasskeyError(w, err)
		return
	}
	respondJSON(w, http.StatusOK, list)
}

// DeletePasskey removes one of the signed-in user's passkeys.
// @Summary Remove a passkey
// @Description Requires a personal sign-in session and the current password. Only the caller's own passkeys can be removed; other IDs return 404.
// @Tags Auth
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param passkeyID path string true "Passkey ID"
// @Param request body object{password=string} true "Current password"
// @Success 204
// @Failure 401 {object} object{error=string}
// @Failure 403 {object} object{error=string}
// @Failure 404 {object} object{error=string}
// @Failure 429 {object} object{error=string}
// @Failure 503 {object} object{error=string}
// @Router /me/passkeys/{passkeyID} [delete]
func (h *Handlers) DeletePasskey(w http.ResponseWriter, r *http.Request) {
	user, ok := h.passkeyOwner(w, r)
	if !ok {
		return
	}
	passkeyID := chi.URLParam(r, "passkeyID")
	if err := h.passkeyService.Delete(r.Context(), user.ID, passkeyID); err != nil {
		h.respondPasskeyError(w, err)
		return
	}
	h.recordSecurityAuditEvent(r, &auth.SecurityAuditEvent{
		ActorUserID:  user.ID,
		ActorEmail:   user.Email,
		Action:       auth.SecurityAuditActionPasskeyRemoved,
		TargetUserID: user.ID,
		TargetEmail:  user.Email,
		Metadata:     map[string]string{"passkey_id": passkeyID},
	})
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) passkeysEnabled(w http.ResponseWriter) bool {
	if h.passkeyService == nil {
		respondError(w, http.StatusServiceUnavailable, "Passkeys are not configured on this server")
		return false
	}
	return true
}

// personalPasskeyClaims admits only a person's own interactive session; shared API tokens cannot
// manage passkeys.
func (h *Handlers) personalPasskeyClaims(w http.ResponseWriter, r *http.Request) (*auth.Claims, bool) {
	if !h.passkeysEnabled(w) {
		return nil, false
	}
	claims, ok := auth.GetClaims(r.Context())
	if !ok {
		respondError(w, http.StatusUnauthorized, "Authentication required")
		return nil, false
	}
	if claims.TokenKind == auth.TokenKindAPIToken {
		respondError(w, http.StatusForbidden, "API tokens cannot manage passkeys; sign in instead")
		return nil, false
	}
	return claims, true
}

// passkeyOwner requires a personal session plus fresh password confirmation in the request body.
// Wrong passwords count toward the same failed-attempt limit as password sign-in.
func (h *Handlers) passkeyOwner(w http.ResponseWriter, r *http.Request) (*tenant.User, bool) {
	claims, ok := h.personalPasskeyClaims(w, r)
	if !ok {
		return nil, false
	}
	var req struct {
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return nil, false
	}
	user, err := h.tenantService.GetUserByID(r.Context(), claims.UserID)
	if err != nil || !user.IsActive {
		respondError(w, http.StatusUnauthorized, "Authentication required")
		return nil, false
	}
	clientIP := h.clientIP.Resolve(r)
	if result := h.checkLoginAttemptLimit(user.Email, clientIP); result.Limited {
		h.respondLoginRateLimited(w, result)
		return nil, false
	}
	if !h.tenantService.ValidatePassword(user, req.Password) {
		if h.loginAttemptLimiter != nil {
			if result := h.loginAttemptLimiter.RecordFailure(user.Email, clientIP); result.Limited {
				h.respondLoginRateLimited(w, result)
				return nil, false
			}
		}
		// 403, not 401: the session is valid, and clients treat 401 as "signed out".
		respondError(w, http.StatusForbidden, "Current password is incorrect")
		return nil, false
	}
	return user, true
}

func (h *Handlers) recordPasskeyLoginFailure(r *http.Request, user *tenant.User, tenantID, reason string) {
	metadata := map[string]string{"reason": reason, "auth_method": loginMethodPasskey}
	if trimmed := strings.TrimSpace(tenantID); trimmed != "" {
		metadata["tenant_id"] = trimmed
	}
	event := &auth.SecurityAuditEvent{Action: auth.SecurityAuditActionLoginFailed, Metadata: metadata}
	if user != nil {
		event.TargetUserID = user.ID
		event.TargetEmail = user.Email
	}
	h.recordSecurityAuditEvent(r, event)
}

// respondPasskeyError maps service errors without revealing why verification failed.
func (h *Handlers) respondPasskeyError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, passkey.ErrVerification):
		respondError(w, http.StatusUnauthorized, "Passkey verification failed")
	case errors.Is(err, passkey.ErrNotFound):
		respondError(w, http.StatusNotFound, "Passkey not found")
	case errors.Is(err, passkey.ErrLimit):
		respondError(w, http.StatusConflict, "You have reached the maximum number of passkeys")
	case errors.Is(err, passkey.ErrDuplicate):
		respondError(w, http.StatusConflict, "This passkey is already registered")
	case errors.Is(err, passkey.ErrInvalidLabel):
		respondError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, passkey.ErrBusy):
		w.Header().Set("Retry-After", "60")
		respondError(w, http.StatusTooManyRequests, "Too many pending passkey sign-ins. Please try again later.")
	default:
		log.Error().Err(err).Msg("Passkey operation failed")
		respondError(w, http.StatusInternalServerError, "Passkey operation failed")
	}
}
