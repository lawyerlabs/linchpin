package main

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/lawyerlabs/linchpin/internal/modules"
)

type moduleActivateRequest struct {
	Code string `json:"code"`
}

// activationAvailable reports whether paid modules can be activated with a code here: self-hosted and
// license-managed. Hosted and public demo installs never advertise it.
func (h *Handlers) activationAvailable() bool {
	return !demoPublic() && signupFirstUserOnly() && h.licensing != nil
}

// @Summary Activate a paid module with a code
// @Description Redeems an activation code with the licensing service for this installation and workspace, then
// @Description enables the module. Works while the module is read-only after its paid period ended.
// @Tags Modules
// @Security BearerAuth
// @Accept json
// @Param tenantID path string true "Workspace ID"
// @Param moduleID path string true "Module ID, for example finance"
// @Param request body moduleActivateRequest true "Activation code, for example K7Q2M-9XWFD-3HTRP-B6YNC"
// @Success 204 "Module activated and enabled"
// @Failure 400 {object} object{error=string}
// @Failure 403 {object} object{error=string}
// @Failure 404 {object} object{error=string}
// @Failure 409 {object} object{error=string}
// @Failure 429 {object} object{error=string}
// @Failure 503 {object} object{error=string}
// @Router /tenants/{tenantID}/modules/{moduleID}/activate [post]
func (h *Handlers) activateModule(w http.ResponseWriter, r *http.Request) {
	claims, ok := authorizeSelfHostedAdmin(w, r, h.activationAvailable(), "API tokens cannot activate modules; sign in instead")
	if !ok {
		return
	}
	var req moduleActivateRequest
	r.Body = http.MaxBytesReader(w, r.Body, unlockBodyLimit)
	if err := decodeJSON(r, &req); err != nil || req.Code == "" {
		respondError(w, http.StatusBadRequest, "code is required")
		return
	}
	// The code is never logged or echoed: it is a paid credential until the authority binds it.
	err := h.licensing.Activate(r.Context(), chi.URLParam(r, "tenantID"), chi.URLParam(r, "moduleID"), claims.UserID, req.Code)
	if err != nil {
		respondActivateError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// respondActivateError maps authority and enable failures to plain messages.
func respondActivateError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, modules.ErrUnknownModule):
		http.NotFound(w, r)
	case errors.Is(err, modules.ErrActivationNotSupported):
		respondError(w, http.StatusBadRequest, "This module is not activated with a code")
	case errors.Is(err, modules.ErrActivationInput):
		respondError(w, http.StatusBadRequest, "This activation code is not valid")
	case errors.Is(err, modules.ErrActivationRejected):
		respondError(w, http.StatusForbidden, "This activation code is not valid")
	case errors.Is(err, modules.ErrActivationConflict):
		respondError(w, http.StatusConflict, "This workspace is activated on another installation")
	case errors.Is(err, modules.ErrActivationRateLimited):
		respondError(w, http.StatusTooManyRequests, "Too many activation attempts; try again later")
	case errors.Is(err, modules.ErrModuleAdminRequired):
		respondError(w, http.StatusForbidden, "Workspace owner or admin required")
	case errors.Is(err, modules.ErrNoEntitlement):
		respondError(w, http.StatusForbidden, "No current workspace entitlement")
	default:
		respondError(w, http.StatusServiceUnavailable, "Licensing service unavailable")
	}
}
