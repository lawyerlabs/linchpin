package main

import (
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/tenant"
)

func registerAgentMemberRoutes(r chi.Router, h *Handlers) {
	r.Group(func(r chi.Router) {
		r.Use(auth.RequireRole(tenant.RoleOwner, tenant.RoleAdmin))
		registerAgentCredentialRoutes(r, h)
		r.Get("/agent-members", h.ListAgentMembers)
		r.Post("/agent-members", h.CreateAgentMember)
		r.Patch("/agent-members/{agentID}", h.RenameAgentMember)
		r.Delete("/agent-members/{agentID}", h.RevokeAgentMember)
		r.With(auth.RequireRole(tenant.RoleOwner)).Put("/agent-members/pause", h.SetAgentsPaused)
	})
}

func agentMemberError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, tenant.ErrAgentName):
		respondError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, tenant.ErrAgentNotFound):
		respondError(w, http.StatusNotFound, err.Error())
	default:
		respondError(w, http.StatusInternalServerError, "Unable to manage workspace agents")
	}
}

// ListAgentMembers lists workspace agent members and their pause status.
// @Summary List workspace agent members
// @Tags Agents
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Success 200 {object} tenant.AgentRoster
// @Router /tenants/{tenantID}/agent-members [get]
func (h *Handlers) ListAgentMembers(w http.ResponseWriter, r *http.Request) {
	roster, err := h.agentMembers.AgentMembers(r.Context(), chi.URLParam(r, "tenantID"))
	if err != nil {
		agentMemberError(w, err)
		return
	}
	respondJSON(w, http.StatusOK, roster)
}

// CreateAgentMember adds a non-login member to this workspace.
// @Summary Create a non-login agent
// @Tags Agents
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param request body object{name=string} true "Display name"
// @Success 201 {object} tenant.AgentMember
// @Router /tenants/{tenantID}/agent-members [post]
func (h *Handlers) CreateAgentMember(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if !decodeJSONRequest(w, r, &req) {
		return
	}
	member, err := h.agentMembers.CreateAgentMember(r.Context(), chi.URLParam(r, "tenantID"), userIDFromRequest(r), req.Name)
	if err != nil {
		agentMemberError(w, err)
		return
	}
	respondJSON(w, http.StatusCreated, member)
}

// RenameAgentMember changes a workspace agent's display name.
// @Summary Rename a workspace agent
// @Tags Agents
// @Accept json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param agentID path string true "Agent ID"
// @Param request body object{name=string} true "Display name"
// @Success 200 {object} tenant.AgentMember
// @Router /tenants/{tenantID}/agent-members/{agentID} [patch]
func (h *Handlers) RenameAgentMember(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if !decodeJSONRequest(w, r, &req) {
		return
	}
	id := chi.URLParam(r, "agentID")
	if _, err := uuid.Parse(id); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid agent ID")
		return
	}
	err := h.agentMembers.RenameAgentMember(r.Context(), chi.URLParam(r, "tenantID"), userIDFromRequest(r), id, req.Name)
	if err != nil {
		agentMemberError(w, err)
		return
	}
	respondJSON(w, http.StatusOK, tenant.AgentMember{ID: id, Name: strings.TrimSpace(req.Name)})
}

// RevokeAgentMember deactivates an agent while preserving its identity for task history.
// @Summary Revoke a workspace agent
// @Tags Agents
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param agentID path string true "Agent ID"
// @Success 204 "Revoked"
// @Router /tenants/{tenantID}/agent-members/{agentID} [delete]
func (h *Handlers) RevokeAgentMember(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "agentID")
	if _, err := uuid.Parse(id); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid agent ID")
		return
	}
	err := h.agentMembers.RevokeAgentMember(r.Context(), chi.URLParam(r, "tenantID"), userIDFromRequest(r), id)
	if err != nil {
		agentMemberError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SetAgentsPaused changes the workspace-wide agent pause switch.
// @Summary Pause or resume workspace agents (owner only)
// @Tags Agents
// @Accept json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param request body object{paused=bool} true "Whether agents are paused"
// @Success 200 {object} object{paused=bool}
// @Router /tenants/{tenantID}/agent-members/pause [put]
func (h *Handlers) SetAgentsPaused(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Paused *bool `json:"paused"`
	}
	if !decodeJSONRequest(w, r, &req) {
		return
	}
	if req.Paused == nil {
		respondError(w, http.StatusBadRequest, "paused is required")
		return
	}
	err := h.agentMembers.SetAgentsPaused(r.Context(), chi.URLParam(r, "tenantID"), userIDFromRequest(r), *req.Paused)
	if err != nil {
		agentMemberError(w, err)
		return
	}
	respondJSON(w, http.StatusOK, map[string]bool{"paused": *req.Paused})
}
