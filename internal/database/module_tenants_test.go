package database

import (
	"context"
	"testing"
	"testing/fstest"

	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
)

// The no-op path returns before any transaction use, so a nil tx proves no SQL runs.
func TestMigrateTenantSchemaWithoutFilesIsNoop(t *testing.T) {
	if err := MigrateTenantSchema(context.Background(), nil, "invalid/schema", map[string]moduleapi.Module{"m": {}}); err != nil {
		t.Fatal(err)
	}
}

// With no tenant SQL, the runner must not query public.tenants, so a nil pool is safe.
func TestMigrateTenantSchemasWithoutFilesIsNoop(t *testing.T) {
	if err := MigrateTenantSchemas(context.Background(), nil, map[string]moduleapi.Module{"m": {}}); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateTenantSchemaRejectsInvalidSchemaUnit(t *testing.T) {
	mods := map[string]moduleapi.Module{"demo": {ID: "demo", TenantMigrations: fstest.MapFS{"001_t.sql": {Data: []byte("SELECT 1")}}}}
	for _, schema := range []string{"public", "bad-name", "x; DROP TABLE t"} {
		if err := MigrateTenantSchema(context.Background(), nil, schema, mods); err == nil {
			t.Fatalf("schema %q: want error", schema)
		}
	}
}
