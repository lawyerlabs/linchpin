package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/lawyerlabs/linchpin/internal/contacts"
)

// Services is the subset of domain services the agent can call.
type Services struct {
	Contacts *contacts.Service
}

// ChatRequest is a single user turn sent from the frontend.
type ChatRequest struct {
	SaveConversation bool         `json:"save_conversation,omitempty"`
	ConversationID   string       `json:"conversation_id,omitempty"`
	Agent            string       `json:"agent,omitempty"`
	SendFeedback     bool         `json:"send_feedback,omitempty"`
	FeedbackID       string       `json:"feedback_id,omitempty"`
	FeedbackPage     string       `json:"feedback_page,omitempty"`
	FeedbackReply    bool         `json:"feedback_reply,omitempty"`
	Legacy           bool         `json:"-"`
	TaskSession      *TaskSession `json:"-"`
	TasksOnly        bool         `json:"-"`
	Message          string       `json:"message"`
	History          []Message    `json:"history"`      // prior turns (user+assistant pairs)
	PageContext      string       `json:"page_context"` // e.g. "matters" or "tasks"
	Attachments      []Attachment `json:"attachments,omitempty"`
	Model            string       `json:"-"` // set server-side from the agent's assignment
	TenantID         string       `json:"-"` // set from URL param by handler
	SchemaName       string       `json:"-"` // set from tenant lookup by handler
	UserID           string       `json:"-"` // set from JWT claims by handler
}

// ChatReply is returned to the frontend.
type ChatReply struct {
	ConversationID       string     `json:"conversation_id,omitempty"`
	HistorySaveFailed    bool       `json:"history_save_failed,omitempty"`
	FeedbackReplyAddress string     `json:"feedback_reply_address,omitempty"`
	FeedbackID           string     `json:"feedback_id,omitempty"`
	FeedbackPreview      string     `json:"feedback_preview,omitempty"`
	Text                 string     `json:"text"`
	Navigate             *NavAction `json:"navigate,omitempty"`
}

// NavAction tells the frontend to route to a path.
type NavAction struct {
	Path  string `json:"path"`
	Label string `json:"label"`
}

// Agent runs a bounded tool-calling loop for one chat turn.
type Agent struct {
	llm      Chatter
	services Services
	log      zerolog.Logger
}

// NewAgent creates an Agent.
func NewAgent(llm Chatter, svc Services) *Agent {
	return &Agent{llm: llm, services: svc, log: zerolog.Nop()}
}

// NewAgentWithLogger creates an Agent that emits structured audit logs.
func NewAgentWithLogger(llm Chatter, svc Services, logger zerolog.Logger) *Agent {
	return &Agent{llm: llm, services: svc, log: logger}
}

// With returns a copy of the agent that calls llm, for one chat turn.
func (a *Agent) With(llm Chatter) *Agent {
	c := *a
	c.llm = llm
	return &c
}

const systemPrompt = `You are Linchpin's assistant. Linchpin is practice management software for small law, paralegal and consulting firms.
Always work within the current tenant — never reference other tenants.
Use the available tools to answer, then summarize clearly. Use the navigate tool when appropriate to take the user to a relevant page.
Be concise. Dates are YYYY-MM-DD.`

// maxToolRounds caps how many tool-calling rounds one chat turn may run.
// Enough for lookup-then-act
// with room to recover from one tool error.
const maxToolRounds = 4

// toolLimitPrompt is sent before the final, tool-less call when the round
// limit is reached.
const toolLimitPrompt = "Tool limit reached for this turn. Do not request more tools. Summarize what you found or prepared, and tell the user what is still left to do."

// toolLimitNote is appended to the reply when the round limit is reached.
const toolLimitNote = "(This request needed more steps than I can take in one turn, so it may be incomplete. Try a narrower request or continue in a follow-up message.)"

// Validate checks a request without calling the model. Chat and ChatStream
// run it too; callers that must reject a request before committing to a
// streamed response call it first. The error wraps ErrInvalidRequest.
func (a *Agent) Validate(req *ChatRequest) error {
	return req.validate()
}

// Chat runs one agent turn: the model may call tools for up to maxToolRounds
// rounds before it must answer in text. The last navigate call wins. It returns an error wrapping
// ErrInvalidRequest when the request is rejected.
func (a *Agent) Chat(ctx context.Context, req *ChatRequest) (*ChatReply, error) {
	return a.run(ctx, req, nil)
}

// ChatStream runs the same turn as Chat and passes reply text to onDelta as
// the model produces it. Tool rounds run as usual between model calls. Text
// a model emits alongside tool calls may reach onDelta although it is not
// part of the final reply, so the returned ChatReply.Text is authoritative.
func (a *Agent) ChatStream(ctx context.Context, req *ChatRequest, onDelta DeltaFunc) (*ChatReply, error) {
	if onDelta == nil {
		onDelta = func(string) error { return nil }
	}
	return a.run(ctx, req, onDelta)
}

// run is the shared agent loop. A nil onDelta means a plain, non-streaming
// turn.
func (a *Agent) run(ctx context.Context, req *ChatRequest, onDelta DeltaFunc) (*ChatReply, error) {
	if err := a.Validate(req); err != nil {
		return nil, err
	}
	prompt, tools := req.profileTools()
	messages := []Message{{Role: "system", Content: prompt}}
	if req.Agent != ProductFeedback {
		if req.PageContext != "" {
			messages = append(messages, Message{
				Role: "system", Content: fmt.Sprintf("The user is currently on the %q page.", req.PageContext),
			})
		}
		for _, m := range req.History {
			messages = append(messages, Message{Role: m.Role, Content: withAttachments(m.Content, m.Attachments)})
		}
	}
	messages = append(messages, Message{Role: "user", Content: withAttachments(req.Message, req.Attachments)})
	if req.Agent == ProductFeedback {
		resp, err := a.complete(ctx, messages, nil, req.Model, nil)
		if err != nil {
			return nil, fmt.Errorf("llm: %w", err)
		}
		if draft, ok := strings.CutPrefix(strings.TrimSpace(resp.Content), "DRAFT\n"); ok {
			return &ChatReply{Text: "Review and edit your feedback before sending.", FeedbackPreview: strings.TrimSpace(draft), FeedbackID: uuid.NewString()}, nil
		}
		return &ChatReply{Text: resp.Content}, nil
	}

	var nav *NavAction
	matterUnresolved := false
	var matchedMatter string
	for round := 0; round < maxToolRounds; round++ {
		resp, err := a.complete(ctx, messages, tools, req.Model, onDelta)
		if err != nil {
			return nil, fmt.Errorf("llm: %w", err)
		}
		if len(resp.ToolCalls) == 0 {
			return &ChatReply{Text: resp.Content, Navigate: nav}, nil
		}

		messages = append(messages, Message{Role: "assistant", Content: resp.Content, ToolCalls: resp.ToolCalls})
		searchingThisRound := slices.ContainsFunc(resp.ToolCalls, func(call ToolCall) bool {
			return call.Function.Name == "search_matters"
		})
		for _, tc := range resp.ToolCalls {
			name := tc.Function.Name
			var result string
			var navResult *NavAction
			var dispErr error
			if !slices.ContainsFunc(tools, func(t ToolDef) bool { return t.Function.Name == name }) {
				dispErr = fmt.Errorf("tool unavailable")
			} else if req.Agent == MatterAssistant && (matterUnresolved || searchingThisRound) && slices.Contains(matterWriteTools, name) {
				dispErr = fmt.Errorf("resolve the matter before writing")
			} else if matchedMatter != "" && !targetsMatter(tc, matchedMatter) {
				dispErr = fmt.Errorf("task must belong to the matched matter")
			} else {
				result, navResult, dispErr = a.dispatch(ctx, req, tc)
				if name == "search_matters" {
					var matches []contacts.MatterSearchResult
					if dispErr != nil || json.Unmarshal([]byte(result), &matches) != nil || len(matches) != 1 ||
						(matchedMatter != "" && matchedMatter != matches[0].ID) {
						matterUnresolved = true
					} else {
						matchedMatter = matches[0].ID
					}
				}
				a.auditLog(req, name, safeRecordCount(result), dispErr)
			}
			if dispErr != nil {
				result = fmt.Sprintf("error: %v", dispErr)
			}
			if navResult != nil {
				nav = navResult
			}
			messages = append(messages, Message{
				Role:       "tool",
				ToolCallID: tc.ID,
				Content:    result,
			})
		}
	}

	// Round limit reached: one last call without tools forces a text answer.
	messages = append(messages, Message{Role: "system", Content: toolLimitPrompt})
	resp, err := a.complete(ctx, messages, nil, req.Model, onDelta)
	if err != nil {
		return nil, fmt.Errorf("llm final: %w", err)
	}
	text := strings.TrimSpace(resp.Content)
	suffix := toolLimitNote
	if text != "" {
		suffix = "\n\n" + toolLimitNote
	}
	if onDelta != nil {
		if err := onDelta(suffix); err != nil {
			return nil, err
		}
	}
	return &ChatReply{Text: text + suffix, Navigate: nav}, nil
}

func targetsMatter(call ToolCall, matterID string) bool {
	if call.Function.Name != "create_task" && call.Function.Name != "apply_task_template" {
		return true
	}
	var args struct {
		MatterID string `json:"matter_id"`
	}
	return json.Unmarshal([]byte(call.Function.Arguments), &args) == nil && args.MatterID == matterID
}

// complete makes one model call. With onDelta set it streams through a
// StreamChatter, or forwards a plain Chatter's text reply as one delta.
func (a *Agent) complete(ctx context.Context, messages []Message, tools []ToolDef, model string, onDelta DeltaFunc) (*Response, error) {
	if onDelta == nil {
		return a.llm.Chat(ctx, messages, tools, model)
	}
	if s, ok := a.llm.(StreamChatter); ok {
		return s.ChatStream(ctx, messages, tools, model, onDelta)
	}
	resp, err := a.llm.Chat(ctx, messages, tools, model)
	if err != nil {
		return nil, err
	}
	if len(resp.ToolCalls) == 0 && resp.Content != "" {
		if err := onDelta(resp.Content); err != nil {
			return nil, err
		}
	}
	return resp, nil
}

// dispatch calls the correct service for a tool call and returns a JSON string result.
func (a *Agent) dispatch(ctx context.Context, req *ChatRequest, tc ToolCall) (string, *NavAction, error) {
	if req.TaskSession.hasTool(tc.Function.Name) {
		result, err := req.TaskSession.call(ctx, tc)
		return result, nil, err
	}
	if tc.Function.Name != "search_matters" && tc.Function.Name != "get_matter" && (req.Agent != WorkspaceGuide || tc.Function.Name != "navigate") {
		return "", nil, fmt.Errorf("tool unavailable")
	}
	// UseNumber keeps numeric amounts exact instead of rounding through float64.
	var args map[string]any
	dec := json.NewDecoder(strings.NewReader(tc.Function.Arguments))
	dec.UseNumber()
	if err := dec.Decode(&args); err != nil {
		return "", nil, fmt.Errorf("parse args: %w", err)
	}

	str := func(key string) string {
		v, _ := args[key].(string)
		return v
	}
	switch tc.Function.Name {
	case "search_matters":
		if req.UserID == "" || a.services.Contacts == nil {
			return "", nil, fmt.Errorf("matter search unavailable")
		}
		query := strings.TrimSpace(str("query"))
		if utf8.RuneCountInString(query) > 200 {
			return "", nil, fmt.Errorf("matter search is too long")
		}
		matches, err := a.services.Contacts.SearchMatters(ctx, req.TenantID, req.SchemaName, req.UserID, query)
		if err != nil {
			return "", nil, fmt.Errorf("matter search failed")
		}
		out, err := marshalSafe(matches)
		return out, nil, err

	case "get_matter":
		if req.UserID == "" || a.services.Contacts == nil {
			return "", nil, fmt.Errorf("matter lookup unavailable")
		}
		matter, err := a.services.Contacts.GetVisibleMatter(ctx, req.TenantID, req.SchemaName, str("matter_id"), req.UserID)
		if err != nil {
			return "", nil, fmt.Errorf("matter not found")
		}
		out, err := marshalSafe(map[string]string{"id": matter.ID, "name": matter.Name, "contact_id": matter.ContactID})
		return out, nil, err

	case "navigate":
		if !slices.Contains([]string{"/dashboard", "/settings", "/settings/company", "/settings/users"}, str("path")) {
			return "", nil, fmt.Errorf("that destination is unavailable")
		}
		nav := &NavAction{Path: str("path"), Label: str("label")}
		return fmt.Sprintf(`{"navigating_to":%q}`, nav.Path), nav, nil

	default:
		return fmt.Sprintf(`{"error":"unknown tool %q"}`, tc.Function.Name), nil, nil
	}
}

// auditLog emits a structured log line for one tool call.
// It never logs tool arguments, results, prompts, or free-text fields.
func (a *Agent) auditLog(req *ChatRequest, tool string, recordCount int, err error) {
	ev := a.log.Info()
	if err != nil {
		ev = a.log.Error()
	}
	ev.Str("tenant_id", req.TenantID).Str("user_id", req.UserID).Str("model", req.Model).Str("tool", tool)
	if req.TaskSession.hasTool(tool) {
		// MCP validation errors can contain user input.
		ev.Bool("success", err == nil)
	} else if err != nil {
		ev.Err(err)
	} else {
		ev.Int("record_count", recordCount).Str("projection", "llm-safe-v1")
	}
	ev.Msg("ai_tool_call")
}
