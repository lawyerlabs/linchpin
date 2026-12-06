//go:build integration

package contacts

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestMatterWorkspaceMetadataAndVisibility(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	ctx := context.Background()
	firm := testutil.CreateTestTenant(t, pool)
	makeUser := func(role string) string {
		id := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.com")
		testutil.AddUserToTenant(t, pool, firm.ID, id, role)
		return id
	}
	owner, admin, staff, viewer := makeUser("owner"), makeUser("admin"), makeUser("accountant"), makeUser("viewer")
	svc := NewService(pool)
	client, err := svc.Create(ctx, firm.ID, firm.SchemaName, &CreateContactRequest{Name: "Example client", ContactType: ContactTypeCustomer})
	require.NoError(t, err)
	first, err := svc.CreateMatterForUser(ctx, firm.ID, firm.SchemaName, client.ID, owner, CreateMatterRequest{Name: "First"})
	require.NoError(t, err)
	second, err := svc.CreateMatter(ctx, firm.ID, firm.SchemaName, client.ID, "Second")
	require.NoError(t, err)
	list := func(actor string) []MatterWorkspaceRow {
		rows, err := svc.ListWorkspaceMatters(ctx, firm.ID, firm.SchemaName, actor)
		require.NoError(t, err)
		return rows
	}
	rows := list(owner)
	require.Len(t, rows, 2)
	require.Equal(t, "MAT-00001", rows[0].Reference)
	require.Equal(t, "MAT-00002", rows[1].Reference)
	require.Equal(t, owner, *rows[0].ResponsibleLawyerID)
	require.Nil(t, rows[0].Stage)
	require.Nil(t, rows[1].NextKeyDate)
	require.Zero(t, rows[1].OutstandingReviews)
	for _, boardName := range []string{"Lease", "Acquisition"} {
		var boardID, colID string
		err = pool.QueryRow(ctx, "INSERT INTO "+pgx.Identifier{firm.SchemaName, "task_boards"}.Sanitize()+" (tenant_id,name) VALUES ($1,$2) RETURNING id", firm.ID, boardName).Scan(&boardID)
		require.NoError(t, err)
		err = pool.QueryRow(ctx, "INSERT INTO "+pgx.Identifier{firm.SchemaName, "task_columns"}.Sanitize()+" (tenant_id,board_id,name,position) VALUES ($1,$2,'Drafting',1) RETURNING id", firm.ID, boardID).Scan(&colID)
		require.NoError(t, err)
		_, err = pool.Exec(ctx, "INSERT INTO "+pgx.Identifier{firm.SchemaName, "matter_tasks"}.Sanitize()+" (tenant_id,board_id,column_id,contact_id,matter_id,title,whole_matter,created_by) VALUES ($1,$2,$3,$4,$5,'Deal',true,$6)", firm.ID, boardID, colID, client.ID, first.ID, owner)
		require.NoError(t, err)
	}
	hub, err := svc.GetWorkspaceMatter(ctx, firm.ID, firm.SchemaName, first.ID, owner)
	require.NoError(t, err)
	require.Equal(t, "Acquisition › Drafting · Lease › Drafting", *hub.Stage)
	require.Nil(t, list(owner)[1].Stage)
	require.NoError(t, svc.SetMatterAccess(ctx, firm.ID, firm.SchemaName, first.ID, owner, true, []string{staff}))
	require.Len(t, list(admin), 1)
	require.Equal(t, second.ID, list(admin)[0].ID)
	date := "2027-01-18"
	metadata := MatterMetadata{Reference: "EX-1", NextKeyDate: &date, ResponsibleLawyerID: &staff}
	set := func(actor string) error {
		return svc.SetMatterMetadata(ctx, firm.ID, firm.SchemaName, first.ID, actor, metadata, nil, nil)
	}
	require.ErrorIs(t, set(admin), ErrMatterNotFound)
	require.ErrorIs(t, set(staff), ErrMatterAccessForbidden)
	require.NoError(t, set(owner))
	stale := rows[0].MatterMetadata
	stale.Reference = "EX-OLD"
	require.ErrorIs(t, svc.SetMatterMetadata(ctx, firm.ID, firm.SchemaName, first.ID, owner, stale, &rows[0].MatterMetadata, nil), ErrMatterMetadataChanged)
	require.NoError(t, svc.SetMatterMetadata(ctx, firm.ID, firm.SchemaName, first.ID, owner, metadata, &metadata, nil))
	changed := list(staff)[0]
	require.Equal(t, metadata, changed.MatterMetadata)
	require.Equal(t, "Example client", changed.ClientName)
	metadata.ResponsibleLawyerID = &admin
	require.ErrorIs(t, set(owner), ErrMatterMetadata)
	metadata.ResponsibleLawyerID = &viewer
	require.ErrorIs(t, set(owner), ErrMatterMetadata)
	metadata.ResponsibleLawyerID = nil
	metadata.Reference = "mat-00002"
	require.ErrorIs(t, set(owner), ErrMatterReference)
	metadata.Reference = "MAT-00003"
	require.NoError(t, set(owner))
	_, err = svc.CreateMatter(ctx, firm.ID, firm.SchemaName, client.ID, "Third")
	require.NoError(t, err)
	require.Equal(t, "MAT-00004", list(owner)[2].Reference)
	metadata.Reference = "MAT-00002"
	metadata.ResponsibleLawyerID = &admin
	require.NoError(t, svc.SetMatterMetadata(ctx, firm.ID, firm.SchemaName, second.ID, owner, metadata, nil, nil))
	_, err = pool.Exec(ctx, "DELETE FROM public.tenant_users WHERE tenant_id=$1 AND user_id=$2", firm.ID, admin)
	require.NoError(t, err)
	require.Nil(t, list(owner)[1].ResponsibleLawyerID)

	area := "20"
	metadata.ResponsibleLawyerID = nil
	metadata.PracticeArea = &area
	require.ErrorIs(t, svc.SetMatterMetadata(ctx, firm.ID, firm.SchemaName, second.ID, owner, metadata, nil, nil), ErrMatterMetadata)
	_, err = pool.Exec(ctx, `UPDATE public.tenants SET settings=COALESCE(settings,'{}'::jsonb)||'{"practice_areas":[{"code":"20","name":"Dispute Resolution"}]}' WHERE id=$1`, firm.ID)
	require.NoError(t, err)
	require.NoError(t, svc.SetMatterMetadata(ctx, firm.ID, firm.SchemaName, second.ID, owner, metadata, nil, nil))
	require.Equal(t, &area, list(owner)[1].PracticeArea)
	// A code dropped from the firm's list stays on matters that already carry it.
	_, err = pool.Exec(ctx, `UPDATE public.tenants SET settings=COALESCE(settings,'{}'::jsonb)||'{"practice_areas":[]}' WHERE id=$1`, firm.ID)
	require.NoError(t, err)
	require.NoError(t, svc.SetMatterMetadata(ctx, firm.ID, firm.SchemaName, second.ID, owner, metadata, &metadata, nil))
	metadata.PracticeArea = nil
	require.NoError(t, svc.SetMatterMetadata(ctx, firm.ID, firm.SchemaName, second.ID, owner, metadata, nil, nil))
	require.Nil(t, list(owner)[1].PracticeArea)
}
