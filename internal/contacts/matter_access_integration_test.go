//go:build integration

package contacts

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestMatterAccessSchema(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	ctx := context.Background()
	firm := testutil.CreateTestTenant(t, pool)
	other := testutil.CreateTestTenant(t, pool)
	service := NewService(pool)
	client, err := service.Create(ctx, firm.ID, firm.SchemaName, &CreateContactRequest{Name: "Example client", ContactType: ContactTypeCustomer})
	require.NoError(t, err)
	matter, err := service.CreateMatter(ctx, firm.ID, firm.SchemaName, client.ID, "Example matter")
	require.NoError(t, err)

	matters := pgx.Identifier{firm.SchemaName, "matters"}.Sanitize()
	access := pgx.Identifier{firm.SchemaName, "matter_access"}.Sanitize()
	var restricted bool
	err = pool.QueryRow(ctx, "SELECT restricted FROM "+matters+" WHERE id = $1", matter.ID).Scan(&restricted)
	require.NoError(t, err)
	require.False(t, restricted, "existing and new matters must default to shared")

	user := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.com")
	_, err = pool.Exec(ctx, "INSERT INTO public.tenant_users (tenant_id, user_id, role) VALUES ($1, $2, 'viewer')", firm.ID, user)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, "INSERT INTO "+access+" (tenant_id, matter_id, user_id) VALUES ($1, $2, $3)", firm.ID, matter.ID, user)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, "INSERT INTO "+access+" (tenant_id, matter_id, user_id) VALUES ($1, $2, $3)", other.ID, matter.ID, user)
	require.Error(t, err, "a grant must not link a matter to another tenant")
}

func TestMatterAccessChangesAreAudited(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	ctx := context.Background()
	firm := testutil.CreateTestTenant(t, pool)
	service := NewService(pool)
	client, err := service.Create(ctx, firm.ID, firm.SchemaName, &CreateContactRequest{Name: "Example client", ContactType: ContactTypeCustomer})
	require.NoError(t, err)
	matter, err := service.CreateMatter(ctx, firm.ID, firm.SchemaName, client.ID, "Example matter")
	require.NoError(t, err)
	actor := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.com")
	member := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.com")
	_, err = pool.Exec(ctx, "INSERT INTO public.tenant_users (tenant_id, user_id, role) VALUES ($1, $2, 'owner'), ($1, $3, 'viewer')", firm.ID, actor, member)
	require.NoError(t, err)
	require.NoError(t, service.SetMatterAccess(ctx, firm.ID, firm.SchemaName, matter.ID, actor, true, []string{member}))
	state, err := service.GetMatterAccess(ctx, firm.ID, firm.SchemaName, matter.ID, actor)
	require.NoError(t, err)
	require.True(t, state.Restricted)
	require.Equal(t, []string{member}, state.UserIDs)
	_, err = service.GetMatterAccess(ctx, firm.ID, firm.SchemaName, matter.ID, member)
	require.ErrorIs(t, err, ErrMatterNotFound)
	var events int
	err = pool.QueryRow(ctx, "SELECT count(*) FROM "+pgx.Identifier{firm.SchemaName, "matter_access_events"}.Sanitize()+" WHERE actor_user_id = $1 AND matter_id = $2", actor, matter.ID).Scan(&events)
	require.NoError(t, err)
	require.Equal(t, 1, events)
	var eventRestricted bool
	var eventIDs []byte
	var occurredAt time.Time
	err = pool.QueryRow(ctx, "SELECT restricted, user_ids, occurred_at FROM "+pgx.Identifier{firm.SchemaName, "matter_access_events"}.Sanitize()+" WHERE actor_user_id = $1 AND matter_id = $2", actor, matter.ID).Scan(&eventRestricted, &eventIDs, &occurredAt)
	require.NoError(t, err)
	require.True(t, eventRestricted)
	var recordedIDs []string
	require.NoError(t, json.Unmarshal(eventIDs, &recordedIDs))
	require.Equal(t, []string{member}, recordedIDs)
	require.WithinDuration(t, time.Now(), occurredAt, time.Minute)

	err = service.SetMatterAccess(ctx, firm.ID, firm.SchemaName, matter.ID, actor, true, []string{uuid.NewString()})
	require.Error(t, err)
	state, err = service.GetMatterAccess(ctx, firm.ID, firm.SchemaName, matter.ID, actor)
	require.NoError(t, err)
	require.Equal(t, []string{member}, state.UserIDs, "invalid changes must not partially replace access")
	err = service.SetMatterAccess(ctx, firm.ID, firm.SchemaName, matter.ID, member, false, nil)
	require.ErrorIs(t, err, ErrMatterAccessForbidden)
	state, err = service.GetMatterAccess(ctx, firm.ID, firm.SchemaName, matter.ID, actor)
	require.NoError(t, err)
	require.True(t, state.Restricted, "a viewer must not change access")
	_, err = pool.Exec(ctx, "UPDATE public.tenant_users SET is_active = false WHERE tenant_id = $1 AND user_id = $2", firm.ID, member)
	require.NoError(t, err)
	err = service.SetMatterAccess(ctx, firm.ID, firm.SchemaName, matter.ID, actor, true, []string{member})
	require.ErrorIs(t, err, ErrMatterAccessMembers)
}

func TestMatterAccessConcurrentChanges(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	ctx := context.Background()
	firm := testutil.CreateTestTenant(t, pool)
	service := NewService(pool)
	client, err := service.Create(ctx, firm.ID, firm.SchemaName, &CreateContactRequest{Name: "Example client", ContactType: ContactTypeCustomer})
	require.NoError(t, err)
	matter, err := service.CreateMatter(ctx, firm.ID, firm.SchemaName, client.ID, "Example matter")
	require.NoError(t, err)
	owner := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.com")
	first := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.com")
	second := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.com")
	_, err = pool.Exec(ctx, "INSERT INTO public.tenant_users (tenant_id,user_id,role) VALUES ($1,$2,'owner'),($1,$3,'viewer'),($1,$4,'viewer')", firm.ID, owner, first, second)
	require.NoError(t, err)
	start := make(chan struct{})
	errs := make(chan error, 2)
	for _, member := range []string{first, second} {
		go func() {
			<-start
			errs <- service.SetMatterAccess(ctx, firm.ID, firm.SchemaName, matter.ID, owner, true, []string{member})
		}()
	}
	close(start)
	require.NoError(t, <-errs)
	require.NoError(t, <-errs)
	state, err := service.GetMatterAccess(ctx, firm.ID, firm.SchemaName, matter.ID, owner)
	require.NoError(t, err)
	require.True(t, state.Restricted)
	require.Len(t, state.UserIDs, 1)
	require.Contains(t, []string{first, second}, state.UserIDs[0])
	var events, distinctStates int
	err = pool.QueryRow(ctx, "SELECT count(*), count(DISTINCT user_ids) FROM "+pgx.Identifier{firm.SchemaName, "matter_access_events"}.Sanitize()+" WHERE matter_id = $1", matter.ID).Scan(&events, &distinctStates)
	require.NoError(t, err)
	require.Equal(t, 2, events)
	require.Equal(t, 2, distinctStates)
}

func TestMatterVisibility(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	ctx := context.Background()
	firm := testutil.CreateTestTenant(t, pool)
	other := testutil.CreateTestTenant(t, pool)
	service := NewService(pool)
	client, err := service.Create(ctx, firm.ID, firm.SchemaName, &CreateContactRequest{Name: "Example client", ContactType: ContactTypeCustomer})
	require.NoError(t, err)
	matter, err := service.CreateMatter(ctx, firm.ID, firm.SchemaName, client.ID, "Example matter")
	require.NoError(t, err)
	shared, err := service.CreateMatter(ctx, firm.ID, firm.SchemaName, client.ID, "Shared matter")
	require.NoError(t, err)
	owner := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.com")
	member := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.com")
	outsider := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.com")
	_, err = pool.Exec(ctx, "INSERT INTO public.tenant_users (tenant_id, user_id, role) VALUES ($1, $2, 'owner'), ($1, $3, 'viewer'), ($1, $4, 'admin')", firm.ID, owner, member, outsider)
	require.NoError(t, err)
	visible, err := service.CanViewMatter(ctx, firm.ID, firm.SchemaName, matter.ID, outsider)
	require.NoError(t, err)
	require.True(t, visible)
	require.NoError(t, service.SetMatterAccess(ctx, firm.ID, firm.SchemaName, matter.ID, owner, true, []string{member}))
	list, err := service.ListVisibleMatters(ctx, firm.ID, firm.SchemaName, client.ID, outsider)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, shared.ID, list[0].ID)
	_, err = service.GetVisibleMatter(ctx, firm.ID, firm.SchemaName, matter.ID, outsider)
	require.ErrorIs(t, err, ErrMatterNotFound)
	_, err = service.GetVisibleMatter(ctx, firm.ID, firm.SchemaName, matter.ID, owner)
	require.NoError(t, err)
	for _, tc := range []struct {
		user string
		want bool
	}{{owner, true}, {member, true}, {outsider, false}} {
		visible, err = service.CanViewMatter(ctx, firm.ID, firm.SchemaName, matter.ID, tc.user)
		require.NoError(t, err)
		require.Equal(t, tc.want, visible)
	}
	visible, err = service.CanViewMatter(ctx, other.ID, firm.SchemaName, matter.ID, member)
	require.NoError(t, err)
	require.False(t, visible)
	_, err = pool.Exec(ctx, "UPDATE public.tenant_users SET is_active = false WHERE tenant_id = $1 AND user_id = $2", firm.ID, member)
	require.NoError(t, err)
	visible, err = service.CanViewMatter(ctx, firm.ID, firm.SchemaName, matter.ID, member)
	require.NoError(t, err)
	require.False(t, visible)
}
