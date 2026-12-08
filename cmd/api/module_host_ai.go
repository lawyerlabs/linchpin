package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"gorm.io/gorm"

	"github.com/lawyerlabs/linchpin/internal/ai"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/credentials"
	"github.com/lawyerlabs/linchpin/internal/modules"
	"github.com/lawyerlabs/linchpin/internal/tasks"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
)

// errDemoPrivate wraps ErrSessionRequired so module routes can map it to 403.
var errDemoPrivate = fmt.Errorf("%w: private data is unavailable on the public demo", moduleapi.ErrSessionRequired)

// hostClaims is the one gate for module AI services. aiCall also requires the workspace AI
// switch (ADR-012), so module code cannot reach a provider or chat history while AI is off.
// session requires an interactive session, as core /ai/chat does. private marks personal
// data, which is refused on the public demo, matching the chat-history handlers.
func (h *Handlers) hostClaims(ctx context.Context, aiCall, session, private bool) (*auth.Claims, error) {
	claims, ok := auth.GetClaims(ctx)
	if !ok || claims.TenantID == "" || claims.UserID == "" {
		return nil, moduleapi.ErrWorkspaceRequired
	}
	if session && claims.TokenKind != auth.TokenKindAccessToken {
		return nil, moduleapi.ErrSessionRequired
	}
	if private && demoPublic() {
		return nil, errDemoPrivate
	}
	if aiCall && !h.aiAllowed(ctx, claims.TenantID) {
		return nil, moduleapi.ErrAIOff
	}
	return claims, nil
}

// hostErr maps repository misses to moduleapi.ErrNotFound at the host boundary.
func hostErr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, contacts.ErrMatterNotFound) {
		return fmt.Errorf("%w: %w", moduleapi.ErrNotFound, err)
	}
	if errors.Is(err, tasks.ErrInvalid) {
		return fmt.Errorf("%w: %w", moduleapi.ErrInvalid, err)
	}
	return err
}

// aiModuleID is the only module given AI services (ADR-012 amendment). Widen deliberately.
const aiModuleID = "assistant"

// moduleHostAI is a separate type so other modules cannot reach AI services by asserting
// moduleHost to moduleapi.AIServices.
type moduleHostAI struct{ h *Handlers }

const financeAssistantModule = "finance"

var _ moduleapi.AIServices = moduleHostAI{}

// AI returns nil for every module except the assistant.
func (host moduleHost) AI() moduleapi.AIServices {
	if host.id != aiModuleID {
		return nil
	}
	return moduleHostAI{host.h}
}

func (a moduleHostAI) Matters() moduleapi.Matters { return moduleHostMatters(a) }

func (a moduleHostAI) ChatHistory() moduleapi.ChatHistory { return moduleHostChatHistory(a) }

func (a moduleHostAI) ChatModel() moduleapi.ChatModel { return moduleHostChatModel{h: a.h} }

func (a moduleHostAI) FinanceChatModel(revalidateReads func() error) moduleapi.ChatModel {
	return moduleHostChatModel{h: a.h, finance: true, revalidateReads: revalidateReads}
}

func (a moduleHostAI) Tasks() moduleapi.Tasks { return moduleHostTasks(a) }

func (a moduleHostAI) DraftModel() moduleapi.DraftModel { return moduleHostDraftModel(a) }

func (a moduleHostAI) ReadTools(ctx context.Context) ([]moduleapi.ToolDef, error) {
	if err := a.CheckFinanceAssistant(ctx, false); err != nil {
		return nil, err
	}
	declared := modules.Installed[financeAssistantModule].AIReadTools
	out := make([]moduleapi.ToolDef, 0, len(declared))
	for _, tool := range declared {
		out = append(out, tool.Definition)
	}
	return out, nil
}

func (a moduleHostAI) InvokeReadTool(ctx context.Context, name string, args json.RawMessage) (json.RawMessage, error) {
	if err := a.CheckFinanceAssistant(ctx, false); err != nil {
		return nil, moduleapi.ErrNotFound
	}
	for _, tool := range modules.Installed[financeAssistantModule].AIReadTools {
		if tool.Definition.Function.Name == name {
			result, err := tool.Invoke(ctx, newModuleHost(a.h, financeAssistantModule), args)
			if err != nil || !json.Valid(result) {
				return nil, moduleapi.ErrNotFound
			}
			return result, nil
		}
	}
	return nil, moduleapi.ErrNotFound
}

// AgentEnabled reads the same switch as the chat roster (TenantSettings.ChatAgentOn). It is
// policy, not data, so it needs no session and ignores the AI switch, which model calls check.
// Unknown IDs are refused like the settings update, which only stores known profiles.
func (a moduleHostAI) AgentEnabled(ctx context.Context, agentID string) (bool, error) {
	claims, err := a.h.hostClaims(ctx, false, false, false)
	if err != nil {
		return false, err
	}
	if !ai.KnownProfile(agentID) {
		return false, fmt.Errorf("%w: unknown agent", moduleapi.ErrInvalid)
	}
	t, err := a.h.tenantService.GetTenant(ctx, claims.TenantID)
	if err != nil {
		return false, err
	}
	return t.Settings.ChatAgentOn(agentID), nil
}

// draftCompleter is the outbound call behind DraftModel. Tests replace it.
type draftCompleter interface {
	Complete(ctx context.Context, system string, parts []moduleapi.ContentPart) (string, error)
}

// workspaceDraftResolver resolves the workspace default AI provider entry. Credential
// resolution enforces the key and acknowledgement and writes the call audit.
func workspaceDraftResolver(store *credentials.Service) func(ctx context.Context, tenantID, userID string) (draftCompleter, error) {
	return func(ctx context.Context, tenantID, userID string) (draftCompleter, error) {
		values, err := store.Resolve(ctx, credentials.Call{TenantID: tenantID, UserID: userID, Provider: credentials.ProviderAI, Feature: "agent_draft"})
		if err != nil {
			return nil, fmt.Errorf("%w: %w", moduleapi.ErrProviderUnavailable, err)
		}
		return ai.NewWorkspaceCompleter(values[credentials.FieldBaseURL], values[credentials.FieldAPIKey], values[credentials.FieldModel], os.Getenv("AI_TRUSTED_PROVIDER_URL"))
	}
}

// moduleHostDraftModel allows agent-run tokens: drafts run as the agent member.
type moduleHostDraftModel struct{ h *Handlers }

func (m moduleHostDraftModel) Generate(ctx context.Context, system string, parts []moduleapi.ContentPart) (string, error) {
	claims, err := m.h.hostClaims(ctx, true, false, false)
	if err != nil {
		return "", err
	}
	if m.h.draftCompleter == nil {
		return "", moduleapi.ErrProviderUnavailable
	}
	c, err := m.h.draftCompleter(ctx, claims.TenantID, claims.UserID)
	if err != nil {
		return "", err
	}
	return c.Complete(ctx, system, parts)
}

type moduleHostMatters struct{ h *Handlers }

func (m moduleHostMatters) Search(ctx context.Context, query string) ([]moduleapi.MatterSummary, error) {
	claims, err := m.h.hostClaims(ctx, false, false, false)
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
	claims, err := m.h.hostClaims(ctx, false, false, false)
	if err != nil {
		return nil, err
	}
	matter, err := m.h.contactsService.GetVisibleMatter(ctx, claims.TenantID, m.h.getSchemaName(ctx, claims.TenantID), id, claims.UserID)
	if err != nil {
		return nil, hostErr(err)
	}
	return &moduleapi.MatterSummary{ID: matter.ID, Name: matter.Name, ContactID: matter.ContactID}, nil
}

type moduleHostChatHistory struct{ h *Handlers }

func (c moduleHostChatHistory) List(ctx context.Context, agents []string) ([]moduleapi.ConversationSummary, error) {
	claims, err := c.h.hostClaims(ctx, true, true, true)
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
	claims, err := c.h.hostClaims(ctx, true, true, true)
	if err != nil {
		return nil, err
	}
	if c.h.chatHistory == nil {
		return nil, errors.New("chat history unavailable")
	}
	rows, err := c.h.chatHistory.Messages(ctx, claims.TenantID, claims.UserID, id, agents)
	if err != nil {
		return nil, hostErr(err)
	}
	out := make([]moduleapi.ChatMessage, 0, len(rows))
	for _, r := range rows {
		out = append(out, moduleapi.ChatMessage{Role: r.Role, Content: r.Content, Attachments: toModuleAttachments(r.Attachments)})
	}
	return out, nil
}

func (c moduleHostChatHistory) Check(ctx context.Context, id string, agents []string) error {
	claims, err := c.h.hostClaims(ctx, true, true, true)
	if err != nil {
		return err
	}
	if c.h.chatHistory == nil {
		return errors.New("chat history unavailable")
	}
	return hostErr(c.h.chatHistory.Check(ctx, claims.TenantID, claims.UserID, id, agents))
}

func (c moduleHostChatHistory) Append(ctx context.Context, conversationID, agent, question, answer string, attachments []moduleapi.Attachment) (string, error) {
	claims, err := c.h.hostClaims(ctx, true, true, true)
	if err != nil {
		return "", err
	}
	if c.h.chatHistory == nil {
		return "", errors.New("chat history unavailable")
	}
	if agent == "" || strings.TrimSpace(question) == "" || utf8.RuneCountInString(question) > ai.MaxMessageRunes || len(attachments) > ai.MaxAttachments {
		return "", moduleapi.ErrInvalid
	}
	id, err := c.h.chatHistory.Append(ctx, claims.TenantID, claims.UserID, conversationID, agent, question, answer, toAIAttachments(attachments))
	return id, hostErr(err)
}

func (c moduleHostChatHistory) Delete(ctx context.Context, id string, agents []string) error {
	claims, err := c.h.hostClaims(ctx, true, true, true)
	if err != nil {
		return err
	}
	if c.h.chatHistory == nil {
		return errors.New("chat history unavailable")
	}
	if agents == nil {
		agents = []string{} // nil means "any agent" to History.Delete; modules must name agents
	}
	deleted, err := c.h.chatHistory.Delete(ctx, claims.TenantID, claims.UserID, id, agents)
	if err == nil && !deleted {
		return moduleapi.ErrNotFound
	}
	return err
}

type moduleHostChatModel struct {
	h               *Handlers
	finance         bool
	revalidateReads func() error
}

func (m moduleHostChatModel) ChatStream(ctx context.Context, agentID string, messages []moduleapi.ModelMessage, tools []moduleapi.ToolDef, onDelta moduleapi.ModelDelta) (*moduleapi.ModelResponse, error) {
	claims, err := m.h.hostClaims(ctx, true, true, false)
	if err != nil {
		return nil, err
	}
	if m.finance && agentID != ai.MatterAssistant {
		return nil, moduleapi.ErrInvalid
	}
	if m.h.chatLLM == nil {
		return nil, errors.New("chat model unavailable")
	}
	llm, model, err := m.h.chatLLM(ctx, claims.TenantID, claims.UserID, agentID)
	if err != nil {
		return nil, err
	}
	if m.finance {
		if err := (moduleHostAI{m.h}).CheckFinanceAssistant(ctx, false); err != nil {
			return nil, err
		}
		if m.revalidateReads != nil {
			if err := m.revalidateReads(); err != nil {
				return nil, err
			}
		}
	}
	resp, err := streamChatter(ctx, llm, toAIMessages(messages), toAITools(tools), model, func(text string) error { return onDelta(text) })
	if err != nil {
		return nil, err
	}
	return &moduleapi.ModelResponse{Content: resp.Content, ToolCalls: toModuleToolCalls(resp.ToolCalls)}, nil
}

// moduleHostTasks reads tasks with the same scope and visibility as the task routes.
type moduleHostTasks struct{ h *Handlers }

func (t moduleHostTasks) scope(ctx context.Context) (tasks.Scope, error) {
	claims, err := t.h.hostClaims(ctx, false, false, false)
	if err != nil {
		return tasks.Scope{}, err
	}
	if t.h.taskRepo == nil {
		return tasks.Scope{}, errors.New("tasks unavailable")
	}
	return tasks.Scope{Schema: t.h.getSchemaName(ctx, claims.TenantID), Tenant: claims.TenantID, Actor: claims.UserID}, nil
}

func (t moduleHostTasks) list(ctx context.Context, s tasks.Scope, f tasks.Filter) (moduleapi.TaskPage, error) {
	page, err := t.h.taskRepo.List(ctx, s, f)
	if err != nil {
		return moduleapi.TaskPage{}, hostErr(err)
	}
	out := moduleapi.TaskPage{Items: make([]moduleapi.Task, 0, len(page.Items)), Total: page.Total}
	for _, task := range page.Items {
		out.Items = append(out.Items, toModuleTask(task))
	}
	return out, nil
}

func (t moduleHostTasks) ListMatter(ctx context.Context, matterID string, limit, offset int) (moduleapi.TaskPage, error) {
	s, err := t.scope(ctx)
	if err != nil {
		return moduleapi.TaskPage{}, err
	}
	if matterID == "" {
		return moduleapi.TaskPage{}, moduleapi.ErrNotFound
	}
	return t.list(ctx, s, tasks.Filter{MatterID: matterID, Limit: limit, Offset: offset})
}

// MyDeadlines mirrors GET /deadlines.
func (t moduleHostTasks) MyDeadlines(ctx context.Context, period string, limit, offset int) (moduleapi.TaskPage, error) {
	s, err := t.scope(ctx)
	if err != nil {
		return moduleapi.TaskPage{}, err
	}
	workspace, err := t.h.tenantService.GetTenant(ctx, s.Tenant)
	if err != nil {
		return moduleapi.TaskPage{}, err
	}
	zone, err := time.LoadLocation(workspace.Settings.Timezone)
	if err != nil {
		return moduleapi.TaskPage{}, err
	}
	today := time.Now().In(zone)
	f := tasks.Filter{Assignee: s.Actor, Incomplete: true, Limit: limit, Offset: offset}
	switch period {
	case "overdue":
		f.DueBefore = today.AddDate(0, 0, -1).Format(time.DateOnly)
	case "upcoming":
		f.DueAfter = today.Format(time.DateOnly)
	default:
		return moduleapi.TaskPage{}, hostErr(tasks.ErrInvalid)
	}
	return t.list(ctx, s, f)
}

func (t moduleHostTasks) Get(ctx context.Context, id string) (*moduleapi.Task, error) {
	s, err := t.scope(ctx)
	if err != nil {
		return nil, err
	}
	task, err := t.h.taskRepo.Get(ctx, s, id, "")
	if err != nil {
		return nil, hostErr(err)
	}
	out := toModuleTask(task)
	return &out, nil
}

func toModuleTask(t tasks.Task) moduleapi.Task {
	out := moduleapi.Task{ID: t.ID, MatterID: t.MatterID, BoardID: t.BoardID, ColumnID: t.ColumnID, Title: t.Title, Description: t.Description, WholeMatter: t.WholeMatter, HighPriority: t.HighPriority}
	if t.AssigneeUserID != nil {
		out.AssigneeUserID = *t.AssigneeUserID
	}
	if t.DueDate != nil {
		out.DueDate = *t.DueDate
	}
	return out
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
