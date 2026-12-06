package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"gorm.io/gorm"

	"github.com/lawyerlabs/linchpin/internal/ai"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/tasks"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/stretchr/testify/require"
)

type aiMatterRepo struct {
	contacts.Repository
	search []contacts.MatterSearchResult
	get    *contacts.Matter
}

func (r aiMatterRepo) SearchMatters(context.Context, string, string, string, string) ([]contacts.MatterSearchResult, error) {
	return r.search, nil
}

func (r aiMatterRepo) GetVisibleMatter(context.Context, string, string, string, string) (*contacts.Matter, error) {
	if r.get == nil {
		return nil, contacts.ErrMatterNotFound
	}
	return r.get, nil
}

// streamOnlyLLM records what the adapter passed through and streams one fragment.
type streamOnlyLLM struct {
	gotMessages []ai.Message
	gotTools    []ai.ToolDef
	gotModel    string
}

func (s *streamOnlyLLM) Chat(context.Context, []ai.Message, []ai.ToolDef, string) (*ai.Response, error) {
	return &ai.Response{Content: "plain"}, nil
}

func (s *streamOnlyLLM) ChatStream(_ context.Context, msgs []ai.Message, tools []ai.ToolDef, model string, onDelta ai.DeltaFunc) (*ai.Response, error) {
	s.gotMessages, s.gotTools, s.gotModel = msgs, tools, model
	if err := onDelta("hi"); err != nil {
		return nil, err
	}
	return &ai.Response{Content: "hi", ToolCalls: []ai.ToolCall{{ID: "c1", Type: "function", Function: ai.FunctionCall{Name: "f", Arguments: "{}"}}}}, nil
}

func TestModuleHostAIRequiresAuthenticatedWorkspace(t *testing.T) {
	host := moduleHost{h: &Handlers{}, id: "assistant"}.AI()
	ctx := t.Context()

	_, err := host.Matters().Search(ctx, "x")
	require.ErrorIs(t, err, moduleapi.ErrWorkspaceRequired)
	_, err = host.Matters().Get(ctx, "m")
	require.ErrorIs(t, err, moduleapi.ErrWorkspaceRequired)
	_, err = host.ChatHistory().List(ctx, nil)
	require.ErrorIs(t, err, moduleapi.ErrWorkspaceRequired)
	_, err = host.ChatHistory().Messages(ctx, "c", nil)
	require.ErrorIs(t, err, moduleapi.ErrWorkspaceRequired)
	require.ErrorIs(t, host.ChatHistory().Delete(ctx, "c", nil), moduleapi.ErrWorkspaceRequired)
	require.ErrorIs(t, host.ChatHistory().Check(ctx, "c", nil), moduleapi.ErrWorkspaceRequired)
	_, err = host.ChatHistory().Append(ctx, "", "matter", "q", "a", nil)
	require.ErrorIs(t, err, moduleapi.ErrWorkspaceRequired)
	_, err = host.ChatModel().ChatStream(ctx, "matter", nil, nil, nil)
	require.ErrorIs(t, err, moduleapi.ErrWorkspaceRequired)
	_, err = host.Tasks().ListMatter(ctx, "m", 0, 0)
	require.ErrorIs(t, err, moduleapi.ErrWorkspaceRequired)
	_, err = host.Tasks().MyDeadlines(ctx, "overdue", 0, 0)
	require.ErrorIs(t, err, moduleapi.ErrWorkspaceRequired)
	_, err = host.Tasks().Get(ctx, "t")
	require.ErrorIs(t, err, moduleapi.ErrWorkspaceRequired)
}

func TestModuleHostServicesExposeAI(t *testing.T) {
	var services moduleapi.Services = moduleHost{h: &Handlers{}, id: "assistant"}
	require.NotNil(t, services.AI().Tasks())
}

func TestModuleHostAIOnlyForAssistant(t *testing.T) {
	var services moduleapi.Services = moduleHost{h: &Handlers{}, id: "trust"}
	require.Nil(t, services.AI())
	_, ok := services.(moduleapi.AIServices)
	require.False(t, ok, "other modules must not reach AI services by type assertion")
	_, ok = services.(interface {
		AgentEnabled(context.Context, string) (bool, error)
	})
	require.False(t, ok, "other modules must not reach the agent switches")
}

func TestModuleHostMattersConvertsTypes(t *testing.T) {
	repo := aiMatterRepo{search: []contacts.MatterSearchResult{{ID: "m1", Name: "Lease", ContactID: "c1", ClientName: "Acme"}}, get: &contacts.Matter{ID: "m2", Name: "Sale", ContactID: "c2"}}
	h := &Handlers{contactsService: contacts.NewServiceWithRepository(repo)}
	host := moduleHost{h: h, id: "assistant"}.AI()
	ctx := contextWithClaims(t.Context(), createTestClaims("u1", "", "t1", "owner"))

	found, err := host.Matters().Search(ctx, "lease")
	require.NoError(t, err)
	require.Equal(t, []moduleapi.MatterSummary{{ID: "m1", Name: "Lease", ContactID: "c1", ClientName: "Acme"}}, found)

	got, err := host.Matters().Get(ctx, "m2")
	require.NoError(t, err)
	require.Equal(t, &moduleapi.MatterSummary{ID: "m2", Name: "Sale", ContactID: "c2"}, got)

	h.contactsService = contacts.NewServiceWithRepository(aiMatterRepo{})
	_, err = host.Matters().Get(ctx, "hidden")
	require.ErrorIs(t, err, moduleapi.ErrNotFound)
}

func TestModuleHostChatModelStreamsAndConverts(t *testing.T) {
	llm := &streamOnlyLLM{}
	h := &Handlers{chatLLM: fixedChatLLM(llm), tenantService: aiTenants(t, true)}
	host := moduleHost{h: h, id: "assistant"}.AI()
	ctx := sessionCtx(t)

	var deltas []string
	resp, err := host.ChatModel().ChatStream(ctx, ai.MatterAssistant,
		[]moduleapi.ModelMessage{{Role: "user", Content: "q", Attachments: []moduleapi.Attachment{{Type: "matter", ID: "m1"}}}},
		[]moduleapi.ToolDef{{Type: "function", Function: moduleapi.ToolFunction{Name: "f", Parameters: map[string]any{}}}},
		func(text string) error { deltas = append(deltas, text); return nil })
	require.NoError(t, err)
	require.Equal(t, []string{"hi"}, deltas)
	require.Equal(t, "hi", resp.Content)
	require.Equal(t, []moduleapi.ToolCall{{ID: "c1", Type: "function", Function: moduleapi.ToolCallFunction{Name: "f", Arguments: "{}"}}}, resp.ToolCalls)
	require.Equal(t, []ai.Attachment{{Type: "matter", ID: "m1"}}, llm.gotMessages[0].Attachments)
	require.Equal(t, "f", llm.gotTools[0].Function.Name)
	require.Equal(t, "test-model", llm.gotModel)
}

func TestModuleHostChatModelPropagatesDeltaError(t *testing.T) {
	stop := errors.New("stop")
	h := &Handlers{chatLLM: fixedChatLLM(&streamOnlyLLM{}), tenantService: aiTenants(t, true)}
	host := moduleHost{h: h, id: "assistant"}.AI()
	ctx := sessionCtx(t)

	_, err := host.ChatModel().ChatStream(ctx, ai.MatterAssistant, nil, nil, func(string) error { return stop })
	require.ErrorIs(t, err, stop)
}

// sessionCtx carries an interactive owner session in workspace t1.
func sessionCtx(t *testing.T) context.Context {
	claims := createTestClaims("u1", "", "t1", "owner")
	claims.TokenKind = auth.TokenKindAccessToken
	return contextWithClaims(t.Context(), claims)
}

// aiTenants is a tenant service holding workspace t1 with the AI switch set to on.
func aiTenants(t *testing.T, on bool) *tenant.Service {
	t.Helper()
	repo := newMockTenantRepository()
	repo.addTestTenant("t1", "Workspace", "workspace")
	repo.tenants["t1"].Settings.AIEnabled = &on
	return newTestTenantService(repo)
}

type failingLLM struct{ t *testing.T }

func (f failingLLM) Chat(context.Context, []ai.Message, []ai.ToolDef, string) (*ai.Response, error) {
	f.t.Fatal("provider called while AI is off")
	return nil, nil
}

func TestModuleHostAIRespectsSwitchAndSessionKind(t *testing.T) {
	h := &Handlers{chatLLM: fixedChatLLM(failingLLM{t}), tenantService: aiTenants(t, false), chatHistory: &ai.History{}}
	host := moduleHost{h: h, id: "assistant"}.AI()
	session := createTestClaims("u1", "", "t1", "owner")
	session.TokenKind = auth.TokenKindAccessToken
	ctx := contextWithClaims(t.Context(), session)

	_, err := host.ChatModel().ChatStream(ctx, ai.MatterAssistant, nil, nil, func(string) error { return nil })
	require.ErrorIs(t, err, moduleapi.ErrAIOff)
	_, err = host.ChatHistory().List(ctx, nil)
	require.ErrorIs(t, err, moduleapi.ErrAIOff)
	require.ErrorIs(t, host.ChatHistory().Check(ctx, "c", nil), moduleapi.ErrAIOff)
	_, err = host.ChatHistory().Append(ctx, "", "matter", "q", "a", nil)
	require.ErrorIs(t, err, moduleapi.ErrAIOff)
	require.ErrorIs(t, host.ChatHistory().Delete(ctx, "c", nil), moduleapi.ErrAIOff)

	apiToken := createTestClaims("u1", "", "t1", "owner")
	tokenCtx := contextWithClaims(t.Context(), apiToken)
	_, err = host.ChatHistory().Messages(tokenCtx, "c", nil)
	require.ErrorIs(t, err, moduleapi.ErrSessionRequired)
	require.ErrorIs(t, host.ChatHistory().Delete(tokenCtx, "c", nil), moduleapi.ErrSessionRequired)
	require.ErrorIs(t, host.ChatHistory().Check(tokenCtx, "c", nil), moduleapi.ErrSessionRequired)
	_, err = host.ChatHistory().Append(tokenCtx, "", "matter", "q", "a", nil)
	require.ErrorIs(t, err, moduleapi.ErrSessionRequired)
}

func TestModuleHostChatStreamRequiresSession(t *testing.T) {
	h := &Handlers{chatLLM: fixedChatLLM(failingLLM{t}), tenantService: aiTenants(t, true)}
	host := moduleHost{h: h, id: "assistant"}.AI()
	tokenCtx := contextWithClaims(t.Context(), createTestClaims("u1", "", "t1", "owner"))
	_, err := host.ChatModel().ChatStream(tokenCtx, ai.MatterAssistant, nil, nil, func(string) error { return nil })
	require.ErrorIs(t, err, moduleapi.ErrSessionRequired)
}

func TestModuleHostRefusesHistoryOnPublicDemo(t *testing.T) {
	t.Setenv("DEMO_MODE", "true")
	t.Setenv("DEMO_PUBLIC", "true")
	h := &Handlers{chatLLM: fixedChatLLM(&streamOnlyLLM{}), tenantService: aiTenants(t, true), chatHistory: &ai.History{}}
	host := moduleHost{h: h, id: "assistant"}.AI()
	session := createTestClaims("u1", "", "t1", "owner")
	session.TokenKind = auth.TokenKindAccessToken
	ctx := contextWithClaims(t.Context(), session)

	_, err := host.ChatHistory().List(ctx, []string{"matter"})
	require.ErrorIs(t, err, moduleapi.ErrSessionRequired)
	_, err = host.ChatHistory().Messages(ctx, "c", []string{"matter"})
	require.ErrorIs(t, err, moduleapi.ErrSessionRequired)
	require.ErrorIs(t, host.ChatHistory().Check(ctx, "c", []string{"matter"}), moduleapi.ErrSessionRequired)
	_, err = host.ChatHistory().Append(ctx, "", "matter", "q", "a", nil)
	require.ErrorIs(t, err, moduleapi.ErrSessionRequired)
	require.ErrorIs(t, host.ChatHistory().Delete(ctx, "c", []string{"matter"}), moduleapi.ErrSessionRequired)
	// An unsaved chat works on the demo, as core /ai/chat does.
	resp, err := host.ChatModel().ChatStream(ctx, ai.MatterAssistant, nil, nil, func(string) error { return nil })
	require.NoError(t, err)
	require.Equal(t, "hi", resp.Content)
}

func TestModuleHostAppendValidates(t *testing.T) {
	// History has no DB: a valid call would panic, so every case must stop before it.
	h := &Handlers{tenantService: aiTenants(t, true), chatHistory: &ai.History{}}
	history := moduleHost{h: h, id: "assistant"}.AI().ChatHistory()
	ctx := sessionCtx(t)
	tooMany := make([]moduleapi.Attachment, ai.MaxAttachments+1)
	for name, call := range map[string]func() error{
		"empty agent":    func() error { _, err := history.Append(ctx, "", "", "q", "a", nil); return err },
		"empty question": func() error { _, err := history.Append(ctx, "", "matter", " ", "a", nil); return err },
		"long question": func() error {
			_, err := history.Append(ctx, "", "matter", strings.Repeat("é", ai.MaxMessageRunes+1), "a", nil)
			return err
		},
		"too many attached": func() error { _, err := history.Append(ctx, "", "matter", "q", "a", tooMany); return err },
	} {
		require.ErrorIs(t, call(), moduleapi.ErrInvalid, name)
	}
}

func TestModuleHostMapsRepositoryErrors(t *testing.T) {
	require.ErrorIs(t, hostErr(pgx.ErrNoRows), moduleapi.ErrNotFound)
	require.ErrorIs(t, hostErr(gorm.ErrRecordNotFound), moduleapi.ErrNotFound)
	require.ErrorIs(t, hostErr(contacts.ErrMatterNotFound), moduleapi.ErrNotFound)
	require.ErrorIs(t, hostErr(tasks.ErrInvalid), moduleapi.ErrInvalid)
	other := errors.New("other")
	require.Equal(t, other, hostErr(other))
}

func TestModuleHostTasksRejectsUnknownPeriod(t *testing.T) {
	h := &Handlers{tenantService: aiTenants(t, true), taskRepo: tasks.New(nil)}
	host := moduleHost{h: h, id: "assistant"}.AI()
	ctx := contextWithClaims(t.Context(), createTestClaims("u1", "", "t1", "owner"))
	_, err := host.Tasks().MyDeadlines(ctx, "someday", 0, 0)
	require.ErrorIs(t, err, moduleapi.ErrInvalid)
}

func TestModuleHostAgentEnabled(t *testing.T) {
	repo := newMockTenantRepository()
	repo.addTestTenant("t1", "Workspace", "workspace").Settings.ChatAgents = map[string]bool{ai.MatterAssistant: false}
	off := false
	other := repo.addTestTenant("t2", "Other", "other")
	other.Settings.ChatAgents = map[string]bool{ai.MatterAssistant: true, ai.ProductFeedback: false}
	other.Settings.AIEnabled = &off
	h := &Handlers{tenantService: newTestTenantService(repo)}
	host := moduleHost{h: h, id: "assistant"}.AI()
	// An API token is enough: the switch is policy, not chat data.
	ctx := contextWithClaims(t.Context(), createTestClaims("u1", "", "t1", "member"))

	for agent, want := range map[string]bool{ai.MatterAssistant: false, ai.ProductFeedback: true, ai.WorkspaceGuide: true} {
		got, err := host.AgentEnabled(ctx, agent)
		require.NoError(t, err)
		require.Equal(t, want, got, agent)
	}
	_, err := host.AgentEnabled(ctx, "unknown")
	require.ErrorIs(t, err, moduleapi.ErrInvalid)

	// Each workspace reads only its own settings; the AI switch is not folded in.
	otherCtx := contextWithClaims(t.Context(), createTestClaims("u2", "", "t2", "member"))
	got, err := host.AgentEnabled(otherCtx, ai.MatterAssistant)
	require.NoError(t, err)
	require.True(t, got)
	got, err = host.AgentEnabled(otherCtx, ai.ProductFeedback)
	require.NoError(t, err)
	require.False(t, got)

	_, err = host.AgentEnabled(t.Context(), ai.MatterAssistant)
	require.ErrorIs(t, err, moduleapi.ErrWorkspaceRequired)
}
