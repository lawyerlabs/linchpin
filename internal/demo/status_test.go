//go:build integration

package demo

import (
	"context"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewStatusReaderRejectsNilPool(t *testing.T) {
	reader, err := NewStatusReader(nil)
	require.Error(t, err)
	assert.Nil(t, reader)
	assert.Contains(t, err.Error(), "database pool is not configured")
}

func TestStatusReaderReadsDemoEntityCountsAndKeys(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	schema := testutil.SetupTestSchema(t, pool)
	ctx := context.Background()

	createDemoStatusTable(t, ctx, pool, schema, "contacts", "name TEXT NOT NULL")
	insertDemoStatusRows(t, ctx, pool, schema, "contacts", "name", []string{
		"Kestrel", "Birch", "Alder", "Juniper", "Elm",
		"Hazel", "Fir", "Ivy", "Dogwood", "Cedar", "Gorse",
	})

	reader, err := NewStatusReader(pool)
	require.NoError(t, err)

	status, err := reader.ReadDemoStatus(ctx, schema, 3)
	require.NoError(t, err)

	assert.Equal(t, 3, status.User)
	assert.Equal(t, 11, status.Contacts.Count)
	assert.Equal(t, []string{
		"Alder", "Birch", "Cedar", "Dogwood", "Elm",
		"Fir", "Gorse", "Hazel", "Ivy", "Juniper",
	}, status.Contacts.Keys)
}

func TestStatusReaderRejectsUnsafeSchemaName(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	reader, err := NewStatusReader(pool)
	require.NoError(t, err)

	_, err = reader.ReadDemoStatus(context.Background(), "tenant-demo-invalid", 1)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `invalid SQL identifier "tenant-demo-invalid"`)
}

func createDemoStatusTable(t *testing.T, ctx context.Context, pool *pgxpool.Pool, schema, table, columns string) {
	t.Helper()
	execDemoStatusSQL(t, ctx, pool, schema, table, "CREATE TABLE %s ("+columns+")")
}

func insertDemoStatusRows(t *testing.T, ctx context.Context, pool *pgxpool.Pool, schema, table, column string, values []string) {
	t.Helper()
	qualifiedTable := demoStatusQualifiedTable(t, schema, table)
	quotedColumn, err := database.QuoteIdentifier(column)
	require.NoError(t, err)

	for _, value := range values {
		_, err := pool.Exec(ctx, fmt.Sprintf("INSERT INTO %s (%s) VALUES ($1)", qualifiedTable, quotedColumn), value)
		require.NoError(t, err)
	}
}

func execDemoStatusSQL(t *testing.T, ctx context.Context, pool *pgxpool.Pool, schema, table, statement string) {
	t.Helper()
	_, err := pool.Exec(ctx, fmt.Sprintf(statement, demoStatusQualifiedTable(t, schema, table)))
	require.NoError(t, err)
}

func demoStatusQualifiedTable(t *testing.T, schema, table string) string {
	t.Helper()
	qualifiedTable, err := database.QualifiedTable(schema, table)
	require.NoError(t, err)
	return qualifiedTable
}
