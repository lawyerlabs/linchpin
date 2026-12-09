//go:build ee && integration

package modules

import (
	"context"
	"maps"
	"testing"

	"github.com/lawyerlabs/linchpin/ee/finance"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/stretchr/testify/require"
)

// Proves the startup path on real Postgres: modules.Migrate applies the finance shared and tenant
// SQL, and a fresh tenant schema gets the ledger tables. Installed is restored afterwards.
func TestFinanceStartupMigrateCreatesTenantLedger(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	saved := maps.Clone(Installed)
	t.Cleanup(func() {
		clear(Installed)
		maps.Copy(Installed, saved)
	})
	clear(Installed)
	Installed[finance.ID] = finance.Module()

	tenant := testutil.CreateTestTenant(t, pool)
	require.NoError(t, Migrate(context.Background(), pool))

	var exists bool
	require.NoError(t, pool.QueryRow(context.Background(),
		`SELECT to_regclass($1) IS NOT NULL`, tenant.SchemaName+".accounts").Scan(&exists))
	require.True(t, exists, "tenant schema %s must have the finance accounts table", tenant.SchemaName)
	require.NoError(t, CheckTenants(context.Background(), pool), "startup check must pass after migrate")
}
