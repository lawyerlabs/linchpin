package database

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"gorm.io/gorm"
)

// Guard is read-only, including on a fresh database.
func GuardModules(ctx context.Context, pool *pgxpool.Pool, installed map[string]moduleapi.Module) error {
	if pool == nil {
		return fmt.Errorf("missing pgx pool")
	}
	var exists bool
	if err := pool.QueryRow(ctx, "SELECT to_regclass('public.module_requirements') IS NOT NULL").Scan(&exists); err != nil || !exists {
		return err
	}
	rows, err := pool.Query(ctx, "SELECT module_id FROM public.module_requirements ORDER BY module_id")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		if _, ok := installed[id]; !ok {
			return fmt.Errorf("database requires missing module %q; restore the matching build", id)
		}
	}
	return rows.Err()
}

func MigrateModules(ctx context.Context, pool *pgxpool.Pool, installed map[string]moduleapi.Module) error {
	var ready bool
	if err := pool.QueryRow(ctx, "SELECT to_regclass('public.module_migrations') IS NOT NULL").Scan(&ready); err != nil || !ready {
		return err
	}
	for _, m := range installed {
		files, err := fs.Glob(m.Migrations, "*.sql")
		if err != nil {
			return err
		}
		err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "LOCK TABLE public.module_migrations IN EXCLUSIVE MODE"); err != nil {
				return err
			}
			for _, name := range files {
				var applied bool
				if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM public.module_migrations WHERE module_id=$1 AND migration=$2)", m.ID, name).Scan(&applied); err != nil {
					return err
				}
				if applied {
					continue
				}
				sql, err := fs.ReadFile(m.Migrations, name)
				if err != nil {
					return err
				}
				if _, err = tx.Exec(ctx, string(sql)); err != nil {
					return fmt.Errorf("%s/%s: %w", m.ID, name, err)
				}
				if _, err = tx.Exec(ctx, "INSERT INTO public.module_migrations(module_id,migration) VALUES ($1,$2)", m.ID, name); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func BoundInstallation(ctx context.Context, pool *pgxpool.Pool) (string, error) {
	var bound string
	err := pool.QueryRow(ctx, "SELECT COALESCE((SELECT installation_id::text FROM public.module_installation),'')").Scan(&bound)
	return bound, err
}

func BindInstallation(ctx context.Context, pool *pgxpool.Pool, installation string, installed map[string]moduleapi.Module) error {
	for id, mod := range installed {
		files, err := fs.Glob(mod.Migrations, "*.sql")
		if err != nil {
			return err
		}
		for _, file := range files {
			var applied bool
			if err := pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM public.module_migrations WHERE module_id=$1 AND migration=$2)", id, file).Scan(&applied); err != nil {
				return err
			}
			if !applied {
				return fmt.Errorf("run the matching migrator: missing %s/%s", id, file)
			}
		}
	}
	tag, err := pool.Exec(ctx, "INSERT INTO public.module_installation(singleton,installation_id) VALUES(true,$1) ON CONFLICT(singleton) DO UPDATE SET installation_id=EXCLUDED.installation_id WHERE module_installation.installation_id=EXCLUDED.installation_id", installation)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errors.New("installation binding conflict")
	}
	return nil
}

// InstallationToken stores generated as the bound installation's credential unless one is already stored, and
// returns the stored one, so concurrent first starts agree on a single token. Call it after BindInstallation.
func InstallationToken(ctx context.Context, pool *pgxpool.Pool, generated string) (string, error) {
	var token string
	err := pool.QueryRow(ctx, "UPDATE public.module_installation SET installation_token=COALESCE(installation_token,$1) RETURNING installation_token", generated).Scan(&token)
	return token, err
}

func ModuleReceipt(ctx context.Context, pool *pgxpool.Pool, workspace, id string) (bool, string, error) {
	var enabled bool
	var receipt string
	err := pool.QueryRow(ctx, "SELECT enabled,receipt FROM public.tenant_modules WHERE tenant_id=$1 AND module_id=$2", workspace, id).Scan(&enabled, &receipt)
	return enabled, receipt, err
}

// Known limit: keeps only a strictly higher (revision, issued). Unlock receipts are revision 1, so a later
// unlock receipt cannot replace an earlier one at the same revision. Upgrade by ordering on issued alone.
func SaveModuleReceipt(ctx context.Context, pool *pgxpool.Pool, workspace, id string, revision, issued int64, receipt string) error {
	_, err := pool.Exec(ctx, `INSERT INTO public.tenant_modules(tenant_id,module_id,revision,issued_at,receipt) VALUES($1,$2,$3,$4,$5)
 ON CONFLICT(tenant_id,module_id) DO UPDATE SET revision=excluded.revision,issued_at=excluded.issued_at,receipt=excluded.receipt
 WHERE (tenant_modules.revision,tenant_modules.issued_at)<(excluded.revision,excluded.issued_at)`, workspace, id, revision, issued, receipt)
	return err
}

var ErrModuleAdminRequired = errors.New("active workspace owner or admin required")

func SetModuleEnabled(ctx context.Context, pool *pgxpool.Pool, workspace, id, actor string, on bool, verify func(string) error) error {
	return setModuleEnabled(ctx, pool, workspace, id, actor, on, verify, nil)
}

// SetModuleEnabledWithReceipt stores a new receipt and enables the module in one transaction, after the same
// admin check. The receipt is saved only if the actor may activate the module.
func SetModuleEnabledWithReceipt(ctx context.Context, pool *pgxpool.Pool, workspace, id, actor string, receipt string, revision, issued int64, verify func(string) error) error {
	return setModuleEnabled(ctx, pool, workspace, id, actor, true, verify, &storedReceipt{receipt, revision, issued})
}

type storedReceipt struct {
	receipt          string
	revision, issued int64
}

func setModuleEnabled(ctx context.Context, pool *pgxpool.Pool, workspace, id, actor string, on bool, verify func(string) error, store *storedReceipt) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// Recheck membership after the authority round trip and serialize against role changes.
		var allowed bool
		err := tx.QueryRow(ctx, `SELECT true FROM public.tenant_users tu JOIN public.users u ON u.id=tu.user_id
 WHERE tu.tenant_id=$1 AND tu.user_id=$2 AND tu.is_active AND u.is_active AND tu.role IN ('owner','admin') FOR SHARE OF tu,u`, workspace, actor).Scan(&allowed)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrModuleAdminRequired
		}
		if err != nil {
			return err
		}
		if !on {
			_, err := tx.Exec(ctx, "UPDATE public.tenant_modules SET enabled=false,enabled_by=$3,enabled_at=now() WHERE tenant_id=$1 AND module_id=$2", workspace, id, actor)
			return err
		}
		if store != nil {
			if _, err := tx.Exec(ctx, `INSERT INTO public.tenant_modules(tenant_id,module_id,revision,issued_at,receipt) VALUES($1,$2,$3,$4,$5)
 ON CONFLICT(tenant_id,module_id) DO UPDATE SET revision=excluded.revision,issued_at=excluded.issued_at,receipt=excluded.receipt
 WHERE (tenant_modules.revision,tenant_modules.issued_at)<(excluded.revision,excluded.issued_at)`, workspace, id, store.revision, store.issued, store.receipt); err != nil {
				return err
			}
		}
		var receipt string
		if err := tx.QueryRow(ctx, "SELECT receipt FROM public.tenant_modules WHERE tenant_id=$1 AND module_id=$2 FOR UPDATE", workspace, id).Scan(&receipt); err != nil {
			return err
		}
		if err := verify(receipt); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO public.module_requirements(module_id) VALUES($1) ON CONFLICT DO NOTHING", id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "UPDATE public.tenant_modules SET enabled=true,enabled_by=$3,enabled_at=now() WHERE tenant_id=$1 AND module_id=$2", workspace, id, actor)
		return err
	})
}

type ModuleWorkspace struct{ Workspace, Module string }

func EnabledModules(ctx context.Context, pool *pgxpool.Pool) ([]ModuleWorkspace, error) {
	rows, err := pool.Query(ctx, "SELECT tenant_id::text,module_id FROM public.tenant_modules WHERE enabled")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (ModuleWorkspace, error) {
		var s ModuleWorkspace
		err := row.Scan(&s.Workspace, &s.Module)
		return s, err
	})
}

func LockModuleAccess(tx *gorm.DB, workspace, id string) (bool, string, error) {
	var row struct {
		Enabled bool
		Receipt string
	}
	err := tx.Raw("SELECT enabled,receipt FROM public.tenant_modules WHERE tenant_id=? AND module_id=? FOR SHARE", workspace, id).Scan(&row).Error
	return row.Enabled, row.Receipt, err
}

// TenantAccessRow is the tenant state read inside a caller's transaction.
type TenantAccessRow struct {
	SchemaName string
	Timezone   string
	IsActive   bool
}

// LockTenantAccess reads the tenant row in tx. With lock set it takes FOR SHARE so revocation waits.
func LockTenantAccess(tx *gorm.DB, tenantID string, lock bool) (TenantAccessRow, error) {
	var t TenantAccessRow
	q := "SELECT schema_name, is_active, COALESCE(settings->>'timezone', '') AS timezone FROM public.tenants WHERE id = ?"
	if lock {
		q += " FOR SHARE"
	}
	return t, tx.Raw(q, tenantID).Scan(&t).Error
}

// MemberAccessRow is the membership and user state read inside a caller's transaction.
type MemberAccessRow struct {
	Role     string
	IsActive bool
}

// LockMemberAccess reads the membership and user rows in tx. With lock set it takes FOR SHARE OF tu, us.
func LockMemberAccess(tx *gorm.DB, tenantID, userID string, lock bool) (MemberAccessRow, error) {
	var u MemberAccessRow
	q := `SELECT tu.role, tu.is_active AND us.is_active AS is_active
		FROM public.tenant_users tu JOIN public.users us ON us.id = tu.user_id
		WHERE tu.tenant_id = ? AND tu.user_id = ?`
	if lock {
		q += " FOR SHARE OF tu, us"
	}
	return u, tx.Raw(q, tenantID, userID).Scan(&u).Error
}

// ReadModuleAccess reads the module row in tx without a lock, for read-only transactions.
func ReadModuleAccess(tx *gorm.DB, workspace, id string) (bool, string, error) {
	var row struct {
		Enabled bool
		Receipt string
	}
	err := tx.Raw("SELECT enabled, receipt FROM public.tenant_modules WHERE tenant_id = ? AND module_id = ?", workspace, id).Scan(&row).Error
	return row.Enabled, row.Receipt, err
}

func SaveModuleOperation(tx *gorm.DB, workspace, module, id string, result json.RawMessage) error {
	if err := tx.Exec("INSERT INTO public.module_requirements(module_id) VALUES(?) ON CONFLICT DO NOTHING", module).Error; err != nil {
		return err
	}
	return tx.Exec("INSERT INTO public.module_operation_results(tenant_id,module_id,operation_id,result) VALUES(?,?,?,?::jsonb)", workspace, module, id, string(result)).Error
}
