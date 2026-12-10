//go:build integration

package main

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The core schema builds a working firm schema and holds no Finance tables;
// paid modules add their own through the module migration runner.
func TestCoreSchemaBuildsPracticeTenant(t *testing.T) {
	pool := setupMigrationTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	require.NoError(t, ensureMigrationsTable(ctx, pool))
	require.NoError(t, migrateUp(ctx, pool, "../../migrations", 0))

	_, err := pool.Exec(ctx, `INSERT INTO public.tenants (id, name, slug, schema_name) VALUES ('11111111-1111-1111-1111-111111111111', 'Firm', 'firm', 'tenant_firm')`)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, "SELECT create_tenant_schema('tenant_firm')")
	require.NoError(t, err)

	tables := func(schema string) []string {
		rows, err := pool.Query(ctx, "SELECT table_name FROM information_schema.tables WHERE table_schema=$1 ORDER BY 1", schema)
		require.NoError(t, err)
		defer rows.Close()
		var names []string
		for rows.Next() {
			var name string
			require.NoError(t, rows.Scan(&name))
			names = append(names, name)
		}
		require.NoError(t, rows.Err())
		return names
	}

	tenantTables := tables("tenant_firm")
	for _, want := range []string{"contacts", "matters", "matter_access", "matter_tasks", "task_boards", "task_drafts", "documents", "workspace_file_shares", "email_log", "workspace_file_destinations"} {
		assert.Contains(t, tenantTables, want)
	}
	for _, schema := range []string{"tenant_firm", "public"} {
		for _, finance := range []string{"accounts", "journal_entries", "invoices", "payments", "bank_accounts", "tax_codes", "email_templates", "vat_rates", "tenant_period_closes"} {
			assert.NotContains(t, tables(schema), finance, "%s.%s", schema, finance)
		}
	}

	var reference string
	require.NoError(t, pool.QueryRow(ctx, `WITH c AS (
		INSERT INTO tenant_firm.contacts (tenant_id, name, contact_type) VALUES ('11111111-1111-1111-1111-111111111111', 'Client', 'CUSTOMER') RETURNING id)
		INSERT INTO tenant_firm.matters (tenant_id, contact_id, name) SELECT '11111111-1111-1111-1111-111111111111', id, 'First matter' FROM c RETURNING reference`).Scan(&reference))
	assert.Equal(t, "MAT-00001", reference)

	// Chat history and product feedback tables come from the assistant module (ADR-012).
	for _, moved := range []string{"chat_conversations", "chat_turns", "product_feedback_receipts"} {
		assert.NotContains(t, tables("public"), moved)
	}
	column := func() bool {
		var exists bool
		require.NoError(t, pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema='public' AND table_name='module_installation' AND column_name='installation_token')").Scan(&exists))
		return exists
	}
	require.True(t, column(), "002 adds the installation credential column")
	require.NoError(t, migrateDown(ctx, pool, "../../migrations", 1))
	require.False(t, column(), "002 rolls back")
	require.ErrorContains(t, migrateDown(ctx, pool, "../../migrations", 1), "cannot be migrated down")
}
