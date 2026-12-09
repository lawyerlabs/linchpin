package accounting

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// CustomerSales is one customer's posted sales net of credit notes, before tax, in base currency.
type CustomerSales struct {
	ContactID   string          `json:"contact_id"`
	ContactName string          `json:"contact_name"`
	Sales       decimal.Decimal `json:"sales"`
}

// Activity is one posted or voided journal entry. Amount is its base-currency debit total.
type Activity struct {
	EntryID     string             `json:"entry_id"`
	EntryNumber string             `json:"entry_number"`
	EntryDate   string             `json:"entry_date"`
	Description string             `json:"description"`
	SourceType  string             `json:"source_type"`
	Status      JournalEntryStatus `json:"status"`
	Amount      decimal.Decimal    `json:"amount"`
}

// TopCustomers ranks customers by revenue posted from start to end by their sales invoices and
// credit notes, including the reversals of voided documents on their own dates, so the amounts tie
// to the income statement's revenue for the same period. Ordered by amount, name and ID; customers
// with no net sales are left out. Any restricted contributing entry refuses the whole list.
func (r *GORMRepository) TopCustomers(ctx context.Context, schema, tenantID, actorID string, start, end time.Time, limit int) ([]CustomerSales, error) {
	scope, err := r.scopeFor(ctx, schema, tenantID, actorID)
	if err != nil {
		return nil, err
	}
	query := strings.ReplaceAll(`
SELECT c.id AS contact_id, c.name AS contact_name,
  COALESCE(SUM(l.base_credit - l.base_debit), 0) AS sales,
  COALESCE(BOOL_OR(`+scope.hiddenEntryExpr("je")+`), FALSE) AS restricted
FROM %.journal_entries je
JOIN %.invoices i ON i.tenant_id = je.tenant_id
  AND i.journal_entry_id = CASE WHEN je.source_type = 'VOID' THEN je.source_id ELSE je.id END
JOIN %.contacts c ON c.id = i.contact_id AND c.tenant_id = i.tenant_id
JOIN %.journal_entry_lines l ON l.journal_entry_id = je.id AND l.tenant_id = je.tenant_id
JOIN %.accounts a ON a.id = l.account_id AND a.tenant_id = l.tenant_id AND a.account_type = 'REVENUE'
WHERE je.tenant_id = @tenant AND je.entry_date BETWEEN @start AND @end AND je.status IN ('POSTED','VOIDED')
  AND i.invoice_type IN ('SALES', 'CREDIT_NOTE')
GROUP BY c.id, c.name
ORDER BY sales DESC, c.name, c.id
`, "%.", `"`+schema+`".`)
	var rows []struct {
		CustomerSales `gorm:"embedded"`
		Restricted    bool
	}
	if err := r.db.WithContext(ctx).Raw(query, scope.matters, sql.Named("tenant", tenantID),
		sql.Named("start", start), sql.Named("end", end)).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := []CustomerSales{}
	for _, row := range rows {
		if row.Restricted {
			return nil, ErrReportAccess
		}
		if row.Sales.IsPositive() {
			out = append(out, row.CustomerSales)
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// RecentActivity lists the latest posted or voided entries dated on or before end, newest first,
// ordered by date, entry number and ID. If any listed entry is hidden from the actor the list is
// refused rather than filtered, so the refusal does not depend on which entry was hidden.
func (r *GORMRepository) RecentActivity(ctx context.Context, schema, tenantID, actorID string, end time.Time, limit int) ([]Activity, error) {
	scope, err := r.scopeFor(ctx, schema, tenantID, actorID)
	if err != nil {
		return nil, err
	}
	query := strings.ReplaceAll(`
SELECT je.id AS entry_id, je.entry_number, TO_CHAR(je.entry_date, 'YYYY-MM-DD') AS entry_date, je.description,
  COALESCE(je.source_type, '') AS source_type, je.status,
  (SELECT COALESCE(SUM(l.base_debit), 0) FROM %.journal_entry_lines l WHERE l.journal_entry_id = je.id AND l.tenant_id = je.tenant_id) AS amount,
  `+scope.hiddenEntryExpr("je")+` AS restricted
FROM %.journal_entries je
WHERE je.tenant_id = @tenant AND je.entry_date <= @end AND je.status IN ('POSTED','VOIDED')
ORDER BY je.entry_date DESC, je.entry_number DESC, je.id DESC
LIMIT @limit
`, "%.", `"`+schema+`".`)
	var rows []struct {
		Activity   `gorm:"embedded"`
		Restricted bool
	}
	if err := r.db.WithContext(ctx).Raw(query, scope.matters, sql.Named("tenant", tenantID),
		sql.Named("end", end), sql.Named("limit", limit)).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]Activity, 0, len(rows))
	for _, row := range rows {
		if row.Restricted {
			return nil, ErrReportAccess
		}
		out = append(out, row.Activity)
	}
	return out, nil
}
