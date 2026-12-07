//go:build integration

package tenant

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/stretchr/testify/require"
)

func TestTenantModuleMigrationsOnCreateIntegration(t *testing.T) {
	ctx := context.Background()
	pool := testutil.SetupTestDB(t)
	modules := migrationTestModules("CREATE TABLE module_items(id integer);")
	svc := NewServiceWithRepository(NewRepository(pool).WithModules(modules))
	firm, err := svc.CreateTenant(ctx, &CreateTenantRequest{Name: "Test Firm", Slug: "module-test-" + uuid.NewString()[:8]})
	require.NoError(t, err)

	var tableExists, trackingExists, recorded bool
	require.NoError(t, pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", firm.SchemaName+".module_items").Scan(&tableExists))
	require.NoError(t, pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", firm.SchemaName+".module_migrations").Scan(&trackingExists))
	require.NoError(t, pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM "+firm.SchemaName+".module_migrations WHERE module_id='demo' AND migration='001_items.sql')").Scan(&recorded))
	require.True(t, tableExists)
	require.True(t, trackingExists)
	require.True(t, recorded)
	t.Cleanup(func() { _ = svc.DeleteTenant(context.Background(), firm.ID) })
}

func TestTenantModuleMigrationFailureRollsBackCreateIntegration(t *testing.T) {
	ctx := context.Background()
	pool := testutil.SetupTestDB(t)
	modules := migrationTestModules("THIS IS NOT SQL;")
	svc := NewServiceWithRepository(NewRepository(pool).WithModules(modules))
	slug := "module-fail-" + uuid.NewString()[:8]
	_, err := svc.CreateTenant(ctx, &CreateTenantRequest{Name: "Fail Firm", Slug: slug})
	require.Error(t, err)
	var count int
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM tenants WHERE slug=$1", slug).Scan(&count))
	require.Zero(t, count)
	var schemaExists bool
	require.NoError(t, pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM pg_namespace WHERE nspname=$1)", "tenant_"+strings.ReplaceAll(slug, "-", "_")).Scan(&schemaExists))
	require.False(t, schemaExists)
}

func TestTenantModuleMigrationDeletionIntegration(t *testing.T) {
	ctx := context.Background()
	pool := testutil.SetupTestDB(t)
	modules := migrationTestModules("CREATE TABLE module_items(id integer);")
	svc := NewServiceWithRepository(NewRepository(pool).WithModules(modules))
	firm, err := svc.CreateTenant(ctx, &CreateTenantRequest{Name: "Delete Firm", Slug: "module-delete-" + uuid.NewString()[:8]})
	require.NoError(t, err)
	require.NoError(t, svc.DeleteTenant(ctx, firm.ID))
	var schemaExists bool
	require.NoError(t, pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM pg_namespace WHERE nspname=$1)", firm.SchemaName).Scan(&schemaExists))
	require.False(t, schemaExists)
	var rowExists bool
	require.NoError(t, pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM tenants WHERE id=$1)", firm.ID).Scan(&rowExists))
	require.False(t, rowExists)
}

func TestTenantCreateConcurrentWithExistingFirmMigrationIntegration(t *testing.T) {
	ctx := context.Background()
	pool := testutil.SetupTestDB(t)
	existing := testutil.CreateTestTenant(t, pool)
	modules := migrationTestModules("CREATE TABLE module_items(id integer);")
	svc := NewServiceWithRepository(NewRepository(pool).WithModules(modules))

	migrateDone := make(chan error, 1)
	go func() { migrateDone <- database.MigrateTenantSchemas(ctx, pool, modules) }()
	created, createErr := svc.CreateTenant(ctx, &CreateTenantRequest{Name: "Concurrent Firm", Slug: "module-concurrent-" + uuid.NewString()[:8]})
	migrationErr := <-migrateDone
	require.NoError(t, createErr)
	require.NoError(t, migrationErr)
	for _, schema := range []string{existing.SchemaName, created.SchemaName} {
		var count int
		require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM "+schema+".module_migrations WHERE module_id='demo' AND migration='001_items.sql'").Scan(&count), fmt.Sprintf("schema %s", schema))
		require.Equal(t, 1, count)
		var exists bool
		require.NoError(t, pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", schema+".module_items").Scan(&exists))
		require.True(t, exists)
	}
	t.Cleanup(func() { _ = svc.DeleteTenant(context.Background(), created.ID) })
}

func migrationTestModules(sql string) map[string]moduleapi.Module {
	return map[string]moduleapi.Module{
		"demo": {ID: "demo", TenantMigrations: fstest.MapFS{"001_items.sql": {Data: []byte(sql)}}},
	}
}

// First-owner signup creates its firm through the same insert as CreateTenant, so it gets module tables too.
func TestTenantModuleMigrationsOnFirstOwnerIntegration(t *testing.T) {
	ctx := context.Background()
	pool := testutil.NewIsolatedDB(t)
	repo := NewRepository(pool).WithModules(migrationTestModules("CREATE TABLE module_items(id integer);"))
	user, firm, settings := firstOwnerFixture(t)
	require.NoError(t, repo.CreateFirstOwner(ctx, user, firm, settings))
	var tableExists bool
	require.NoError(t, pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", firm.SchemaName+".module_items").Scan(&tableExists))
	require.True(t, tableExists)
}
