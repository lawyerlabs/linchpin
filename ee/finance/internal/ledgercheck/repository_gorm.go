package ledgercheck

import (
	"context"
	"fmt"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// GORMRepository implements Repository on the request transaction.
type GORMRepository struct {
	db *gorm.DB
}

// NewGORMRepository creates a ledger check repository on tx.
func NewGORMRepository(tx *gorm.DB) *GORMRepository { return &GORMRepository{db: tx} }

// documentStatuses are the statuses that count in the sub-ledger.
const documentStatuses = "('SENT', 'PARTIALLY_PAID', 'PAID', 'OVERDUE')"

// paidTolerance ignores differences smaller than half a cent.
const paidTolerance = "0.005"

func (r *GORMRepository) tables(schemaName string, names ...string) (map[string]string, error) {
	out := make(map[string]string, len(names))
	for _, name := range names {
		q, err := database.QualifiedTable(schemaName, name)
		if err != nil {
			return nil, err
		}
		out[name] = q
	}
	return out, nil
}

func (r *GORMRepository) db_(ctx context.Context) *gorm.DB { return r.db.WithContext(ctx) }

// RequireVisibility checks unposted documents too: a restricted invoice may have no ledger entry yet.
func (r *GORMRepository) RequireVisibility(ctx context.Context, schema, tenantID, userID string) error {
	visible, err := contacts.NewGORMRepository(r.db).VisibleMatterIDs(ctx, schema, tenantID, userID)
	if err != nil {
		return err
	}
	invoices, err := database.TenantTable(r.db.WithContext(ctx), schema, "invoices")
	if err != nil {
		return err
	}
	allocations, err := database.TenantTable(r.db.WithContext(ctx), schema, "payment_allocations")
	if err != nil {
		return err
	}
	allocated := allocations.Select("1").Where("payment_allocations.tenant_id = invoices.tenant_id AND payment_allocations.invoice_id = invoices.id")
	var hidden bool
	q := invoices.Select("1").Where("tenant_id = ? AND matter_id IS NOT NULL AND matter_id NOT IN (?)", tenantID, visible).
		Where("status IN "+documentStatuses+" OR EXISTS (?)", allocated)
	if err = r.db.WithContext(ctx).Raw("SELECT EXISTS (?)", q).Scan(&hidden).Error; err != nil {
		return err
	}
	if hidden {
		return accounting.ErrReportAccess
	}
	return nil
}

// SubLedgerBalances adds up what is still owed on open documents.
func (r *GORMRepository) SubLedgerBalances(ctx context.Context, schemaName, tenantID string) (Balances, error) {
	t, err := r.tables(schemaName, "invoices")
	if err != nil {
		return Balances{}, err
	}
	var row struct{ Receivables, Payables decimal.Decimal }
	query := `SELECT
		COALESCE(SUM(CASE invoice_type WHEN 'SALES' THEN total - amount_paid WHEN 'CREDIT_NOTE' THEN -(total - amount_paid) END), 0) AS receivables,
		COALESCE(SUM(CASE invoice_type WHEN 'PURCHASE' THEN total - amount_paid WHEN 'PURCHASE_CREDIT_NOTE' THEN -(total - amount_paid) END), 0) AS payables
		FROM ` + t["invoices"] + ` WHERE tenant_id = ? AND status IN ` + documentStatuses
	if err := r.db_(ctx).Raw(query, tenantID).Scan(&row).Error; err != nil {
		return Balances{}, fmt.Errorf("sum open documents: %w", err)
	}
	return Balances{Receivables: row.Receivables, Payables: row.Payables}, nil
}

// aggregate runs count+sum and examples queries.
func (r *GORMRepository) aggregate(ctx context.Context, summary, examples string, args ...interface{}) (Aggregate, error) {
	var row struct {
		Count  int
		Amount decimal.Decimal
	}
	if err := r.db_(ctx).Raw(summary, args...).Scan(&row).Error; err != nil {
		return Aggregate{}, err
	}
	out := Aggregate{Count: row.Count, Amount: row.Amount}
	if row.Count == 0 {
		return out, nil
	}
	if err := r.db_(ctx).Raw(examples, args...).Scan(&out.Examples).Error; err != nil {
		return Aggregate{}, err
	}
	return out, nil
}

// UnpostedDocuments finds sent or paid documents that have no journal entry.
func (r *GORMRepository) UnpostedDocuments(ctx context.Context, schemaName, tenantID string) (Aggregate, error) {
	t, err := r.tables(schemaName, "invoices")
	if err != nil {
		return Aggregate{}, err
	}
	where := ` FROM ` + t["invoices"] + ` WHERE tenant_id = ? AND status IN ` + documentStatuses + ` AND journal_entry_id IS NULL AND total <> 0`
	return r.aggregate(ctx,
		`SELECT COUNT(*) AS count, COALESCE(SUM(total), 0) AS amount`+where,
		`SELECT invoice_number`+where+` ORDER BY issue_date, invoice_number LIMIT 10`, tenantID)
}

// supportedPaid is what the payments and credit applications recorded against a document add up to.
func supportedPaid(t map[string]string) string {
	return `(
		COALESCE((SELECT SUM(pa.amount) FROM ` + t["payment_allocations"] + ` pa
			JOIN ` + t["payments"] + ` p ON p.id = pa.payment_id
			WHERE pa.invoice_id = i.id AND p.reversed_by_payment_id IS NULL AND p.reversal_of_payment_id IS NULL), 0)
		+ COALESCE((SELECT SUM(ca.amount) FROM ` + t["credit_note_applications"] + ` ca
			WHERE (ca.invoice_id = i.id OR ca.credit_note_id = i.id) AND ca.reversed_at IS NULL), 0)
	)`
}

// UnsupportedPaidAmounts finds documents paid for more than their recorded payments and credits.
func (r *GORMRepository) UnsupportedPaidAmounts(ctx context.Context, schemaName, tenantID string) (Aggregate, error) {
	t, err := r.tables(schemaName, "invoices", "payments", "payment_allocations", "credit_note_applications")
	if err != nil {
		return Aggregate{}, err
	}
	from := ` FROM ` + t["invoices"] + ` i WHERE i.tenant_id = ? AND i.status IN ` + documentStatuses +
		` AND i.amount_paid > 0 AND i.amount_paid - ` + supportedPaid(t) + ` > ` + paidTolerance
	return r.aggregate(ctx,
		`SELECT COUNT(*) AS count, COALESCE(SUM(i.amount_paid - `+supportedPaid(t)+`), 0) AS amount`+from,
		`SELECT i.invoice_number`+from+` ORDER BY i.issue_date, i.invoice_number LIMIT 10`, tenantID)
}

// UnpostedPayments finds payments that have no journal entry.
func (r *GORMRepository) UnpostedPayments(ctx context.Context, schemaName, tenantID string) (Aggregate, error) {
	t, err := r.tables(schemaName, "payments")
	if err != nil {
		return Aggregate{}, err
	}
	where := ` FROM ` + t["payments"] + ` WHERE tenant_id = ? AND journal_entry_id IS NULL AND amount <> 0`
	return r.aggregate(ctx,
		`SELECT COUNT(*) AS count, COALESCE(SUM(amount), 0) AS amount`+where,
		`SELECT payment_number`+where+` ORDER BY payment_date, payment_number LIMIT 10`, tenantID)
}

// UnallocatedPayments finds live payments not fully allocated to documents.
func (r *GORMRepository) UnallocatedPayments(ctx context.Context, schemaName, tenantID string) (Aggregate, error) {
	t, err := r.tables(schemaName, "payments", "payment_allocations")
	if err != nil {
		return Aggregate{}, err
	}
	left := `p.amount - COALESCE((SELECT SUM(pa.amount) FROM ` + t["payment_allocations"] + ` pa WHERE pa.payment_id = p.id), 0)`
	from := ` FROM ` + t["payments"] + ` p WHERE p.tenant_id = ? AND p.reversed_by_payment_id IS NULL AND p.reversal_of_payment_id IS NULL AND ` + left + ` > ` + paidTolerance
	return r.aggregate(ctx,
		`SELECT COUNT(*) AS count, COALESCE(SUM(`+left+`), 0) AS amount`+from,
		`SELECT p.payment_number`+from+` ORDER BY p.payment_date, p.payment_number LIMIT 10`, tenantID)
}
