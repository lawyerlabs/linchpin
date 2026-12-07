//go:build integration

package testutil_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/lawyerlabs/linchpin/internal/testutil"
)

func TestCreateTestTenantSetupHook(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	called := false

	tenant := testutil.CreateTestTenant(t, pool, func(ctx context.Context, tx pgx.Tx, schemaName string) error {
		called = true
		var coreTableExists bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM information_schema.tables
				WHERE table_schema = $1 AND table_name = 'matters'
			)
		`, schemaName).Scan(&coreTableExists); err != nil {
			return err
		}
		if !coreTableExists {
			return fmt.Errorf("expected core matters table in schema %s", schemaName)
		}
		return nil
	})

	if !called {
		t.Fatal("expected tenant setup hook to run")
	}
	if tenant == nil {
		t.Fatal("expected tenant")
	}
}
