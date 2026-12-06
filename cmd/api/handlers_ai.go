package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/go-chi/chi/v5"
	"github.com/lawyerlabs/linchpin/internal/ai"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/credentials"
	"github.com/lawyerlabs/linchpin/internal/tenant"
)

// AIChat handles POST /api/v1/tenants/{tenantID}/ai/chat
// @Summary AI chat
// @Description Natural-language turn for a configured workspace chat agent
// @Tags AI
// @Description Send "Accept: text/event-stream" to stream the reply as server-sent events
// @Description (delta, then done or error). Without it the reply is one JSON object.
// @Accept json
// @Produce json
// @Produce text/event-stream
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param body body ai.ChatRequest true "Chat request"
// @Success 200 {object} ai.ChatReply
// @Failure 400 {object} object{error=string}
// @Failure 403 {object} object{error=string}
// @Failure 409 {object} object{error=string}
// @Failure 413 {object} object{error=string}
// @Failure 501 {object} object{error=string}
// @Router /api/v1/tenants/{tenantID}/ai/chat [post]
func (h *Handlers) AIChat(w http.ResponseWriter, r *http.Request) {
	if h.aiAgent == nil || h.chatLLM == nil {
		respondError(w, http.StatusServiceUnavailable, "AI is unavailable: the operator must set "+credentials.EnvMasterKey)
		return
	}

	tenantID := chi.URLParam(r, "tenantID")

	claims, _ := auth.GetClaims(r.Context())

	var req ai.ChatRequest
	r.Body = http.MaxBytesReader(w, r.Body, ai.MaxRequestBytes)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			respondError(w, http.StatusRequestEntityTooLarge, "request body too large")
			return
		}
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.TenantID = tenantID
	req.Legacy = req.Agent == ""
	if claims != nil {
		req.UserID = claims.UserID
		req.TasksOnly = !tenant.GetRolePermissions(claims.Role).CanCreateEntries
	}
	if err := h.aiAgent.Validate(&req); err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	useTasks := false
	if h.tenantService != nil {
		workspace, err := h.tenantService.GetTenant(r.Context(), tenantID)
		if err != nil {
			respondError(w, http.StatusNotFound, "Workspace not found")
			return
		}
		req.SchemaName = workspace.SchemaName
		if claims == nil || (!req.Legacy && claims.TokenKind != auth.TokenKindAccessToken) {
			respondError(w, http.StatusForbidden, "Chat agents require a signed-in user")
			return
		}
		if req.Legacy {
			req.Agent = ai.MatterAssistant
		}

		roster := h.chatAgents(workspace.Settings, claims.Role, nil)
		selected := slices.IndexFunc(roster, func(agent chatAgent) bool { return agent.ID == req.Agent })
		if selected < 0 || !roster[selected].Enabled || !roster[selected].Available {
			respondError(w, http.StatusForbidden, "This agent is unavailable in this workspace")
			return
		}
		useTasks = req.Agent == ai.MatterAssistant || (req.Legacy && slices.ContainsFunc(roster, func(agent chatAgent) bool {
			return agent.ID == ai.MatterAssistant && agent.Available && agent.Enabled
		}))
	} else {
		req.SchemaName = h.getSchemaName(r.Context(), tenantID)
	}

	if req.SaveConversation || req.ConversationID != "" {
		if !req.SaveConversation || req.Legacy || req.SendFeedback || claims == nil || claims.UserID == "" || claims.TokenKind != auth.TokenKindAccessToken || demoPublic() {
			respondError(w, 403, "Private conversation unavailable")
			return
		}
		if h.chatHistory == nil {
			respondError(w, 503, "Chat history unavailable")
			return
		}
		if req.ConversationID != "" {
			if _, err := uuid.Parse(req.ConversationID); err != nil {
				respondError(w, 404, "Conversation unavailable")
				return
			}
			err := h.chatHistory.Check(r.Context(), req.TenantID, req.UserID, req.ConversationID, []string{req.Agent})
			if errors.Is(err, pgx.ErrNoRows) {
				respondError(w, 404, "Conversation expired or deleted")
				return
			}
			if err != nil {
				respondError(w, 503, "Chat history unavailable")
				return
			}
		}
	}
	if req.SendFeedback {
		h.productFeedback(w, r, &req)
		return
	}
	userID := ""
	if claims != nil {
		userID = claims.UserID
	}
	agent, err := h.chatAgentFor(r.Context(), tenantID, userID, &req)
	if err != nil {
		respondError(w, http.StatusConflict, err.Error())
		return
	}
	if useTasks && claims.TokenKind == auth.TokenKindAccessToken {
		_, bearer, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		session, err := ai.OpenTaskSession(r.Context(), h.chatTaskPort, tenantID, bearer)
		if err != nil {
			respondError(w, http.StatusServiceUnavailable, "Task tools unavailable")
			return
		}
		defer func() { _ = session.Close() }()
		req.TaskSession = session
	}
	if req.Agent == ai.MatterAssistant && req.TaskSession == nil {
		respondError(w, http.StatusForbidden, "Task chat requires a signed-in user")
		return
	}

	// Model calls may outlast the server-wide write timeout; the router's
	// request timeout still bounds the turn through r.Context().
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(aiChatWriteWindow))

	if acceptsEventStream(r) {
		h.aiChatStream(w, r, agent, &req)
		return
	}

	reply, err := agent.Chat(r.Context(), &req)
	if errors.Is(err, ai.ErrInvalidRequest) {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		respondError(w, http.StatusInternalServerError, "agent error")
		return
	}

	h.finishChat(r, &req, reply)
	respondJSON(w, http.StatusOK, reply)
}

// aiChatWriteWindow is how long an AI chat response may take to write.
const aiChatWriteWindow = 2 * time.Minute

func acceptsEventStream(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), "text/event-stream")
}

// aiChatStream answers an AI chat turn as server-sent events:
//
//	event: delta  data: {"text": "..."}             zero or more, in order
//	event: done   data: ChatReply                   final reply, ends the stream
//	event: error  data: {"message": "..."}          ends the stream
//
// Validation runs first so a rejected request still gets a plain JSON 400.
// The model call runs on the request context, so a client that disconnects
// or aborts cancels the upstream request.
func (h *Handlers) aiChatStream(w http.ResponseWriter, r *http.Request, agent *ai.Agent, req *ai.ChatRequest) {
	if err := agent.Validate(req); err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	sse := newSSEWriter(w)
	reply, err := agent.ChatStream(r.Context(), req, func(text string) error {
		return sse.event("delta", map[string]string{"text": text})
	})
	if err != nil {
		ctxErr := r.Context().Err()
		if errors.Is(ctxErr, context.Canceled) {
			return // client went away; nobody is listening
		}
		msg := "The assistant could not answer. Try again."
		if errors.Is(ctxErr, context.DeadlineExceeded) {
			msg = "The assistant took too long to answer. Try a narrower request."
		}
		_ = sse.event("error", map[string]string{"message": msg})
		return
	}
	h.finishChat(r, req, reply)
	_ = sse.event("done", reply)
}

func (h *Handlers) finishChat(r *http.Request, req *ai.ChatRequest, reply *ai.ChatReply) {
	if req.SaveConversation {
		id, err := h.chatHistory.Append(r.Context(), req, reply)
		if err != nil {
			reply.HistorySaveFailed = true
		} else {
			reply.ConversationID = id
		}
	}
	if reply.FeedbackPreview != "" {
		if claims, ok := auth.GetClaims(r.Context()); ok {
			reply.FeedbackReplyAddress = claims.Email
		}
	}
}

// sseWriter writes server-sent events and flushes each one. If the writer
// cannot flush, events still arrive, just all at once when the handler ends.
type sseWriter struct {
	w  http.ResponseWriter
	rc *http.ResponseController
}

func newSSEWriter(w http.ResponseWriter) *sseWriter {
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	s := &sseWriter{w: w, rc: http.NewResponseController(w)}
	_ = s.rc.Flush()
	return s
}

func (s *sseWriter) event(name string, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", name, b); err != nil {
		return err
	}
	if err := s.rc.Flush(); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	return nil
}

// chatAgentFor builds the agent for one chat turn from the tenant's assignment for req.Agent and
// sets the model server-side. The returned error is safe to show to the user.
func (h *Handlers) chatAgentFor(ctx context.Context, tenantID, userID string, req *ai.ChatRequest) (*ai.Agent, error) {
	llm, model, err := h.chatLLM(ctx, tenantID, userID, req.Agent)
	if err != nil {
		return nil, err
	}
	req.Model = model
	return h.aiAgent.With(llm), nil
}

// chatLLMResolver is nil when the credential store is not configured, so chat reports unavailable.
func chatLLMResolver(store *credentials.Service) func(ctx context.Context, tenantID, userID, agentID string) (ai.Chatter, string, error) {
	if !store.Configured() {
		return nil
	}
	return workspaceChatResolver(store)
}

// chatSetupError is a message safe to show the user when a turn cannot reach its provider.
type chatSetupError string

func (e chatSetupError) Error() string { return string(e) }

// workspaceChatResolver resolves the tenant's assignment for an agent to a client for the assigned
// provider. Credential resolution enforces the key and acknowledgement and writes the call audit.
func workspaceChatResolver(store *credentials.Service) func(ctx context.Context, tenantID, userID, agentID string) (ai.Chatter, string, error) {
	return func(ctx context.Context, tenantID, userID, agentID string) (ai.Chatter, string, error) {
		assignment, err := store.Assignment(ctx, tenantID, agentID)
		if errors.Is(err, credentials.ErrNotFound) {
			return nil, "", chatSetupError("No model is assigned to this agent. An admin can assign one in Settings.")
		}
		if err != nil {
			return nil, "", chatSetupError("The assigned provider is unavailable. Try again.")
		}
		values, err := store.Resolve(ctx, credentials.Call{TenantID: tenantID, UserID: userID, Provider: assignment.Provider, Feature: "chat:" + agentID})
		if err != nil {
			return nil, "", chatSetupError("The assigned provider is not configured or not approved for this workspace.")
		}
		client, err := ai.NewWorkspaceClient(values[credentials.FieldBaseURL], values[credentials.FieldAPIKey], assignment.Model, os.Getenv("AI_TRUSTED_PROVIDER_URL"))
		if err != nil {
			return nil, "", chatSetupError("The assigned provider address is not allowed")
		}
		return client, assignment.Model, nil
	}
}
