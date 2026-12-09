package database

import (
	"context"
	"fmt"
	"io/fs"
	"sort"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"gorm.io/gorm"
)

type tenantFile struct {
	module, name string
	fsys         fs.FS
}

// tenantFiles lists tenant SQL in module-ID then filename order. Modules without TenantMigrations contribute nothing.
func tenantFiles(installed map[string]moduleapi.Module) ([]tenantFile, error) {
	ids := make([]string, 0, len(installed))
	for id := range installed {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var out []tenantFile
	for _, id := range ids {
		m := installed[id]
		if m.TenantMigrations == nil {
			continue
		}
		names, err := fs.Glob(m.TenantMigrations, "*.sql")
		if err != nil {
			return nil, fmt.Errorf("%s: %w", id, err)
		}
		sort.Strings(names)
		for _, name := range names {
			out = append(out, tenantFile{id, name, m.TenantMigrations})
		}
	}
	return out, nil
}

// validFirmSchema rejects unsafe identifiers and the shared public schema. Callers must not pass public.
func validFirmSchema(schema string) error {
	if schema == "public" {
		return fmt.Errorf("firm schema must not be public")
	}
	return ValidateIdentifier(schema)
}

func trackingTable(schema string) (string, error) {
	return QualifiedTable(schema, "module_migrations")
}

// tenantConn is the transaction surface the tenant migrator needs. pgx.Tx and gorm transaction pools adapt to it.
type tenantConn interface {
	Exec(ctx context.Context, query string, args ...any) error
	QueryRow(ctx context.Context, query string, args ...any) rowScanner
}

type rowScanner interface {
	Scan(dest ...any) error
}

type pgxTenantConn struct{ tx pgx.Tx }

func (c pgxTenantConn) Exec(ctx context.Context, query string, args ...any) error {
	_, err := c.tx.Exec(ctx, query, args...)
	return err
}

func (c pgxTenantConn) QueryRow(ctx context.Context, query string, args ...any) rowScanner {
	return c.tx.QueryRow(ctx, query, args...)
}

// sqlTenantConn adapts gorm's ConnPool, e.g. the *sql.Tx behind db.Transaction. Callers own the transaction.
type sqlTenantConn struct{ pool gorm.ConnPool }

func (c sqlTenantConn) Exec(ctx context.Context, query string, args ...any) error {
	_, err := c.pool.ExecContext(ctx, query, args...)
	return err
}

func (c sqlTenantConn) QueryRow(ctx context.Context, query string, args ...any) rowScanner {
	return c.pool.QueryRowContext(ctx, query, args...)
}

// MigrateTenantSchema applies missing tenant SQL to one firm. Required: tx is a caller-owned transaction; the caller
// commits on nil and rolls back on error. With no tenant SQL installed it returns nil without touching the database.
func MigrateTenantSchema(ctx context.Context, tx pgx.Tx, schema string, installed map[string]moduleapi.Module) error {
	return migrateTenantSchema(ctx, pgxTenantConn{tx}, schema, installed)
}

// MigrateTenantSchemaSQL is MigrateTenantSchema for a gorm transaction (tx.Statement.ConnPool). Same contract: the
// caller owns the transaction and commits or rolls back.
func MigrateTenantSchemaSQL(ctx context.Context, pool gorm.ConnPool, schema string, installed map[string]moduleapi.Module) error {
	return migrateTenantSchema(ctx, sqlTenantConn{pool}, schema, installed)
}

func migrateTenantSchema(ctx context.Context, conn tenantConn, schema string, installed map[string]moduleapi.Module) error {
	files, err := tenantFiles(installed)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return nil
	}
	if err := validFirmSchema(schema); err != nil {
		return err
	}
	table, err := trackingTable(schema)
	if err != nil {
		return err
	}
	// Serializes concurrent runners for this schema until the caller's transaction ends.
	if err := conn.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", "module_tenant:"+schema); err != nil {
		return err
	}
	if err := conn.Exec(ctx, "CREATE TABLE IF NOT EXISTS "+table+` (
  module_id text NOT NULL,
  migration text NOT NULL,
  applied_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (module_id, migration)
)`); err != nil {
		return err
	}
	var original string
	if err := conn.QueryRow(ctx, "SELECT current_setting('search_path')").Scan(&original); err != nil {
		return err
	}
	quoted, err := QuoteIdentifier(schema)
	if err != nil {
		return err
	}
	if err := conn.Exec(ctx, "SELECT set_config('search_path', $1, true)", quoted); err != nil {
		return err
	}
	for _, f := range files {
		var applied bool
		if err := conn.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM "+table+" WHERE module_id=$1 AND migration=$2)", f.module, f.name).Scan(&applied); err != nil {
			return err
		}
		if applied {
			continue
		}
		body, err := fs.ReadFile(f.fsys, f.name)
		if err != nil {
			return err
		}
		if err := conn.Exec(ctx, string(body)); err != nil {
			return fmt.Errorf("%s/%s in %s: %w", f.module, f.name, schema, err)
		}
		if err := conn.Exec(ctx, "INSERT INTO "+table+"(module_id,migration) VALUES($1,$2)", f.module, f.name); err != nil {
			return err
		}
	}
	return conn.Exec(ctx, "SELECT set_config('search_path', $1, true)", original)
}

// MigrateTenantSchemas applies tenant SQL to every firm in public.tenants, one transaction per firm, in schema-name order.
// A failure stops at that firm. Rerunning resumes, since applied files are skipped.
func MigrateTenantSchemas(ctx context.Context, pool *pgxpool.Pool, installed map[string]moduleapi.Module) error {
	files, err := tenantFiles(installed)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return nil
	}
	schemas, err := firmSchemas(ctx, pool)
	if err != nil {
		return err
	}
	for i, schema := range schemas {
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			return MigrateTenantSchema(ctx, tx, schema, installed)
		})
		if err != nil {
			// Remaining counts the failed firm: it rolled back, so it and every later firm are unmigrated.
			return fmt.Errorf("migrate module tenant schema %s (%d of %d remaining): %w", schema, len(schemas)-i, len(schemas), err)
		}
	}
	return nil
}

// CheckTenantModules is read-only. It fails if any firm lacks the tracking table or an applied shipped tenant file.
func CheckTenantModules(ctx context.Context, pool *pgxpool.Pool, installed map[string]moduleapi.Module) error {
	files, err := tenantFiles(installed)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return nil
	}
	schemas, err := firmSchemas(ctx, pool)
	if err != nil {
		return err
	}
	for _, schema := range schemas {
		if err := validFirmSchema(schema); err != nil {
			return err
		}
		table, err := trackingTable(schema)
		if err != nil {
			return err
		}
		var exists bool
		if err := pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", table).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return fmt.Errorf("tenant schema %s has no module_migrations table; run the tenant migrator", schema)
		}
		for _, f := range files {
			var applied bool
			if err := pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM "+table+" WHERE module_id=$1 AND migration=$2)", f.module, f.name).Scan(&applied); err != nil {
				return err
			}
			if !applied {
				return fmt.Errorf("run the tenant migrator: missing %s/%s in %s", f.module, f.name, schema)
			}
		}
	}
	return nil
}

func firmSchemas(ctx context.Context, pool *pgxpool.Pool) ([]string, error) {
	rows, err := pool.Query(ctx, "SELECT schema_name FROM public.tenants ORDER BY schema_name")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
