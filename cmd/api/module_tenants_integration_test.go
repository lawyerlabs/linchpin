//go:build integration

package main

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lawyerlabs/linchpin/internal/modules"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/stretchr/testify/require"
)

// installTenantGateModule installs a fake module with tenant SQL and restores Installed afterwards.
// Tests in this package run sequentially, so the map swap is not shared with another test.
func installTenantGateModule(t *testing.T, id string) {
	t.Helper()
	prev, had := modules.Installed[id]
	modules.Installed[id] = moduleapi.Module{
		ID:               id,
		Version:          "1",
		Migrations:       fstest.MapFS{},
		TenantMigrations: fstest.MapFS{"001_gate.sql": {Data: []byte("CREATE TABLE gate_widgets(id int);")}},
	}
	t.Cleanup(func() {
		if had {
			modules.Installed[id] = prev
		} else {
			delete(modules.Installed, id)
		}
	})
}

// isolatedTestDB creates a fresh database on the test server with only core migrations applied.
// Shared testutil data holds module_requirements from other packages, so the guard must not see it.
func isolatedTestDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx := t.Context()
	base := testutil.SetupTestDB(t)
	name := "gate_" + strings.ReplaceAll(uuid.NewString(), "-", "")

	admin, err := pgx.ConnectConfig(ctx, base.Config().ConnConfig.Copy())
	require.NoError(t, err)
	// Cleanup runs after t.Context is cancelled, so it uses its own context.
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := admin.Exec(cleanupCtx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)"); err != nil {
			t.Errorf("drop isolated test database %s: %v", name, err)
		}
		_ = admin.Close(cleanupCtx)
	})
	_, err = admin.Exec(ctx, "CREATE DATABASE "+name)
	require.NoError(t, err)

	cfg := base.Config()
	cfg.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	files, err := filepath.Glob("../../migrations/*.up.sql")
	require.NoError(t, err)
	sort.Strings(files)
	for _, file := range files {
		sql, err := os.ReadFile(file)
		require.NoError(t, err)
		_, err = pool.Exec(ctx, string(sql))
		require.NoError(t, err, file)
	}
	return pool
}

func TestProductionStartupTenantGateIntegration(t *testing.T) {
	pool := isolatedTestDB(t)
	testutil.CreateTestTenant(t, pool)
	installTenantGateModule(t, "tenantgate")

	// Missing tenant SQL: the production builder must stop at CheckTenants, before any config-dependent setup.
	_, err := buildProductionAPIApplication(t.Context(), &Config{}, pool)
	require.Error(t, err)
	require.ErrorContains(t, err, "run the tenant migrator")

	// Migrate applies the installed tenant SQL to every firm, which clears the gate.
	require.NoError(t, modules.Migrate(t.Context(), pool))
	require.NoError(t, modules.CheckTenants(t.Context(), pool))

	// With the tenant SQL applied and minimal valid config, startup succeeds.
	_, err = buildProductionAPIApplication(t.Context(), &Config{
		DocumentsDir: t.TempDir(),
		JWTSecret:    "0123456789abcdef0123456789abcdef",
	}, pool)
	require.NoError(t, err)
}
