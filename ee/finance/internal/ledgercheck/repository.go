package ledgercheck

import "context"

// Repository reads the sub-ledgers.
type Repository interface {
	SubLedgerBalances(ctx context.Context, schemaName, tenantID string) (Balances, error)
	UnpostedDocuments(ctx context.Context, schemaName, tenantID string) (Aggregate, error)
	UnsupportedPaidAmounts(ctx context.Context, schemaName, tenantID string) (Aggregate, error)
	UnpostedPayments(ctx context.Context, schemaName, tenantID string) (Aggregate, error)
	UnallocatedPayments(ctx context.Context, schemaName, tenantID string) (Aggregate, error)
}
