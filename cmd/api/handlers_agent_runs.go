package main

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/tasks"
)

func registerAgentCredentialRoutes(r chi.Router, h *Handlers) {
	r.Get("/agent-members/{agentID}/runner-credentials", h.listRunnerCredentials)
	r.Post("/agent-members/{agentID}/runner-credentials", h.issueRunnerCredential)
	r.Delete("/agent-members/{agentID}/runner-credentials/{credentialID}", h.revokeRunnerCredential)
	r.Get("/agent-members/{agentID}/runs", h.recentAgentRuns)
}
func registerAgentRunnerRoutes(r chi.Router, h *Handlers) {
	r.Post("/agent-runs/claim", h.claimAgentRun)
	r.Patch("/agent-runs/{runID}", h.reportAgentRun)
}

func adminAgentScope(w http.ResponseWriter, r *http.Request) (tasks.Scope, string, bool) {
	agent := chi.URLParam(r, "agentID")
	if uuid.Validate(agent) != nil {
		respondError(w, http.StatusBadRequest, "Invalid agent ID")
		return tasks.Scope{}, "", false
	}
	return tasks.Scope{Tenant: chi.URLParam(r, "tenantID"), Actor: userIDFromRequest(r)}, agent, true
}

// @Summary List an agent's runner credentials
// @Tags Agents
// @Security BearerAuth
// @Param tenantID path string true "Workspace ID"
// @Param agentID path string true "Agent ID"
// @Success 200 {array} tasks.RunnerCredential
// @Router /tenants/{tenantID}/agent-members/{agentID}/runner-credentials [get]
func (h *Handlers) listRunnerCredentials(w http.ResponseWriter, r *http.Request) {
	s, a, ok := adminAgentScope(w, r)
	if !ok {
		return
	}
	items, err := h.taskRepo.RunnerCredentials(r.Context(), s, a)
	if err != nil {
		agentWorkError(w, err)
		return
	}
	respondJSON(w, http.StatusOK, items)
}

// @Summary Issue a runner credential valid for 90 days
// @Tags Agents
// @Security BearerAuth
// @Param tenantID path string true "Workspace ID"
// @Param agentID path string true "Agent ID"
// @Success 201 {object} tasks.RunnerCredential
// @Router /tenants/{tenantID}/agent-members/{agentID}/runner-credentials [post]
func (h *Handlers) issueRunnerCredential(w http.ResponseWriter, r *http.Request) {
	s, a, ok := adminAgentScope(w, r)
	if !ok {
		return
	}
	c, err := h.taskRepo.IssueRunner(r.Context(), s, a)
	if err != nil {
		agentWorkError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	respondJSON(w, http.StatusCreated, c)
}

// @Summary Revoke a runner credential and cancel its active runs
// @Tags Agents
// @Security BearerAuth
// @Param tenantID path string true "Workspace ID"
// @Param agentID path string true "Agent ID"
// @Param credentialID path string true "Runner credential ID"
// @Success 204 "Revoked"
// @Router /tenants/{tenantID}/agent-members/{agentID}/runner-credentials/{credentialID} [delete]
func (h *Handlers) revokeRunnerCredential(w http.ResponseWriter, r *http.Request) {
	s, a, ok := adminAgentScope(w, r)
	if !ok {
		return
	}
	id := chi.URLParam(r, "credentialID")
	if uuid.Validate(id) != nil {
		respondError(w, http.StatusBadRequest, "Invalid credential ID")
		return
	}
	if err := h.taskRepo.RevokeRunner(r.Context(), s, a, id); err != nil {
		agentWorkError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// @Summary List recent agent runs, newest first
// @Tags Agents
// @Security BearerAuth
// @Param tenantID path string true "Workspace ID"
// @Param agentID path string true "Agent ID"
// @Success 200 {array} tasks.RunStatus
// @Router /tenants/{tenantID}/agent-members/{agentID}/runs [get]
func (h *Handlers) recentAgentRuns(w http.ResponseWriter, r *http.Request) {
	s, a, ok := adminAgentScope(w, r)
	if !ok {
		return
	}
	s.Schema = h.getSchemaName(r.Context(), s.Tenant)
	items, err := h.taskRepo.RecentAgentRuns(r.Context(), s, a)
	if err != nil {
		agentWorkError(w, err)
		return
	}
	respondJSON(w, http.StatusOK, items)
}

// @Summary Claim the next run assigned to this runner's agent
// @Tags Agents
// @Security BearerAuth
// @Success 200 {object} tasks.RunClaim
// @Success 204 "No work, poll in 30 seconds"
// @Router /agent-runs/claim [post]
func (h *Handlers) claimAgentRun(w http.ResponseWriter, r *http.Request) {
	c, _ := auth.GetClaims(r.Context())
	claim, err := h.taskRepo.ClaimAgentRun(r.Context(), h.agentWorkScope(r), c.ID)
	if err != nil {
		agentWorkError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if claim == nil {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	respondJSON(w, http.StatusOK, claim)
}

type agentRunReport struct {
	Status   string  `json:"status"`
	Progress *string `json:"progress"`
}

// @Summary Send a heartbeat, progress, or terminal result using the claiming runner credential
// @Tags Agents
// @Security BearerAuth
// @Param runID path string true "Claimed run ID"
// @Param request body agentRunReport true "Status and progress, or an empty object for heartbeat"
// @Success 204 "Recorded"
// @Router /agent-runs/{runID} [patch]
func (h *Handlers) reportAgentRun(w http.ResponseWriter, r *http.Request) {
	c, _ := auth.GetClaims(r.Context())
	id := chi.URLParam(r, "runID")
	if uuid.Validate(id) != nil {
		respondError(w, http.StatusBadRequest, "Invalid run ID")
		return
	}
	var body agentRunReport
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if !decodeJSONRequest(w, r, &body) {
		return
	}
	if err := h.taskRepo.ReportAgentRun(r.Context(), h.agentWorkScope(r), c.ID, id, body.Status, body.Progress); err != nil {
		agentWorkError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
