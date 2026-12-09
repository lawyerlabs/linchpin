package ledgercheck

import "context"

// Repository reads the sub-ledgers.
type Repository interface {
	RequireVisibility(ctx context.Context, schema, tenantID, userID string) error
	SubLedgerBalances(ctx context.Context, schemaName, tenantID string) (Balances, error)
	UnpostedDocuments(ctx context.Context, schemaName, tenantID string) (Aggregate, error)
	UnsupportedPaidAmounts(ctx context.Context, schemaName, tenantID string) (Aggregate, error)
	UnpostedPayments(ctx context.Context, schemaName, tenantID string) (Aggregate, error)
	UnallocatedPayments(ctx context.Context, schemaName, tenantID string) (Aggregate, error)
}
