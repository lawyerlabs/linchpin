package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/rs/zerolog"
)

// ChatRequest is a single user turn sent from the frontend. Core serves only the
// Workspace Guide; other agents come from the assistant module.
type ChatRequest struct {
	Agent       string    `json:"agent,omitempty"`
	Message     string    `json:"message"`
	History     []Message `json:"history"`      // prior turns (user+assistant pairs)
	PageContext string    `json:"page_context"` // e.g. "dashboard" or "settings"
	Model       string    `json:"-"`            // set server-side from the agent's assignment
	TenantID    string    `json:"-"`            // set from URL param by handler
	UserID      string    `json:"-"`            // set from JWT claims by handler
}

// ChatReply is returned to the frontend.
type ChatReply struct {
	Text     string     `json:"text"`
	Navigate *NavAction `json:"navigate,omitempty"`
}

// NavAction tells the frontend to route to a path.
type NavAction struct {
	Path  string `json:"path"`
	Label string `json:"label"`
}

// Agent runs a bounded tool-calling loop for one Workspace Guide turn.
type Agent struct {
	llm Chatter
	log zerolog.Logger
}

// NewAgent creates an Agent.
func NewAgent(llm Chatter) *Agent {
	return &Agent{llm: llm, log: zerolog.Nop()}
}

// NewAgentWithLogger creates an Agent that emits structured audit logs.
func NewAgentWithLogger(llm Chatter, logger zerolog.Logger) *Agent {
	return &Agent{llm: llm, log: logger}
}

// With returns a copy of the agent that calls llm, for one chat turn.
func (a *Agent) With(llm Chatter) *Agent {
	c := *a
	c.llm = llm
	return &c
}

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
	tools := []ToolDef{navigationTool}
	messages := []Message{{Role: "system", Content: guidePrompt}}
	if req.PageContext != "" {
		messages = append(messages, Message{
			Role: "system", Content: fmt.Sprintf("The user is currently on the %q page.", req.PageContext),
		})
	}
	for _, m := range req.History {
		messages = append(messages, Message{Role: m.Role, Content: m.Content})
	}
	messages = append(messages, Message{Role: "user", Content: req.Message})

	var nav *NavAction
	for round := 0; round < maxToolRounds; round++ {
		resp, err := a.complete(ctx, messages, tools, req.Model, onDelta)
		if err != nil {
			return nil, fmt.Errorf("llm: %w", err)
		}
		if len(resp.ToolCalls) == 0 {
			return &ChatReply{Text: resp.Content, Navigate: nav}, nil
		}

		messages = append(messages, Message{Role: "assistant", Content: resp.Content, ToolCalls: resp.ToolCalls})
		for _, tc := range resp.ToolCalls {
			result, navResult, dispErr := a.dispatch(tc)
			a.auditLog(req, tc.Function.Name, safeRecordCount(result), dispErr)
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

// dispatch runs the Guide's only tool, navigate, and returns a JSON string result.
func (a *Agent) dispatch(tc ToolCall) (string, *NavAction, error) {
	if tc.Function.Name != "navigate" {
		return "", nil, fmt.Errorf("tool unavailable")
	}
	var args struct{ Path, Label string }
	if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil {
		return "", nil, fmt.Errorf("parse args: %w", err)
	}
	if !slices.Contains([]string{"/dashboard", "/settings", "/settings/company", "/settings/users"}, args.Path) {
		return "", nil, fmt.Errorf("that destination is unavailable")
	}
	return fmt.Sprintf(`{"navigating_to":%q}`, args.Path), &NavAction{Path: args.Path, Label: args.Label}, nil
}

// auditLog emits a structured log line for one tool call.
// It never logs tool arguments, results, prompts, or free-text fields.
func (a *Agent) auditLog(req *ChatRequest, tool string, recordCount int, err error) {
	ev := a.log.Info()
	if err != nil {
		ev = a.log.Error()
	}
	ev.Str("tenant_id", req.TenantID).Str("user_id", req.UserID).Str("model", req.Model).Str("tool", tool)
	if err != nil {
		ev.Err(err)
	} else {
		ev.Int("record_count", recordCount).Str("projection", "llm-safe-v1")
	}
	ev.Msg("ai_tool_call")
}
