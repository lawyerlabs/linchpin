//go:build integration

package documents_test

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/documents"
	"github.com/lawyerlabs/linchpin/internal/tasks"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/stretchr/testify/require"
)

// TestWorkspaceFileMatterAccessDenies pins the practice-core access rules for files.
// It uses no Finance records or permissions, so it must pass unchanged once Finance
// is removed from the core.
func TestWorkspaceFileMatterAccessDenies(t *testing.T) {
	ctx := context.Background()
	pool := testutil.SetupTestDB(t)
	firm := testutil.CreateTestTenant(t, pool)
	other := testutil.CreateTestTenant(t, pool)
	db, err := database.NewGormDBFromPool(ctx, pool)
	require.NoError(t, err)
	store, err := documents.NewLocalStore(t.TempDir())
	require.NoError(t, err)
	svc := documents.NewWorkspaceFiles(db, store)

	member := func(tenantID, role string) documents.FileActor {
		id := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.invalid")
		testutil.AddUserToTenant(t, pool, tenantID, id, role)
		return documents.FileActor{Schema: firm.SchemaName, TenantID: firm.ID, UserID: id}
	}
	owner, staff, viewer := member(firm.ID, "owner"), member(firm.ID, "accountant"), member(firm.ID, "viewer")
	outsider := member(other.ID, "owner") // a member of another firm, pointed at this firm
	stranger := documents.FileActor{Schema: firm.SchemaName, TenantID: firm.ID, UserID: uuid.NewString()}

	cs := contacts.NewService(pool)
	client, err := cs.Create(ctx, firm.ID, firm.SchemaName, &contacts.CreateContactRequest{Name: "Synthetic client", ContactType: contacts.ContactTypeCustomer})
	require.NoError(t, err)
	matter := func(name string) documents.FileScope {
		m, err := cs.CreateMatter(ctx, firm.ID, firm.SchemaName, client.ID, name)
		require.NoError(t, err)
		return documents.FileScope{Type: "matter", ID: m.ID}
	}
	private, public := matter("Restricted dispute"), matter("Open lease")
	require.NoError(t, cs.SetMatterAccess(ctx, firm.ID, firm.SchemaName, private.ID, owner.UserID, true, nil))

	ts := tasks.Scope{Schema: firm.SchemaName, Tenant: firm.ID, Actor: owner.UserID}
	tr := tasks.New(db)
	board, err := tr.SaveBoard(ctx, ts, "", "Litigation")
	require.NoError(t, err)
	column, err := tr.SaveColumn(ctx, ts, tasks.Column{BoardID: board.ID, Name: "Work", Position: 0})
	require.NoError(t, err)
	newTask := func(m documents.FileScope, title string) documents.FileScope {
		item, err := tr.Create(ctx, ts, tasks.Task{BoardID: board.ID, ColumnID: column.ID, MatterID: m.ID, Title: title})
		require.NoError(t, err)
		return documents.FileScope{Type: "task", ID: item.ID}
	}
	privateTask, publicTask := newTask(private, "Draft claim"), newTask(public, "Review lease")

	upload := func(a documents.FileActor, d documents.FileScope) (documents.WorkspaceFile, error) {
		return svc.Upload(ctx, a, d, "note.txt", "text/plain", 4, strings.NewReader("note"))
	}
	open := func(a documents.FileActor, id string) error {
		_, r, err := svc.Open(ctx, a, id)
		if err == nil {
			_, _ = io.Copy(io.Discard, r)
			require.NoError(t, r.Close())
		}
		return err
	}
	listIDs := func(a documents.FileActor, scope *documents.FileScope) []string {
		files, err := svc.List(ctx, a, scope)
		require.NoError(t, err)
		ids := make([]string, 0, len(files))
		for _, f := range files {
			ids = append(ids, f.ID)
		}
		return ids
	}

	onMatter, err := upload(owner, private)
	require.NoError(t, err)
	onTask, err := upload(owner, privateTask)
	require.NoError(t, err)
	onPublic, err := upload(owner, public)
	require.NoError(t, err)

	t.Run("staff without matter access cannot list, open, upload or share", func(t *testing.T) {
		require.ElementsMatch(t, []string{onPublic.ID}, listIDs(staff, nil))
		require.Empty(t, listIDs(staff, &private))
		require.Empty(t, listIDs(staff, &privateTask))
		require.ErrorIs(t, open(staff, onMatter.ID), documents.ErrFileNotFound)
		require.ErrorIs(t, open(staff, onTask.ID), documents.ErrFileNotFound)
		_, err := upload(staff, private)
		require.ErrorIs(t, err, documents.ErrFileNotFound)
		_, err = upload(staff, privateTask)
		require.ErrorIs(t, err, documents.ErrFileNotFound)
		_, err = svc.Share(ctx, staff, onPublic.ID, private)
		require.Error(t, err)
		_, err = svc.Share(ctx, staff, onMatter.ID, public)
		require.Error(t, err)
	})

	t.Run("owner cannot leak a restricted file by sharing it to a destination staff can see", func(t *testing.T) {
		// Sharing is the owner's call; once shared, staff see it only through the open placement.
		_, err := svc.Share(ctx, owner, onMatter.ID, publicTask)
		require.NoError(t, err)
		files, err := svc.List(ctx, staff, nil)
		require.NoError(t, err)
		for _, f := range files {
			for _, s := range f.Scopes {
				require.NotEqual(t, private.ID, s.ID, "restricted matter scope must not be revealed")
			}
		}
		require.NoError(t, svc.Unshare(ctx, owner, onMatter.ID, publicTask))
		require.ErrorIs(t, open(staff, onMatter.ID), documents.ErrFileNotFound)
	})

	t.Run("viewer can read open files but cannot write", func(t *testing.T) {
		require.NoError(t, open(viewer, onPublic.ID))
		require.ErrorIs(t, open(viewer, onMatter.ID), documents.ErrFileNotFound)
		_, err := upload(viewer, public)
		require.ErrorIs(t, err, documents.ErrFileForbidden)
		_, err = svc.Share(ctx, viewer, onPublic.ID, publicTask)
		require.ErrorIs(t, err, documents.ErrFileForbidden)
	})

	t.Run("non-members and other firms are refused", func(t *testing.T) {
		for _, a := range []documents.FileActor{outsider, stranger} {
			require.ErrorIs(t, open(a, onPublic.ID), documents.ErrFileForbidden)
			_, err := svc.List(ctx, a, nil)
			require.ErrorIs(t, err, documents.ErrFileForbidden)
			_, err = upload(a, public)
			require.ErrorIs(t, err, documents.ErrFileForbidden)
		}
		crossSchema := owner
		crossSchema.Schema = other.SchemaName
		require.ErrorIs(t, open(crossSchema, onPublic.ID), documents.ErrFileForbidden)
	})

	t.Run("restricting a matter later hides its files", func(t *testing.T) {
		require.NoError(t, open(staff, onPublic.ID))
		require.NoError(t, cs.SetMatterAccess(ctx, firm.ID, firm.SchemaName, public.ID, owner.UserID, true, nil))
		require.ErrorIs(t, open(staff, onPublic.ID), documents.ErrFileNotFound)
		require.Empty(t, listIDs(staff, nil))
	})

	t.Run("deactivated members lose access", func(t *testing.T) {
		require.NoError(t, open(owner, onPublic.ID))
		_, err := pool.Exec(ctx, "UPDATE tenant_users SET is_active=false WHERE tenant_id=$1 AND user_id=$2", firm.ID, viewer.UserID)
		require.NoError(t, err)
		require.ErrorIs(t, open(viewer, onPublic.ID), documents.ErrFileForbidden)
	})
}
