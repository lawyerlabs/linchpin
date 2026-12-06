package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lawyerlabs/linchpin/internal/ai"
	"github.com/lawyerlabs/linchpin/internal/credentials"
	"github.com/lawyerlabs/linchpin/internal/tasks"
)

type generatedAgentDraft struct {
	Body       string   `json:"body"`
	SourceRefs []string `json:"source_refs"`
}

func workspaceDraftResolver(store *credentials.Service) func(context.Context, tasks.Scope) (ai.DraftProvider, error) {
	return func(ctx context.Context, s tasks.Scope) (ai.DraftProvider, error) {
		values, err := store.Resolve(ctx, credentials.Call{TenantID: s.Tenant, UserID: s.Actor, Provider: credentials.ProviderAI, Feature: "agent_draft"})
		if err != nil {
			return nil, err
		}
		return ai.NewWorkspaceDraftProvider(values[credentials.FieldBaseURL], values[credentials.FieldAPIKey], values[credentials.FieldModel], os.Getenv("AI_TRUSTED_PROVIDER_URL"))
	}
}

// @Summary Generate a draft through the workspace provider using the assigned task and accessible files
// @Tags Tasks
// @Security BearerAuth
// @Param taskID path string true "Bound task ID"
// @Success 200 {object} generatedAgentDraft
// @Router /agent-work/{taskID}/generate-draft [post]
func (h *Handlers) generateAgentDraft(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if h.agentDraftProvider == nil {
		respondError(w, 503, "Workspace provider unavailable")
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(aiChatWriteWindow + time.Second))
	ctx := r.Context()
	scope := h.agentWorkScope(r)
	if !h.aiAllowed(ctx, scope.Tenant) {
		respondAIOff(w)
		return
	}
	work, err := h.taskRepo.AgentWork(ctx, scope, chi.URLParam(r, "taskID"))
	if err != nil {
		agentWorkError(w, err)
		return
	}
	const maxFiles = 64
	const maxBytes = 8 << 20
	if len(work.Documents) > maxFiles {
		respondError(w, 413, "Too many attached files for drafting")
		return
	}
	input := ai.DraftInput{Task: work.Task.Title, Description: work.Task.Description, Matter: work.Matter.Name, Client: work.Client.Name}
	firm, err := h.tenantService.GetTenant(ctx, scope.Tenant)
	if err != nil {
		respondError(w, 500, "Unable to read firm settings")
		return
	}
	input.Practice = firm.Settings.PracticeDescription
	result := generatedAgentDraft{SourceRefs: []string{}}
	remaining := int64(maxBytes)
	for _, doc := range work.Documents {
		if doc.FileSize > remaining {
			respondError(w, 413, "Attached files exceed the draft size limit")
			return
		}
		info, reader, err := h.taskRepo.OpenAgentDocument(ctx, scope, work.Task.ID, doc.ID, h.agentDocumentStore)
		if err != nil {
			agentWorkError(w, err)
			return
		}
		data, err := io.ReadAll(io.LimitReader(reader, remaining+1))
		closeErr := reader.Close()
		if err != nil || closeErr != nil {
			respondError(w, 500, "Unable to read attached file")
			return
		}
		if int64(len(data)) > remaining {
			respondError(w, 413, "Attached files exceed the draft size limit")
			return
		}
		remaining -= int64(len(data))
		input.Files = append(input.Files, ai.DraftFile{ID: info.ID, Name: info.FileName, ContentType: info.ContentType, Data: data})
		result.SourceRefs = append(result.SourceRefs, "document:"+info.ID)
	}
	draft, err := h.taskRepo.ReserveAgentDraft(ctx, scope, work)
	if errors.Is(err, tasks.ErrDraftAttempts) {
		respondError(w, 409, "Draft generation limit reached")
		return
	}
	if err != nil {
		agentWorkError(w, err)
		return
	}
	input.Instructions, input.PreviousDraft, input.ReviewFeedback = draft.Instructions, draft.PreviousDraft, draft.ReviewFeedback
	provider, err := h.agentDraftProvider(ctx, scope)
	if err != nil {
		respondError(w, 503, "Workspace provider configuration or acknowledgement unavailable")
		return
	}
	result.Body, err = provider.Generate(ctx, input)
	if err != nil {
		respondError(w, 502, "Workspace provider could not generate the draft")
		return
	}
	// A pause or reassignment during the model call also revokes access to the result.
	current, err := h.taskRepo.AgentWork(ctx, scope, work.Task.ID)
	if err != nil {
		agentWorkError(w, err)
		return
	}
	visible := make(map[string]bool, len(current.Documents))
	for _, doc := range current.Documents {
		visible[doc.ID] = true
	}
	for _, doc := range work.Documents {
		if !visible[doc.ID] {
			agentWorkError(w, tasks.ErrForbidden)
			return
		}
	}
	if current.DraftVersion != work.DraftVersion {
		agentWorkError(w, tasks.ErrReviewConflict)
		return
	}
	respondJSON(w, 200, result)
}
