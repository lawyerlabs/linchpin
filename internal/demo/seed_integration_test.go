//go:build integration

package demo

import (
	"context"
	"testing"

	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestSeedCreatesPracticeData(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	ctx := context.Background()
	const schema = "tenant_demo9"
	cleanup := func() {
		_, _ = pool.Exec(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
		_, _ = pool.Exec(ctx, "DELETE FROM tenant_users WHERE tenant_id = 'b9000000-0000-0000-0000-000000000001'")
		_, _ = pool.Exec(ctx, "DELETE FROM tenants WHERE slug = 'demo9'")
		_, _ = pool.Exec(ctx, "DELETE FROM users WHERE email = 'demo9@example.com'")
	}
	cleanup()
	t.Cleanup(cleanup)

	_, err := pool.Exec(ctx, GenerateSeedForUser(SeedTemplate(), 9))
	require.NoError(t, err)

	counts := map[string]string{
		"matters":      "SELECT COUNT(*) FROM " + schema + ".matters",
		"matter_tasks": "SELECT COUNT(*) FROM " + schema + ".matter_tasks",
		"task_boards":  "SELECT COUNT(*) FROM " + schema + ".task_boards",
	}
	for name, q := range counts {
		var n int
		require.NoError(t, pool.QueryRow(ctx, q).Scan(&n), name)
		require.Positive(t, n, "seed must create %s", name)
	}
}
