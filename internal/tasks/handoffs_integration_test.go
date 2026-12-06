//go:build integration

package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestColumnHandoffs(t *testing.T) {
	ctx := context.Background()
	pool := testutil.SetupTestDB(t)
	firm := testutil.CreateTestTenant(t, pool)
	db, err := database.NewGormDBFromPool(ctx, pool)
	require.NoError(t, err)
	r := New(db)
	member := func(role string) Scope {
		id := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.invalid")
		testutil.AddUserToTenant(t, pool, firm.ID, id, role)
		return Scope{Schema: firm.SchemaName, Tenant: firm.ID, Actor: id}
	}
	admin, staff := member("admin"), member("accountant")
	members := tenant.NewGORMRepository(db)
	bot, err := members.CreateAgentMember(ctx, firm.ID, admin.Actor, "Drafting agent")
	require.NoError(t, err)
	agent := Scope{Schema: firm.SchemaName, Tenant: firm.ID, Actor: bot.ID}
	contactsSvc := contacts.NewService(pool)
	client, err := contactsSvc.Create(ctx, firm.ID, firm.SchemaName, &contacts.CreateContactRequest{Name: "Example client", ContactType: contacts.ContactTypeCustomer})
	require.NoError(t, err)
	matter, err := contactsSvc.CreateMatter(ctx, firm.ID, firm.SchemaName, client.ID, "Example matter")
	require.NoError(t, err)
	board, err := r.SaveBoard(ctx, admin, "", "Drafting")
	require.NoError(t, err)
	column := func(name string) Column {
		c, err := r.SaveColumn(ctx, admin, Column{BoardID: board.ID, Name: name})
		require.NoError(t, err)
		return c
	}
	inbox, working, review, done := column("Inbox"), column("Draft"), column("Review"), column("Done")
	handoff := ColumnHandoff{HandlerID: bot.ID, Instructions: "First prompt", ReviewColumnID: review.ID, NextColumnID: done.ID, BackColumnID: working.ID}
	working.Handoff = &handoff
	_, err = r.SaveColumn(ctx, staff, working)
	require.ErrorIs(t, err, ErrForbidden)
	bad := handoff
	bad.NextColumnID = uuid.NewString()
	working.Handoff = &bad
	_, err = r.SaveColumn(ctx, admin, working)
	require.Error(t, err)
	working.Handoff = &handoff
	_, err = r.SaveColumn(ctx, admin, working)
	require.NoError(t, err)
	working.Handoff = nil // An older client updates the name without changing the handoff.
	working.Name = "Drafting"
	_, err = r.SaveColumn(ctx, admin, working)
	require.NoError(t, err)
	selected := func() *ColumnHandoff {
		cols, err := r.Columns(ctx, admin, board.ID)
		require.NoError(t, err)
		for _, c := range cols {
			if c.ID == working.ID {
				return c.Handoff
			}
		}
		t.Fatal("working column missing")
		return nil
	}
	saved := selected()
	require.NotNil(t, saved)
	require.Equal(t, bot.Name, saved.HandlerName)
	require.Equal(t, auth.RoleAgent, saved.HandlerRole)

	inbox.Handoff = &ColumnHandoff{HandlerID: staff.Actor}
	_, err = r.SaveColumn(ctx, admin, inbox)
	require.NoError(t, err)
	item, err := r.Create(ctx, admin, Task{MatterID: matter.ID, BoardID: board.ID, ColumnID: inbox.ID, Title: "Draft a letter"})
	require.NoError(t, err)
	require.Equal(t, &staff.Actor, item.AssigneeUserID)
	private, err := contactsSvc.CreateMatter(ctx, firm.ID, firm.SchemaName, client.ID, "Restricted")
	require.NoError(t, err)
	require.NoError(t, contactsSvc.SetMatterAccess(ctx, firm.ID, firm.SchemaName, private.ID, admin.Actor, true, []string{admin.Actor}))
	_, err = r.Create(ctx, admin, Task{MatterID: private.ID, BoardID: board.ID, ColumnID: inbox.ID, Title: "Private task"})
	require.ErrorIs(t, err, contacts.ErrMatterNotFound)
	move := func(ctx context.Context, c Column) (Task, error) {
		raw, err := json.Marshal(c.ID)
		require.NoError(t, err)
		return r.Patch(ctx, admin, item.ID, "", map[string]json.RawMessage{"column_id": raw})
	}

	// A failed enqueue must also roll back the move, assignment and task history.
	history, err := r.History(ctx, admin, item.ID)
	require.NoError(t, err)
	undo := errors.New("rollback test constraint")
	err = database.InTransaction(ctx, db, func(ctx context.Context) error {
		if err := database.Session(ctx, db).Exec("ALTER TABLE public.agent_runs ADD CONSTRAINT test_handoff_rejected CHECK (task_id <> '" + uuid.MustParse(item.ID).String() + "') NOT VALID").Error; err != nil {
			return err
		}
		_, err := move(ctx, working)
		require.ErrorContains(t, err, "test_handoff_rejected")
		return undo
	})
	require.ErrorIs(t, err, undo)
	current, err := r.Get(ctx, admin, item.ID, "")
	require.NoError(t, err)
	require.Equal(t, inbox.ID, current.ColumnID)
	require.Equal(t, &staff.Actor, current.AssigneeUserID)
	unchanged, err := r.History(ctx, admin, item.ID)
	require.NoError(t, err)
	require.Equal(t, history, unchanged)

	first, err := move(ctx, working)
	require.NoError(t, err)
	require.Equal(t, "queued", first.RunStatus)
	require.Equal(t, &bot.ID, first.AssigneeUserID)
	_, err = move(ctx, working)
	require.NoError(t, err)
	// Leave and reenter before claim; a second handoff still reuses the queued run.
	_, err = move(ctx, done)
	require.NoError(t, err)
	_, err = move(ctx, working)
	require.NoError(t, err)
	runs, err := r.RecentAgentRuns(ctx, admin, bot.ID)
	require.NoError(t, err)
	require.Len(t, runs, 1)
	history, err = r.History(ctx, admin, item.ID)
	require.NoError(t, err)
	var granted, reused bool
	for _, e := range history {
		if e.Field != "handoff" {
			continue
		}
		var h struct {
			HandlerID string `json:"handler_id"`
			Queued    bool   `json:"queued"`
		}
		require.NoError(t, json.Unmarshal(e.NewValue, &h))
		if h.HandlerID == bot.ID {
			if h.Queued {
				granted = true
			} else {
				reused = true
			}
		}
	}
	require.True(t, granted)
	require.True(t, reused)
	alternate := column("After approval")
	handoff.NextColumnID = alternate.ID
	handoff.Instructions = "Revised prompt"
	working.Handoff = &handoff
	_, err = r.SaveColumn(ctx, admin, working)
	require.NoError(t, err)
	require.ErrorIs(t, r.DeleteColumn(ctx, admin, board.ID, done.ID), ErrReviewConflict)
	cred, err := r.IssueRunner(ctx, admin, bot.ID)
	require.NoError(t, err)
	claim := func() (context.Context, *auth.Claims, *RunClaim) {
		run, err := r.ClaimAgentRun(ctx, agent, cred.ID)
		require.NoError(t, err)
		require.NotNil(t, run)
		claims, err := r.ValidateAPIToken(ctx, run.Token)
		require.NoError(t, err)
		return context.WithValue(ctx, auth.ClaimsContextKey, claims), claims, run
	}
	runCtx, claims, run := claim()
	require.Equal(t, "First prompt", run.Instructions)
	require.Equal(t, working.ID, claims.AgentReview.ChangesColumnID)
	require.Equal(t, done.ID, claims.AgentReview.ApprovedColumnID)
	firstDraft, err := r.AgentSubmitDraft(runCtx, agent, item.ID, DraftSubmission{Body: "Version one"}, claims.AgentReview)
	require.NoError(t, err)
	require.False(t, firstDraft.CanReview)
	waiting, err := r.List(ctx, admin, Filter{NeedsMyReview: true})
	require.NoError(t, err)
	require.Len(t, waiting.Items, 1)
	require.Equal(t, item.ID, waiting.Items[0].ID)
	_, err = r.DecideReview(ctx, admin, item.ID, ReviewInput{Version: 1, Decision: "request_changes"})
	require.NoError(t, err)
	runCtx, claims, run = claim()
	require.Equal(t, "Revised prompt", run.Instructions)
	_, err = r.AgentSubmitDraft(runCtx, agent, item.ID, DraftSubmission{ExpectedVersion: 1, Body: "Version two"}, claims.AgentReview)
	require.NoError(t, err)
	_, err = r.DecideReview(ctx, admin, item.ID, ReviewInput{Version: 2, Decision: "approve"})
	require.NoError(t, err)
	current, err = r.Get(ctx, admin, item.ID, "")
	require.NoError(t, err)
	require.Equal(t, alternate.ID, current.ColumnID)
	// A non-lawyer admin's approval and an agent's denial use the existing review policy.
	require.Equal(t, "finished", current.RunStatus)

	item, err = r.Create(ctx, admin, Task{BoardID: board.ID, MatterID: matter.ID, ColumnID: working.ID, Title: "Another letter"})
	require.NoError(t, err)
	_, _, run = claim()
	progress := "Provider unavailable"
	require.NoError(t, r.ReportAgentRun(ctx, agent, cred.ID, run.ID, "failed", &progress))
	page, err := r.List(ctx, admin, Filter{BoardID: board.ID})
	require.NoError(t, err)
	var failed Task
	for _, v := range page.Items {
		if v.ID == item.ID {
			failed = v
		}
	}
	require.Equal(t, "failed", failed.RunStatus)
	require.Equal(t, progress, failed.RunProgress)

	expiring, err := r.Create(ctx, admin, Task{BoardID: board.ID, MatterID: matter.ID, ColumnID: working.ID, Title: "Draft pending"})
	require.NoError(t, err)
	_, _, run = claim()
	_, err = pool.Exec(ctx, "UPDATE public.agent_runs SET expires_at=now()-interval '1 second',progress='Processing' WHERE id=$1", run.ID)
	require.NoError(t, err)
	expired, err := r.Get(ctx, admin, expiring.ID, "")
	require.NoError(t, err)
	require.Equal(t, "failed", expired.RunStatus)
	require.Contains(t, expired.RunProgress, "expired")
	require.NotContains(t, expired.RunProgress, "Processing")

	require.NoError(t, members.RevokeAgentMember(ctx, firm.ID, admin.Actor, bot.ID))
	require.Nil(t, selected())
	unassigned, err := r.Create(ctx, admin, Task{BoardID: board.ID, MatterID: matter.ID, ColumnID: working.ID, Title: "No agent"})
	require.NoError(t, err)
	require.Nil(t, unassigned.AssigneeUserID)
	require.Empty(t, unassigned.RunStatus)
}
