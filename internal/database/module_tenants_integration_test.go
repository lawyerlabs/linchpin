//go:build integration

package database

import (
	"context"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func tenantModules(sql string) map[string]moduleapi.Module {
	return map[string]moduleapi.Module{"demo": {ID: "demo", TenantMigrations: fstest.MapFS{"001_t.sql": {Data: []byte(sql)}}}}
}

func TestMigrateTenantSchemaIntegration(t *testing.T) {
	ctx := context.Background()
	pool := testutil.SetupTestDB(t)
	schema := "mt_" + sanitizeForTest(t.Name())
	_, err := pool.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize())
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
	})

	mods := tenantModules("CREATE TABLE widgets(id int);")
	require.NoError(t, pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		return MigrateTenantSchema(ctx, tx, schema, mods)
	}))
	// Rerun must be a no-op, not a duplicate CREATE.
	require.NoError(t, pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		return MigrateTenantSchema(ctx, tx, schema, mods)
	}))
	var n int
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM "+pgx.Identifier{schema, "module_migrations"}.Sanitize()).Scan(&n))
	require.Equal(t, 1, n)

	var sp string
	require.NoError(t, pool.QueryRow(ctx, "SHOW search_path").Scan(&sp))
	require.NotContains(t, sp, schema, "search_path must not leak outside the transaction")
}

func TestMigrateTenantSchemaRollbackAndCheckIntegration(t *testing.T) {
	ctx := context.Background()
	pool := testutil.SetupTestDB(t)
	schema := "mr_" + sanitizeForTest(t.Name())
	_, err := pool.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize())
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
	})

	// A failing file must roll back the whole firm transaction, including the tracking table.
	bad := tenantModules("CREATE TABLE a(id int); SELECT 1/0;")
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		return MigrateTenantSchema(ctx, tx, schema, bad)
	})
	require.Error(t, err)
	var exists bool
	require.NoError(t, pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", schema+".module_migrations").Scan(&exists))
	require.False(t, exists, "rollback must remove tracking table")

	good := tenantModules("CREATE TABLE widgets(id int);")
	require.NoError(t, pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		return MigrateTenantSchema(ctx, tx, schema, good)
	}))
	require.NoError(t, pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", schema+".module_migrations").Scan(&exists))
	require.True(t, exists)
}

func TestMigrateTenantSchemaSQLGormTransactionIntegration(t *testing.T) {
	ctx := context.Background()
	pool := testutil.SetupTestDB(t)
	gdb, err := NewGormDBFromPool(ctx, pool)
	require.NoError(t, err)
	schema := "mg_" + sanitizeForTest(t.Name())
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
	})

	// Failing migration: schema and tracking row created in the same gorm transaction must roll back together.
	bad := tenantModules("CREATE TABLE a(id int); SELECT 1/0;")
	err = gdb.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("CREATE SCHEMA " + pgx.Identifier{schema}.Sanitize()).Error; err != nil {
			return err
		}
		return MigrateTenantSchemaSQL(ctx, tx.Statement.ConnPool, schema, bad)
	})
	require.Error(t, err)
	var exists bool
	require.NoError(t, pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM pg_namespace WHERE nspname=$1)", schema).Scan(&exists))
	require.False(t, exists, "rollback must remove schema")

	// Success: table visible before commit, and search_path restored inside the same transaction.
	good := tenantModules("CREATE TABLE widgets(id int);")
	require.NoError(t, gdb.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("CREATE SCHEMA " + pgx.Identifier{schema}.Sanitize()).Error; err != nil {
			return err
		}
		if err := MigrateTenantSchemaSQL(ctx, tx.Statement.ConnPool, schema, good); err != nil {
			return err
		}
		var sp string
		if err := tx.Raw("SHOW search_path").Scan(&sp).Error; err != nil {
			return err
		}
		require.NotContains(t, sp, schema, "search_path must be restored inside the transaction")
		var inTx bool
		if err := tx.Raw("SELECT to_regclass($1) IS NOT NULL", schema+".widgets").Scan(&inTx).Error; err != nil {
			return err
		}
		require.True(t, inTx, "migrated table must be visible before commit")
		return nil
	}))
	require.NoError(t, pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", schema+".widgets").Scan(&exists))
	require.True(t, exists)
}

// Tenant SQL resolves unqualified names in the firm schema only, so a shared public table cannot be altered by accident.
func TestMigrateTenantSchemaSearchPathExcludesPublicIntegration(t *testing.T) {
	ctx := context.Background()
	pool := testutil.SetupTestDB(t)
	schema := "mp_" + sanitizeForTest(t.Name())
	shared := "shared_" + sanitizeForTest(t.Name())
	_, err := pool.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize())
	require.NoError(t, err)
	_, err = pool.Exec(ctx, "CREATE TABLE public."+pgx.Identifier{shared}.Sanitize()+"(id int)")
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
		_, _ = pool.Exec(context.Background(), "DROP TABLE IF EXISTS public."+pgx.Identifier{shared}.Sanitize())
	})

	// Firm schema has no table named shared, so the unqualified ALTER must fail and leave public untouched.
	bad := tenantModules("ALTER TABLE " + pgx.Identifier{shared}.Sanitize() + " ADD COLUMN leaked int;")
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		return MigrateTenantSchema(ctx, tx, schema, bad)
	})
	require.Error(t, err)
	var cols int
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM information_schema.columns WHERE table_schema='public' AND table_name=$1 AND column_name='leaked'", shared).Scan(&cols))
	require.Equal(t, 0, cols, "shared public table must not be altered")

	// Explicit public qualification still resolves for reads.
	ok := tenantModules("CREATE TABLE copied AS SELECT id FROM public." + pgx.Identifier{shared}.Sanitize() + ";")
	require.NoError(t, pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		return MigrateTenantSchema(ctx, tx, schema, ok)
	}))
	var exists bool
	require.NoError(t, pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", schema+".copied").Scan(&exists))
	require.True(t, exists)
}

func TestMigrateTenantSchemasRunnerAndCheckIntegration(t *testing.T) {
	ctx := context.Background()
	pool := testutil.SetupTestDB(t)
	tenant := testutil.CreateTestTenant(t, pool)
	mods := tenantModules("CREATE TABLE gadgets(id int);")

	// Guard fails before the runner: tracking table absent for this firm.
	require.Error(t, CheckTenantModules(ctx, pool, mods))

	require.NoError(t, MigrateTenantSchemas(ctx, pool, mods))
	require.NoError(t, CheckTenantModules(ctx, pool, mods), "guard must pass once every firm is migrated")

	// Runner is resumable: rerun is a no-op for applied files.
	require.NoError(t, MigrateTenantSchemas(ctx, pool, mods))
	var n int
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM "+pgx.Identifier{tenant.SchemaName, "module_migrations"}.Sanitize()).Scan(&n))
	require.Equal(t, 1, n)
}

func sanitizeForTest(name string) string {
	out := make([]byte, 0, len(name))
	for i := 0; i < len(name) && len(out) < 40; i++ {
		c := name[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '_':
			out = append(out, c)
		case c >= 'A' && c <= 'Z':
			out = append(out, c+32)
		default:
			out = append(out, '_')
		}
	}
	return string(out)
}

func TestMigrateTenantSchemaIncrementalAndSearchPathIntegration(t *testing.T) {
	ctx := context.Background()
	pool := testutil.SetupTestDB(t)
	schema := "mi_" + sanitizeForTest(t.Name())
	_, err := pool.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize())
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
	})

	one := map[string]moduleapi.Module{"demo": {ID: "demo", TenantMigrations: fstest.MapFS{
		"001_t.sql": {Data: []byte("CREATE TABLE widgets(id int);")},
	}}}
	require.NoError(t, pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		return MigrateTenantSchema(ctx, tx, schema, one)
	}))

	two := map[string]moduleapi.Module{"demo": {ID: "demo", TenantMigrations: fstest.MapFS{
		"001_t.sql": {Data: []byte("CREATE TABLE widgets(id int);")},
		"002_t.sql": {Data: []byte("CREATE TABLE gadgets(id int);")},
	}}}
	require.NoError(t, pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// Set a custom transaction-local search_path so restoration is checked against a known prior value.
		if _, err := tx.Exec(ctx, "SELECT set_config('search_path', 'pg_catalog, public', true)"); err != nil {
			return err
		}
		var before string
		if err := tx.QueryRow(ctx, "SELECT current_setting('search_path')").Scan(&before); err != nil {
			return err
		}
		if err := MigrateTenantSchema(ctx, tx, schema, two); err != nil {
			return err
		}
		// Inside the transaction, search_path must be restored to exactly its prior value after the runner.
		var after string
		if err := tx.QueryRow(ctx, "SELECT current_setting('search_path')").Scan(&after); err != nil {
			return err
		}
		require.Equal(t, before, after, "search_path must be restored exactly inside the transaction")
		return nil
	}))
	var n int
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM "+pgx.Identifier{schema, "module_migrations"}.Sanitize()).Scan(&n))
	require.Equal(t, 2, n, "001 must not be reapplied; 002 applied once")
}

func TestMigrateTenantSchemasPartialProgressIntegration(t *testing.T) {
	ctx := context.Background()
	pool := testutil.SetupTestDB(t)
	// Firms run in schema_name order, so a runs before b.
	a := "ma_" + sanitizeForTest(t.Name())
	b := "mb_" + sanitizeForTest(t.Name())
	for _, s := range []string{a, b} {
		_, err := pool.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{s}.Sanitize())
		require.NoError(t, err)
		_, err = pool.Exec(ctx, `INSERT INTO public.tenants (id, name, slug, schema_name, settings, is_active, created_at, updated_at)
			VALUES (gen_random_uuid(), $1, $1, $1, '{}', true, now(), now())`, s)
		require.NoError(t, err)
	}
	t.Cleanup(func() {
		for _, s := range []string{a, b} {
			_, _ = pool.Exec(context.Background(), "DELETE FROM public.tenants WHERE schema_name = $1", s)
			_, _ = pool.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+pgx.Identifier{s}.Sanitize()+" CASCADE")
		}
	})

	// Fail only the firm whose schema is b.
	bad := tenantModules("DO $$ BEGIN IF current_schema() = '" + b + "' THEN RAISE EXCEPTION 'boom'; END IF; END $$; CREATE TABLE t_ok(id int);")
	err := MigrateTenantSchemas(ctx, pool, bad)
	require.ErrorContains(t, err, "migrate module tenant schema "+b+" (")
	require.ErrorContains(t, err, "remaining): ")
	require.ErrorContains(t, err, "boom")

	// a committed before b failed; b rolled back and has no tracking table.
	var exists bool
	require.NoError(t, pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", a+".module_migrations").Scan(&exists))
	require.True(t, exists, "earlier firm must stay committed")
	require.NoError(t, pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", b+".module_migrations").Scan(&exists))
	require.False(t, exists, "failing firm must roll back")

	// Rerun with a fixed file completes b and skips nothing in a incorrectly.
	good := tenantModules("CREATE TABLE t_ok(id int);")
	require.NoError(t, MigrateTenantSchemas(ctx, pool, good))
	require.NoError(t, pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", b+".t_ok").Scan(&exists))
	require.True(t, exists)
}

func TestMigrateTenantSchemaSerializesConcurrentRunnersIntegration(t *testing.T) {
	ctx := context.Background()
	pool := testutil.SetupTestDB(t)
	schema := "mc_" + sanitizeForTest(t.Name())
	_, err := pool.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize())
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
	})

	// Non-idempotent SQL: a duplicate application would fail with "already exists".
	mods := tenantModules("CREATE TABLE once(id int);")
	const runners = 4
	errs := make(chan error, runners)
	for i := 0; i < runners; i++ {
		go func() {
			errs <- pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
				return MigrateTenantSchema(ctx, tx, schema, mods)
			})
		}()
	}
	for i := 0; i < runners; i++ {
		require.NoError(t, <-errs)
	}
	var n int
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM "+pgx.Identifier{schema, "module_migrations"}.Sanitize()).Scan(&n))
	require.Equal(t, 1, n)
}
