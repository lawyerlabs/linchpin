package main

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lawyerlabs/linchpin/internal/ai"
	"github.com/lawyerlabs/linchpin/internal/auth"
)

// @Summary List the signed-in user's saved conversations
// @Tags AI
// @Security BearerAuth
// @Param tenantID path string true "Workspace"
// @Success 200 {array} ai.Conversation
// @Router /tenants/{tenantID}/ai/conversations [get]
func (h *Handlers) ListChatHistory(w http.ResponseWriter, r *http.Request) {
	h.chatHistoryRequest(w, r)
}

// @Summary Read a saved conversation
// @Tags AI
// @Security BearerAuth
// @Param tenantID path string true "Workspace"
// @Param conversationID path string true "Conversation"
// @Success 200 {array} ai.Message
// @Router /tenants/{tenantID}/ai/conversations/{conversationID} [get]
func (h *Handlers) GetChatHistory(w http.ResponseWriter, r *http.Request) { h.chatHistoryRequest(w, r) }

// @Summary Delete a saved conversation
// @Tags AI
// @Security BearerAuth
// @Param tenantID path string true "Workspace"
// @Param conversationID path string true "Conversation"
// @Success 200 {object} object{success=bool}
// @Router /tenants/{tenantID}/ai/conversations/{conversationID} [delete]
func (h *Handlers) DeleteChatHistory(w http.ResponseWriter, r *http.Request) {
	h.chatHistoryRequest(w, r)
}

func (h *Handlers) chatHistoryRequest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	claims, ok := auth.GetClaims(r.Context())
	workspace := chi.URLParam(r, "tenantID")
	if !ok || claims.TokenKind != auth.TokenKindAccessToken || claims.UserID == "" || claims.TenantID != workspace || demoPublic() {
		respondError(w, 403, "Private chat history requires a personal workspace session")
		return
	}
	if h.chatHistory == nil {
		respondError(w, 503, "Chat history unavailable")
		return
	}
	id := chi.URLParam(r, "conversationID")
	if id != "" {
		if _, err := uuid.Parse(id); err != nil {
			respondError(w, 404, "Conversation unavailable")
			return
		}
	}
	var data any
	var err error
	var agents []string
	for _, profile := range ai.Profiles {
		agents = append(agents, profile.ID)
	}
	switch {
	case r.Method == http.MethodDelete:
		// nil: the user may delete their own conversation under any agent, including retired ones.
		_, err = h.chatHistory.Delete(r.Context(), workspace, claims.UserID, id, nil)
		data = map[string]bool{"success": true}
	case id != "":
		data, err = h.chatHistory.Messages(r.Context(), workspace, claims.UserID, id, agents)
	default:
		data, err = h.chatHistory.List(r.Context(), workspace, claims.UserID, agents)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		respondError(w, 404, "Conversation unavailable")
		return
	}
	if err != nil {
		respondError(w, 500, "Could not access chat history")
		return
	}
	respondJSON(w, 200, data)
}
