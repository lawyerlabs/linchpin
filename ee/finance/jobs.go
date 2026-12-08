package finance

import (
	"context"
	"errors"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"gorm.io/gorm"
)

func runRecurringInvoices(ctx context.Context, host moduleapi.Services, run moduleapi.JobRun) error {
	ledger, ok := host.(Services)
	if !ok {
		return errors.New("scheduled finance ledger unavailable")
	}
	var generated bool
	if err := ledger.WriteLedger(ctx, func(tx *gorm.DB, schema string) error {
		c := call{tx: tx, schema: schema, tenantID: run.WorkspaceID, userID: run.ActorID,
			svc: accounting.NewServiceWithRepository(accounting.NewGORMRepository(tx))}
		var err error
		generated, err = c.recurringSvc().GenerateScheduled(ctx, schema, run.WorkspaceID, run.ActorID, run.Today)
		return err
	}); err != nil || !generated {
		return err
	}
	return host.Transaction(ctx, func(tx moduleapi.Transaction) error {
		// Firm-level audit contains no invoice, client, or restricted matter details.
		return tx.Audit("recurring-invoices.scheduled", "workspace", run.WorkspaceID, nil)
	})
}
