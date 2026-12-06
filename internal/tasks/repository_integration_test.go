//go:build integration

package tasks

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestMatterTaskWorkflow(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	ctx := context.Background()
	firm := testutil.CreateTestTenant(t, pool)
	other := testutil.CreateTestTenant(t, pool)
	db, err := database.NewGormDBFromPool(ctx, pool)
	require.NoError(t, err)
	r := New(db)
	person := func(role string) Scope {
		id := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.com")
		_, err := pool.Exec(ctx, "INSERT INTO public.tenant_users(tenant_id,user_id,role) VALUES ($1,$2,$3)", firm.ID, id, role)
		require.NoError(t, err)
		return Scope{firm.SchemaName, firm.ID, id}
	}
	owner := person("owner")
	staff := person("accountant")
	viewer := person("viewer")
	matters := contacts.NewService(pool)
	c, err := matters.Create(ctx, firm.ID, firm.SchemaName, &contacts.CreateContactRequest{Name: "Example", ContactType: contacts.ContactTypeCustomer})
	require.NoError(t, err)
	m, err := matters.CreateMatter(ctx, firm.ID, firm.SchemaName, c.ID, "One")
	require.NoError(t, err)
	n, err := matters.CreateMatter(ctx, firm.ID, firm.SchemaName, c.ID, "Two")
	require.NoError(t, err)
	_, err = r.SaveBoard(ctx, staff, "", "Example")
	require.ErrorIs(t, err, ErrForbidden)
	b, err := r.SaveBoard(ctx, owner, "", "Drafting")
	require.NoError(t, err)
	a, err := r.SaveColumn(ctx, owner, Column{BoardID: b.ID, Name: "Draft"})
	require.NoError(t, err)
	done, err := r.SaveColumn(ctx, owner, Column{BoardID: b.ID, Name: "Signed", Position: 1, Completed: true})
	require.NoError(t, err)
	tmpl, err := r.SaveTemplate(ctx, owner, Template{BoardID: b.ID, Name: "Draft", Items: []Item{{ColumnID: a.ID, Title: "Draft instrument"}}})
	require.NoError(t, err)
	applied, err := r.ApplyTemplate(ctx, staff, tmpl.ID, n.ID)
	require.NoError(t, err)
	require.Len(t, applied, 1)
	date := "2026-12-31"
	input := Task{MatterID: m.ID, BoardID: b.ID, ColumnID: a.ID, Title: "First draft", DueDate: &date, AssigneeUserID: &staff.Actor}
	_, err = r.Create(ctx, viewer, input)
	require.ErrorIs(t, err, ErrForbidden)
	v, err := r.Create(ctx, staff, input)
	require.NoError(t, err)
	require.NoError(t, r.SetPin(ctx, viewer, v.ID, true))
	require.NoError(t, r.SetPin(ctx, viewer, v.ID, true))
	personal, err := r.Get(ctx, viewer, v.ID, "")
	require.NoError(t, err)
	require.True(t, personal.Pinned)
	shared, err := r.Patch(ctx, staff, v.ID, "", map[string]json.RawMessage{"high_priority": json.RawMessage("true")})
	require.NoError(t, err)
	require.True(t, shared.HighPriority)
	require.False(t, shared.Pinned)
	_, err = r.Patch(ctx, viewer, v.ID, "", map[string]json.RawMessage{"high_priority": json.RawMessage("false")})
	require.ErrorIs(t, err, ErrForbidden)
	require.NoError(t, r.SetPin(ctx, viewer, v.ID, false))
	require.NoError(t, r.SetPin(ctx, viewer, v.ID, false))
	_, err = r.Patch(ctx, staff, v.ID, "", map[string]json.RawMessage{"high_priority": json.RawMessage("false")})
	require.NoError(t, err)
	rows, err := r.List(ctx, viewer, Filter{BoardID: b.ID})
	require.NoError(t, err)
	require.Len(t, rows.Items, 2)
	_, err = r.Get(ctx, staff, v.ID, n.ID)
	require.Error(t, err)
	_, err = r.Get(ctx, Scope{other.SchemaName, other.ID, owner.Actor}, v.ID, "")
	require.Error(t, err)
	require.NoError(t, matters.SetMatterAccess(ctx, firm.ID, firm.SchemaName, m.ID, owner.Actor, true, nil))
	activity, err := r.Activity(ctx, owner, m.ID, 0)
	require.NoError(t, err)
	require.NotEmpty(t, activity)
	for _, event := range activity {
		require.Equal(t, staff.Actor, event.AssigneeID)
		require.Equal(t, "Draft", event.Status)
		require.True(t, event.AssigneeKnown)
	}
	hidden, err := r.Activity(ctx, viewer, m.ID, 0)
	require.NoError(t, err)
	require.Empty(t, hidden)
	report, err := r.Activity(ctx, viewer, "", 0)
	require.NoError(t, err)
	require.Len(t, report, 1)
	require.Equal(t, n.ID, report[0].MatterID)
	require.True(t, report[0].AssigneeKnown)
	require.Empty(t, report[0].AssigneeID)
	require.Error(t, r.SetPin(ctx, viewer, v.ID, true))
	rows, err = r.List(ctx, staff, Filter{BoardID: b.ID})
	require.NoError(t, err)
	require.Len(t, rows.Items, 1)
	_, err = r.Create(ctx, owner, input)
	require.Error(t, err)
	preserved, err := r.Get(ctx, owner, v.ID, "")
	require.NoError(t, err)
	require.Equal(t, &staff.Actor, preserved.AssigneeUserID)
	require.Equal(t, &date, preserved.DueDate)
	tab := pgx.Identifier{firm.SchemaName, "matter_task_events"}.Sanitize()
	snapshot := func(table, id string) string {
		var data string
		require.NoError(t, pool.QueryRow(ctx, "SELECT to_jsonb(row)::text FROM "+pgx.Identifier{firm.SchemaName, table}.Sanitize()+" row WHERE id=$1", id).Scan(&data))
		return data
	}
	mBefore := snapshot("matters", m.ID)
	value, _ := json.Marshal(done.ID)
	v, err = r.Patch(ctx, owner, v.ID, m.ID, map[string]json.RawMessage{"column_id": value, "due_date": []byte("null")})
	require.NoError(t, err)
	require.Nil(t, v.DueDate)
	_, err = r.Patch(ctx, owner, v.ID, m.ID, map[string]json.RawMessage{"column_id": value})
	require.NoError(t, err)
	var count int
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM "+tab+" WHERE task_id=$1 AND field='column' AND actor_user_id=$2 AND occurred_at IS NOT NULL", v.ID, owner.Actor).Scan(&count))
	require.Equal(t, 1, count)
	require.Equal(t, mBefore, snapshot("matters", m.ID))
	events, err := r.History(ctx, owner, v.ID)
	require.NoError(t, err)
	require.Len(t, events, 5)
	require.Equal(t, "high_priority", events[1].Field)
	require.Equal(t, "true", string(events[1].NewValue))
	require.WithinDuration(t, time.Now(), events[4].OccurredAt, time.Minute)
	_, err = r.History(ctx, staff, v.ID)
	require.Error(t, err)
	done.Name = "Complete"
	_, err = r.SaveColumn(ctx, owner, done)
	require.NoError(t, err)
	events, err = r.History(ctx, owner, v.ID)
	require.NoError(t, err)
	for _, e := range events {
		if e.Field == "column" {
			require.Contains(t, string(e.NewValue), "Signed")
		}
	}
	history, err := r.Activity(ctx, owner, m.ID, 0)
	require.NoError(t, err)
	require.Equal(t, "Signed", history[0].Status)
	require.True(t, history[0].Completed)
	require.Equal(t, "Draft", history[len(history)-1].Status)
	require.False(t, history[len(history)-1].Completed)
	older, err := r.Activity(ctx, owner, m.ID, history[0].ID)
	require.NoError(t, err)
	require.Equal(t, history[1:], older)
	tmpl.Items[0].Title = "Second version"
	_, err = r.SaveTemplate(ctx, owner, tmpl)
	require.NoError(t, err)
	original, err := r.Get(ctx, owner, applied[0].ID, "")
	require.NoError(t, err)
	require.Equal(t, "Draft instrument", original.Title)
	// Each concurrent writer must audit the value committed by the preceding writer.
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, day := range []string{"2027-01-01", "2027-01-02"} {
		go func() {
			<-start
			raw, _ := json.Marshal(day)
			_, err := r.Patch(ctx, owner, v.ID, "", map[string]json.RawMessage{"due_date": raw})
			results <- err
		}()
	}
	close(start)
	require.NoError(t, <-results)
	require.NoError(t, <-results)
	events, err = r.History(ctx, owner, v.ID)
	require.NoError(t, err)
	require.Equal(t, string(events[len(events)-2].NewValue), string(events[len(events)-1].OldValue))
	_, err = pool.Exec(ctx, "ALTER TABLE "+tab+" ADD CONSTRAINT test_reject_assignment CHECK (field <> 'assignee')")
	require.NoError(t, err)
	_, err = r.Patch(ctx, owner, v.ID, "", map[string]json.RawMessage{"assignee_user_id": []byte("null")})
	require.Error(t, err)
	current, err := r.Get(ctx, owner, v.ID, "")
	require.NoError(t, err)
	require.Equal(t, &staff.Actor, current.AssigneeUserID)
	_, err = pool.Exec(ctx, "UPDATE "+tab+" SET occurred_at=now() WHERE task_id=$1", v.ID)
	require.ErrorContains(t, err, "append only")
	require.Error(t, r.DeleteColumn(ctx, owner, b.ID, done.ID))
}

func TestTaskSearchHonorsMatterVisibility(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	ctx := context.Background()
	firm := testutil.CreateTestTenant(t, pool)
	db, err := database.NewGormDBFromPool(ctx, pool)
	require.NoError(t, err)
	r := New(db)
	person := func(role string) Scope {
		id := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.com")
		_, err := pool.Exec(ctx, "INSERT INTO public.tenant_users(tenant_id,user_id,role) VALUES ($1,$2,$3)", firm.ID, id, role)
		require.NoError(t, err)
		return Scope{firm.SchemaName, firm.ID, id}
	}
	owner := person("owner")
	staff := person("accountant")
	matters := contacts.NewService(pool)
	c, err := matters.Create(ctx, firm.ID, firm.SchemaName, &contacts.CreateContactRequest{Name: "Example", ContactType: contacts.ContactTypeCustomer})
	require.NoError(t, err)
	open, err := matters.CreateMatter(ctx, firm.ID, firm.SchemaName, c.ID, "Open")
	require.NoError(t, err)
	secret, err := matters.CreateMatter(ctx, firm.ID, firm.SchemaName, c.ID, "Secret")
	require.NoError(t, err)
	b, err := r.SaveBoard(ctx, owner, "", "Drafting")
	require.NoError(t, err)
	col, err := r.SaveColumn(ctx, owner, Column{BoardID: b.ID, Name: "Draft"})
	require.NoError(t, err)
	_, err = r.Create(ctx, owner, Task{MatterID: open.ID, BoardID: b.ID, ColumnID: col.ID, Title: "Review NDA"})
	require.NoError(t, err)
	_, err = r.Create(ctx, owner, Task{MatterID: secret.ID, BoardID: b.ID, ColumnID: col.ID, Title: "Review NDA draft"})
	require.NoError(t, err)
	_, err = r.Create(ctx, owner, Task{MatterID: open.ID, BoardID: b.ID, ColumnID: col.ID, Title: "Call client"})
	require.NoError(t, err)
	require.NoError(t, matters.SetMatterAccess(ctx, firm.ID, firm.SchemaName, secret.ID, owner.Actor, true, nil))

	page, err := r.List(ctx, staff, Filter{Search: "nda", Limit: 10})
	require.NoError(t, err)
	require.Len(t, page.Items, 1, "restricted matter task must not leak through search")
	require.Equal(t, "Review NDA", page.Items[0].Title)

	page, err = r.List(ctx, owner, Filter{Search: "NDA", Limit: 10})
	require.NoError(t, err)
	require.Len(t, page.Items, 2)
}

func TestTaskSearchAppliesAuthorizationBeforeLimit(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	ctx := context.Background()
	firm := testutil.CreateTestTenant(t, pool)
	db, err := database.NewGormDBFromPool(ctx, pool)
	require.NoError(t, err)
	r := New(db)
	person := func(role string) Scope {
		id := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.com")
		_, err := pool.Exec(ctx, "INSERT INTO public.tenant_users(tenant_id,user_id,role) VALUES ($1,$2,$3)", firm.ID, id, role)
		require.NoError(t, err)
		return Scope{firm.SchemaName, firm.ID, id}
	}
	owner := person("owner")
	staff := person("accountant")
	matters := contacts.NewService(pool)
	c, err := matters.Create(ctx, firm.ID, firm.SchemaName, &contacts.CreateContactRequest{Name: "Example", ContactType: contacts.ContactTypeCustomer})
	require.NoError(t, err)
	open, err := matters.CreateMatter(ctx, firm.ID, firm.SchemaName, c.ID, "Open")
	require.NoError(t, err)
	secret, err := matters.CreateMatter(ctx, firm.ID, firm.SchemaName, c.ID, "Secret")
	require.NoError(t, err)
	b, err := r.SaveBoard(ctx, owner, "", "Drafting")
	require.NoError(t, err)
	col, err := r.SaveColumn(ctx, owner, Column{BoardID: b.ID, Name: "Draft"})
	require.NoError(t, err)
	// Restricted matches sort first (earlier due dates); the one visible match sorts last.
	for i := range 12 {
		date := fmt.Sprintf("2026-01-%02d", i+1)
		_, err = r.Create(ctx, owner, Task{MatterID: secret.ID, BoardID: b.ID, ColumnID: col.ID, Title: "Review NDA", DueDate: &date})
		require.NoError(t, err)
	}
	visibleDate := "2026-12-31"
	visible, err := r.Create(ctx, owner, Task{MatterID: open.ID, BoardID: b.ID, ColumnID: col.ID, Title: "Review NDA final", DueDate: &visibleDate})
	require.NoError(t, err)
	require.NoError(t, matters.SetMatterAccess(ctx, firm.ID, firm.SchemaName, secret.ID, owner.Actor, true, nil))

	page, err := r.List(ctx, staff, Filter{Search: "nda", Limit: 10})
	require.NoError(t, err)
	require.Equal(t, int64(1), page.Total, "count must exclude restricted matches")
	require.Len(t, page.Items, 1)
	require.Equal(t, visible.ID, page.Items[0].ID)
	for _, item := range page.Items {
		require.NotEqual(t, secret.ID, item.MatterID, "restricted matter task must not appear")
	}
}
