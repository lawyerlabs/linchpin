package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/lawyerlabs/linchpin/internal/ai"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/credentials"
	"github.com/lawyerlabs/linchpin/internal/tenant"
)

// maxAgentModelRequestBytes bounds an assignment request body.
const maxAgentModelRequestBytes = 4 << 10

// providerTestTimeout bounds the model-list call made when an admin tests a provider.
const providerTestTimeout = 15 * time.Second

type agentModelResponse struct {
	AgentID   string    `json:"agent_id"`
	Provider  string    `json:"provider"`
	Model     string    `json:"model"`
	UpdatedAt time.Time `json:"updated_at"`
}

// respondAssignmentError maps assignment and resolve errors without echoing provider details.
func respondAssignmentError(w http.ResponseWriter, err error, fallback string) {
	switch {
	case errors.Is(err, credentials.ErrNotFound):
		respondError(w, http.StatusNotFound, "No model is assigned to this agent")
	case errors.Is(err, credentials.ErrUnknownProvider):
		respondError(w, http.StatusNotFound, "Unknown provider")
	case errors.Is(err, credentials.ErrProviderNotConfigured), errors.Is(err, credentials.ErrNotAcknowledged), errors.Is(err, credentials.ErrNotConfigured):
		respondError(w, http.StatusConflict, "The provider is not configured or not approved for this workspace")
	default:
		respondCredentialError(w, err, fallback)
	}
}

// ListAgentModels lists the provider and model each chat agent uses.
// @Summary List agent model assignments
// @Tags Provider keys
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Success 200 {array} agentModelResponse
// @Failure 403 {object} object{error=string}
// @Failure 503 {object} object{error=string}
// @Router /tenants/{tenantID}/agent-models [get]
func (h *Handlers) ListAgentModels(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.authorizeCredentialAdmin(w, r); !ok {
		return
	}
	rows, err := h.credentialService.Assignments(r.Context(), chi.URLParam(r, "tenantID"))
	if err != nil {
		respondCredentialError(w, err, "Failed to list agent models")
		return
	}
	out := make([]agentModelResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, agentModelResponse{AgentID: row.AgentID, Provider: row.Provider, Model: row.Model, UpdatedAt: row.UpdatedAt})
	}
	respondJSON(w, http.StatusOK, out)
}

// PutAgentModel assigns a configured AI provider entry and model to a chat agent.
// @Summary Assign a provider and model to a chat agent
// @Tags Provider keys
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param agentID path string true "Agent ID"
// @Param request body object{provider=string,model=string} true "Assignment"
// @Success 200 {object} agentModelResponse
// @Failure 400 {object} object{error=string}
// @Failure 403 {object} object{error=string}
// @Failure 404 {object} object{error=string}
// @Router /tenants/{tenantID}/agent-models/{agentID} [put]
func (h *Handlers) PutAgentModel(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.authorizeCredentialAdmin(w, r)
	if !ok {
		return
	}
	agentID := chi.URLParam(r, "agentID")
	if !ai.KnownProfile(agentID) {
		respondError(w, http.StatusNotFound, "Unknown agent")
		return
	}
	var req struct {
		Provider string `json:"provider"`
		Model    string `json:"model"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxAgentModelRequestBytes)
	if err := decodeJSON(r, &req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	tenantID := chi.URLParam(r, "tenantID")
	metadata := map[string]string{"provider": req.Provider, "model": req.Model}
	if err := h.changeAgentModel(r, claims, tenant.AuditActionAgentModelAssigned, agentID, metadata, func(ctx context.Context) error {
		return h.credentialService.Assign(ctx, tenantID, claims.UserID, agentID, req.Provider, req.Model)
	}); err != nil {
		respondAssignmentError(w, err, "Failed to assign model")
		return
	}
	row, err := h.credentialService.Assignment(r.Context(), tenantID, agentID)
	if err != nil {
		respondAssignmentError(w, err, "Failed to read agent model")
		return
	}
	respondJSON(w, http.StatusOK, agentModelResponse{AgentID: row.AgentID, Provider: row.Provider, Model: row.Model, UpdatedAt: row.UpdatedAt})
}

// DeleteAgentModel removes a chat agent's provider and model assignment.
// @Summary Remove a chat agent's model assignment
// @Tags Provider keys
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param agentID path string true "Agent ID"
// @Success 200 {object} object{status=string}
// @Failure 403 {object} object{error=string}
// @Failure 404 {object} object{error=string}
// @Router /tenants/{tenantID}/agent-models/{agentID} [delete]
func (h *Handlers) DeleteAgentModel(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.authorizeCredentialAdmin(w, r)
	if !ok {
		return
	}
	tenantID := chi.URLParam(r, "tenantID")
	agentID := chi.URLParam(r, "agentID")
	if err := h.changeAgentModel(r, claims, tenant.AuditActionAgentModelRemoved, agentID, nil, func(ctx context.Context) error {
		return h.credentialService.Unassign(ctx, tenantID, agentID)
	}); err != nil {
		respondAssignmentError(w, err, "Failed to remove agent model")
		return
	}
	respondJSON(w, http.StatusOK, map[string]string{"status": "removed"})
}

// TestCredentials checks that a stored AI provider accepts the workspace's key by listing its models.
// @Summary Test an AI provider
// @Description Lists the provider's models with the stored key. Upstream responses are not returned.
// @Tags Provider keys
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param provider path string true "AI provider ID"
// @Success 200 {object} object{ok=bool,models=[]string}
// @Failure 400 {object} object{error=string}
// @Failure 403 {object} object{error=string}
// @Failure 409 {object} object{error=string}
// @Failure 502 {object} object{error=string}
// @Router /tenants/{tenantID}/credentials/{provider}/test [post]
func (h *Handlers) TestCredentials(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.authorizeCredentialAdmin(w, r)
	if !ok {
		return
	}
	provider := chi.URLParam(r, "provider")
	if !credentials.IsAIProvider(provider) {
		respondError(w, http.StatusBadRequest, "Only AI providers can be tested")
		return
	}
	tenantID := chi.URLParam(r, "tenantID")
	if !h.aiAllowed(r.Context(), tenantID) {
		respondAIOff(w)
		return
	}
	values, err := h.credentialService.Resolve(r.Context(), credentials.Call{TenantID: tenantID, UserID: claims.UserID, Provider: provider, Feature: "provider_test"})
	if err != nil {
		respondAssignmentError(w, err, "Failed to test provider")
		return
	}
	client, err := ai.NewWorkspaceClient(values[credentials.FieldBaseURL], values[credentials.FieldAPIKey], values[credentials.FieldModel], os.Getenv("AI_TRUSTED_PROVIDER_URL"))
	if err != nil {
		respondError(w, http.StatusConflict, "The provider address is not allowed")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), providerTestTimeout)
	defer cancel()
	models, err := client.Models(ctx)
	if err != nil {
		respondError(w, http.StatusBadGateway, "The provider did not accept the request")
		return
	}
	respondJSON(w, http.StatusOK, map[string]any{"ok": true, "models": models})
}

func (h *Handlers) changeAgentModel(r *http.Request, claims *auth.Claims, action, agentID string, metadata map[string]string, write func(context.Context) error) error {
	tenantID := chi.URLParam(r, "tenantID")
	return h.credentialService.InTransaction(r.Context(), func(ctx context.Context) error {
		if err := write(ctx); err != nil {
			return err
		}
		return h.tenantService.RecordTenantAuditEvent(ctx, &tenant.TenantAuditEvent{
			TenantID: tenantID, ActorUserID: claims.UserID, Action: action,
			TargetType: tenant.AuditTargetAgent, TargetID: agentID, Metadata: metadata,
		})
	})
}
