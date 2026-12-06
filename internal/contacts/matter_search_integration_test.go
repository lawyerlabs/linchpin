//go:build integration

package contacts

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestSearchMattersAuthorizedAndTenantScoped(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	ctx := context.Background()
	firm := testutil.CreateTestTenant(t, pool)
	other := testutil.CreateTestTenant(t, pool)
	member := testutil.CreateTestUser(t, pool, "search-"+uuid.NewString()+"@example.test")
	outsider := testutil.CreateTestUser(t, pool, "search-"+uuid.NewString()+"@example.test")
	testutil.AddUserToTenant(t, pool, firm.ID, member, "accountant")
	testutil.AddUserToTenant(t, pool, other.ID, outsider, "owner")

	svc := NewService(pool)
	client, err := svc.Create(ctx, firm.ID, firm.SchemaName, &CreateContactRequest{Name: "Synthetic Holdings", ContactType: ContactTypeCustomer})
	require.NoError(t, err)
	lease, err := svc.CreateMatter(ctx, firm.ID, firm.SchemaName, client.ID, "Commercial lease")
	require.NoError(t, err)
	_, err = svc.CreateMatter(ctx, firm.ID, firm.SchemaName, client.ID, "Shareholders 50%_split")
	require.NoError(t, err)

	byClient, err := svc.SearchMatters(ctx, firm.ID, firm.SchemaName, member, "synthetic")
	require.NoError(t, err)
	require.Len(t, byClient, 2, "two matters for one client")
	for _, r := range byClient {
		require.Equal(t, "Synthetic Holdings", r.ClientName)
	}

	byName, err := svc.SearchMatters(ctx, firm.ID, firm.SchemaName, member, "LEASE")
	require.NoError(t, err)
	require.Equal(t, []MatterSearchResult{{ID: lease.ID, Name: "Commercial lease", ContactID: client.ID, ClientName: "Synthetic Holdings"}}, byName)

	literal, err := svc.SearchMatters(ctx, firm.ID, firm.SchemaName, member, "%")
	require.NoError(t, err)
	require.Len(t, literal, 1, "LIKE wildcards are matched literally")

	denied, err := svc.SearchMatters(ctx, firm.ID, firm.SchemaName, outsider, "synthetic")
	require.NoError(t, err)
	require.Empty(t, denied, "non-member gets no suggestions")

	crossTenant, err := svc.SearchMatters(ctx, other.ID, other.SchemaName, outsider, "synthetic")
	require.NoError(t, err)
	require.Empty(t, crossTenant)

	_, err = pool.Exec(ctx, `UPDATE public.tenant_users SET is_active = false WHERE tenant_id = $1 AND user_id = $2`, firm.ID, member)
	require.NoError(t, err)
	revoked, err := svc.SearchMatters(ctx, firm.ID, firm.SchemaName, member, "synthetic")
	require.NoError(t, err)
	require.Empty(t, revoked, "revocation applies on the next search")

	empty, err := svc.SearchMatters(ctx, firm.ID, firm.SchemaName, member, "   ")
	require.NoError(t, err)
	require.Empty(t, empty)
}

func TestSearchMattersHidesRestrictedMatter(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	ctx := context.Background()
	firm := testutil.CreateTestTenant(t, pool)
	owner := testutil.CreateTestUser(t, pool, "search-"+uuid.NewString()+"@example.test")
	named := testutil.CreateTestUser(t, pool, "search-"+uuid.NewString()+"@example.test")
	admin := testutil.CreateTestUser(t, pool, "search-"+uuid.NewString()+"@example.test")
	testutil.AddUserToTenant(t, pool, firm.ID, owner, "owner")
	testutil.AddUserToTenant(t, pool, firm.ID, named, "accountant")
	testutil.AddUserToTenant(t, pool, firm.ID, admin, "admin")

	svc := NewService(pool)
	client, err := svc.Create(ctx, firm.ID, firm.SchemaName, &CreateContactRequest{Name: "Synthetic Holdings", ContactType: ContactTypeCustomer})
	require.NoError(t, err)
	restricted, err := svc.CreateMatter(ctx, firm.ID, firm.SchemaName, client.ID, "Restricted dispute")
	require.NoError(t, err)
	shared, err := svc.CreateMatter(ctx, firm.ID, firm.SchemaName, client.ID, "Shared lease")
	require.NoError(t, err)
	require.NoError(t, svc.SetMatterAccess(ctx, firm.ID, firm.SchemaName, restricted.ID, owner, true, []string{named}))

	ids := func(user, q string) []string {
		res, err := svc.SearchMatters(ctx, firm.ID, firm.SchemaName, user, q)
		require.NoError(t, err)
		out := []string{}
		for _, r := range res {
			out = append(out, r.ID)
		}
		return out
	}

	require.Equal(t, []string{shared.ID}, ids(admin, "synthetic"), "unnamed admin sees only the shared matter")
	require.Empty(t, ids(admin, "dispute"), "hidden matter contributes no result")
	require.ElementsMatch(t, []string{restricted.ID, shared.ID}, ids(named, "synthetic"))
	require.ElementsMatch(t, []string{restricted.ID, shared.ID}, ids(owner, "synthetic"))

	require.NoError(t, svc.SetMatterAccess(ctx, firm.ID, firm.SchemaName, restricted.ID, owner, true, nil))
	require.Equal(t, []string{shared.ID}, ids(named, "synthetic"), "revocation applies on the next search")
}
