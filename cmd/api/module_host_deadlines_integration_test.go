//go:build integration

package main

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/tasks"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestCalendarHostDeadlineTasks(t *testing.T) {
	ctx := context.Background()
	pool := testutil.SetupTestDB(t)
	// Users first: cleanups run in reverse, so firm schemas that reference them go first.
	users := make([]string, 5)
	for i := range users {
		users[i] = testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.com")
	}
	firm := testutil.CreateTestTenant(t, pool)
	otherFirm := testutil.CreateTestTenant(t, pool)
	join := func(u, workspace, role string) context.Context {
		_, err := pool.Exec(ctx, "INSERT INTO public.tenant_users(tenant_id,user_id,role) VALUES ($1,$2,$3)", workspace, u, role)
		require.NoError(t, err)
		claims := createTestClaims(u, "", workspace, role)
		claims.TokenKind = auth.TokenKindAccessToken
		return contextWithClaims(ctx, claims)
	}
	ownerID, viewerID, staffID, outsiderID, leaverID := users[0], users[1], users[2], users[3], users[4]
	owner := join(ownerID, firm.ID, "owner")
	viewer := join(viewerID, firm.ID, "viewer")
	staff := join(staffID, firm.ID, "admin")
	join(outsiderID, otherFirm.ID, "owner")
	join(leaverID, firm.ID, "admin")
	_, err := pool.Exec(ctx, "UPDATE public.tenant_users SET is_active=false WHERE tenant_id=$1 AND user_id=$2", firm.ID, leaverID)
	require.NoError(t, err)
	db, err := database.NewGormDBFromPool(ctx, pool)
	require.NoError(t, err)
	h := &Handlers{moduleDB: db, taskRepo: tasks.New(db), tenantService: tenant.NewService(pool)}

	// Only the calendar module gets deadline writes.
	_, ok := newModuleHost(h, "assistant").(moduleapi.DeadlineTasks)
	require.False(t, ok)
	host, ok := newModuleHost(h, calendarModuleID).(moduleapi.DeadlineTasks)
	require.True(t, ok)

	s := tasks.Scope{Schema: firm.SchemaName, Tenant: firm.ID, Actor: ownerID}
	matters := contacts.NewService(pool)
	c, err := matters.Create(ctx, firm.ID, firm.SchemaName, &contacts.CreateContactRequest{Name: "Example", ContactType: contacts.ContactTypeCustomer})
	require.NoError(t, err)
	m, err := matters.CreateMatter(ctx, firm.ID, firm.SchemaName, c.ID, "One")
	require.NoError(t, err)
	b, err := h.taskRepo.SaveBoard(ctx, s, "", "Drafting")
	require.NoError(t, err)
	col, err := h.taskRepo.SaveColumn(ctx, s, tasks.Column{BoardID: b.ID, Name: "Draft"})
	require.NoError(t, err)
	due := "2026-12-15"
	task, err := h.taskRepo.Create(ctx, s, tasks.Task{MatterID: m.ID, BoardID: b.ID, ColumnID: col.ID, Title: "File reply", DueDate: &due, AssigneeUserID: &staffID})
	require.NoError(t, err)
	viewed, err := h.taskRepo.Create(ctx, s, tasks.Task{MatterID: m.ID, BoardID: b.ID, ColumnID: col.ID, Title: "Read file", DueDate: &due, AssigneeUserID: &viewerID})
	require.NoError(t, err)

	t.Run("route lists and moves only as the signed-in user", func(t *testing.T) {
		page, err := host.UserDeadlines(staff, staffID, "2026-12-01", "2026-12-31", 0, 0)
		require.NoError(t, err)
		require.Len(t, page.Items, 1)
		require.Equal(t, task.ID, page.Items[0].ID)
		outside, err := host.UserDeadlines(staff, staffID, "2027-01-01", "2027-01-31", 0, 0)
		require.NoError(t, err)
		require.Empty(t, outside.Items)

		_, err = host.UserDeadlines(owner, staffID, "2026-12-01", "2026-12-31", 0, 0)
		require.ErrorIs(t, err, moduleapi.ErrForbidden)
		_, err = host.SetDueDate(owner, staffID, task.ID, "2026-12-20")
		require.ErrorIs(t, err, moduleapi.ErrForbidden)
		_, err = host.UserDeadlines(staff, staffID, "2026-12-31", "2026-12-01", 0, 0)
		require.ErrorIs(t, err, moduleapi.ErrInvalid)
		_, err = host.SetDueDate(staff, staffID, task.ID, "15/12/2026")
		require.ErrorIs(t, err, moduleapi.ErrInvalid)
		_, err = host.SetDueDate(staff, staffID, "not-a-task", "2026-12-20")
		require.ErrorIs(t, err, moduleapi.ErrInvalid)
		_, err = host.UserDeadlines(staff, "not-a-user", "2026-12-01", "2026-12-31", 0, 0)
		require.ErrorIs(t, err, moduleapi.ErrInvalid)

		moved, err := host.SetDueDate(staff, staffID, task.ID, "2026-12-18")
		require.NoError(t, err)
		require.Equal(t, "2026-12-18", moved.DueDate)
		history, err := h.taskRepo.History(ctx, s, task.ID)
		require.NoError(t, err)
		last := history[len(history)-1]
		require.Equal(t, "due_date", last.Field)
		require.Equal(t, staffID, last.ActorUserID)
	})

	t.Run("viewer cannot move and hidden matters are not found", func(t *testing.T) {
		_, err := host.SetDueDate(viewer, viewerID, viewed.ID, "2026-12-19")
		require.ErrorIs(t, err, moduleapi.ErrForbidden)

		require.NoError(t, matters.SetMatterAccess(ctx, firm.ID, firm.SchemaName, m.ID, ownerID, true, nil))
		defer func() {
			require.NoError(t, matters.SetMatterAccess(ctx, firm.ID, firm.SchemaName, m.ID, ownerID, false, nil))
		}()
		page, err := host.UserDeadlines(staff, staffID, "2026-12-01", "2026-12-31", 0, 0)
		require.NoError(t, err)
		require.Empty(t, page.Items)
		_, err = host.SetDueDate(staff, staffID, task.ID, "2026-12-21")
		require.ErrorIs(t, err, moduleapi.ErrNotFound)
	})

	t.Run("job acts as a member inside its transaction", func(t *testing.T) {
		stop := errors.New("job failed")
		err := db.Transaction(func(tx *gorm.DB) error {
			bound := *h
			bound.moduleDB = tx
			job := &moduleTx{ctx: ctx, h: &bound, workspace: firm.ID, schema: firm.SchemaName, actor: uuid.NewString(), module: calendarModuleID}
			jctx := context.WithValue(ctx, moduleJobContextKey{}, job)
			page, err := host.UserDeadlines(jctx, staffID, "2026-12-01", "2026-12-31", 0, 0)
			require.NoError(t, err)
			require.Len(t, page.Items, 1)
			_, err = host.SetDueDate(jctx, staffID, task.ID, "2026-12-24")
			require.NoError(t, err)
			for _, stranger := range []string{uuid.NewString(), outsiderID, leaverID} {
				page, err := host.UserDeadlines(jctx, stranger, "2026-12-01", "2026-12-31", 0, 0)
				require.NoError(t, err)
				require.Empty(t, page.Items, "non-, other-firm and inactive members see no matters")
				_, err = host.SetDueDate(jctx, stranger, task.ID, "2026-12-24")
				require.ErrorIs(t, err, moduleapi.ErrNotFound)
			}
			return stop
		})
		require.ErrorIs(t, err, stop)
		got, err := h.taskRepo.Get(ctx, s, task.ID, "")
		require.NoError(t, err)
		require.Equal(t, "2026-12-18", *got.DueDate, "job rollback undoes the move")
		before, err := h.taskRepo.History(ctx, s, task.ID)
		require.NoError(t, err)

		require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
			bound := *h
			bound.moduleDB = tx
			job := &moduleTx{ctx: ctx, h: &bound, workspace: firm.ID, schema: firm.SchemaName, actor: uuid.NewString(), module: calendarModuleID}
			_, err := host.SetDueDate(context.WithValue(ctx, moduleJobContextKey{}, job), staffID, task.ID, "2026-12-24")
			return err
		}))
		got, err = h.taskRepo.Get(ctx, s, task.ID, "")
		require.NoError(t, err)
		require.Equal(t, "2026-12-24", *got.DueDate, "job commit keeps the move")
		after, err := h.taskRepo.History(ctx, s, task.ID)
		require.NoError(t, err)
		require.Len(t, after, len(before)+1, "rolled-back event left no trace; committed one did")
		require.Equal(t, staffID, after[len(after)-1].ActorUserID)
	})
}
