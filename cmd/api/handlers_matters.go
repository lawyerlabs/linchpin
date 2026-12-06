package main

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/contacts"
)

// ListMatters lists matters for a tenant's client.
// @Summary List client matters
// @Tags Contacts
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param contactID path string true "Client contact ID"
// @Success 200 {array} contacts.Matter
// @Router /tenants/{tenantID}/contacts/{contactID}/matters [get]
func (h *Handlers) ListMatters(w http.ResponseWriter, r *http.Request) {
	tenantID, contactID := chi.URLParam(r, "tenantID"), chi.URLParam(r, "contactID")
	claims, ok := auth.GetClaims(r.Context())
	if !ok {
		respondError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	if _, err := uuid.Parse(contactID); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid contact ID")
		return
	}
	matters, err := h.contactsService.ListVisibleMatters(r.Context(), tenantID, h.getSchemaName(r.Context(), tenantID), contactID, claims.UserID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to list matters")
		return
	}
	respondJSON(w, http.StatusOK, matters)
}

// CreateMatter creates a matter for a tenant's active client.
// @Summary Create client matter
// @Tags Contacts
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param contactID path string true "Client contact ID"
// @Param request body contacts.CreateMatterRequest true "Matter name"
// @Success 201 {object} contacts.Matter
// @Failure 400 {object} object{error=string}
// @Router /tenants/{tenantID}/contacts/{contactID}/matters [post]
func (h *Handlers) CreateMatter(w http.ResponseWriter, r *http.Request) {
	tenantID, contactID := chi.URLParam(r, "tenantID"), chi.URLParam(r, "contactID")
	if _, err := uuid.Parse(contactID); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid contact ID")
		return
	}
	var req contacts.CreateMatterRequest
	if !decodeJSONRequest(w, r, &req) {
		return
	}
	claims, ok := auth.GetClaims(r.Context())
	if !ok {
		respondError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	matter, err := h.contactsService.CreateMatterForUser(r.Context(), tenantID, h.getSchemaName(r.Context(), tenantID), contactID, claims.UserID, req)
	if errors.Is(err, contacts.ErrMatterClient) || errors.Is(err, contacts.ErrInvalidMatterName) || errors.Is(err, contacts.ErrInvalidTags) || errors.Is(err, contacts.ErrReservedTag) {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to create matter")
		return
	}
	respondJSON(w, http.StatusCreated, matter)
}

// GetMatter returns a tenant-scoped matter.
// @Summary Get client matter
// @Tags Contacts
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param matterID path string true "Matter ID"
// @Success 200 {object} contacts.MatterWorkspaceRow
// @Failure 404 {object} object{error=string}
// @Router /tenants/{tenantID}/matters/{matterID} [get]
func (h *Handlers) GetMatter(w http.ResponseWriter, r *http.Request) {
	tenantID, matterID := chi.URLParam(r, "tenantID"), chi.URLParam(r, "matterID")
	claims, ok := auth.GetClaims(r.Context())
	if !ok {
		respondError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	if _, err := uuid.Parse(matterID); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid matter ID")
		return
	}
	matter, err := h.contactsService.GetWorkspaceMatter(r.Context(), tenantID, h.getSchemaName(r.Context(), tenantID), matterID, claims.UserID)
	if errors.Is(err, contacts.ErrMatterNotFound) {
		respondError(w, http.StatusNotFound, err.Error())
		return
	}
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to get matter")
		return
	}
	respondJSON(w, http.StatusOK, matter)
}

// @Summary List accessible matters and outstanding review counts
// @Tags Matters
// @Security BearerAuth
// @Produce json
// @Param tenantID path string true "Tenant ID"
// @Success 200 {array} contacts.MatterWorkspaceRow
// @Router /tenants/{tenantID}/matters [get]
func (h *Handlers) ListWorkspaceMatters(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.GetClaims(r.Context())
	if !ok {
		respondError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	tenantID := chi.URLParam(r, "tenantID")
	rows, err := h.contactsService.ListWorkspaceMatters(r.Context(), tenantID, h.getSchemaName(r.Context(), tenantID), claims.UserID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to list matters")
		return
	}
	respondJSON(w, http.StatusOK, rows)
}

// @Summary Replace workspace metadata on a visible matter as owner or admin
// @Tags Matters
// @Security BearerAuth
// @Accept json
// @Param tenantID path string true "Tenant ID"
// @Param matterID path string true "Matter ID"
// @Param request body contacts.SetMatterMetadataRequest true "Workspace metadata"
// @Success 204
// @Failure 400,403,404,409 {object} object{error=string}
// @Router /tenants/{tenantID}/matters/{matterID}/metadata [put]
func (h *Handlers) SetMatterMetadata(w http.ResponseWriter, r *http.Request) {
	claims, ok := matterAccessManager(w, r)
	if !ok {
		return
	}
	tenantID, matterID := chi.URLParam(r, "tenantID"), chi.URLParam(r, "matterID")
	var req contacts.SetMatterMetadataRequest
	if err := decodeJSON(r, &req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid metadata")
		return
	}
	err := h.contactsService.SetMatterMetadata(r.Context(), tenantID, h.getSchemaName(r.Context(), tenantID), matterID, claims.UserID, req.MatterMetadata, req.Expected, req.Tags)
	switch {
	case errors.Is(err, contacts.ErrMatterNotFound):
		respondError(w, http.StatusNotFound, "Matter not found")
	case errors.Is(err, contacts.ErrMatterAccessForbidden):
		respondError(w, http.StatusForbidden, "Insufficient permissions")
	case errors.Is(err, contacts.ErrMatterMetadata), errors.Is(err, contacts.ErrInvalidTags), errors.Is(err, contacts.ErrReservedTag):
		respondError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, contacts.ErrMatterReference), errors.Is(err, contacts.ErrMatterMetadataChanged):
		respondError(w, http.StatusConflict, err.Error())
	case err != nil:
		respondError(w, http.StatusInternalServerError, "Failed to update matter")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
