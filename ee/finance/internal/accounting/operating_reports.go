package accounting

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

type AgingBuckets struct {
	Current    decimal.Decimal `json:"current"`
	Days1To30  decimal.Decimal `gorm:"column:days_1_30" json:"days_1_30"`
	Days31To60 decimal.Decimal `gorm:"column:days_31_60" json:"days_31_60"`
	Days61To90 decimal.Decimal `gorm:"column:days_61_90" json:"days_61_90"`
	DaysOver90 decimal.Decimal `gorm:"column:days_over_90" json:"days_over_90"`
	Total      decimal.Decimal `json:"total"`
}

type AgingRow struct {
	ContactID    string `json:"contact_id"`
	ContactName  string `json:"contact_name"`
	AgingBuckets `gorm:"embedded"`
}

type AgingReport struct {
	AsOfDate string       `json:"as_of_date"`
	Currency string       `json:"currency"`
	Rows     []AgingRow   `json:"rows"`
	Totals   AgingBuckets `json:"totals"`
}

type CashFlowRow struct {
	AccountID   string          `json:"account_id"`
	AccountCode string          `json:"account_code"`
	AccountName string          `json:"account_name"`
	Inflow      decimal.Decimal `json:"inflow"`
	Outflow     decimal.Decimal `json:"outflow"`
	NetChange   decimal.Decimal `json:"net_change"`
}

type CashFlowReport struct {
	StartDate   string          `json:"start_date"`
	EndDate     string          `json:"end_date"`
	Currency    string          `json:"currency"`
	OpeningCash decimal.Decimal `json:"opening_cash"`
	ClosingCash decimal.Decimal `json:"closing_cash"`
	NetChange   decimal.Decimal `json:"net_change"`
	Rows        []CashFlowRow   `json:"rows"`
}

// Aging reconstructs open documents from dated allocations and credit applications.
// A reversal only changes a period on or after its effective accounting date.
func (r *GORMRepository) Aging(ctx context.Context, schema, tenantID, actorID, currency string, asOf time.Time, payables bool) (AgingReport, error) {
	return r.aging(ctx, schema, tenantID, actorID, currency, "", asOf, payables)
}

// aging limits the report to one contact when contactID is set; restricted activity of other
// contacts then does not refuse it.
func (r *GORMRepository) aging(ctx context.Context, schema, tenantID, actorID, currency, contactID string, asOf time.Time, payables bool) (AgingReport, error) {
	report := AgingReport{AsOfDate: asOf.Format(time.DateOnly), Currency: currency, Rows: []AgingRow{}}
	scope, err := r.scopeFor(ctx, schema, tenantID, actorID)
	if err != nil {
		return report, err
	}
	kind, credit := "SALES", "CREDIT_NOTE"
	if payables {
		kind, credit = "PURCHASE", "PURCHASE_CREDIT_NOTE"
	}
	query := strings.ReplaceAll(openDocsCTE+`
SELECT contact_id, name AS contact_name,
  COALESCE(SUM(outstanding) FILTER (WHERE due_date >= @cutoff), 0) AS current,
  COALESCE(SUM(outstanding) FILTER (WHERE CAST(@cutoff AS date) - due_date BETWEEN 1 AND 30), 0) AS days_1_30,
  COALESCE(SUM(outstanding) FILTER (WHERE CAST(@cutoff AS date) - due_date BETWEEN 31 AND 60), 0) AS days_31_60,
  COALESCE(SUM(outstanding) FILTER (WHERE CAST(@cutoff AS date) - due_date BETWEEN 61 AND 90), 0) AS days_61_90,
  COALESCE(SUM(outstanding) FILTER (WHERE CAST(@cutoff AS date) - due_date > 90), 0) AS days_over_90,
  SUM(outstanding) AS total, BOOL_OR(restricted_invoice OR restricted_settlement) AS restricted
FROM open_docs WHERE outstanding <> 0 OR restricted_settlement GROUP BY contact_id, name ORDER BY name, contact_id
`, "%.", `"`+schema+`".`)
	var rows []struct {
		AgingRow   `gorm:"embedded"`
		Restricted bool
	}
	// Named arguments can coexist with a positional GORM subquery.
	err = r.db.WithContext(ctx).Raw(query, scope.matters,
		sql.Named("tenant", tenantID), sql.Named("kind", kind), sql.Named("credit", credit),
		sql.Named("contact", contactID), sql.Named("cutoff", asOf), sql.Named("next_day", asOf.AddDate(0, 0, 1))).Scan(&rows).Error
	if err != nil {
		return report, err
	}
	for _, row := range rows {
		if row.Restricted {
			return AgingReport{}, ErrReportAccess
		}
		report.Rows = append(report.Rows, row.AgingRow)
		report.Totals.Current = report.Totals.Current.Add(row.Current)
		report.Totals.Days1To30 = report.Totals.Days1To30.Add(row.Days1To30)
		report.Totals.Days31To60 = report.Totals.Days31To60.Add(row.Days31To60)
		report.Totals.Days61To90 = report.Totals.Days61To90.Add(row.Days61To90)
		report.Totals.DaysOver90 = report.Totals.DaysOver90.Add(row.DaysOver90)
		report.Totals.Total = report.Totals.Total.Add(row.Total)
	}
	return report, nil
}

// openDocsCTE lists the documents open at @cutoff with their base-currency outstanding amounts,
// as Aging dates them. Imported allocations with no effective date use the payment date. Credit
// applications move no cash and reduce the amount open on both documents. It takes the visible
// matters as its one positional argument.
const openDocsCTE = `
WITH visible_matters AS (?),
open_docs AS (
  SELECT i.contact_id, c.name, i.due_date,
    (CASE WHEN i.invoice_type = @credit THEN -1 ELSE 1 END) *
    (i.base_total - ROUND(i.exchange_rate * (settlements.amount + credits.amount), 2)) AS outstanding,
    i.matter_id IS NOT NULL AND i.matter_id NOT IN (SELECT id FROM visible_matters) AS restricted_invoice,
    settlements.restricted OR credits.restricted AS restricted_settlement
  FROM %.invoices i
  JOIN %.contacts c ON c.id = i.contact_id AND c.tenant_id = i.tenant_id
  CROSS JOIN LATERAL (
    SELECT COALESCE(SUM(pa.amount), 0) AS amount,
      COALESCE(BOOL_OR(EXISTS (
        SELECT 1 FROM %.payment_allocations other
        JOIN %.invoices linked ON linked.id = other.invoice_id AND linked.tenant_id = other.tenant_id
        WHERE other.payment_id = p.id AND other.tenant_id = p.tenant_id
          AND linked.matter_id IS NOT NULL AND linked.matter_id NOT IN (SELECT id FROM visible_matters)
      )), FALSE) AS restricted
    FROM %.payment_allocations pa
    JOIN %.payments p ON p.id = pa.payment_id AND p.tenant_id = pa.tenant_id
    LEFT JOIN %.payments rev ON rev.id = p.reversed_by_payment_id AND rev.tenant_id = p.tenant_id
    WHERE pa.tenant_id = i.tenant_id AND pa.invoice_id = i.id
      AND p.reversal_of_payment_id IS NULL AND p.payment_date <= @cutoff
      AND COALESCE(pa.effective_date, p.payment_date) <= @cutoff
      AND (p.reversed_by_payment_id IS NULL OR rev.payment_date > @cutoff)
  ) settlements
  CROSS JOIN LATERAL (
    SELECT COALESCE(SUM(ca.amount), 0) AS amount,
      COALESCE(BOOL_OR(linked.matter_id IS NOT NULL AND linked.matter_id NOT IN (SELECT id FROM visible_matters)), FALSE) AS restricted
    FROM %.credit_note_applications ca
    JOIN %.invoices linked ON linked.tenant_id = ca.tenant_id
      AND linked.id = CASE WHEN ca.invoice_id = i.id THEN ca.credit_note_id ELSE ca.invoice_id END
    WHERE ca.tenant_id = i.tenant_id AND (ca.invoice_id = i.id OR ca.credit_note_id = i.id)
      AND ca.applied_at < @next_day AND (ca.reversed_at IS NULL OR ca.reversed_at >= @next_day)
  ) credits
  WHERE i.tenant_id = @tenant AND i.invoice_type IN (@kind, @credit)
    AND (@contact = '' OR i.contact_id = CAST(NULLIF(@contact, '') AS uuid))
    AND i.issue_date <= @cutoff AND i.status <> 'DRAFT'
    AND (i.status <> 'VOIDED' OR EXISTS (SELECT 1 FROM %.journal_entries j
      WHERE j.tenant_id = i.tenant_id AND j.source_type = 'VOID' AND j.source_id = i.journal_entry_id
        AND j.entry_date > @cutoff))
)
`

// CashFlow rolls forward cash-account balances from base-currency journal lines.
// Posted payments identify additional cash accounts even when no Banking feed is linked.
// Transfers between cash accounts appear in both accounts and net to zero.
func (r *GORMRepository) CashFlow(ctx context.Context, schema, tenantID, actorID, currency string, start, end time.Time) (CashFlowReport, error) {
	report := CashFlowReport{StartDate: start.Format(time.DateOnly), EndDate: end.Format(time.DateOnly), Currency: currency, Rows: []CashFlowRow{}}
	scope, err := r.scopeFor(ctx, schema, tenantID, actorID)
	if err != nil {
		return report, err
	}
	query := strings.ReplaceAll(`
WITH posted_payment_cash AS (
  SELECT DISTINCT cash_leg.account_id
  FROM %.payments p
  JOIN %.journal_entries payment_entry ON payment_entry.id = p.journal_entry_id AND payment_entry.tenant_id = p.tenant_id
    AND payment_entry.source_type = 'PAYMENT' AND payment_entry.source_id = p.id
  JOIN %.journal_entry_lines cash_leg ON cash_leg.journal_entry_id = payment_entry.id AND cash_leg.tenant_id = payment_entry.tenant_id
  WHERE p.tenant_id = @tenant AND p.reversal_of_payment_id IS NULL AND payment_entry.entry_date <= @end
    AND payment_entry.status IN ('POSTED','VOIDED')
)
SELECT a.id AS account_id, a.code AS account_code, a.name AS account_name,
  COALESCE(SUM(l.base_debit - l.base_credit) FILTER (WHERE je.entry_date < @start), 0) AS opening,
  COALESCE(SUM(l.base_debit) FILTER (WHERE je.entry_date >= @start), 0) AS inflow,
  COALESCE(SUM(l.base_credit) FILTER (WHERE je.entry_date >= @start), 0) AS outflow,
  `+scope.restrictedExpr()+` AS restricted
FROM %.journal_entries je
JOIN %.journal_entry_lines l ON l.journal_entry_id = je.id AND l.tenant_id = je.tenant_id
JOIN %.accounts a ON a.id = l.account_id AND a.tenant_id = l.tenant_id
WHERE je.tenant_id = @tenant AND je.entry_date <= @end AND je.status IN ('POSTED','VOIDED')
  AND a.account_type = 'ASSET' AND a.code NOT IN ('1200','1210','2100')
  AND (a.code = '1100' OR a.id IN (SELECT account_id FROM posted_payment_cash)
    OR EXISTS (SELECT 1 FROM %.bank_accounts b WHERE b.tenant_id = a.tenant_id AND b.gl_account_id = a.id))
GROUP BY a.id, a.code, a.name ORDER BY a.code, a.id
`, "%.", `"`+schema+`".`)
	var rows []struct {
		CashFlowRow `gorm:"embedded"`
		Opening     decimal.Decimal
		Restricted  bool
	}
	err = r.db.WithContext(ctx).Raw(query, scope.matters, sql.Named("tenant", tenantID),
		sql.Named("start", start), sql.Named("end", end)).Scan(&rows).Error
	if err != nil {
		return report, err
	}
	for _, row := range rows {
		if row.Restricted {
			return CashFlowReport{}, ErrReportAccess
		}
		row.NetChange = row.Inflow.Sub(row.Outflow)
		report.OpeningCash = report.OpeningCash.Add(row.Opening)
		report.NetChange = report.NetChange.Add(row.NetChange)
		report.Rows = append(report.Rows, row.CashFlowRow)
	}
	report.ClosingCash = report.OpeningCash.Add(report.NetChange)
	return report, nil
}
