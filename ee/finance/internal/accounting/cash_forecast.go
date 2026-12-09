package accounting

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/recurrence"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/taxcodes"
)

// ForecastWeeks is the forecast horizon in weekly buckets.
const ForecastWeeks = 13

// ForecastFlows are base-currency cash movements. Credit notes reduce receipts or payments.
type ForecastFlows struct {
	Receipts         decimal.Decimal `json:"receipts"`
	Payments         decimal.Decimal `json:"payments"`
	ExpectedReceipts decimal.Decimal `json:"expected_receipts"`
	ExpectedPayments decimal.Decimal `json:"expected_payments"`
}

// ForecastWeek is one week after the cutoff. Closing cash rolls forward booked flows only;
// ClosingWithExpected also adds the dated expected business.
type ForecastWeek struct {
	Week        int             `json:"week"`
	StartDate   string          `json:"start_date"`
	EndDate     string          `json:"end_date"`
	OpeningCash decimal.Decimal `json:"opening_cash"`
	ForecastFlows
	ClosingCash         decimal.Decimal `json:"closing_cash"`
	ClosingWithExpected decimal.Decimal `json:"closing_with_expected"`
}

// ForecastCommitment is expected business with no reliable payment date.
type ForecastCommitment struct {
	Kind      string          `json:"kind"` // quote, expense or recurring
	Reference string          `json:"reference"`
	Name      string          `json:"name"`
	Receipt   bool            `json:"receipt"`
	Amount    decimal.Decimal `json:"amount"`
}

// ForecastReconciliation ties booked receivables or payables to aging for the same cutoff.
type ForecastReconciliation struct {
	WithinHorizon decimal.Decimal `json:"within_horizon"`
	BeyondHorizon decimal.Decimal `json:"beyond_horizon"`
	Aging         decimal.Decimal `json:"aging"`
}

type CashForecast struct {
	AsOfDate      string                 `json:"as_of_date"`
	Currency      string                 `json:"currency"`
	OpeningCash   decimal.Decimal        `json:"opening_cash"`
	Weeks         []ForecastWeek         `json:"weeks"`
	BeyondHorizon ForecastFlows          `json:"beyond_horizon"`
	Undated       []ForecastCommitment   `json:"undated"`
	Receivables   ForecastReconciliation `json:"receivables"`
	Payables      ForecastReconciliation `json:"payables"`
}

// CashForecast projects cash for ForecastWeeks weeks after asOf.
//
// Opening cash is the cash-flow report's closing cash at asOf. Booked receivables and payables
// are the documents Aging finds open at asOf, placed in the week of their due date; anything due
// on or before asOf falls in week one, and anything due after the horizon is shown beyond it.
//
// Expected business is current state, not as of asOf. It is dated only where the code fixes the
// date: a scheduled recurring run is issued on its run day (overdue runs one per day from asOf, as
// the scheduler catches up) and falls due payment_terms_days later; a draft invoice created from
// a quote or a recurring run falls due on its due date until it is sent and becomes booked; a
// sent invoice issued after asOf is not open in Aging at asOf, so it also counts as expected on
// its due date. Each run's tax uses its tax code's rate on the run's issue date, as generation
// does. Accepted unconverted quotes, approved unposted expenses and active templates the
// scheduler skips or cannot generate (an unapproved matter schedule, or a line whose tax code is
// inactive or unusable) have no reliable date and are listed as undated. Held
// templates are excluded, as recurring hides them until their source is verified. Any restricted
// source refuses the whole forecast.
func (r *GORMRepository) CashForecast(ctx context.Context, schema, tenantID, actorID, currency string, asOf time.Time) (CashForecast, error) {
	out := CashForecast{AsOfDate: asOf.Format(time.DateOnly), Currency: currency, Undated: []ForecastCommitment{}}
	cash, err := r.CashFlow(ctx, schema, tenantID, actorID, currency, asOf, asOf)
	if err != nil {
		return CashForecast{}, err
	}
	out.OpeningCash = cash.ClosingCash
	scope, err := r.scopeFor(ctx, schema, tenantID, actorID)
	if err != nil {
		return CashForecast{}, err
	}
	weeks := make([]ForecastFlows, ForecastWeeks)
	place := func(due time.Time) *ForecastFlows {
		days := int(due.Sub(asOf).Hours()/24 + 0.5)
		if days <= 0 {
			return &weeks[0]
		}
		if week := (days - 1) / 7; week < ForecastWeeks {
			return &weeks[week]
		}
		return &out.BeyondHorizon
	}

	for _, payables := range []bool{false, true} {
		booked, err := r.bookedByDueDate(ctx, scope, schema, tenantID, asOf, payables)
		if err != nil {
			return CashForecast{}, err
		}
		aging, err := r.Aging(ctx, schema, tenantID, actorID, currency, asOf, payables)
		if err != nil {
			return CashForecast{}, err
		}
		rec := &out.Receivables
		if payables {
			rec = &out.Payables
		}
		rec.Aging = aging.Totals.Total
		for _, b := range booked {
			flows := place(b.DueDate)
			if flows == &out.BeyondHorizon {
				rec.BeyondHorizon = rec.BeyondHorizon.Add(b.Amount)
			} else {
				rec.WithinHorizon = rec.WithinHorizon.Add(b.Amount)
			}
			if payables {
				flows.Payments = flows.Payments.Add(b.Amount)
			} else {
				flows.Receipts = flows.Receipts.Add(b.Amount)
			}
		}
	}

	expected, undated, err := r.expectedBusiness(ctx, scope, schema, tenantID, asOf)
	if err != nil {
		return CashForecast{}, err
	}
	out.Undated = append(out.Undated, undated...)
	for _, e := range expected {
		flows := place(e.DueDate)
		if e.Receipt {
			flows.ExpectedReceipts = flows.ExpectedReceipts.Add(e.Amount)
		} else {
			flows.ExpectedPayments = flows.ExpectedPayments.Add(e.Amount)
		}
	}

	closing, withExpected := out.OpeningCash, out.OpeningCash
	for i, flows := range weeks {
		start := asOf.AddDate(0, 0, 7*i+1)
		week := ForecastWeek{Week: i + 1, StartDate: start.Format(time.DateOnly), EndDate: start.AddDate(0, 0, 6).Format(time.DateOnly),
			OpeningCash: closing, ForecastFlows: flows}
		closing = closing.Add(flows.Receipts).Sub(flows.Payments)
		withExpected = withExpected.Add(flows.Receipts).Sub(flows.Payments).Add(flows.ExpectedReceipts).Sub(flows.ExpectedPayments)
		week.ClosingCash, week.ClosingWithExpected = closing, withExpected
		out.Weeks = append(out.Weeks, week)
	}
	return out, nil
}

type datedAmount struct {
	DueDate time.Time
	Amount  decimal.Decimal
	Receipt bool
}

// bookedByDueDate totals the documents Aging finds open at asOf by due date.
func (r *GORMRepository) bookedByDueDate(ctx context.Context, scope *actorScope, schema, tenantID string, asOf time.Time, payables bool) ([]datedAmount, error) {
	kind, credit := "SALES", "CREDIT_NOTE"
	if payables {
		kind, credit = "PURCHASE", "PURCHASE_CREDIT_NOTE"
	}
	query := strings.ReplaceAll(openDocsCTE+`
SELECT due_date, SUM(outstanding) AS amount, BOOL_OR(restricted_invoice OR restricted_settlement) AS restricted
FROM open_docs WHERE outstanding <> 0 OR restricted_settlement GROUP BY due_date ORDER BY due_date
`, "%.", `"`+schema+`".`)
	var rows []struct {
		DueDate    time.Time
		Amount     decimal.Decimal
		Restricted bool
	}
	if err := r.db.WithContext(ctx).Raw(query, scope.matters,
		sql.Named("tenant", tenantID), sql.Named("kind", kind), sql.Named("credit", credit),
		sql.Named("contact", ""), sql.Named("cutoff", asOf), sql.Named("next_day", asOf.AddDate(0, 0, 1))).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]datedAmount, 0, len(rows))
	for _, row := range rows {
		if row.Restricted {
			return nil, ErrReportAccess
		}
		out = append(out, datedAmount{DueDate: row.DueDate, Amount: row.Amount})
	}
	return out, nil
}

// recurringTemplate is an active recurring template and the lines each run copies.
type recurringTemplate struct {
	ID                 string
	Name               string
	Receipt            bool
	Sign               int
	Frequency          string
	StartDate          time.Time
	EndDate            *time.Time
	NextGenerationDate time.Time
	LastScheduledDate  *time.Time
	PaymentTermsDays   int
	Scheduled          bool
	ExchangeRate       decimal.Decimal
	Restricted         bool
	Lines              []recurringLine `gorm:"-"`
}

// recurringLine is a template line: its net amount after discount, rounded as
// invoicing.InvoiceLine.Calculate rounds it, and the tax it asks for.
type recurringLine struct {
	TemplateID   string
	Sub          decimal.Decimal
	TaxCodeID    *string
	TaxRate      decimal.Decimal
	TaxTreatment string
}

var hundred = decimal.NewFromInt(100)

// runAmount is the base-currency total of a run issued on issue. A line naming a tax code uses
// the code's rate on that date, as generation resolves it; a line without one keeps its stored
// rate. It reports false when generation would refuse the run: a named code that is missing,
// inactive or not usable on this kind of document.
func (t recurringTemplate) runAmount(issue time.Time, codes map[string]*taxcodes.TaxCode) (decimal.Decimal, bool) {
	total := decimal.Zero
	for _, l := range t.Lines {
		rate := l.TaxRate
		if l.TaxCodeID != nil {
			code := codes[*l.TaxCodeID]
			if code == nil || !code.IsActive || !code.UsableOn(!t.Receipt) {
				return decimal.Zero, false
			}
			rate = code.RateOn(issue)
		}
		total = total.Add(l.Sub)
		if l.TaxTreatment != "REVERSE_CHARGE" {
			total = total.Add(l.Sub.Mul(rate).Div(hundred).Round(2))
		}
	}
	return t.ExchangeRate.Mul(total).Round(2).Mul(decimal.NewFromInt(int64(t.Sign))), true
}

// storedAmount is a run's total at the rates stored on the template, for listing a template the
// scheduler cannot generate.
func (t recurringTemplate) storedAmount() decimal.Decimal {
	stored := t
	stored.Lines = make([]recurringLine, len(t.Lines))
	for i, l := range t.Lines {
		l.TaxCodeID = nil
		stored.Lines[i] = l
	}
	amount, _ := stored.runAmount(time.Time{}, nil)
	return amount
}

// runIssueDates dates each run the scheduler will issue on or before last, as GenerateScheduled
// does: a run is issued on its day, or when catching up on the next day without a run (one run
// per day from asOf); none is issued after end_date. Each falls due payment_terms_days later.
func (t recurringTemplate) runIssueDates(asOf, last time.Time) []time.Time {
	slot := asOf
	if t.LastScheduledDate != nil && !t.LastScheduledDate.Before(asOf) {
		slot = t.LastScheduledDate.AddDate(0, 0, 1)
	}
	var due []time.Time
	for run := t.NextGenerationDate; ; run = t.next(run) {
		issue := run
		if issue.Before(slot) {
			issue = slot
		}
		if issue.After(last) || t.EndDate != nil && issue.After(*t.EndDate) {
			return due
		}
		slot = issue.AddDate(0, 0, 1)
		due = append(due, issue)
	}
}

// next mirrors recurring.RecurringInvoice.CalculateNextDate.
func (t recurringTemplate) next(from time.Time) time.Time {
	switch t.Frequency {
	case "WEEKLY":
		return from.AddDate(0, 0, 7)
	case "BIWEEKLY":
		return from.AddDate(0, 0, 14)
	case "QUARTERLY":
		return recurrence.AddMonths(from, 3, t.StartDate.Day())
	case "YEARLY":
		return recurrence.AddMonths(from, 12, t.StartDate.Day())
	default:
		return recurrence.AddMonths(from, 1, t.StartDate.Day())
	}
}

// expectedBusiness returns dated expected flows and undated commitments, in base currency.
func (r *GORMRepository) expectedBusiness(ctx context.Context, scope *actorScope, schema, tenantID string, asOf time.Time) ([]datedAmount, []ForecastCommitment, error) {
	db := r.db.WithContext(ctx)
	named := func(q string) string { return strings.ReplaceAll(q, "%.", `"`+schema+`".`) }
	// Signs follow aging: a credit note reduces receipts or payments.
	const sideSQL = `invoice_type IN ('SALES','CREDIT_NOTE') AS receipt,
  CASE WHEN invoice_type IN ('CREDIT_NOTE','PURCHASE_CREDIT_NOTE') THEN -1 ELSE 1 END AS sign`

	var templates []recurringTemplate
	if err := db.Raw(named(`
WITH visible_matters AS (?)
SELECT r.id::text AS id, r.name, `+sideSQL+`, r.frequency, r.start_date, r.end_date, r.next_generation_date, r.last_scheduled_date,
  r.payment_terms_days, r.exchange_rate,
  ((r.source_state = 'independent' AND r.source_invoice_id IS NULL) OR (r.source_state = 'invoice' AND r.source_invoice_id IS NOT NULL))
    AND (r.matter_id IS NULL OR r.matter_schedule_approved_by IS NOT NULL) AS scheduled,
  r.matter_id IS NOT NULL AND r.matter_id NOT IN (SELECT id FROM visible_matters) AS restricted
FROM %.recurring_invoices r
WHERE r.tenant_id = @tenant AND r.is_active AND r.source_state <> 'held'
ORDER BY r.name, r.id`), scope.matters, sql.Named("tenant", tenantID)).Scan(&templates).Error; err != nil {
		return nil, nil, err
	}
	var lines []recurringLine
	if err := db.Raw(named(`
SELECT l.recurring_invoice_id::text AS template_id, l.tax_code_id::text AS tax_code_id, l.tax_rate, l.tax_treatment,
  ROUND(l.quantity * l.unit_price - l.quantity * l.unit_price * l.discount_percent / 100, 2) AS sub
FROM %.recurring_invoice_lines l JOIN %.recurring_invoices r ON r.id = l.recurring_invoice_id
WHERE r.tenant_id = @tenant AND r.is_active AND r.source_state <> 'held'
ORDER BY l.recurring_invoice_id, l.id`), sql.Named("tenant", tenantID)).Scan(&lines).Error; err != nil {
		return nil, nil, err
	}
	byTemplate := map[string][]recurringLine{}
	for _, l := range lines {
		byTemplate[l.TemplateID] = append(byTemplate[l.TemplateID], l)
	}
	codeList, err := taxcodes.NewGORMRepository(r.db).List(ctx, schema, tenantID, true)
	if err != nil {
		return nil, nil, err
	}
	codes := make(map[string]*taxcodes.TaxCode, len(codeList))
	for i := range codeList {
		codes[codeList[i].ID] = &codeList[i]
	}

	var drafts []struct {
		DueDate    time.Time
		Receipt    bool
		Sign       int
		Amount     decimal.Decimal
		Restricted bool
	}
	if err := db.Raw(named(`
WITH visible_matters AS (?)
SELECT i.due_date, `+sideSQL+`, i.base_total AS amount,
  i.matter_id IS NOT NULL AND i.matter_id NOT IN (SELECT id FROM visible_matters) AS restricted
FROM %.invoices i
WHERE i.tenant_id = @tenant AND (
  i.status = 'DRAFT' AND (i.recurring_invoice_id IS NOT NULL
    OR EXISTS (SELECT 1 FROM %.quotes q WHERE q.tenant_id = i.tenant_id AND q.converted_to_invoice_id = i.id))
  -- Sent after the cutoff: not open in Aging at the cutoff, so not booked.
  OR i.status NOT IN ('DRAFT', 'VOIDED') AND i.issue_date > @asof)`),
		scope.matters, sql.Named("tenant", tenantID), sql.Named("asof", asOf)).Scan(&drafts).Error; err != nil {
		return nil, nil, err
	}

	var commitments []struct {
		ForecastCommitment `gorm:"embedded"`
		Restricted         bool
	}
	if err := db.Raw(named(`
WITH visible_matters AS (?)
SELECT 'quote' AS kind, q.quote_number AS reference, c.name, TRUE AS receipt, ROUND(q.total * q.exchange_rate, 2) AS amount,
  q.matter_id IS NOT NULL AND q.matter_id NOT IN (SELECT id FROM visible_matters) AS restricted
FROM %.quotes q JOIN %.contacts c ON c.id = q.contact_id AND c.tenant_id = q.tenant_id
WHERE q.tenant_id = @tenant AND q.status = 'ACCEPTED' AND q.converted_to_invoice_id IS NULL
UNION ALL
SELECT 'expense', e.expense_number, e.merchant, FALSE, e.base_amount,
  EXISTS (SELECT 1 FROM %.finance_expense_receipts r WHERE r.tenant_id = e.tenant_id AND r.expense_id = e.id
    AND r.matter_id NOT IN (SELECT id FROM visible_matters))
FROM %.expenses e WHERE e.tenant_id = @tenant AND e.status = 'APPROVED'
ORDER BY 1, 2`), scope.matters, sql.Named("tenant", tenantID)).Scan(&commitments).Error; err != nil {
		return nil, nil, err
	}

	var dated []datedAmount
	var undated []ForecastCommitment
	last := asOf.AddDate(0, 0, 7*ForecastWeeks)
	for _, t := range templates {
		if t.Restricted {
			return nil, nil, ErrReportAccess
		}
		t.Lines = byTemplate[t.ID]
		_, generable := t.runAmount(asOf, codes)
		if !t.Scheduled || !generable {
			undated = append(undated, ForecastCommitment{Kind: "recurring", Reference: t.Frequency, Name: t.Name, Receipt: t.Receipt, Amount: t.storedAmount()})
			continue
		}
		for _, issue := range t.runIssueDates(asOf, last) {
			amount, _ := t.runAmount(issue, codes)
			dated = append(dated, datedAmount{DueDate: issue.AddDate(0, 0, t.PaymentTermsDays), Amount: amount, Receipt: t.Receipt})
		}
	}
	for _, d := range drafts {
		if d.Restricted {
			return nil, nil, ErrReportAccess
		}
		dated = append(dated, datedAmount{DueDate: d.DueDate, Amount: d.Amount.Mul(decimal.NewFromInt(int64(d.Sign))), Receipt: d.Receipt})
	}
	for _, c := range commitments {
		if c.Restricted {
			return nil, nil, ErrReportAccess
		}
		undated = append(undated, c.ForecastCommitment)
	}
	return dated, undated, nil
}
