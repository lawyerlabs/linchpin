package main

import (
	"context"
	"errors"

	"github.com/lawyerlabs/linchpin/internal/ai"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
)

var (
	errWorkspaceRequired   = errors.New("authenticated workspace required")
	errInteractiveRequired = errors.New("signed-in session required")
	errAIOff               = errors.New("AI is turned off for this workspace")
)

// hostClaims is the one gate for module AI services. aiCall also requires the workspace AI
// switch (ADR-012), so module code cannot reach a provider or chat history while AI is off.
// private requires an interactive session, matching the chat-history handlers.
func (h *Handlers) hostClaims(ctx context.Context, aiCall, private bool) (*auth.Claims, error) {
	claims, ok := auth.GetClaims(ctx)
	if !ok || claims.TenantID == "" || claims.UserID == "" {
		return nil, errWorkspaceRequired
	}
	if private && claims.TokenKind != auth.TokenKindAccessToken {
		return nil, errInteractiveRequired
	}
	if aiCall && !h.aiAllowed(ctx, claims.TenantID) {
		return nil, errAIOff
	}
	return claims, nil
}

var _ moduleapi.AIServices = moduleHost{}

func (host moduleHost) Matters() moduleapi.Matters { return moduleHostMatters{host.h} }

func (host moduleHost) ChatHistory() moduleapi.ChatHistory { return moduleHostChatHistory{host.h} }

func (host moduleHost) ChatModel() moduleapi.ChatModel { return moduleHostChatModel{host.h} }

type moduleHostMatters struct{ h *Handlers }

func (m moduleHostMatters) Search(ctx context.Context, query string) ([]moduleapi.MatterSummary, error) {
	claims, err := m.h.hostClaims(ctx, false, false)
	if err != nil {
		return nil, err
	}
	rows, err := m.h.contactsService.SearchMatters(ctx, claims.TenantID, m.h.getSchemaName(ctx, claims.TenantID), claims.UserID, query)
	if err != nil {
		return nil, err
	}
	out := make([]moduleapi.MatterSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, moduleapi.MatterSummary{ID: r.ID, Name: r.Name, ContactID: r.ContactID, ClientName: r.ClientName})
	}
	return out, nil
}

func (m moduleHostMatters) Get(ctx context.Context, id string) (*moduleapi.MatterSummary, error) {
	claims, err := m.h.hostClaims(ctx, false, false)
	if err != nil {
		return nil, err
	}
	matter, err := m.h.contactsService.GetVisibleMatter(ctx, claims.TenantID, m.h.getSchemaName(ctx, claims.TenantID), id, claims.UserID)
	if err != nil {
		return nil, err
	}
	return &moduleapi.MatterSummary{ID: matter.ID, Name: matter.Name, ContactID: matter.ContactID}, nil
}

type moduleHostChatHistory struct{ h *Handlers }

func (c moduleHostChatHistory) List(ctx context.Context, agents []string) ([]moduleapi.ConversationSummary, error) {
	claims, err := c.h.hostClaims(ctx, true, true)
	if err != nil {
		return nil, err
	}
	if c.h.chatHistory == nil {
		return nil, errors.New("chat history unavailable")
	}
	rows, err := c.h.chatHistory.List(ctx, claims.TenantID, claims.UserID, agents)
	if err != nil {
		return nil, err
	}
	out := make([]moduleapi.ConversationSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, moduleapi.ConversationSummary{ID: r.ID, Agent: r.Agent, Title: r.Title, UpdatedAt: r.UpdatedAt})
	}
	return out, nil
}

func (c moduleHostChatHistory) Messages(ctx context.Context, id string, agents []string) ([]moduleapi.ChatMessage, error) {
	claims, err := c.h.hostClaims(ctx, true, true)
	if err != nil {
		return nil, err
	}
	if c.h.chatHistory == nil {
		return nil, errors.New("chat history unavailable")
	}
	rows, err := c.h.chatHistory.Messages(ctx, claims.TenantID, claims.UserID, id, agents)
	if err != nil {
		return nil, err
	}
	out := make([]moduleapi.ChatMessage, 0, len(rows))
	for _, r := range rows {
		out = append(out, moduleapi.ChatMessage{Role: r.Role, Content: r.Content, Attachments: toModuleAttachments(r.Attachments)})
	}
	return out, nil
}

func (c moduleHostChatHistory) Delete(ctx context.Context, id string) error {
	claims, err := c.h.hostClaims(ctx, true, true)
	if err != nil {
		return err
	}
	if c.h.chatHistory == nil {
		return errors.New("chat history unavailable")
	}
	return c.h.chatHistory.Delete(ctx, claims.TenantID, claims.UserID, id)
}

type moduleHostChatModel struct{ h *Handlers }

func (m moduleHostChatModel) ChatStream(ctx context.Context, agentID string, messages []moduleapi.ModelMessage, tools []moduleapi.ToolDef, onDelta moduleapi.ModelDelta) (*moduleapi.ModelResponse, error) {
	claims, err := m.h.hostClaims(ctx, true, false)
	if err != nil {
		return nil, err
	}
	if m.h.chatLLM == nil {
		return nil, errors.New("chat model unavailable")
	}
	llm, model, err := m.h.chatLLM(ctx, claims.TenantID, claims.UserID, agentID)
	if err != nil {
		return nil, err
	}
	resp, err := streamChatter(ctx, llm, toAIMessages(messages), toAITools(tools), model, func(text string) error { return onDelta(text) })
	if err != nil {
		return nil, err
	}
	return &moduleapi.ModelResponse{Content: resp.Content, ToolCalls: toModuleToolCalls(resp.ToolCalls)}, nil
}

// streamChatter uses the streaming call when the client supports it. A plain Chatter
// receives its whole reply as one delta, matching ai.Agent's behavior.
func streamChatter(ctx context.Context, llm ai.Chatter, messages []ai.Message, tools []ai.ToolDef, model string, onDelta ai.DeltaFunc) (*ai.Response, error) {
	if s, ok := llm.(ai.StreamChatter); ok {
		return s.ChatStream(ctx, messages, tools, model, onDelta)
	}
	resp, err := llm.Chat(ctx, messages, tools, model)
	if err != nil {
		return nil, err
	}
	if resp.Content != "" {
		if err := onDelta(resp.Content); err != nil {
			return nil, err
		}
	}
	return resp, nil
}

func toModuleAttachments(in []ai.Attachment) []moduleapi.Attachment {
	if len(in) == 0 {
		return nil
	}
	out := make([]moduleapi.Attachment, 0, len(in))
	for _, a := range in {
		out = append(out, moduleapi.Attachment{Type: a.Type, ID: a.ID})
	}
	return out
}

func toAIAttachments(in []moduleapi.Attachment) []ai.Attachment {
	if len(in) == 0 {
		return nil
	}
	out := make([]ai.Attachment, 0, len(in))
	for _, a := range in {
		out = append(out, ai.Attachment{Type: a.Type, ID: a.ID})
	}
	return out
}

func toAIMessages(in []moduleapi.ModelMessage) []ai.Message {
	out := make([]ai.Message, 0, len(in))
	for _, m := range in {
		out = append(out, ai.Message{Role: m.Role, Content: m.Content, ToolCallID: m.ToolCallID, ToolCalls: toAIToolCalls(m.ToolCalls), Attachments: toAIAttachments(m.Attachments)})
	}
	return out
}

func toAITools(in []moduleapi.ToolDef) []ai.ToolDef {
	if in == nil {
		return nil
	}
	out := make([]ai.ToolDef, 0, len(in))
	for _, t := range in {
		out = append(out, ai.ToolDef{Type: t.Type, Function: ai.FunctionSpec{Name: t.Function.Name, Description: t.Function.Description, Parameters: t.Function.Parameters}})
	}
	return out
}

func toAIToolCalls(in []moduleapi.ToolCall) []ai.ToolCall {
	if in == nil {
		return nil
	}
	out := make([]ai.ToolCall, 0, len(in))
	for _, c := range in {
		out = append(out, ai.ToolCall{ID: c.ID, Type: c.Type, Function: ai.FunctionCall{Name: c.Function.Name, Arguments: c.Function.Arguments}})
	}
	return out
}

func toModuleToolCalls(in []ai.ToolCall) []moduleapi.ToolCall {
	if in == nil {
		return nil
	}
	out := make([]moduleapi.ToolCall, 0, len(in))
	for _, c := range in {
		out = append(out, moduleapi.ToolCall{ID: c.ID, Type: c.Type, Function: moduleapi.ToolCallFunction{Name: c.Function.Name, Arguments: c.Function.Arguments}})
	}
	return out
}
