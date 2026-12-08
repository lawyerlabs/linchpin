package assistant

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
)

// historyAgents are the module's agents whose saved conversations it lists. The Guide's stay core.
var historyAgents = []string{matterAgent, feedbackAgent}

type conversationJSON struct {
	ID        string    `json:"id"`
	Agent     string    `json:"agent"`
	Title     string    `json:"title"`
	UpdatedAt time.Time `json:"updated_at"`
}

type messageJSON struct {
	Role        string           `json:"role"`
	Content     string           `json:"content,omitempty"`
	Attachments []attachmentJSON `json:"attachments,omitempty"`
}

func listConversations(ai moduleapi.AIServices, w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	rows, err := ai.ChatHistory().List(r.Context(), historyAgents)
	if err != nil {
		respondHostError(w, err)
		return
	}
	out := make([]conversationJSON, 0, len(rows))
	for _, c := range rows {
		out = append(out, conversationJSON{c.ID, c.Agent, c.Title, c.UpdatedAt})
	}
	respondJSON(w, http.StatusOK, out)
}

func getConversation(ai moduleapi.AIServices, w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, ok := conversationID(w, r)
	if !ok {
		return
	}
	rows, err := ai.ChatHistory().Messages(r.Context(), id, historyAgents)
	if err != nil {
		respondHistoryError(w, err)
		return
	}
	out := make([]messageJSON, 0, len(rows))
	for _, m := range rows {
		msg := messageJSON{Role: m.Role, Content: m.Content}
		for _, a := range m.Attachments {
			msg.Attachments = append(msg.Attachments, attachmentJSON{Type: a.Type, ID: a.ID})
		}
		out = append(out, msg)
	}
	respondJSON(w, http.StatusOK, out)
}

func deleteConversation(ai moduleapi.AIServices, w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, ok := conversationID(w, r)
	if !ok {
		return
	}
	// historyAgents, never nil: the host then deletes only the module's own conversations.
	if err := ai.ChatHistory().Delete(r.Context(), id, historyAgents); err != nil {
		respondHistoryError(w, err)
		return
	}
	respondJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// conversationID reads the {id} route param. r.PathValue works only because chi >= 5.0.12
// calls SetPathValue when it routes (core uses v5.5.0, mux.go:485-488).
func conversationID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if uuid.Validate(id) != nil {
		respondError(w, http.StatusNotFound, "Conversation unavailable")
		return "", false
	}
	return id, true
}

func respondJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func respondError(w http.ResponseWriter, status int, msg string) {
	respondJSON(w, status, map[string]string{"error": msg})
}

// respondHistoryError maps a missing or agent-filtered conversation to 404, like core.
func respondHistoryError(w http.ResponseWriter, err error) {
	if errors.Is(err, moduleapi.ErrNotFound) {
		respondError(w, http.StatusNotFound, "Conversation unavailable")
		return
	}
	respondHostError(w, err)
}

// respondHostError maps host sentinels to core's statuses with fixed messages. It never
// echoes host or provider error text; anything unrecognized is 503.
func respondHostError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, moduleapi.ErrNotFound):
		respondError(w, http.StatusNotFound, "Not found")
	case errors.Is(err, moduleapi.ErrInvalid):
		respondError(w, http.StatusBadRequest, "Invalid request")
	case errors.Is(err, moduleapi.ErrFinanceSharingOff):
		respondError(w, http.StatusForbidden, "Finance Assistant provider sharing is turned off")
	case errors.Is(err, moduleapi.ErrAIOff):
		respondError(w, http.StatusForbidden, "AI is turned off for this workspace")
	case errors.Is(err, moduleapi.ErrSessionRequired), errors.Is(err, moduleapi.ErrWorkspaceRequired):
		respondError(w, http.StatusForbidden, "A signed-in workspace session is required")
	default:
		respondError(w, http.StatusServiceUnavailable, "The assistant is unavailable")
	}
}
