package main

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/contacts"

	"github.com/lawyerlabs/linchpin/internal/tenant"
)

func matterAccessManager(w http.ResponseWriter, r *http.Request) (*auth.Claims, bool) {
	claims, ok := auth.GetClaims(r.Context())
	if !ok {
		respondError(w, http.StatusUnauthorized, "Authentication required")
		return nil, false
	}
	if claims.Role != tenant.RoleOwner && claims.Role != tenant.RoleAdmin {
		respondError(w, http.StatusForbidden, "Insufficient permissions")
		return nil, false
	}
	if _, err := uuid.Parse(chi.URLParam(r, "matterID")); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid matter ID")
		return nil, false
	}
	return claims, true
}

type matterAccessRequest struct {
	Restricted *bool    `json:"restricted"`
	UserIDs    []string `json:"user_ids"`
}

// @Summary Get matter access settings
// @Tags Matters
// @Security BearerAuth
// @Produce json
// @Param tenantID path string true "Tenant ID"
// @Param matterID path string true "Matter ID"
// @Success 200 {object} contacts.MatterAccess
// @Failure 403,404 {object} object{error=string}
// @Router /tenants/{tenantID}/matters/{matterID}/access [get]
func (h *Handlers) GetMatterAccess(w http.ResponseWriter, r *http.Request) {
	claims, ok := matterAccessManager(w, r)
	if !ok {
		return
	}
	tenantID, matterID := chi.URLParam(r, "tenantID"), chi.URLParam(r, "matterID")
	state, err := h.contactsService.GetMatterAccess(r.Context(), tenantID, h.getSchemaName(r.Context(), tenantID), matterID, claims.UserID)
	if errors.Is(err, contacts.ErrMatterNotFound) {
		respondError(w, http.StatusNotFound, "Matter not found")
		return
	}
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to get matter access")
		return
	}
	respondJSON(w, http.StatusOK, state)
}

// @Summary Replace matter access settings and named grants
// @Tags Matters
// @Security BearerAuth
// @Accept json
// @Param tenantID path string true "Tenant ID"
// @Param matterID path string true "Matter ID"
// @Param request body matterAccessRequest true "Access settings"
// @Success 204
// @Failure 400,403,404 {object} object{error=string}
// @Router /tenants/{tenantID}/matters/{matterID}/access [put]
func (h *Handlers) SetMatterAccess(w http.ResponseWriter, r *http.Request) {
	claims, ok := matterAccessManager(w, r)
	if !ok {
		return
	}
	var req matterAccessRequest
	if err := decodeJSON(r, &req); err != nil || req.Restricted == nil {
		respondError(w, http.StatusBadRequest, "A restricted value and valid access list are required")
		return
	}
	for _, id := range req.UserIDs {
		if _, err := uuid.Parse(id); err != nil {
			respondError(w, http.StatusBadRequest, "Invalid user ID")
			return
		}
	}
	tenantID, matterID := chi.URLParam(r, "tenantID"), chi.URLParam(r, "matterID")
	err := h.contactsService.SetMatterAccess(r.Context(), tenantID, h.getSchemaName(r.Context(), tenantID), matterID, claims.UserID, *req.Restricted, req.UserIDs)
	switch {
	case errors.Is(err, contacts.ErrMatterNotFound):
		respondError(w, http.StatusNotFound, "Matter not found")
	case errors.Is(err, contacts.ErrMatterAccessForbidden):
		respondError(w, http.StatusForbidden, "Insufficient permissions")
	case errors.Is(err, contacts.ErrMatterAccessMembers):
		respondError(w, http.StatusBadRequest, err.Error())
	case err != nil:
		respondError(w, http.StatusInternalServerError, "Failed to update matter access")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
