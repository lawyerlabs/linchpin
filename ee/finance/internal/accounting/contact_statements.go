package accounting

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// StatementLine is one dated movement on a contact's receivable or payable balance.
type StatementLine struct {
	Date      string          `json:"date"`
	Kind      string          `json:"kind"`
	Reference string          `json:"reference"`
	Amount    decimal.Decimal `json:"amount"`
	Balance   decimal.Decimal `json:"balance"`
}

// StatementSection is the receivables or payables side of a statement. Payable amounts are
// positive when the firm owes the contact, as in aged payables.
type StatementSection struct {
	Side    string          `json:"side"`
	Opening decimal.Decimal `json:"opening_balance"`
	Lines   []StatementLine `json:"lines"`
	Closing decimal.Decimal `json:"closing_balance"`
}

type ContactStatement struct {
	ContactID   string             `json:"contact_id"`
	ContactName string             `json:"contact_name"`
	StartDate   string             `json:"start_date"`
	EndDate     string             `json:"end_date"`
	Currency    string             `json:"currency"`
	Sections    []StatementSection `json:"sections"`
}

type BalanceConfirmation struct {
	ContactID   string       `json:"contact_id"`
	ContactName string       `json:"contact_name"`
	AsOfDate    string       `json:"as_of_date"`
	Currency    string       `json:"currency"`
	Receivables AgingBuckets `json:"receivables"`
	Payables    AgingBuckets `json:"payables"`
}

type ContactBalanceRow struct {
	ContactID   string          `json:"contact_id"`
	ContactName string          `json:"contact_name"`
	Receivable  decimal.Decimal `json:"receivable"`
	Payable     decimal.Decimal `json:"payable"`
}

type ContactBalancesReport struct {
	AsOfDate        string              `json:"as_of_date"`
	Currency        string              `json:"currency"`
	Rows            []ContactBalanceRow `json:"rows"`
	TotalReceivable decimal.Decimal     `json:"total_receivable"`
	TotalPayable    decimal.Decimal     `json:"total_payable"`
}

type statementContact struct {
	Name        string
	ContactType string
}

func (r *GORMRepository) statementContact(ctx context.Context, schema, tenantID, contactID string) (statementContact, error) {
	var contact statementContact
	err := r.db.WithContext(ctx).Raw(`SELECT name, contact_type FROM "`+schema+`".contacts WHERE tenant_id = ? AND id = ?`, tenantID, contactID).Scan(&contact).Error
	if err == nil && contact.ContactType == "" {
		err = gorm.ErrRecordNotFound
	}
	return contact, err
}

// BalanceConfirmation is the contact's aging on asOf for both sides. Restricted activity of the
// contact refuses it exactly as the aging reports do.
func (r *GORMRepository) BalanceConfirmation(ctx context.Context, schema, tenantID, actorID, currency, contactID string, asOf time.Time) (BalanceConfirmation, error) {
	contact, err := r.statementContact(ctx, schema, tenantID, contactID)
	if err != nil {
		return BalanceConfirmation{}, err
	}
	receivables, err := r.aging(ctx, schema, tenantID, actorID, currency, contactID, asOf, false)
	if err != nil {
		return BalanceConfirmation{}, err
	}
	payables, err := r.aging(ctx, schema, tenantID, actorID, currency, contactID, asOf, true)
	if err != nil {
		return BalanceConfirmation{}, err
	}
	return BalanceConfirmation{ContactID: contactID, ContactName: contact.Name, AsOfDate: asOf.Format(time.DateOnly),
		Currency: currency, Receivables: receivables.Totals, Payables: payables.Totals}, nil
}

// ContactBalances lists contacts with a non-zero receivable or payable on asOf. It is the
// firm-wide aging of both sides, so it is refused whenever either aging report would be.
func (r *GORMRepository) ContactBalances(ctx context.Context, schema, tenantID, actorID, currency string, asOf time.Time) (ContactBalancesReport, error) {
	report := ContactBalancesReport{AsOfDate: asOf.Format(time.DateOnly), Currency: currency, Rows: []ContactBalanceRow{}}
	receivables, err := r.Aging(ctx, schema, tenantID, actorID, currency, asOf, false)
	if err != nil {
		return ContactBalancesReport{}, err
	}
	payables, err := r.Aging(ctx, schema, tenantID, actorID, currency, asOf, true)
	if err != nil {
		return ContactBalancesReport{}, err
	}
	// Both lists are ordered by name then ID; merge them in that order.
	i, j := 0, 0
	for i < len(receivables.Rows) || j < len(payables.Rows) {
		var row ContactBalanceRow
		switch {
		case j == len(payables.Rows) || i < len(receivables.Rows) && agingBefore(receivables.Rows[i], payables.Rows[j]):
			row = ContactBalanceRow{ContactID: receivables.Rows[i].ContactID, ContactName: receivables.Rows[i].ContactName, Receivable: receivables.Rows[i].Total}
			i++
		case i == len(receivables.Rows) || agingBefore(payables.Rows[j], receivables.Rows[i]):
			row = ContactBalanceRow{ContactID: payables.Rows[j].ContactID, ContactName: payables.Rows[j].ContactName, Payable: payables.Rows[j].Total}
			j++
		default:
			row = ContactBalanceRow{ContactID: receivables.Rows[i].ContactID, ContactName: receivables.Rows[i].ContactName,
				Receivable: receivables.Rows[i].Total, Payable: payables.Rows[j].Total}
			i, j = i+1, j+1
		}
		if row.Receivable.IsZero() && row.Payable.IsZero() {
			continue
		}
		report.Rows = append(report.Rows, row)
		report.TotalReceivable = report.TotalReceivable.Add(row.Receivable)
		report.TotalPayable = report.TotalPayable.Add(row.Payable)
	}
	return report, nil
}

// agingBefore matches the aging query's ORDER BY name, contact_id (byte order for the UUID text).
func agingBefore(a, b AgingRow) bool {
	if a.ContactName != b.ContactName {
		return a.ContactName < b.ContactName
	}
	return a.ContactID < b.ContactID
}

// ContactStatement takes its opening and closing balances from the contact's aging on the day
// before start and on end, so both tie to the aging reports and inherit their refusals. Period
// lines touching a matter the actor cannot see refuse the whole statement.
func (r *GORMRepository) ContactStatement(ctx context.Context, schema, tenantID, actorID, currency, contactID string, start, end time.Time) (ContactStatement, error) {
	contact, err := r.statementContact(ctx, schema, tenantID, contactID)
	if err != nil {
		return ContactStatement{}, err
	}
	statement := ContactStatement{ContactID: contactID, ContactName: contact.Name, StartDate: start.Format(time.DateOnly),
		EndDate: end.Format(time.DateOnly), Currency: currency, Sections: []StatementSection{}}
	for _, payables := range []bool{false, true} {
		section, err := r.statementSection(ctx, schema, tenantID, actorID, currency, contactID, start, end, payables)
		if err != nil {
			return ContactStatement{}, err
		}
		wanted := contact.ContactType == "BOTH" || (contact.ContactType == "SUPPLIER") == payables
		if wanted || len(section.Lines) > 0 || !section.Opening.IsZero() || !section.Closing.IsZero() {
			statement.Sections = append(statement.Sections, section)
		}
	}
	return statement, nil
}

type statementEvent struct {
	Day       time.Time
	Kind      string
	Reference string
	Amount    decimal.Decimal
	Hidden    bool
}

func (r *GORMRepository) statementSection(ctx context.Context, schema, tenantID, actorID, currency, contactID string, start, end time.Time, payables bool) (StatementSection, error) {
	section := StatementSection{Side: "receivables", Lines: []StatementLine{}}
	if payables {
		section.Side = "payables"
	}
	opening, err := r.aging(ctx, schema, tenantID, actorID, currency, contactID, start.AddDate(0, 0, -1), payables)
	if err != nil {
		return section, err
	}
	closing, err := r.aging(ctx, schema, tenantID, actorID, currency, contactID, end, payables)
	if err != nil {
		return section, err
	}
	events, err := r.statementEvents(ctx, schema, tenantID, actorID, contactID, end, payables)
	if err != nil {
		return section, err
	}
	section.Opening, section.Closing = opening.Totals.Total, closing.Totals.Total
	before, balance := decimal.Zero, section.Opening
	for _, event := range events {
		if event.Day.Before(start) {
			before = before.Add(event.Amount)
			continue
		}
		if event.Hidden {
			return StatementSection{}, ErrReportAccess
		}
		balance = balance.Add(event.Amount)
		section.Lines = append(section.Lines, StatementLine{Date: event.Day.Format(time.DateOnly), Kind: event.Kind,
			Reference: event.Reference, Amount: event.Amount, Balance: balance})
	}
	// The lines restate the aging calculation; a difference is a defect, never a figure to show.
	if !before.Equal(section.Opening) || !balance.Equal(section.Closing) {
		return StatementSection{}, fmt.Errorf("contact statement does not reconcile to aging")
	}
	return section, nil
}

// statementEvents lists the movements behind the aging of one contact through end, using the
// aging query's dating rules. Each settlement changes a document's base balance by the change in
// its rounded cumulative settlement, so the lines sum exactly to the aging totals. A credit
// application between two documents of the contact nets to zero and is omitted. Same-day
// lines are ordered: documents issued, payments, credit applications, reversals, voids, then by
// reference and source ID.
func (r *GORMRepository) statementEvents(ctx context.Context, schema, tenantID, actorID, contactID string, end time.Time, payables bool) ([]statementEvent, error) {
	scope, err := r.scopeFor(ctx, schema, tenantID, actorID)
	if err != nil {
		return nil, err
	}
	kind, credit := "SALES", "CREDIT_NOTE"
	if payables {
		kind, credit = "PURCHASE", "PURCHASE_CREDIT_NOTE"
	}
	query := strings.ReplaceAll(`
WITH visible_matters AS (?),
docs AS (
  SELECT i.id, i.invoice_number, i.invoice_type, i.issue_date, i.base_total, i.exchange_rate,
    CASE WHEN i.invoice_type = @credit THEN -1 ELSE 1 END AS sign,
    i.matter_id IS NOT NULL AND i.matter_id NOT IN (SELECT id FROM visible_matters) AS hidden,
    CASE WHEN i.status = 'VOIDED' THEN (SELECT MAX(j.entry_date) FROM %.journal_entries j
      WHERE j.tenant_id = i.tenant_id AND j.source_type = 'VOID' AND j.source_id = i.journal_entry_id) END AS void_date,
    i.status
  FROM %.invoices i
  WHERE i.tenant_id = @tenant AND i.contact_id = @contact AND i.invoice_type IN (@kind, @credit)
    AND i.status <> 'DRAFT' AND i.issue_date <= @end
),
live AS (SELECT * FROM docs WHERE status <> 'VOIDED' OR void_date IS NOT NULL),
allocations AS (
  SELECT pa.invoice_id AS doc_id, pa.amount, p.id AS payment_id, p.payment_number, rev.id AS rev_id,
    rev.payment_number AS rev_number, rev.payment_date AS rev_date,
    GREATEST(p.payment_date, COALESCE(pa.effective_date, p.payment_date)) AS day,
    EXISTS (SELECT 1 FROM %.payment_allocations other
      JOIN %.invoices linked ON linked.id = other.invoice_id AND linked.tenant_id = other.tenant_id
      WHERE other.payment_id = p.id AND other.tenant_id = p.tenant_id
        AND linked.matter_id IS NOT NULL AND linked.matter_id NOT IN (SELECT id FROM visible_matters)) AS hidden
  FROM %.payment_allocations pa
  JOIN %.payments p ON p.id = pa.payment_id AND p.tenant_id = pa.tenant_id
  LEFT JOIN %.payments rev ON rev.id = p.reversed_by_payment_id AND rev.tenant_id = p.tenant_id
  WHERE pa.tenant_id = @tenant AND pa.invoice_id IN (SELECT id FROM live) AND p.reversal_of_payment_id IS NULL
),
applications AS (
  SELECT d.id AS doc_id, ca.id, ca.amount, cn.invoice_number || ' / ' || inv.invoice_number AS reference,
    CAST(ca.applied_at AS date) AS day, CAST(ca.reversed_at AS date) AS reversed_day,
    (cn.matter_id IS NOT NULL AND cn.matter_id NOT IN (SELECT id FROM visible_matters))
      OR (inv.matter_id IS NOT NULL AND inv.matter_id NOT IN (SELECT id FROM visible_matters)) AS hidden
  FROM %.credit_note_applications ca
  JOIN %.invoices cn ON cn.id = ca.credit_note_id AND cn.tenant_id = ca.tenant_id
  JOIN %.invoices inv ON inv.id = ca.invoice_id AND inv.tenant_id = ca.tenant_id
  JOIN live d ON d.id IN (ca.credit_note_id, ca.invoice_id)
  WHERE ca.tenant_id = @tenant
),
settlements AS (
  SELECT doc_id, day, 2 AS rank, 'payment' AS kind, payment_id AS source_id, payment_number AS reference, amount, hidden
  FROM allocations WHERE rev_id IS NULL OR rev_date > day
  UNION ALL
  SELECT doc_id, rev_date, 4, 'payment_reversal', rev_id, rev_number, -amount, hidden
  FROM allocations WHERE rev_date > day
  UNION ALL
  SELECT doc_id, day, 3, 'credit_application', id, reference, amount, hidden
  FROM applications WHERE reversed_day IS NULL OR reversed_day > day
  UNION ALL
  SELECT doc_id, reversed_day, 4, 'credit_application_reversal', id, reference, -amount, hidden
  FROM applications WHERE reversed_day > day
),
-- A document enters aging on its issue date, carrying any earlier settlement with it.
kept AS (
  SELECT s.doc_id, GREATEST(s.day, d.issue_date) AS day, s.rank, s.kind, s.source_id, s.reference, s.amount, s.hidden
  FROM settlements s JOIN live d ON d.id = s.doc_id WHERE d.void_date IS NULL OR s.day < d.void_date
),
running AS (
  SELECT kept.*, SUM(amount) OVER (PARTITION BY doc_id ORDER BY day, rank, reference, source_id
    ROWS UNBOUNDED PRECEDING) AS after FROM kept
),
events AS (
  SELECT issue_date AS day, 1 AS rank, CASE WHEN invoice_type = @credit THEN 'credit_note' ELSE 'invoice' END AS kind,
    id AS source_id, invoice_number AS reference, sign * base_total AS amount, hidden
  FROM live
  UNION ALL
  SELECT r.day, r.rank, r.kind, r.source_id, r.reference,
    -d.sign * (ROUND(d.exchange_rate * r.after, 2) - ROUND(d.exchange_rate * (r.after - r.amount), 2)), r.hidden OR d.hidden
  FROM running r JOIN live d ON d.id = r.doc_id
  UNION ALL
  SELECT GREATEST(d.void_date, d.issue_date), 5, 'void', d.id, d.invoice_number,
    -d.sign * (d.base_total - ROUND(d.exchange_rate * COALESCE((SELECT SUM(k.amount) FROM kept k WHERE k.doc_id = d.id), 0), 2)), d.hidden
  FROM live d WHERE d.void_date IS NOT NULL
)
SELECT day, kind, reference, SUM(amount) AS amount, BOOL_OR(hidden) AS hidden
FROM events WHERE day <= @end
GROUP BY day, rank, kind, source_id, reference
HAVING rank = 1 OR SUM(amount) <> 0 OR BOOL_OR(hidden)
ORDER BY day, rank, reference, source_id
`, "%.", `"`+schema+`".`)
	var events []statementEvent
	err = r.db.WithContext(ctx).Raw(query, scope.matters,
		sql.Named("tenant", tenantID), sql.Named("contact", contactID), sql.Named("kind", kind),
		sql.Named("credit", credit), sql.Named("end", end)).Scan(&events).Error
	return events, err
}
