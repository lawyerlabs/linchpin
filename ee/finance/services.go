// Package finance is the Linchpin finance module (ADR-013). It reaches the core only
// through github.com/lawyerlabs/linchpin/pkg/moduleapi and the host-provided ledger transactions.
package finance

import (
	"context"

	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"gorm.io/gorm"
)

// ID is the module ID. The host gives finance ledger transactions only to this module.
const ID = "finance"

// Services adds ledger transactions to the host services. The host binds each callback to
// the authenticated workspace and user in ctx. fn receives a transaction on the same
// connection and the workspace schema name, which callers must qualify explicitly. The
// transaction rolls back when fn returns an error. ReadLedger runs read-only.
type Services interface {
	moduleapi.Services
	ReadLedger(ctx context.Context, fn func(tx *gorm.DB, schema string) error) error
	WriteLedger(ctx context.Context, fn func(tx *gorm.DB, schema string) error) error
}
