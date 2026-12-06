package ai

import (
	"context"
	"testing"

	"github.com/lawyerlabs/linchpin/internal/contacts"

	"github.com/stretchr/testify/require"
)

func TestJournalToolsRequireAuthenticatedActor(t *testing.T) {
	agent := NewAgent(nil, Services{})
	req := &ChatRequest{TenantID: "tenant-1", SchemaName: "tenant_schema", UserID: "user-1"}
	for _, name := range []string{"list_journal_entries", "get_journal_entry"} {
		_, _, err := agent.dispatch(context.Background(), req, ToolCall{Function: FunctionCall{Name: name, Arguments: "{}"}})
		require.ErrorContains(t, err, "unavailable")
	}
}

type visibleMatterRepository struct {
	contacts.Repository
	userID, matterID string
}

func (r *visibleMatterRepository) GetVisibleMatter(_ context.Context, _, _, matterID, userID string) (*contacts.Matter, error) {
	r.userID, r.matterID = userID, matterID
	if matterID != "m-visible" {
		return nil, contacts.ErrMatterNotFound
	}
	return &contacts.Matter{ID: matterID, Name: "Lease", ContactID: "c-1"}, nil
}

func TestGetMatterUsesVisibility(t *testing.T) {
	repo := &visibleMatterRepository{}
	agent := NewAgent(nil, Services{Contacts: contacts.NewServiceWithRepository(repo)})
	req := &ChatRequest{TenantID: "tenant-1", SchemaName: "s", UserID: "user-1", Agent: MatterAssistant, TasksOnly: true}
	out, _, err := agent.dispatch(context.Background(), req, ToolCall{Function: FunctionCall{Name: "get_matter", Arguments: `{"matter_id":"m-visible"}`}})
	require.NoError(t, err)
	require.Contains(t, out, `"name":"Lease"`)
	require.Equal(t, "user-1", repo.userID)
	_, _, err = agent.dispatch(context.Background(), req, ToolCall{Function: FunctionCall{Name: "get_matter", Arguments: `{"matter_id":"m-hidden"}`}})
	require.ErrorContains(t, err, "not found")
	_, _, err = agent.dispatch(context.Background(), &ChatRequest{TenantID: "tenant-1", Agent: MatterAssistant}, ToolCall{Function: FunctionCall{Name: "get_matter", Arguments: `{"matter_id":"m-visible"}`}})
	require.ErrorContains(t, err, "unavailable")
}
