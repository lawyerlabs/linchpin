package main

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/credentials"
	"github.com/lawyerlabs/linchpin/internal/tenant"
)

// maxCredentialRequestBytes bounds a provider-key request body.
const maxCredentialRequestBytes = 64 << 10

// authorizeCredentialAdmin allows owners and admins on an interactive session, and only when
// the operator has configured the credential store.
func (h *Handlers) authorizeCredentialAdmin(w http.ResponseWriter, r *http.Request) (*auth.Claims, bool) {
	claims, ok := auth.GetClaims(r.Context())
	if !ok {
		respondError(w, http.StatusUnauthorized, "Not authenticated")
		return nil, false
	}
	if claims.TokenKind == auth.TokenKindAPIToken {
		respondError(w, http.StatusForbidden, "API tokens cannot manage provider keys; sign in instead")
		return nil, false
	}
	if !auth.CanManageSettings(claims.Role) {
		respondError(w, http.StatusForbidden, "Only workspace owners and admins can manage provider keys")
		return nil, false
	}
	if !h.credentialService.Configured() {
		respondError(w, http.StatusServiceUnavailable, credentials.ErrNotConfigured.Error()+": the operator must set "+credentials.EnvMasterKey)
		return nil, false
	}
	return claims, true
}

// respondCredentialError maps service errors without ever echoing submitted values.
func respondCredentialError(w http.ResponseWriter, err error, fallback string) {
	var validation *credentials.ValidationError
	switch {
	case errors.As(err, &validation):
		respondError(w, http.StatusBadRequest, validation.Message)
	case errors.Is(err, credentials.ErrUnknownProvider):
		respondError(w, http.StatusNotFound, "Unknown provider")
	case errors.Is(err, credentials.ErrNotFound):
		respondError(w, http.StatusNotFound, "Nothing stored for this provider")
	case errors.Is(err, credentials.ErrProviderAssigned):
		respondError(w, http.StatusConflict, "Unassign agents using this provider first")
	default:
		respondError(w, http.StatusInternalServerError, fallback)
	}
}

// ListCredentials describes the workspace's providers and stored keys without secret values.
// @Summary List provider keys
// @Description List providers and stored credential metadata. Secret values are never returned. Requires owner or admin on an interactive session.
// @Tags Provider keys
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Success 200 {array} credentials.ProviderStatus
// @Failure 403 {object} object{error=string}
// @Failure 503 {object} object{error=string}
// @Router /tenants/{tenantID}/credentials [get]
func (h *Handlers) ListCredentials(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.authorizeCredentialAdmin(w, r); !ok {
		return
	}
	statuses, err := h.credentialService.List(r.Context(), chi.URLParam(r, "tenantID"))
	if err != nil {
		respondCredentialError(w, err, "Failed to list provider keys")
		return
	}
	respondJSON(w, http.StatusOK, statuses)
}

// PutCredentials stores or replaces some of a provider's fields.
// @Summary Save provider keys
// @Description Store or replace provider fields. Fields left out keep their values. Requires owner or admin on an interactive session.
// @Tags Provider keys
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param provider path string true "Provider ID"
// @Param request body object{values=map[string]string} true "Field values"
// @Success 200 {object} object{status=string}
// @Failure 400 {object} object{error=string}
// @Failure 403 {object} object{error=string}
// @Failure 404 {object} object{error=string}
// @Router /tenants/{tenantID}/credentials/{provider} [put]
func (h *Handlers) PutCredentials(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.authorizeCredentialAdmin(w, r)
	if !ok {
		return
	}
	var req struct {
		Values map[string]string `json:"values"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxCredentialRequestBytes)
	if !decodeJSONRequest(w, r, &req) {
		return
	}
	provider := chi.URLParam(r, "provider")
	fields := make([]string, 0, len(req.Values))
	for name := range req.Values {
		fields = append(fields, name)
	}
	sort.Strings(fields)
	if err := h.changeProvider(r, claims, tenant.AuditActionProviderKeysUpdated, provider, map[string]string{"fields": strings.Join(fields, ",")}, func(ctx context.Context, tenantID string) error {
		return h.credentialService.Put(ctx, tenantID, claims.UserID, provider, req.Values)
	}); err != nil {
		respondCredentialError(w, err, "Failed to save provider keys")
		return
	}
	respondJSON(w, http.StatusOK, map[string]string{"status": "saved"})
}

// DeleteCredentials removes every stored field of a provider.
// @Summary Remove provider keys
// @Tags Provider keys
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param provider path string true "Provider ID"
// @Success 200 {object} object{status=string}
// @Failure 403 {object} object{error=string}
// @Failure 404 {object} object{error=string}
// @Router /tenants/{tenantID}/credentials/{provider} [delete]
func (h *Handlers) DeleteCredentials(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.authorizeCredentialAdmin(w, r)
	if !ok {
		return
	}
	provider := chi.URLParam(r, "provider")
	if err := h.changeProvider(r, claims, tenant.AuditActionProviderKeysRemoved, provider, nil, func(ctx context.Context, tenantID string) error {
		return h.credentialService.Delete(ctx, tenantID, provider)
	}); err != nil {
		respondCredentialError(w, err, "Failed to remove provider keys")
		return
	}
	respondJSON(w, http.StatusOK, map[string]string{"status": "removed"})
}

// AcknowledgeProvider records consent to send workspace data to a provider.
// @Summary Acknowledge provider data sharing
// @Tags Provider keys
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param provider path string true "Provider ID"
// @Success 200 {object} object{status=string}
// @Failure 403 {object} object{error=string}
// @Failure 404 {object} object{error=string}
// @Router /tenants/{tenantID}/credentials/{provider}/acknowledgement [put]
func (h *Handlers) AcknowledgeProvider(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.authorizeCredentialAdmin(w, r)
	if !ok {
		return
	}
	provider := chi.URLParam(r, "provider")
	if err := h.changeProvider(r, claims, tenant.AuditActionProviderAcknowledged, provider, nil, func(ctx context.Context, tenantID string) error {
		return h.credentialService.Acknowledge(ctx, tenantID, claims.UserID, provider)
	}); err != nil {
		respondCredentialError(w, err, "Failed to record acknowledgement")
		return
	}
	respondJSON(w, http.StatusOK, map[string]string{"status": "acknowledged"})
}

// WithdrawProviderAcknowledgement stops credentials for a provider from being used.
// @Summary Withdraw provider data-sharing acknowledgement
// @Tags Provider keys
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param provider path string true "Provider ID"
// @Success 200 {object} object{status=string}
// @Failure 403 {object} object{error=string}
// @Failure 404 {object} object{error=string}
// @Router /tenants/{tenantID}/credentials/{provider}/acknowledgement [delete]
func (h *Handlers) WithdrawProviderAcknowledgement(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.authorizeCredentialAdmin(w, r)
	if !ok {
		return
	}
	provider := chi.URLParam(r, "provider")
	if err := h.changeProvider(r, claims, tenant.AuditActionProviderAcknowledgementWithdrawn, provider, nil, func(ctx context.Context, tenantID string) error {
		return h.credentialService.WithdrawAcknowledgement(ctx, tenantID, provider)
	}); err != nil {
		respondCredentialError(w, err, "Failed to withdraw acknowledgement")
		return
	}
	respondJSON(w, http.StatusOK, map[string]string{"status": "withdrawn"})
}

func (h *Handlers) changeProvider(r *http.Request, claims *auth.Claims, action, provider string, metadata map[string]string, write func(context.Context, string) error) error {
	tenantID := chi.URLParam(r, "tenantID")
	return h.credentialService.InTransaction(r.Context(), func(ctx context.Context) error {
		if err := write(ctx, tenantID); err != nil {
			return err
		}
		return h.tenantService.RecordTenantAuditEvent(ctx, &tenant.TenantAuditEvent{
			TenantID: tenantID, ActorUserID: claims.UserID, Action: action,
			TargetType: tenant.AuditTargetProvider, TargetID: provider, Metadata: metadata,
		})
	})
}
