//go:build chatmcp

package ai

import (
	"context"
	"fmt"

	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/lawyerlabs/linchpin/internal/contacts"

	"github.com/stretchr/testify/require"
)

func TestInternalChatTaskMCP(t *testing.T) {
	t.Chdir("../..")
	const tenantID = "98899fea-b76a-4ed7-ba42-eaba59230af5"
	const taskID = "e342b4cf-b0d1-4784-b6b2-eb276204b611"
	var calls atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/api/v1/tenants/"+tenantID+"/tasks/"+taskID || r.Method != http.MethodPatch || r.Header.Get("Authorization") != "Bearer synthetic-session" {
			http.Error(w, "wrong identity, tenant or operation", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"title":"updated"}`))
	}))
	defer api.Close()
	base, err := url.Parse(api.URL)
	require.NoError(t, err)
	ctx := t.Context()
	s, err := OpenTaskSession(ctx, base.Port(), tenantID, "synthetic-session")
	require.NoError(t, err)
	defer s.Close()
	a := &Agent{}
	req := &ChatRequest{TaskSession: s, TasksOnly: true}
	call := ToolCall{Function: FunctionCall{Name: "update_task", Arguments: `{"task_id":"` + taskID + `","title":"updated"}`}}
	result, _, err := a.dispatch(ctx, req, call)
	require.NoError(t, err)
	require.JSONEq(t, `{"title":"updated"}`, result)
	call.Function.Arguments = `{"task_id":"` + taskID + `","user_id":"invented"}`
	_, _, err = a.dispatch(ctx, req, call)
	require.Error(t, err)
	call.Function.Name = "list_invoices"
	_, _, err = a.dispatch(ctx, req, call)
	require.Error(t, err)
	require.EqualValues(t, 1, calls.Load())
}

type chatMCPModel struct {
	next []*Response
}

func (m *chatMCPModel) Chat(context.Context, []Message, []ToolDef, string) (*Response, error) {
	reply := m.next[0]
	m.next = m.next[1:]
	return reply, nil
}

type chatMatterSearch struct {
	contacts.Repository
	matches []contacts.MatterSearchResult
}

func (s chatMatterSearch) SearchMatters(_ context.Context, schema, tenantID, actor, query string) ([]contacts.MatterSearchResult, error) {
	if schema != "workspace_schema" || tenantID != "98899fea-b76a-4ed7-ba42-eaba59230af5" || actor != "signed-in-actor" || query != "lease" {
		return nil, fmt.Errorf("unexpected search context")
	}
	return s.matches, nil
}

func TestMatterAssistantMCPUsesTheMatchedMatterAndActor(t *testing.T) {
	t.Chdir("../..")
	const tenantID = "98899fea-b76a-4ed7-ba42-eaba59230af5"
	const matterID = "e342b4cf-b0d1-4784-b6b2-eb276204b611"
	var calls atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/api/v1/tenants/"+tenantID+"/matters/"+matterID+"/tasks" ||
			r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer synthetic-session" {
			http.Error(w, "wrong identity, tenant or operation", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"title":"Renewal"}`))
	}))
	defer api.Close()
	base, err := url.Parse(api.URL)
	require.NoError(t, err)
	session, err := OpenTaskSession(t.Context(), base.Port(), tenantID, "synthetic-session")
	require.NoError(t, err)
	defer session.Close()

	for _, tc := range []struct {
		name      string
		matches   []contacts.MatterSearchResult
		targetID  string
		viewer    bool
		wantCalls int32
	}{
		{"ambiguous results", []contacts.MatterSearchResult{{ID: matterID}, {ID: "another"}}, matterID, false, 0},
		{"wrong matched matter", []contacts.MatterSearchResult{{ID: "another"}}, matterID, false, 0},
		{"viewer cannot write", []contacts.MatterSearchResult{{ID: matterID}}, matterID, true, 0},
		{"matched matter", []contacts.MatterSearchResult{{ID: matterID}}, matterID, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls.Store(0)
			model := &chatMCPModel{next: []*Response{
				{ToolCalls: []ToolCall{{ID: "search", Function: FunctionCall{Name: "search_matters", Arguments: `{"query":"lease"}`}}}},
				{ToolCalls: []ToolCall{{ID: "create", Function: FunctionCall{Name: "create_task", Arguments: fmt.Sprintf(
					`{"title":"Renewal","matter_id":%q,"board_id":%q,"column_id":%q}`, tc.targetID, matterID, matterID)}}}},
				{Content: "Turn complete."},
			}}
			agent := NewAgent(model, Services{Contacts: contacts.NewServiceWithRepository(chatMatterSearch{matches: tc.matches})})
			_, err := agent.Chat(t.Context(), &ChatRequest{
				Agent: MatterAssistant, TenantID: tenantID, SchemaName: "workspace_schema", UserID: "signed-in-actor",
				Message: "Find the lease and add a renewal task.", TaskSession: session, TasksOnly: tc.viewer,
			})
			require.NoError(t, err)
			require.Equal(t, tc.wantCalls, calls.Load())
		})
	}
}
