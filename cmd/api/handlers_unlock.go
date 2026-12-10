package main

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/modules"
)

// unlockBodyLimit bounds the email/code request; both fields are short.
const unlockBodyLimit = 4 << 10

type unlockStartRequest struct {
	Email string `json:"email"`
}

type unlockConfirmRequest struct {
	Email string `json:"email"`
	Code  string `json:"code"`
}

// unlockAvailable reports whether email unlock can run on this install: self-hosted, configured, and the
// assistant is installed. Hosted and public demo installs never advertise it.
func (h *Handlers) unlockAvailable() bool {
	_, installed := modules.Installed[modules.PerpetualModule]
	return !demoPublic() && signupFirstUserOnly() && h.unlock != nil && h.licensing != nil && installed
}

// authorizeUnlock is the self-hosted, interactive owner/admin gate for email unlock. Hosted and public demo
// installs have no unlock, so they return 404 rather than advertising it.
func (h *Handlers) authorizeUnlock(w http.ResponseWriter, r *http.Request) (*auth.Claims, bool) {
	return authorizeSelfHostedAdmin(w, r, h.unlockAvailable(), "API tokens cannot unlock modules; sign in instead")
}

// authorizeSelfHostedAdmin answers 404 where the feature is unavailable, then requires a signed-in session (not an
// API token) of a workspace owner or admin. apiTokenMessage is the refusal shown to an API token.
func authorizeSelfHostedAdmin(w http.ResponseWriter, r *http.Request, available bool, apiTokenMessage string) (*auth.Claims, bool) {
	if !available {
		http.NotFound(w, r)
		return nil, false
	}
	claims, ok := auth.GetClaims(r.Context())
	if !ok {
		respondError(w, http.StatusUnauthorized, "Not authenticated")
		return nil, false
	}
	if claims.TokenKind == auth.TokenKindAPIToken {
		respondError(w, http.StatusForbidden, apiTokenMessage)
		return nil, false
	}
	if !auth.CanManageSettings(claims.Role) {
		respondError(w, http.StatusForbidden, "Workspace owner or admin required")
		return nil, false
	}
	return claims, true
}

// @Summary Email a code to unlock the AI assistant
// @Tags Modules
// @Security BearerAuth
// @Accept json
// @Param tenantID path string true "Workspace ID"
// @Param request body unlockStartRequest true "Email address to send the code to"
// @Success 202 {object} object{status=string}
// @Failure 400 {object} object{error=string}
// @Failure 403 {object} object{error=string}
// @Failure 404 {object} object{error=string}
// @Failure 429 {object} object{error=string}
// @Failure 502 {object} object{error=string}
// @Failure 503 {object} object{error=string}
// @Router /tenants/{tenantID}/modules/assistant/unlock/start [post]
func (h *Handlers) startUnlock(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.authorizeUnlock(w, r); !ok {
		return
	}
	var req unlockStartRequest
	r.Body = http.MaxBytesReader(w, r.Body, unlockBodyLimit)
	if err := decodeJSON(r, &req); err != nil || req.Email == "" {
		respondError(w, http.StatusBadRequest, "email is required")
		return
	}
	// The email is never logged: it is personal data, and the authority error text can echo it.
	err := h.unlock.Start(r.Context(), chi.URLParam(r, "tenantID"), req.Email)
	if err != nil {
		respondUnlockError(w, err)
		return
	}
	respondJSON(w, http.StatusAccepted, map[string]string{"status": "code_sent"})
}

// @Summary Confirm the emailed code and enable the AI assistant
// @Tags Modules
// @Security BearerAuth
// @Accept json
// @Param tenantID path string true "Workspace ID"
// @Param request body unlockConfirmRequest true "Email address and the 6-digit code"
// @Success 204 "Assistant unlocked and enabled"
// @Failure 400 {object} object{error=string}
// @Failure 403 {object} object{error=string}
// @Failure 404 {object} object{error=string}
// @Failure 429 {object} object{error=string}
// @Failure 502 {object} object{error=string}
// @Failure 503 {object} object{error=string}
// @Router /tenants/{tenantID}/modules/assistant/unlock/confirm [post]
func (h *Handlers) confirmUnlock(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.authorizeUnlock(w, r)
	if !ok {
		return
	}
	var req unlockConfirmRequest
	r.Body = http.MaxBytesReader(w, r.Body, unlockBodyLimit)
	if err := decodeJSON(r, &req); err != nil || req.Email == "" || req.Code == "" {
		respondError(w, http.StatusBadRequest, "email and code are required")
		return
	}
	workspace := chi.URLParam(r, "tenantID")
	// The code is single-use: confirm once, then store and enable from the receipt alone, so the module
	// stays on if the authority goes offline later.
	receipt, _, err := h.unlock.Confirm(r.Context(), workspace, req.Email, req.Code)
	if err != nil {
		respondUnlockError(w, err)
		return
	}
	if err := h.licensing.EnableUnlock(r.Context(), workspace, modules.PerpetualModule, claims.UserID, receipt); err != nil {
		respondUnlockError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// respondUnlockError maps authority and enable failures without echoing the email or the code.
func respondUnlockError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, modules.ErrUnlockInput):
		respondError(w, http.StatusBadRequest, "Check the email address and code")
	case errors.Is(err, modules.ErrUnlockRejected):
		respondError(w, http.StatusForbidden, "The code is wrong, expired or already used")
	case errors.Is(err, modules.ErrUnlockRateLimited):
		respondError(w, http.StatusTooManyRequests, "Too many unlock requests; try again later")
	case errors.Is(err, modules.ErrUnlockSendFailed):
		respondError(w, http.StatusBadGateway, "The code email could not be sent")
	case errors.Is(err, modules.ErrUnlockNotConfigured):
		respondError(w, http.StatusServiceUnavailable, "Email unlock is not configured on the licensing service")
	case errors.Is(err, modules.ErrUnlockReceipt):
		respondError(w, http.StatusBadGateway, "The licensing service returned an invalid receipt")
	case errors.Is(err, modules.ErrModuleAdminRequired):
		respondError(w, http.StatusForbidden, "Workspace owner or admin required")
	case errors.Is(err, modules.ErrNoEntitlement):
		respondError(w, http.StatusForbidden, "No current workspace entitlement")
	default:
		respondError(w, http.StatusServiceUnavailable, "Unlock service unavailable")
	}
}
