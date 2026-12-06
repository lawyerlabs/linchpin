//go:build integration

package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestExactDraftReview(t *testing.T) {
	ctx := context.Background()
	pool := testutil.SetupTestDB(t)
	firm := testutil.CreateTestTenant(t, pool)
	other := testutil.CreateTestTenant(t, pool)
	db, err := database.NewGormDBFromPool(ctx, pool)
	require.NoError(t, err)
	repo := New(db)
	matters := contacts.NewService(pool)
	member := func(role string) Scope {
		id := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.com")
		testutil.AddUserToTenant(t, pool, firm.ID, id, role)
		return Scope{firm.SchemaName, firm.ID, id}
	}
	owner, admin, staff, viewer := member("owner"), member("admin"), member("accountant"), member("viewer")
	contact, err := matters.Create(ctx, firm.ID, firm.SchemaName, &contacts.CreateContactRequest{Name: "Example", ContactType: contacts.ContactTypeCustomer})
	require.NoError(t, err)
	matter, err := matters.CreateMatter(ctx, firm.ID, firm.SchemaName, contact.ID, "Acquisition")
	require.NoError(t, err)
	sibling, err := matters.CreateMatter(ctx, firm.ID, firm.SchemaName, contact.ID, "Lease")
	require.NoError(t, err)
	board, err := repo.SaveBoard(ctx, owner, "", "Drafting")
	require.NoError(t, err)
	column := func(name string, position int) string {
		col, err := repo.SaveColumn(ctx, owner, Column{BoardID: board.ID, Name: name, Position: position, Completed: position == 2})
		require.NoError(t, err)
		return col.ID
	}
	changes, review, approved := column("Draft", 0), column("Review", 1), column("Approved", 2)
	task := func(title string) Task {
		task, err := repo.Create(ctx, staff, Task{MatterID: matter.ID, Title: title, BoardID: board.ID, ColumnID: changes})
		require.NoError(t, err)
		return task
	}
	first, second := task("Transfer"), task("Closing letter")
	var previous, replacement Task
	for _, target := range []*Task{&previous, &replacement} {
		*target = task("Whole matter candidate")
	}
	marker := map[string]json.RawMessage{"whole_matter": json.RawMessage("true")}
	markerStart := make(chan struct{})
	markerResults := make(chan error, 2)
	for _, candidate := range []Task{previous, replacement} {
		go func() {
			<-markerStart
			_, err := repo.Patch(ctx, owner, candidate.ID, "", marker)
			markerResults <- err
		}()
	}
	close(markerStart)
	firstMark, secondMark := <-markerResults, <-markerResults
	require.True(t, (firstMark == nil) != (secondMark == nil), "exactly one concurrent marker is admitted")
	page, err := repo.List(ctx, owner, Filter{WholeMatter: true, MatterID: matter.ID})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	stageTask := page.Items[0]
	require.True(t, stageTask.WholeMatter)
	events, err := repo.History(ctx, owner, stageTask.ID)
	require.NoError(t, err)
	require.Equal(t, "whole_matter", events[len(events)-1].Field)
	_, err = repo.Create(ctx, owner, Task{WholeMatter: true, MatterID: sibling.ID, Title: "Lease stage", BoardID: board.ID, ColumnID: approved})
	require.NoError(t, err)

	draft := DraftSubmission{Body: "Version one", SourceRefs: []string{"Synthetic instructions §1"}, ReviewColumnID: review, ApprovedColumnID: approved, ChangesColumnID: changes}
	_, err = repo.SubmitDraft(ctx, owner, stageTask.ID, draft)
	require.ErrorIs(t, err, ErrStepTaskRequired)
	for _, task := range []Task{first, second} {
		state, err := repo.SubmitDraft(ctx, staff, task.ID, draft)
		require.NoError(t, err)
		require.False(t, state.CanReview)
		require.Len(t, state.Drafts, 1)
		require.Equal(t, draft.SourceRefs, state.Drafts[0].SourceRefs)
	}
	count := func(actor Scope, filter Filter, want int64) {
		page, err := repo.List(ctx, actor, filter)
		require.NoError(t, err)
		require.Equal(t, want, page.Total)
	}
	_, err = repo.Patch(ctx, owner, first.ID, "", marker)
	require.ErrorIs(t, err, ErrStepTaskRequired)
	count(staff, Filter{NeedsMyReview: true}, 0)
	count(admin, Filter{NeedsMyReview: true}, 2)
	count(viewer, Filter{PendingReview: true}, 2)
	count(owner, Filter{MatterID: sibling.ID, PendingReview: true}, 0)
	_, err = repo.DecideReview(ctx, viewer, first.ID, ReviewInput{1, "approve"})
	require.ErrorIs(t, err, ErrForbidden)
	_, err = repo.DecideReview(ctx, staff, first.ID, ReviewInput{1, "approve"})
	require.ErrorIs(t, err, ErrForbidden)
	_, err = repo.Review(ctx, Scope{other.SchemaName, other.ID, owner.Actor}, first.ID)
	require.Error(t, err)
	move := func(dest string) error {
		raw, _ := json.Marshal(dest)
		_, err := repo.Patch(ctx, staff, first.ID, "", map[string]json.RawMessage{"column_id": raw})
		return err
	}
	require.ErrorIs(t, move(approved), ErrReviewConflict)
	table := func(name string) string { return pgx.Identifier{firm.SchemaName, name}.Sanitize() }
	_, err = pool.Exec(ctx, "CREATE TRIGGER fail_review_audit BEFORE INSERT ON "+table("matter_task_events")+" FOR EACH STATEMENT EXECUTE FUNCTION reject_task_history_mutation()")
	require.NoError(t, err)
	_, err = repo.DecideReview(ctx, admin, first.ID, ReviewInput{1, "approve"})
	require.Error(t, err)
	state, err := repo.Review(ctx, owner, first.ID)
	require.NoError(t, err)
	require.Empty(t, state.Decisions)
	current, err := repo.Get(ctx, owner, first.ID, "")
	require.NoError(t, err)
	require.Equal(t, review, current.ColumnID)
	_, err = pool.Exec(ctx, "DROP TRIGGER fail_review_audit ON "+table("matter_task_events"))
	require.NoError(t, err)
	assertWorkspace := func(wantReviews int) {
		rows, err := matters.ListWorkspaceMatters(ctx, firm.ID, firm.SchemaName, admin.Actor)
		require.NoError(t, err)
		require.Len(t, rows, 2)
		require.Equal(t, matter.ID, rows[0].ID)
		require.Equal(t, wantReviews, rows[0].OutstandingReviews)
		require.NotNil(t, rows[0].Stage)
		require.Equal(t, "Drafting › Draft", *rows[0].Stage)
		require.Equal(t, sibling.ID, rows[1].ID)
		require.Zero(t, rows[1].OutstandingReviews)
		require.NotNil(t, rows[1].Stage)
		require.Equal(t, "Drafting › Approved", *rows[1].Stage)
	}
	assertWorkspace(2)
	state, err = repo.DecideReview(ctx, admin, first.ID, ReviewInput{1, "approve"})
	require.NoError(t, err)
	require.Len(t, state.Decisions, 1)
	require.Equal(t, admin.Actor, state.Decisions[0].ReviewerID)
	require.False(t, state.Decisions[0].DecidedAt.IsZero())
	count(owner, Filter{PendingReview: true}, 1)
	assertWorkspace(1)
	current, err = repo.Get(ctx, owner, first.ID, "")
	require.NoError(t, err)
	require.Equal(t, approved, current.ColumnID)
	require.ErrorIs(t, move(review), ErrReviewConflict)
	draft.ExpectedVersion = 1
	draft.Body = "Revised version two"
	state, err = repo.SubmitDraft(ctx, staff, first.ID, draft)
	require.NoError(t, err)
	require.Len(t, state.Drafts, 2)
	_, err = repo.DecideReview(ctx, admin, first.ID, ReviewInput{1, "approve"})
	require.ErrorIs(t, err, ErrReviewConflict)
	count(admin, Filter{NeedsMyReview: true}, 2)
	_, err = pool.Exec(ctx, "UPDATE "+table("matters")+" SET responsible_lawyer_id=$1 WHERE id=$2", staff.Actor, matter.ID)
	require.NoError(t, err)
	count(staff, Filter{NeedsMyReview: true}, 2)
	state, err = repo.DecideReview(ctx, staff, first.ID, ReviewInput{2, "request_changes"})
	require.NoError(t, err)
	require.Len(t, state.Decisions, 2)
	require.ErrorIs(t, move(approved), ErrReviewConflict)
	draft.ExpectedVersion = 2
	_, err = repo.SubmitDraft(ctx, staff, first.ID, draft)
	require.NoError(t, err)
	draft.ExpectedVersion = 3
	draft.Body = "Concurrent revision"
	start := make(chan struct{})
	revision := make(chan error, 1)
	decision := make(chan error, 1)
	go func() { <-start; _, err := repo.SubmitDraft(ctx, staff, first.ID, draft); revision <- err }()
	go func() {
		<-start
		_, err := repo.DecideReview(ctx, admin, first.ID, ReviewInput{3, "approve"})
		decision <- err
	}()
	close(start)
	require.NoError(t, <-revision)
	err = <-decision
	require.True(t, err == nil || errors.Is(err, ErrReviewConflict))
	state, err = repo.Review(ctx, owner, first.ID)
	require.NoError(t, err)
	require.Equal(t, 4, state.Drafts[0].Version)
	require.Less(t, state.Decisions[0].Version, 4)
	count(owner, Filter{PendingReview: true}, 2)
	require.NoError(t, matters.SetMatterAccess(ctx, firm.ID, firm.SchemaName, matter.ID, owner.Actor, true, nil))
	count(admin, Filter{NeedsMyReview: true}, 0)
	_, err = repo.DecideReview(ctx, admin, first.ID, ReviewInput{4, "approve"})
	require.Error(t, err)
	_, err = repo.Review(ctx, admin, first.ID)
	require.Error(t, err)
	_, err = pool.Exec(ctx, "UPDATE "+table("task_drafts")+" SET body='different' WHERE task_id=$1", first.ID)
	require.ErrorContains(t, err, "append only")
	_, err = pool.Exec(ctx, "DELETE FROM "+table("task_review_decisions")+" WHERE task_id=$1", first.ID)
	require.ErrorContains(t, err, "append only")
}
