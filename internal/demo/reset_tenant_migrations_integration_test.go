//go:build integration

package demo

import (
	"context"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/stretchr/testify/require"
)

func TestResetService_ResetMigratesTenantModulesAfterSeed(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	ctx := context.Background()
	schema := "tenant_demo_reset_modules"
	cleanup := func() {
		_, _ = pool.Exec(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
	}
	cleanup()
	t.Cleanup(cleanup)

	installed := map[string]moduleapi.Module{
		"widgets": {ID: "widgets", TenantMigrations: fstest.MapFS{
			"0001_widgets.sql": {Data: []byte("CREATE TABLE " + schema + ".widgets (id INT PRIMARY KEY);")},
		}},
	}
	service, err := NewResetServiceWithModules(ctx, pool, func([]int) string {
		return "CREATE SCHEMA " + schema + ";"
	}, installed)
	require.NoError(t, err)

	user := ResetUser{Number: 7, Email: "demo-modules@example.com", Slug: "demo-modules", Schema: schema}
	require.NoError(t, service.Reset(ctx, []ResetUser{user}, []int{user.Number}))

	var tableExists bool
	require.NoError(t, pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", schema+".widgets").Scan(&tableExists))
	require.True(t, tableExists)
	var applied int
	require.NoError(t, pool.QueryRow(ctx, "SELECT COUNT(*) FROM "+schema+".module_migrations").Scan(&applied))
	require.Equal(t, 1, applied)
}

func TestResetService_ResetSetsRequestedInstanceOperators(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	ctx := context.Background()
	operatorSchema := "tenant_demo_reset_operator"
	memberSchema := "tenant_demo_reset_member"
	users := []ResetUser{
		{Number: 12, Email: "demo-operator@example.com", Slug: "demo-operator", Schema: operatorSchema, Operator: true},
		{Number: 13, Email: "demo-member@example.com", Slug: "demo-member", Schema: memberSchema},
	}
	cleanup := func() {
		_, _ = pool.Exec(ctx, "DROP SCHEMA IF EXISTS "+operatorSchema+" CASCADE; DROP SCHEMA IF EXISTS "+memberSchema+" CASCADE")
		_, _ = pool.Exec(ctx, "DELETE FROM public.users WHERE email IN ($1, $2)", users[0].Email, users[1].Email)
	}
	cleanup()
	t.Cleanup(cleanup)

	seedSQL := "CREATE SCHEMA " + operatorSchema + "; CREATE SCHEMA " + memberSchema + ";" +
		" INSERT INTO public.users (email, password_hash, name) VALUES ('" + users[0].Email + "', 'hash', 'Operator'), ('" + users[1].Email + "', 'hash', 'Member')"
	service, err := NewResetService(ctx, pool, func([]int) string { return seedSQL })
	require.NoError(t, err)
	require.NoError(t, service.Reset(ctx, users, []int{users[0].Number, users[1].Number}))

	for _, user := range users {
		var operator bool
		require.NoError(t, pool.QueryRow(ctx, "SELECT is_instance_operator FROM public.users WHERE email = $1", user.Email).Scan(&operator))
		require.Equal(t, user.Operator, operator, user.Email)
	}
}

func TestResetService_ResetFailsWhenTenantMigrationFails(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	ctx := context.Background()
	schema := "tenant_demo_reset_modules_bad"
	cleanup := func() {
		_, _ = pool.Exec(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
	}
	cleanup()
	t.Cleanup(cleanup)

	installed := map[string]moduleapi.Module{
		"broken": {ID: "broken", TenantMigrations: fstest.MapFS{
			"0001_broken.sql": {Data: []byte("THIS IS NOT SQL;")},
		}},
	}
	service, err := NewResetServiceWithModules(ctx, pool, func([]int) string {
		return "CREATE SCHEMA " + schema + ";"
	}, installed)
	require.NoError(t, err)

	user := ResetUser{Number: 8, Email: "demo-modules-bad@example.com", Slug: "demo-modules-bad", Schema: schema}
	err = service.Reset(ctx, []ResetUser{user}, []int{user.Number})
	require.ErrorContains(t, err, "migrate tenant schema "+schema)

	// The failed firm migration rolls back, so no tracking row is left behind.
	var trackingExists bool
	require.NoError(t, pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", schema+".module_migrations").Scan(&trackingExists))
	if trackingExists {
		var applied int
		require.NoError(t, pool.QueryRow(ctx, "SELECT COUNT(*) FROM "+schema+".module_migrations").Scan(&applied))
		require.Equal(t, 0, applied)
	}
}

func TestResetService_FailedTenantMigrationRollsBackWholeReset(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	ctx := context.Background()
	firmSchema := "tenant_demo_reset_rollback"
	seededSchema := "tenant_demo_reset_rollback_seeded"
	const (
		tenantID = "21111111-1111-1111-1111-111111111111"
		userID   = "31111111-1111-1111-1111-111111111111"
		slug     = "demo-reset-rollback"
		email    = "demo-reset-rollback@example.com"
	)
	cleanup := func() {
		_, _ = pool.Exec(ctx, "DROP SCHEMA IF EXISTS "+firmSchema+" CASCADE")
		_, _ = pool.Exec(ctx, "DROP SCHEMA IF EXISTS "+seededSchema+" CASCADE")
		_, _ = pool.Exec(ctx, "DELETE FROM public.tenant_users WHERE tenant_id = $1", tenantID)
		_, _ = pool.Exec(ctx, "DELETE FROM public.tenants WHERE id = $1 OR slug = 'demo-reset-rollback-seeded'", tenantID)
		_, _ = pool.Exec(ctx, "DELETE FROM public.users WHERE id = $1 OR email IN ($2, 'seeded-rollback@example.com')", userID, email)
	}
	cleanup()
	t.Cleanup(cleanup)

	// Preexisting firm schema, sentinel data, and public rows that the reset would otherwise replace.
	_, err := pool.Exec(ctx, "CREATE SCHEMA "+firmSchema+"; CREATE TABLE "+firmSchema+".sentinel (id INT PRIMARY KEY); INSERT INTO "+firmSchema+".sentinel VALUES (42);")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO public.users (id, email, password_hash, name) VALUES ($1, $2, 'hash', 'Preexisting')`, userID, email)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO public.tenants (id, name, slug, schema_name) VALUES ($1, 'Preexisting', $2, $3)`, tenantID, slug, firmSchema)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO public.tenant_users (tenant_id, user_id, role) VALUES ($1, $2, 'owner')`, tenantID, userID)
	require.NoError(t, err)

	// Seed runs (multi-statement) before the module migration fails, so the seed must roll back too.
	// The seed re-creates the firm schema, since reset drops it before seeding.
	seedSQL := "INSERT INTO public.users (id, email, password_hash, name) VALUES (gen_random_uuid(), 'seeded-rollback@example.com', 'hash', 'Seeded'); " +
		"CREATE SCHEMA " + firmSchema + "; CREATE SCHEMA " + seededSchema + ";"
	installed := map[string]moduleapi.Module{
		"broken": {ID: "broken", TenantMigrations: fstest.MapFS{
			"0001_broken.sql": {Data: []byte("CREATE TABLE " + firmSchema + ".widgets (id INT PRIMARY KEY); SELECT 1/0;")},
		}},
	}
	service, err := NewResetServiceWithModules(ctx, pool, func([]int) string { return seedSQL }, installed)
	require.NoError(t, err)

	user := ResetUser{Number: 9, Email: email, Slug: slug, Schema: firmSchema}
	err = service.Reset(ctx, []ResetUser{user}, []int{user.Number})
	require.ErrorContains(t, err, "migrate tenant schema "+firmSchema)
	require.ErrorContains(t, err, "0001_broken.sql")
	require.ErrorContains(t, err, "division by zero")

	var sentinel int
	require.NoError(t, pool.QueryRow(ctx, "SELECT id FROM "+firmSchema+".sentinel").Scan(&sentinel))
	require.Equal(t, 42, sentinel)
	assertCount(t, pool, "SELECT COUNT(*) FROM public.users WHERE id = $1 AND name = 'Preexisting'", 1, userID)
	assertCount(t, pool, "SELECT COUNT(*) FROM public.tenants WHERE id = $1 AND name = 'Preexisting'", 1, tenantID)
	assertCount(t, pool, "SELECT COUNT(*) FROM public.tenant_users WHERE tenant_id = $1 AND user_id = $2", 1, tenantID, userID)
	assertCount(t, pool, "SELECT COUNT(*) FROM public.users WHERE email = 'seeded-rollback@example.com'", 0)
	assertCount(t, pool, "SELECT COUNT(*) FROM information_schema.schemata WHERE schema_name = $1", 0, seededSchema)
	assertCount(t, pool, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = $1 AND table_name = 'widgets'", 0, firmSchema)
}

func TestResetService_ResetSucceedsWithSingleConnectionPool(t *testing.T) {
	base := testutil.SetupTestDB(t)
	cfg := base.Config()
	cfg.MaxConns = 1
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	schema := "tenant_demo_reset_single_conn"
	cleanup := func() {
		_, _ = base.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
	}
	cleanup()
	t.Cleanup(cleanup)

	installed := map[string]moduleapi.Module{
		"widgets": {ID: "widgets", TenantMigrations: fstest.MapFS{
			"0001_widgets.sql": {Data: []byte("CREATE TABLE " + schema + ".widgets (id INT PRIMARY KEY);")},
		}},
	}
	service, err := NewResetServiceWithModules(ctx, pool, func([]int) string {
		return "CREATE SCHEMA " + schema + ";"
	}, installed)
	require.NoError(t, err)

	user := ResetUser{Number: 10, Email: "demo-single-conn@example.com", Slug: "demo-single-conn", Schema: schema}
	require.NoError(t, service.Reset(ctx, []ResetUser{user}, []int{user.Number}))
	assertCount(t, base, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = $1 AND table_name = 'widgets'", 1, schema)
}

func TestResetService_FailedSeedRollsBackPriorState(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	ctx := context.Background()
	schema := "tenant_demo_reset_seed_fail"
	const (
		userID = "41111111-1111-1111-1111-111111111111"
		email  = "demo-seed-fail-prior@example.com"
	)
	cleanup := func() {
		_, _ = pool.Exec(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
		_, _ = pool.Exec(ctx, "DELETE FROM public.users WHERE id = $1", userID)
	}
	cleanup()
	t.Cleanup(cleanup)

	_, err := pool.Exec(ctx, "CREATE SCHEMA "+schema+"; CREATE TABLE "+schema+".sentinel (id INT PRIMARY KEY); INSERT INTO "+schema+".sentinel VALUES (7);")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO public.users (id, email, password_hash, name) VALUES ($1, $2, 'hash', 'Prior')`, userID, email)
	require.NoError(t, err)

	// The seed's first statement succeeds, the second fails; the whole reset must roll back.
	seedSQL := "INSERT INTO public.users (id, email, password_hash, name) VALUES (gen_random_uuid(), 'seed-fail-new@example.com', 'hash', 'New'); SELECT * FROM no_such_table_for_seed;"
	service, err := NewResetService(ctx, pool, func([]int) string { return seedSQL })
	require.NoError(t, err)

	user := ResetUser{Number: 11, Email: email, Slug: "demo-seed-fail", Schema: schema}
	err = service.Reset(ctx, []ResetUser{user}, []int{user.Number})
	require.ErrorContains(t, err, "seed demo data")

	var sentinel int
	require.NoError(t, pool.QueryRow(ctx, "SELECT id FROM "+schema+".sentinel").Scan(&sentinel))
	require.Equal(t, 7, sentinel)
	assertCount(t, pool, "SELECT COUNT(*) FROM public.users WHERE id = $1 AND name = 'Prior'", 1, userID)
	assertCount(t, pool, "SELECT COUNT(*) FROM public.users WHERE email = 'seed-fail-new@example.com'", 0)
}

func assertCount(t *testing.T, pool *pgxpool.Pool, query string, want int, args ...any) {
	t.Helper()
	var got int
	require.NoError(t, pool.QueryRow(context.Background(), query, args...).Scan(&got), query)
	require.Equal(t, want, got, query)
}
