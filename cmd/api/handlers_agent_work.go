package main

import (
	"errors"
	"io"
	"mime"
	"net/http"

	"gorm.io/gorm"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/tasks"
)

func registerAgentTaskRoutes(r chi.Router, h *Handlers) {
	r.Route("/agent-work/{taskID}", func(r chi.Router) {
		r.Use(requireBoundTask)
		r.Get("/", h.getAgentWork)
		r.Get("/documents/{documentID}", h.getAgentDocument)
		r.Post("/generate-draft", h.generateAgentDraft)
		r.Post("/drafts", h.agentSubmitDraft)
		r.Patch("/column", h.agentMove)
	})
}

func requireBoundTask(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, ok := auth.GetClaims(r.Context())
		if !ok || c.TokenKind != auth.TokenKindAgentRun || c.Role != auth.RoleAgent || c.TaskID == "" || c.TaskID != chi.URLParam(r, "taskID") {
			respondError(w, http.StatusForbidden, "Credential does not authorize this task")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *Handlers) agentWorkScope(r *http.Request) tasks.Scope {
	c, _ := auth.GetClaims(r.Context())
	return tasks.Scope{Tenant: c.TenantID, Actor: c.UserID, Schema: h.getSchemaName(r.Context(), c.TenantID)}
}

func agentWorkError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, tasks.ErrForbidden):
		respondError(w, http.StatusForbidden, "Agent access denied")
	case errors.Is(err, gorm.ErrRecordNotFound):
		respondError(w, http.StatusNotFound, "Record not found")
	case errors.Is(err, tasks.ErrInvalid):
		respondError(w, http.StatusBadRequest, "Invalid task request")
	case errors.Is(err, tasks.ErrStepTaskRequired), errors.Is(err, tasks.ErrReviewConflict):
		respondError(w, http.StatusConflict, "Task transition unavailable")
	default:
		respondError(w, http.StatusInternalServerError, "Task operation failed")
	}
}

// @Summary Read the assigned task and its matter, client and document metadata
// @Tags Tasks
// @Security BearerAuth
// @Param taskID path string true "Bound task ID"
// @Success 200 {object} tasks.AgentWork
// @Router /agent-work/{taskID} [get]
func (h *Handlers) getAgentWork(w http.ResponseWriter, r *http.Request) {
	work, err := h.taskRepo.AgentWork(r.Context(), h.agentWorkScope(r), chi.URLParam(r, "taskID"))
	if err != nil {
		agentWorkError(w, err)
		return
	}
	respondJSON(w, http.StatusOK, work)
}

// @Summary Download a file attached or shared to the assigned task or its matter
// @Tags Tasks
// @Security BearerAuth
// @Param taskID path string true "Bound task ID"
// @Param documentID path string true "Workspace file ID"
// @Success 200 {file} file
// @Router /agent-work/{taskID}/documents/{documentID} [get]
func (h *Handlers) getAgentDocument(w http.ResponseWriter, r *http.Request) {
	documentID := chi.URLParam(r, "documentID")
	if uuid.Validate(documentID) != nil {
		agentWorkError(w, tasks.ErrForbidden)
		return
	}
	doc, reader, err := h.taskRepo.OpenAgentDocument(r.Context(), h.agentWorkScope(r), chi.URLParam(r, "taskID"), documentID, h.agentDocumentStore)
	if err != nil {
		agentWorkError(w, err)
		return
	}
	defer func() { _ = reader.Close() }()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": doc.FileName}))
	if _, err = io.Copy(w, reader); err != nil {
		panic(http.ErrAbortHandler)
	}
}

type agentDraftBody struct {
	Body            string   `json:"body"`
	ExpectedVersion int      `json:"expected_version"`
	SourceRefs      []string `json:"source_refs"`
}

// @Summary Submit a draft for human review on the assigned task
// @Tags Tasks
// @Security BearerAuth
// @Param taskID path string true "Bound task ID"
// @Param request body agentDraftBody true "Versioned draft"
// @Success 201 {object} tasks.Review
// @Router /agent-work/{taskID}/drafts [post]
func (h *Handlers) agentSubmitDraft(w http.ResponseWriter, r *http.Request) {
	route := userClaimsFromRequest(r).AgentReview
	if route == nil {
		agentWorkError(w, tasks.ErrForbidden)
		return
	}
	var input agentDraftBody
	r.Body = http.MaxBytesReader(w, r.Body, 13<<20)
	if err := taskBody(r, &input); err != nil {
		agentWorkError(w, err)
		return
	}
	review, err := h.taskRepo.AgentSubmitDraft(r.Context(), h.agentWorkScope(r), chi.URLParam(r, "taskID"), tasks.DraftSubmission{ExpectedVersion: input.ExpectedVersion, Body: input.Body, SourceRefs: input.SourceRefs}, route)
	if err != nil {
		agentWorkError(w, err)
		return
	}
	respondJSON(w, http.StatusCreated, review)
}

// @Summary Move the assigned task between non-review columns
// @Tags Tasks
// @Security BearerAuth
// @Param taskID path string true "Bound task ID"
// @Param request body object{column_id=string} true "Destination column"
// @Success 204
// @Router /agent-work/{taskID}/column [patch]
func (h *Handlers) agentMove(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ColumnID string `json:"column_id"`
	}
	if err := taskBody(r, &input); err != nil {
		agentWorkError(w, err)
		return
	}
	if uuid.Validate(input.ColumnID) != nil {
		agentWorkError(w, tasks.ErrInvalid)
		return
	}
	if err := h.taskRepo.AgentMove(r.Context(), h.agentWorkScope(r), chi.URLParam(r, "taskID"), input.ColumnID, userClaimsFromRequest(r).AgentReview); err != nil {
		agentWorkError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
