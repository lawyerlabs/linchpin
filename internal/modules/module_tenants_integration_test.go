//go:build integration

package modules_test

import (
	"context"
	"maps"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5"
	"github.com/lawyerlabs/linchpin/internal/modules"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/stretchr/testify/require"
)

// swapInstalled replaces modules.Installed for one test and restores the original map on cleanup.
// Not safe with t.Parallel; these tests must run sequentially.
func swapInstalled(t *testing.T, mods map[string]moduleapi.Module) {
	t.Helper()
	saved := maps.Clone(modules.Installed)
	clear(modules.Installed)
	maps.Copy(modules.Installed, mods)
	t.Cleanup(func() {
		clear(modules.Installed)
		maps.Copy(modules.Installed, saved)
	})
}

func TestRegistryMigrateOrdersPublicThenTenantIntegration(t *testing.T) {
	ctx := t.Context()
	pool := testutil.SetupTestDB(t)
	const id = "ordprobe"
	// Tenant SQL references a public table, so it only succeeds if public SQL ran first in the same Migrate call.
	swapInstalled(t, map[string]moduleapi.Module{id: {
		ID:         id,
		Version:    "1",
		Migrations: fstest.MapFS{"001_public.sql": {Data: []byte("CREATE TABLE public.ordprobe_parent(id int PRIMARY KEY);")}},
		TenantMigrations: fstest.MapFS{
			"001_tenant.sql": {Data: []byte("CREATE TABLE ordprobe_child(parent_id int REFERENCES public.ordprobe_parent(id));")},
		},
	}})
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DROP TABLE IF EXISTS public.ordprobe_parent CASCADE")
		_, _ = pool.Exec(context.Background(), "DELETE FROM public.module_migrations WHERE module_id=$1", id)
	})

	first := testutil.CreateTestTenant(t, pool)
	require.Error(t, modules.CheckTenants(ctx, pool), "gate must fail before migrate")

	require.NoError(t, modules.Migrate(ctx, pool))
	require.NoError(t, modules.CheckTenants(ctx, pool))

	var n int
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM "+pgx.Identifier{first.SchemaName, "module_migrations"}.Sanitize()+" WHERE module_id=$1", id).Scan(&n))
	require.Equal(t, 1, n)

	// Rerun is a no-op for both public and tenant SQL.
	require.NoError(t, modules.Migrate(ctx, pool))
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM "+pgx.Identifier{first.SchemaName, "module_migrations"}.Sanitize()+" WHERE module_id=$1", id).Scan(&n))
	require.Equal(t, 1, n)

	// A firm created after the first run is picked up on the next Migrate.
	second := testutil.CreateTestTenant(t, pool)
	require.Error(t, modules.CheckTenants(ctx, pool))
	require.NoError(t, modules.Migrate(ctx, pool))
	require.NoError(t, modules.CheckTenants(ctx, pool))
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM "+pgx.Identifier{second.SchemaName, "module_migrations"}.Sanitize()+" WHERE module_id=$1", id).Scan(&n))
	require.Equal(t, 1, n)
}
