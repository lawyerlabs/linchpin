//go:build integration

package main

import (
	"context"
	"fmt"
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
	require.NoError(t, migrateDown(ctx, pool, "../../migrations", 2))
	require.False(t, column(), "002 rolls back")
	require.ErrorContains(t, migrateDown(ctx, pool, "../../migrations", 1), "cannot be migrated down")
}

// 003 makes owners of a single-firm install its operators, leaves multi-firm installs with none,
// and `operator grant|revoke` changes the flag by email.
func TestInstanceOperatorMigrationAndCommand(t *testing.T) {
	for _, tc := range []struct {
		name  string
		firms int
		want  bool
	}{{"single firm keeps its owner", 1, true}, {"multi-firm starts with none", 2, false}} {
		t.Run(tc.name, func(t *testing.T) {
			pool := setupMigrationTestDB(t)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			require.NoError(t, ensureMigrationsTable(ctx, pool))
			require.NoError(t, migrateUp(ctx, pool, "../../migrations", 2))

			_, err := pool.Exec(ctx, `INSERT INTO public.users (id, email, password_hash, name) VALUES
				('a1111111-1111-1111-1111-111111111111', 'owner@firm.test', 'h', 'Owner'),
				('a2222222-2222-2222-2222-222222222222', 'staff@firm.test', 'h', 'Staff')`)
			require.NoError(t, err)
			for i := 1; i <= tc.firms; i++ {
				id := fmt.Sprintf("b%d111111-1111-1111-1111-111111111111", i)
				_, err = pool.Exec(ctx, `INSERT INTO public.tenants (id, name, slug, schema_name) VALUES ($1, 'Firm', $2, $3)`, id, fmt.Sprintf("firm%d", i), fmt.Sprintf("tenant_firm%d", i))
				require.NoError(t, err)
				_, err = pool.Exec(ctx, `INSERT INTO public.tenant_users (tenant_id, user_id, role) VALUES ($1, 'a1111111-1111-1111-1111-111111111111', 'owner'), ($1, 'a2222222-2222-2222-2222-222222222222', 'admin')`, id)
				require.NoError(t, err)
			}
			require.NoError(t, migrateUp(ctx, pool, "../../migrations", 0))

			operator := func(email string) bool {
				var is bool
				require.NoError(t, pool.QueryRow(ctx, "SELECT is_instance_operator FROM public.users WHERE email = $1", email).Scan(&is))
				return is
			}
			assert.Equal(t, tc.want, operator("owner@firm.test"))
			assert.False(t, operator("staff@firm.test"), "firm admins are never backfilled")

			require.NoError(t, setInstanceOperator(ctx, pool, []string{"operator", "grant", " STAFF@firm.test "}))
			assert.True(t, operator("staff@firm.test"))
			require.NoError(t, setInstanceOperator(ctx, pool, []string{"operator", "revoke", "staff@firm.test"}))
			assert.False(t, operator("staff@firm.test"))
			require.ErrorContains(t, setInstanceOperator(ctx, pool, []string{"operator", "grant", "nobody@firm.test"}), "no user")
			require.ErrorContains(t, setInstanceOperator(ctx, pool, []string{"operator", "promote", "staff@firm.test"}), "usage")
		})
	}
}
