//go:build ee

package main

import (
	"context"
	"database/sql"
	"errors"

	"github.com/lawyerlabs/linchpin/ee/finance"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/modules"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"gorm.io/gorm"
)

// financeHost is the only host that offers ledger transactions. It is a separate type from
// moduleHost, so no other module can reach ReadLedger or WriteLedger by type assertion.
type financeHost struct {
	moduleHost
}

var _ finance.Services = financeHost{}

// ReadLedger runs fn in a read-only transaction. PostgreSQL rejects FOR SHARE there, so access
// is checked with plain SELECTs. A concurrent revocation can commit after this check, which is
// acceptable for reads; writes lock the rows instead.
func (host financeHost) ReadLedger(ctx context.Context, fn func(*gorm.DB, string) error) error {
	return host.ledger(ctx, false, fn)
}

// WriteLedger runs fn in a read-write transaction. Shared row locks on the tenant, membership,
// user and module rows make a revocation or deactivation wait until this transaction ends.
func (host financeHost) WriteLedger(ctx context.Context, fn func(*gorm.DB, string) error) error {
	return host.ledger(ctx, true, fn)
}

func (host financeHost) ledger(ctx context.Context, write bool, fn func(*gorm.DB, string) error) error {
	if job := host.jobTransaction(ctx); job != nil {
		if !write {
			return errors.New("scheduled finance transactions require WriteLedger")
		}
		return fn(job.h.moduleDB, job.schema)
	}
	claims, ok := auth.GetClaims(ctx)
	if !ok || claims.TenantID == "" || claims.UserID == "" {
		return moduleapi.ErrWorkspaceRequired
	}
	opts := &sql.TxOptions{ReadOnly: !write}
	if !write {
		// Visibility checks and the report queries they authorize must see the same data.
		opts.Isolation = sql.LevelRepeatableRead
	}
	return host.h.moduleDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		schema, err := financeAccess(tx, host.h, claims, write)
		if err != nil {
			return err
		}
		return fn(tx, schema)
	}, opts)
}

// financeAccess checks the live tenant, membership, user and role on tx, then the module receipt.
// The schema comes from the tenant row, never from the request.
func financeAccess(tx *gorm.DB, h *Handlers, claims *auth.Claims, write bool) (string, error) {
	return firmAccess(tx, h, claims.TenantID, claims.UserID, write, func(role string) bool {
		p := tenant.GetRolePermissions(role)
		return write && p.CanCreateEntries || !write && p.CanViewReports
	})
}

// firmAccess is financeAccess for any firm and role rule. With write set it takes the share locks
// that make a concurrent revocation wait, and requires a writable receipt.
func firmAccess(tx *gorm.DB, h *Handlers, tenantID, userID string, write bool, allow func(role string) bool) (string, error) {
	t, err := database.LockTenantAccess(tx, tenantID, write)
	if err != nil {
		return "", err
	}
	if !t.IsActive {
		return "", tenant.ErrTenantNotFound
	}
	if t.SchemaName == "public" || database.ValidateIdentifier(t.SchemaName) != nil {
		return "", errors.New("invalid firm schema")
	}

	u, err := database.LockMemberAccess(tx, tenantID, userID, write)
	if err != nil {
		return "", err
	}
	if u.Role == "" || !u.IsActive {
		return "", tenant.ErrUserNotInTenant
	}
	if !allow(u.Role) {
		return "", errors.New("finance access denied")
	}
	if err := requireFinanceReceipt(tx, h, tenantID, write); err != nil {
		return "", err
	}
	return t.SchemaName, nil
}

// requireFinanceReceipt mirrors moduleTx.requireWrite. Reads accept an expired receipt, writes do not.
func requireFinanceReceipt(tx *gorm.DB, h *Handlers, workspace string, write bool) error {
	if _, ok := modules.Installed[finance.ID]; !ok {
		return errors.New("module unavailable")
	}
	if h.licensing == nil {
		return nil
	}
	enabled, receipt, err := moduleReceiptRow(tx, workspace, write)
	if err != nil {
		return err
	}
	a, err := h.licensing.ReceiptAccess(workspace, finance.ID, enabled, receipt)
	if err != nil {
		return err
	}
	if !a.Read || write && !a.Write {
		return errors.New("module access denied")
	}
	return nil
}

func moduleReceiptRow(tx *gorm.DB, workspace string, write bool) (bool, string, error) {
	if write {
		return database.LockModuleAccess(tx, workspace, finance.ID)
	}
	return database.ReadModuleAccess(tx, workspace, finance.ID)
}
