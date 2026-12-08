package assistant

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
)

// captureHost applies the same rules as app-linchpin internal/modules.Registry.Register.
type captureHost struct{ mods []moduleapi.Module }

var moduleIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

func (c *captureHost) Register(m moduleapi.Module) {
	if !moduleIDPattern.MatchString(m.ID) || m.Version == "" || m.Migrations == nil {
		panic("incomplete module descriptor")
	}
	c.mods = append(c.mods, m)
}

type fakeAI struct {
	matters      []moduleapi.MatterSummary
	convs        []moduleapi.ConversationSummary
	msgs         []moduleapi.ChatMessage
	replies      []*moduleapi.ModelResponse
	chatErr      error
	searchErr    error
	getErr       error
	historyErr   error
	sent         [][]moduleapi.ModelMessage
	sentTools    [][]moduleapi.ToolDef
	onModelCall  func()
	agents       []string
	deleted      string
	searchCalls  int
	searched     string
	tasks        []moduleapi.Task
	checkErr     error
	appendErr    error
	checked      string
	appended     []string
	appendAtts   []moduleapi.Attachment
	delAgents    []string
	period       string
	draftSystem  string
	disabled     map[string]bool
	agentErr     error
	agentCalls   []string
	draftParts   []moduleapi.ContentPart
	draftErr     error
	invoice      json.RawMessage
	invoiceErr   error
	financeErr   error
	invoiceCalls int
}

func (f *fakeAI) Transaction(context.Context, func(moduleapi.Transaction) error) error {
	return errors.New("unused")
}
func (f *fakeAI) AI() moduleapi.AIServices                          { return f }
func (f *fakeAI) Tasks() moduleapi.Tasks                            { return fakeTasks{f} }
func (f *fakeAI) Matters() moduleapi.Matters                        { return f }
func (f *fakeAI) ChatHistory() moduleapi.ChatHistory                { return f }
func (f *fakeAI) ChatModel() moduleapi.ChatModel                    { return f }
func (f *fakeAI) FinanceChatModel(func() error) moduleapi.ChatModel { return f }
func (f *fakeAI) DraftModel() moduleapi.DraftModel                  { return fakeDraft{f} }
func (f *fakeAI) AgentEnabled(_ context.Context, agent string) (bool, error) {
	f.agentCalls = append(f.agentCalls, agent)
	return !f.disabled[agent], f.agentErr
}

func (f *fakeAI) ReadTools(context.Context) ([]moduleapi.ToolDef, error) {
	return []moduleapi.ToolDef{{Type: "function", Function: moduleapi.ToolFunction{Name: "get_invoice"}}}, f.financeErr
}

func (f *fakeAI) InvokeReadTool(context.Context, string, json.RawMessage) (json.RawMessage, error) {
	f.invoiceCalls++
	return f.invoice, f.invoiceErr
}

func (f *fakeAI) CheckFinanceAssistant(context.Context, bool) error { return f.financeErr }

type fakeDraft struct{ f *fakeAI }

func (d fakeDraft) Generate(_ context.Context, system string, parts []moduleapi.ContentPart) (string, error) {
	d.f.draftSystem, d.f.draftParts = system, parts
	return "draft body", d.f.draftErr
}

func (f *fakeAI) Search(_ context.Context, q string) ([]moduleapi.MatterSummary, error) {
	f.searched = q
	f.searchCalls++
	return f.matters, f.searchErr
}
func (f *fakeAI) Get(_ context.Context, id string) (*moduleapi.MatterSummary, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	for _, m := range f.matters {
		if m.ID == id {
			return &m, nil
		}
	}
	return nil, errors.New("no rows")
}
func (f *fakeAI) List(_ context.Context, agents []string) ([]moduleapi.ConversationSummary, error) {
	f.agents = agents
	return f.convs, f.historyErr
}
func (f *fakeAI) Messages(_ context.Context, _ string, agents []string) ([]moduleapi.ChatMessage, error) {
	f.agents = agents
	if f.historyErr == nil && len(f.msgs) == 0 {
		return nil, moduleapi.ErrNotFound // the host's answer for a missing or agent-filtered conversation
	}
	return f.msgs, f.historyErr
}
func (f *fakeAI) Check(_ context.Context, id string, agents []string) error {
	f.checked, f.agents = id, agents
	return f.checkErr
}
func (f *fakeAI) Append(_ context.Context, convID, agent, q, a string, atts []moduleapi.Attachment) (string, error) {
	f.appended, f.appendAtts = []string{convID, agent, q, a}, atts
	if convID == "" {
		convID = "new-id"
	}
	return convID, f.appendErr
}
func (f *fakeAI) Delete(_ context.Context, id string, agents []string) error {
	f.deleted, f.delAgents = id, agents
	return f.historyErr
}

type fakeTasks struct{ f *fakeAI }

func (t fakeTasks) ListMatter(_ context.Context, matterID string, _, _ int) (moduleapi.TaskPage, error) {
	return moduleapi.TaskPage{Items: t.f.tasks, Total: int64(len(t.f.tasks))}, nil
}
func (t fakeTasks) MyDeadlines(_ context.Context, period string, _, _ int) (moduleapi.TaskPage, error) {
	t.f.period = period
	return moduleapi.TaskPage{Items: t.f.tasks, Total: int64(len(t.f.tasks))}, nil
}
func (t fakeTasks) Get(_ context.Context, id string) (*moduleapi.Task, error) {
	for _, task := range t.f.tasks {
		if task.ID == id {
			return &task, nil
		}
	}
	return nil, moduleapi.ErrNotFound
}
func (f *fakeAI) ChatStream(_ context.Context, _ string, msgs []moduleapi.ModelMessage, tools []moduleapi.ToolDef, onDelta moduleapi.ModelDelta) (*moduleapi.ModelResponse, error) {
	f.sent = append(f.sent, append([]moduleapi.ModelMessage(nil), msgs...))
	f.sentTools = append(f.sentTools, append([]moduleapi.ToolDef(nil), tools...))
	if f.onModelCall != nil {
		f.onModelCall()
	}
	if f.chatErr != nil {
		return nil, f.chatErr
	}
	r := &moduleapi.ModelResponse{Content: "fallback"}
	if len(f.replies) > 0 {
		r, f.replies = f.replies[0], f.replies[1:]
	}
	if r.Content != "" && len(r.ToolCalls) == 0 {
		if err := onDelta(r.Content); err != nil {
			return nil, err
		}
	}
	return r, nil
}

func TestMatterSearchErrorDoesNotLeak(t *testing.T) {
	f := &fakeAI{
		searchErr: errors.New("pq: secret-table broke"),
		replies: []*moduleapi.ModelResponse{
			{ToolCalls: []moduleapi.ToolCall{{ID: "c1", Function: moduleapi.ToolCallFunction{Name: "search_matters", Arguments: `{"query":"lease"}`}}}},
			{Content: "No luck."},
		},
	}
	w := do(mount(t, f), "POST", "/chat", `{"message":"find lease"}`, false)
	if w.Code != 200 || strings.Contains(w.Body.String(), "secret") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	last := f.sent[1][len(f.sent[1])-1]
	if last.Role != "tool" || last.Content != "error: matter search failed" {
		t.Fatalf("tool message: %+v", last)
	}
}

func TestConversationErrors(t *testing.T) {
	// The host filters by agent, so a Guide or core conversation reads as not found.
	for name, c := range map[string]struct {
		err  error
		code int
	}{
		"not found":  {fmt.Errorf("%w: no rows", moduleapi.ErrNotFound), 404},
		"host error": {errors.New("db down"), 503},
	} {
		for _, method := range []string{"GET", "DELETE"} {
			f := &fakeAI{historyErr: c.err}
			w := do(mount(t, f), method, "/conversations/"+convID, "", false)
			if w.Code != c.code || strings.Contains(w.Body.String(), "db down") {
				t.Errorf("%s %s: %d %s", name, method, w.Code, w.Body)
			}
		}
	}
}

func TestToolCallsCappedPerRound(t *testing.T) {
	calls := make([]moduleapi.ToolCall, maxToolCallsRound+2)
	for i := range calls {
		calls[i] = moduleapi.ToolCall{ID: fmt.Sprint(i), Function: moduleapi.ToolCallFunction{Name: "search_matters", Arguments: `{"query":"x"}`}}
	}
	f := &fakeAI{replies: []*moduleapi.ModelResponse{{ToolCalls: calls}, {Content: "done"}}}
	w := do(mount(t, f), "POST", "/chat", `{"message":"many"}`, false)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	// Exactly one tool message per call, matched by ToolCallID; calls past the cap are not run.
	byID := map[string][]string{}
	for _, m := range f.sent[1] {
		if m.Role == "tool" {
			byID[m.ToolCallID] = append(byID[m.ToolCallID], m.Content)
		}
	}
	if len(byID) != len(calls) {
		t.Fatalf("tool messages for %d calls, want %d", len(byID), len(calls))
	}
	for i, c := range calls {
		got := byID[c.ID]
		if len(got) != 1 {
			t.Fatalf("call %s: %d tool messages", c.ID, len(got))
		}
		capped := got[0] == "error: too many tool calls"
		if capped != (i >= maxToolCallsRound) {
			t.Errorf("call %s: %q", c.ID, got[0])
		}
	}
	if f.searchCalls != maxToolCallsRound {
		t.Errorf("search ran %d times, want %d", f.searchCalls, maxToolCallsRound)
	}
}

func TestStreamValidationErrorIsJSON(t *testing.T) {
	w := do(mount(t, &fakeAI{}), "POST", "/chat", `{"message":""}`, true)
	if w.Code != 400 || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") || strings.Contains(w.Body.String(), "event:") {
		t.Fatalf("%d %q %s", w.Code, w.Header().Get("Content-Type"), w.Body)
	}
}

// servicesOnly is a host without AI services.
type servicesOnly struct{}

func (servicesOnly) Transaction(context.Context, func(moduleapi.Transaction) error) error { return nil }
func (servicesOnly) AI() moduleapi.AIServices                                             { return nil }

func mount(t *testing.T, s moduleapi.Services) http.Handler {
	t.Helper()
	var h captureHost
	Register(&h)
	mux := http.NewServeMux()
	for _, r := range h.mods[0].Routes {
		mux.Handle(r.Method+" "+r.Path, r.Handler(s))
	}
	return mux
}

func do(h http.Handler, method, path, body string, sse bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if sse {
		req.Header.Set("Accept", "text/event-stream")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

const convID = "6f1c1f4e-6f0e-4a8e-9d1a-1b2c3d4e5f60"
const matterID = "0b8a7f1e-2c3d-4e5f-8a9b-0c1d2e3f4a5b"

func TestDescriptor(t *testing.T) {
	var h captureHost
	Register(&h)
	if len(h.mods) != 1 {
		t.Fatalf("registered %d modules", len(h.mods))
	}
	m := h.mods[0]
	for _, r := range m.Routes {
		if want := map[string]moduleapi.Permission{"/chat": moduleapi.PermViewReports}[r.Path]; r.Permission != want {
			t.Errorf("%s permission %q, want %q", r.Path, r.Permission, want)
		}
	}
	if m.ID != "assistant" || m.Version != Version || len(m.Capabilities) != 1 || m.Capabilities[0] != "assistant" {
		t.Fatalf("descriptor: %+v", m)
	}
	files, err := fs.Glob(m.Migrations, "*.sql")
	if err != nil || strings.Join(files, ",") != "001_chat_history.sql,002_product_feedback_receipts.sql" {
		t.Fatalf("migrations: %v %v", files, err)
	}
	// The module owns these tables outright (core no longer creates them), and only adds.
	for _, name := range files {
		sql, _ := fs.ReadFile(m.Migrations, name)
		upper := strings.ToUpper(regexp.MustCompile(`(?m)--.*$`).ReplaceAllString(string(sql), ""))
		for _, banned := range []string{"DROP ", "RENAME", "DELETE FROM", "UPDATE ", "TRUNCATE", "INSERT "} {
			if strings.Contains(upper, banned) {
				t.Errorf("%s contains %q", name, banned)
			}
		}
	}
}

func TestChatJSONWithMatterTool(t *testing.T) {
	f := &fakeAI{
		matters: []moduleapi.MatterSummary{{ID: matterID, Name: "Lease", ClientName: "Client"}},
		replies: []*moduleapi.ModelResponse{
			{ToolCalls: []moduleapi.ToolCall{{ID: "c1", Type: "function", Function: moduleapi.ToolCallFunction{Name: "search_matters", Arguments: `{"query":"lease"}`}}}},
			{Content: "Found Lease."},
		},
	}
	w := do(mount(t, f), "POST", "/chat", `{"message":"find lease","attachments":[{"type":"matter","id":"`+matterID+`"}]}`, false)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"text":"Found Lease."`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if f.searched != "lease" || len(f.sent) != 2 {
		t.Fatalf("searched %q, calls %d", f.searched, len(f.sent))
	}
	last := f.sent[1][len(f.sent[1])-1]
	if last.Role != "tool" || !strings.Contains(last.Content, matterID) {
		t.Fatalf("tool result: %+v", last)
	}
	if !strings.Contains(f.sent[0][1].Content, "Attached records") {
		t.Fatal("attachment reference missing")
	}
}

func TestChatSSE(t *testing.T) {
	f := &fakeAI{replies: []*moduleapi.ModelResponse{{Content: "hi"}}}
	w := do(mount(t, f), "POST", "/chat", `{"message":"hello","save_conversation":true}`, true)
	if w.Header().Get("Content-Type") != "text/event-stream" {
		t.Fatalf("content type %q", w.Header().Get("Content-Type"))
	}
	body := w.Body.String()
	var events []string
	sc := bufio.NewScanner(strings.NewReader(body))
	for sc.Scan() {
		if e, ok := strings.CutPrefix(sc.Text(), "event: "); ok {
			events = append(events, e)
		}
	}
	if strings.Join(events, ",") != "delta,done" || !strings.Contains(body, `"conversation_id":"new-id"`) {
		t.Fatalf("events %v body %s", events, body)
	}
	if strings.Join(f.appended, "|") != "|matter|hello|hi" {
		t.Fatalf("appended %v", f.appended)
	}
}

func TestChatSavesConversation(t *testing.T) {
	cont := `{"message":"q","save_conversation":true,"conversation_id":"` + convID + `","attachments":[{"type":"task","id":"` + matterID + `"}]}`
	f := &fakeAI{replies: []*moduleapi.ModelResponse{{Content: "a"}}}
	w := do(mount(t, f), "POST", "/chat", cont, false)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"conversation_id":"`+convID+`"`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if f.checked != convID || strings.Join(f.agents, ",") != "matter" || f.appended[0] != convID || f.appendAtts[0].Type != "task" {
		t.Fatalf("checked %q agents %v appended %v %v", f.checked, f.agents, f.appended, f.appendAtts)
	}

	// Check fails before the model runs.
	for name, c := range map[string]struct {
		f    *fakeAI
		body string
		code int
	}{
		"expired":     {&fakeAI{checkErr: moduleapi.ErrNotFound}, cont, 404},
		"session":     {&fakeAI{checkErr: moduleapi.ErrSessionRequired}, cont, 403},
		"id only":     {&fakeAI{}, `{"message":"q","conversation_id":"` + convID + `"}`, 403},
		"bad id":      {&fakeAI{}, `{"message":"q","save_conversation":true,"conversation_id":"x"}`, 404},
		"check error": {&fakeAI{checkErr: errors.New("db down")}, cont, 503},
	} {
		w := do(mount(t, c.f), "POST", "/chat", c.body, false)
		if w.Code != c.code || len(c.f.sent) != 0 || c.f.appended != nil {
			t.Errorf("%s: %d %s sent=%d", name, w.Code, w.Body, len(c.f.sent))
		}
	}

	// A failed append still returns the reply.
	f = &fakeAI{appendErr: errors.New("db down"), replies: []*moduleapi.ModelResponse{{Content: "a"}}}
	w = do(mount(t, f), "POST", "/chat", `{"message":"q","save_conversation":true}`, false)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"history_save_failed":true`) || strings.Contains(w.Body.String(), "conversation_id") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}

	// Not asked to save: nothing appended.
	f = &fakeAI{}
	if w = do(mount(t, f), "POST", "/chat", `{"message":"q"}`, false); w.Code != 200 || f.appended != nil {
		t.Fatalf("%d appended %v", w.Code, f.appended)
	}
}

func TestTaskTools(t *testing.T) {
	const taskID = "1a2b3c4d-5e6f-4a1b-8c2d-3e4f5a6b7c8d"
	call := func(id, name, args string) moduleapi.ToolCall {
		return moduleapi.ToolCall{ID: id, Function: moduleapi.ToolCallFunction{Name: name, Arguments: args}}
	}
	f := &fakeAI{
		tasks: []moduleapi.Task{{ID: taskID, MatterID: matterID, Title: "File", DueDate: "2026-01-02"}},
		replies: []*moduleapi.ModelResponse{
			{ToolCalls: []moduleapi.ToolCall{
				call("a", "list_matter_tasks", `{"matter_id":"`+matterID+`"}`),
				call("b", "list_my_deadlines", `{"period":"overdue"}`),
				call("c", "get_task", `{"task_id":"`+taskID+`"}`),
				call("d", "get_task", `{"task_id":"`+matterID+`"}`),
				call("e", "list_my_deadlines", `{"period":"someday"}`),
				call("f", "list_matter_tasks", `{"matter_id":"`+matterID+`","limit":500}`),
			}},
			{Content: "done"},
		},
	}
	if w := do(mount(t, f), "POST", "/chat", `{"message":"tasks"}`, false); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	got := map[string]string{}
	for _, m := range f.sent[1] {
		if m.Role == "tool" {
			got[m.ToolCallID] = m.Content
		}
	}
	if !strings.Contains(got["a"], `"total":1`) || !strings.Contains(got["a"], `"due_date":"2026-01-02"`) || !strings.Contains(got["a"], `"assignee_user_id":null`) {
		t.Errorf("list_matter_tasks: %s", got["a"])
	}
	if f.period != "overdue" || !strings.Contains(got["b"], taskID) {
		t.Errorf("list_my_deadlines: %q %s", f.period, got["b"])
	}
	if !strings.Contains(got["c"], `"title":"File"`) || got["d"] != "error: task not found" {
		t.Errorf("get_task: %s / %s", got["c"], got["d"])
	}
	if !strings.HasPrefix(got["e"], "error:") || got["f"] != "error: invalid page" {
		t.Errorf("bad args: %s / %s", got["e"], got["f"])
	}
}

func TestChatSSEHostErrorDoesNotLeak(t *testing.T) {
	f := &fakeAI{chatErr: errors.New("provider secret-key rejected")}
	w := do(mount(t, f), "POST", "/chat", `{"message":"hello"}`, true)
	if w.Code != 503 || strings.Contains(w.Body.String(), "event:") || strings.Contains(w.Body.String(), "secret") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

// A host refusal before anything streams keeps the JSON path's status.
func TestChatSSEFirstRoundHostErrorKeepsStatus(t *testing.T) {
	f := &fakeAI{chatErr: fmt.Errorf("%w: secret", moduleapi.ErrAIOff)}
	w := do(mount(t, f), "POST", "/chat", `{"message":"hello"}`, true)
	if w.Code != 403 || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") || strings.Contains(w.Body.String(), "secret") {
		t.Fatalf("%d %q %s", w.Code, w.Header().Get("Content-Type"), w.Body)
	}
}

func TestChatToolLimit(t *testing.T) {
	call := &moduleapi.ModelResponse{ToolCalls: []moduleapi.ToolCall{{ID: "c", Function: moduleapi.ToolCallFunction{Name: "get_matter", Arguments: `{"matter_id":"bad"}`}}}}
	f := &fakeAI{replies: []*moduleapi.ModelResponse{call, call, call, call, {Content: "partial"}}}
	w := do(mount(t, f), "POST", "/chat", `{"message":"loop"}`, false)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "partial") || !strings.Contains(w.Body.String(), "incomplete") || len(f.sent) != maxToolRounds+1 {
		t.Fatalf("%d %s calls=%d", w.Code, w.Body, len(f.sent))
	}
	if !strings.Contains(f.sent[1][len(f.sent[1])-1].Content, "error: matter not found") {
		t.Fatal("bad matter id should return a fixed tool error")
	}
}

func TestChatValidation(t *testing.T) {
	h := mount(t, &fakeAI{})
	long := strings.Repeat("a", MaxMessageRunes+1)
	cases := map[string]struct {
		body string
		code int
	}{
		"bad json":       {`{`, 400},
		"empty":          {`{"message":""}`, 400},
		"blank":          {`{"message":" \n\t "}`, 400},
		"unknown agent":  {`{"message":"x","agent":"guide"}`, 400},
		"too long":       {`{"message":"` + long + `"}`, 400},
		"system history": {`{"message":"x","history":[{"role":"system","content":"y"}]}`, 400},
		"tool history":   {`{"message":"x","history":[{"role":"assistant","content":"y","tool_call_id":"z"}]}`, 400},
		"contact attach": {`{"message":"x","attachments":[{"type":"contact","id":"` + matterID + `"}]}`, 400},
		"bad attach id":  {`{"message":"x","attachments":[{"type":"matter","id":"1"}]}`, 400},
		"too large":      {`{"message":"` + strings.Repeat("a", MaxRequestBytes) + `"}`, 413},
	}
	for name, c := range cases {
		if w := do(h, "POST", "/chat", c.body, false); w.Code != c.code {
			t.Errorf("%s: got %d %s", name, w.Code, w.Body)
		}
	}
	hist := make([]string, MaxHistoryMessages+1)
	for i := range hist {
		hist[i] = `{"role":"user","content":"x"}`
	}
	if w := do(h, "POST", "/chat", `{"message":"x","history":[`+strings.Join(hist, ",")+`]}`, false); w.Code != 400 {
		t.Errorf("history limit: %d", w.Code)
	}
}

func TestHostErrorsMapLikeCore(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		code int
	}{
		"ai off":    {fmt.Errorf("%w: secret", moduleapi.ErrAIOff), 403},
		"session":   {fmt.Errorf("%w: secret", moduleapi.ErrSessionRequired), 403},
		"workspace": {fmt.Errorf("%w: secret", moduleapi.ErrWorkspaceRequired), 403},
		"invalid":   {fmt.Errorf("%w: secret", moduleapi.ErrInvalid), 400},
		"other":     {errors.New("secret"), 503},
	} {
		h := mount(t, &fakeAI{chatErr: c.err, historyErr: c.err})
		for _, r := range [][3]string{{"POST", "/chat", `{"message":"x"}`}, {"GET", "/conversations", ""}, {"GET", "/conversations/" + convID, ""}, {"DELETE", "/conversations/" + convID, ""}} {
			w := do(h, r[0], r[1], r[2], false)
			if w.Code != c.code || strings.Contains(w.Body.String(), "secret") {
				t.Errorf("%s %s %s: %d %s", name, r[0], r[1], w.Code, w.Body)
			}
		}
	}
}

func TestHostWithoutAIServicesFailsClosed(t *testing.T) {
	h := mount(t, servicesOnly{})
	for _, c := range [][2]string{{"POST", "/chat"}, {"GET", "/conversations"}, {"GET", "/conversations/" + convID}, {"DELETE", "/conversations/" + convID}} {
		if w := do(h, c[0], c[1], `{"message":"x"}`, false); w.Code != 503 {
			t.Errorf("%s %s: %d", c[0], c[1], w.Code)
		}
	}
}

func TestConversations(t *testing.T) {
	f := &fakeAI{
		convs: []moduleapi.ConversationSummary{{ID: convID, Agent: "matter", Title: "t", UpdatedAt: time.Unix(0, 0).UTC()}},
		msgs:  []moduleapi.ChatMessage{{Role: "user", Content: "q", Attachments: []moduleapi.Attachment{{Type: "matter", ID: matterID}}}, {Role: "assistant", Content: "a"}},
	}
	h := mount(t, f)

	w := do(h, "GET", "/conversations", "", false)
	var list []conversationJSON
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &list) != nil || len(list) != 1 || list[0].ID != convID {
		t.Fatalf("list %d %s", w.Code, w.Body)
	}
	if w.Header().Get("Cache-Control") != "private, no-store" || strings.Join(f.agents, ",") != "matter,feedback" {
		t.Fatalf("headers/agents: %q %v", w.Header().Get("Cache-Control"), f.agents)
	}

	w = do(h, "GET", "/conversations/"+convID, "", false)
	var msgs []messageJSON
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &msgs) != nil || len(msgs) != 2 || msgs[0].Attachments[0].ID != matterID {
		t.Fatalf("get %d %s", w.Code, w.Body)
	}

	if w = do(h, "DELETE", "/conversations/"+convID, "", false); w.Code != 200 || f.deleted != convID || strings.Join(f.delAgents, ",") != "matter,feedback" {
		t.Fatalf("delete %d %s agents %v", w.Code, w.Body, f.delAgents)
	}

	for _, m := range []string{"GET", "DELETE"} {
		if w = do(h, m, "/conversations/not-a-uuid", "", false); w.Code != 404 {
			t.Errorf("%s bad id: %d", m, w.Code)
		}
	}
}

// TestNoCoreInternalImports fails if any package depends on core internals.
func TestNoCoreInternalImports(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "-test", "./...").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	for _, p := range strings.Fields(string(out)) {
		if strings.HasPrefix(p, "github.com/lawyerlabs/linchpin/") &&
			!strings.HasPrefix(p, "github.com/lawyerlabs/linchpin/pkg/moduleapi") &&
			!strings.HasPrefix(p, "github.com/lawyerlabs/linchpin/ee/assistant") {
			t.Errorf("forbidden core import: %s", p)
		}
	}
}
