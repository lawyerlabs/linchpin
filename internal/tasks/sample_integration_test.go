//go:build integration

package tasks

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestCreateSampleMatter(t *testing.T) {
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
	owner, staff := person("owner"), person("accountant")
	_, err = pool.Exec(ctx, `UPDATE tenants SET settings=settings||'{"practice_areas":[{"code":"50","name":"Wills"}],"primary_practice_area":"50"}' WHERE id=$1`, firm.ID)
	require.NoError(t, err)

	_, err = r.CreateSample(ctx, staff, "")
	require.ErrorIs(t, err, ErrForbidden)

	installed, err := r.InstallStarter(ctx, owner, "wills")
	require.NoError(t, err)
	sample, err := r.CreateSample(ctx, owner, installed.Template.ID)
	require.NoError(t, err)
	require.Equal(t, []string{contacts.SampleTag}, []string(sample.Matter.Tags))
	require.Len(t, sample.Tasks, len(installed.Template.Items))

	_, err = r.CreateSample(ctx, owner, "")
	require.ErrorIs(t, err, contacts.ErrSampleExists)

	svc := contacts.NewService(pool)
	rows, err := svc.ListWorkspaceMatters(ctx, firm.ID, firm.SchemaName, owner.Actor)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "50", *rows[0].PracticeArea)
	require.Equal(t, []string{contacts.SampleTag}, []string(rows[0].Tags))

	// Users cannot claim or strip the sample tag.
	_, err = svc.Create(ctx, firm.ID, firm.SchemaName, &contacts.CreateContactRequest{Name: "Fake", ContactType: contacts.ContactTypeCustomer, Tags: []string{"Sample"}})
	require.ErrorIs(t, err, contacts.ErrReservedTag)
	keep := []string{"vip", "VIP "}
	updated, err := svc.Update(ctx, firm.ID, firm.SchemaName, sample.Matter.ContactID, &contacts.UpdateContactRequest{Tags: &keep})
	require.NoError(t, err)
	require.Equal(t, []string{contacts.SampleTag, "vip"}, []string(updated.Tags))
	note := "kept tags"
	_, err = svc.Update(ctx, firm.ID, firm.SchemaName, sample.Matter.ContactID, &contacts.UpdateContactRequest{Notes: &note})
	require.NoError(t, err)
	stored, err := svc.GetByID(ctx, firm.ID, firm.SchemaName, sample.Matter.ContactID)
	require.NoError(t, err)
	require.Equal(t, []string{contacts.SampleTag, "vip"}, []string(stored.Tags), "omitted tags are left alone")

	tagged, err := svc.Create(ctx, firm.ID, firm.SchemaName, &contacts.CreateContactRequest{Name: "Real", ContactType: contacts.ContactTypeCustomer, Tags: []string{" Referral "}})
	require.NoError(t, err)
	require.Equal(t, []string{"referral"}, []string(tagged.Tags))
	// Sample membership is fixed in the database too, both ways and on both tables.
	for _, stmt := range []string{
		`UPDATE %s.contacts SET tags='{}' WHERE id=$1`,
		`UPDATE %s.matters SET tags='{}' WHERE contact_id=$1`,
		`UPDATE %s.contacts SET tags='{sample}' WHERE id=$1`,
	} {
		id := sample.Matter.ContactID
		if strings.Contains(stmt, "'{sample}'") {
			id = tagged.ID
		}
		_, err = pool.Exec(ctx, fmt.Sprintf(stmt, pgx.Identifier{firm.SchemaName}.Sanitize()), id)
		require.ErrorContains(t, err, "sample tag cannot be added or removed", stmt)
	}

	// Matter tags: omitted keeps them, a list replaces user tags, sample stays.
	matterTags := func() []string {
		rows, err := svc.ListWorkspaceMatters(ctx, firm.ID, firm.SchemaName, owner.Actor)
		require.NoError(t, err)
		return rows[0].Tags
	}
	meta := rows[0].MatterMetadata
	require.NoError(t, svc.SetMatterMetadata(ctx, firm.ID, firm.SchemaName, sample.Matter.ID, owner.Actor, meta, nil, nil))
	require.Equal(t, []string{contacts.SampleTag}, matterTags())
	set := []string{"Urgent", "urgent"}
	require.NoError(t, svc.SetMatterMetadata(ctx, firm.ID, firm.SchemaName, sample.Matter.ID, owner.Actor, meta, nil, &set))
	require.Equal(t, []string{contacts.SampleTag, "urgent"}, matterTags())
	set = []string{}
	require.NoError(t, svc.SetMatterMetadata(ctx, firm.ID, firm.SchemaName, sample.Matter.ID, owner.Actor, meta, nil, &set))
	require.Equal(t, []string{contacts.SampleTag}, matterTags())
	set = []string{"sample", "x"}
	require.NoError(t, svc.SetMatterMetadata(ctx, firm.ID, firm.SchemaName, sample.Matter.ID, owner.Actor, meta, nil, &set))
	require.Equal(t, []string{contacts.SampleTag, "x"}, matterTags())
	full := make([]string, 20)
	for i := range full {
		full[i] = fmt.Sprintf("t%d", i)
	}
	head := full[:19]
	require.NoError(t, svc.SetMatterMetadata(ctx, firm.ID, firm.SchemaName, sample.Matter.ID, owner.Actor, meta, nil, &head))
	require.ErrorIs(t, svc.SetMatterMetadata(ctx, firm.ID, firm.SchemaName, sample.Matter.ID, owner.Actor, meta, nil, &full), contacts.ErrInvalidTags)
	set = []string{"bad tag that is far too long to be accepted as one tag"}
	require.ErrorIs(t, svc.SetMatterMetadata(ctx, firm.ID, firm.SchemaName, sample.Matter.ID, owner.Actor, meta, nil, &set), contacts.ErrInvalidTags)
}
