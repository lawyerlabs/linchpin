//go:build ee && integration

package finance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
)

func (e *ledgerEnv) forecast(t *testing.T, asOf string) accounting.CashForecast {
	t.Helper()
	status, body := e.do(http.MethodGet, "/reports/cash-forecast?as_of_date="+asOf, "")
	require.Equal(t, http.StatusOK, status, string(body))
	var f accounting.CashForecast
	require.NoError(t, json.Unmarshal(body, &f))
	return f
}

func (e *ledgerEnv) setDueDate(t *testing.T, invoiceID, due string) {
	t.Helper()
	require.NoError(t, e.db.Exec("UPDATE "+e.schema+".invoices SET due_date=? WHERE id=?", due, invoiceID).Error)
}

type forecastTotals struct{ receipts, payments, expectedReceipts, expectedPayments decimal.Decimal }

// requireRollsForward checks each week's cash roll-forward and returns the flow totals in weeks.
func requireRollsForward(t *testing.T, f accounting.CashForecast) forecastTotals {
	t.Helper()
	require.Len(t, f.Weeks, accounting.ForecastWeeks)
	var sum forecastTotals
	closing, withExpected := f.OpeningCash, f.OpeningCash
	for _, w := range f.Weeks {
		require.True(t, w.OpeningCash.Equal(closing), "week %d opens at the prior close", w.Week)
		closing = closing.Add(w.Receipts).Sub(w.Payments)
		withExpected = withExpected.Add(w.Receipts).Sub(w.Payments).Add(w.ExpectedReceipts).Sub(w.ExpectedPayments)
		require.True(t, w.ClosingCash.Equal(closing), "week %d", w.Week)
		require.True(t, w.ClosingWithExpected.Equal(withExpected), "week %d", w.Week)
		sum.receipts, sum.payments = sum.receipts.Add(w.Receipts), sum.payments.Add(w.Payments)
		sum.expectedReceipts, sum.expectedPayments = sum.expectedReceipts.Add(w.ExpectedReceipts), sum.expectedPayments.Add(w.ExpectedPayments)
	}
	// Booked amounts within and beyond the horizon tie to aging; expected business does not enter.
	require.True(t, f.Receivables.WithinHorizon.Equal(sum.receipts))
	require.True(t, f.Payables.WithinHorizon.Equal(sum.payments))
	require.True(t, f.Receivables.BeyondHorizon.Equal(f.BeyondHorizon.Receipts))
	require.True(t, f.Payables.BeyondHorizon.Equal(f.BeyondHorizon.Payments))
	require.True(t, f.Receivables.WithinHorizon.Add(f.Receivables.BeyondHorizon).Equal(f.Receivables.Aging), "receivables tie to aging")
	require.True(t, f.Payables.WithinHorizon.Add(f.Payables.BeyondHorizon).Equal(f.Payables.Aging), "payables tie to aging")
	return sum
}

func requireAmount(t *testing.T, want string, got decimal.Decimal, msg string) {
	t.Helper()
	require.True(t, decimal.RequireFromString(want).Equal(got), "%s: got %s, want %s", msg, got, want)
}

func undatedKinds(f accounting.CashForecast) map[string]decimal.Decimal {
	out := map[string]decimal.Decimal{}
	for _, c := range f.Undated {
		out[c.Kind] = out[c.Kind].Add(c.Amount)
	}
	return out
}

func TestCashForecastFromTheBooks(t *testing.T) {
	e := newLedgerEnv(t)
	const asOf = "2026-04-15" // weeks run 04-16..04-22, ..., 07-09..07-15
	customer, _ := e.seedClient(t, "CUSTOMER", nil)
	supplier, _ := e.seedClient(t, "SUPPLIER", nil)
	overdue := e.sentInvoice(t, "SALES", customer, "", "50") // 113, due 03-15
	e.createPayment(t, fmt.Sprintf(`{"payment_type":"RECEIVED","payment_date":"2026-04-02","amount":"60","allocations":[{"invoice_id":%q,"amount":"60"}]}`, overdue.ID), http.StatusCreated)
	later := e.sentInvoice(t, "SALES", customer, "", "100") // 226
	e.setDueDate(t, later.ID, "2026-05-01")                 // week 3
	credit := e.sentInvoice(t, "CREDIT_NOTE", customer, "", "5")
	e.setDueDate(t, credit.ID, "2026-04-16") // week 1, -11.30
	bill := e.sentInvoice(t, "PURCHASE", supplier, "", "25") // 56.50
	e.setDueDate(t, bill.ID, "2026-09-01")                   // beyond the horizon

	f := e.forecast(t, asOf)
	require.Equal(t, asOf, f.AsOfDate)
	require.Equal(t, "CAD", f.Currency)
	require.Equal(t, "2026-04-16", f.Weeks[0].StartDate)
	require.Equal(t, "2026-07-15", f.Weeks[12].EndDate)
	status, body := e.do(http.MethodGet, "/reports/cash-flow?start_date="+asOf+"&end_date="+asOf, "")
	require.Equal(t, http.StatusOK, status, string(body))
	var cash accounting.CashFlowReport
	require.NoError(t, json.Unmarshal(body, &cash))
	require.True(t, cash.ClosingCash.Equal(f.OpeningCash), "opening cash is the cash-flow report's closing cash")
	requireAmount(t, "60", f.OpeningCash, "opening cash")

	sum := requireRollsForward(t, f)
	requireAmount(t, "41.7", f.Weeks[0].Receipts, "overdue 53 less the 11.30 credit enter week one")
	requireAmount(t, "226", f.Weeks[2].Receipts, "week three")
	requireAmount(t, "267.7", sum.receipts, "receipts")
	requireAmount(t, "56.5", f.Payables.BeyondHorizon, "bill due beyond the horizon")
	require.True(t, sum.payments.IsZero())
	requireAmount(t, "327.7", f.Weeks[12].ClosingCash, "60 + 267.70")
	require.Empty(t, f.Undated)

	// Expected business: an accepted quote and an approved expense have no reliable payment date.
	quote := e.createQuote(t, customer, "", "100") // 113
	e.quoteAction(t, quote.ID, "send", http.StatusOK)
	e.quoteAction(t, quote.ID, "accept", http.StatusOK)
	expAcct, payAcct := e.seedExpenseAccounts(t)
	expense := e.createExpenseRaw(t, fmt.Sprintf(`{"expense_date":"2026-04-01","merchant":"Staples","amount":"40.00","currency":"CAD",
		"expense_account_id":%q,"payment_account_id":%q,"requires_receipt":false}`, expAcct, payAcct), http.StatusCreated)
	e.expenseAction(t, expense.ID, "submit", "", http.StatusOK)
	e.expenseAction(t, expense.ID, "approve", "", http.StatusOK)
	// A scheduled monthly retainer of 1,130 runs on 04-20, 05-20 and 06-20 and is due 14 days later.
	retainer := e.createRecurring(t, customer, "2026-04-20")

	f = e.forecast(t, asOf)
	sum = requireRollsForward(t, f)
	requireAmount(t, "267.7", sum.receipts, "expected business stays out of booked receipts")
	requireAmount(t, "327.7", f.Weeks[12].ClosingCash, "booked closing cash")
	requireAmount(t, "3390", sum.expectedReceipts, "three dated retainer runs")
	requireAmount(t, "1130", f.Weeks[2].ExpectedReceipts, "run due 05-04")
	requireAmount(t, "1130", f.Weeks[11].ExpectedReceipts, "run due 07-04")
	requireAmount(t, "3717.7", f.Weeks[12].ClosingWithExpected, "327.70 + 3,390")
	undated := undatedKinds(f)
	requireAmount(t, "113", undated["quote"], "accepted quote")
	requireAmount(t, "40", undated["expense"], "approved expense")

	// Converting the quote moves it from undated to the draft invoice's due date, once.
	status, body = e.do(http.MethodPost, "/quotes/"+quote.ID+"/convert", `{"issue_date":"2026-04-10","due_date":"2026-05-10"}`)
	require.Equal(t, http.StatusCreated, status, string(body))
	var converted struct{ Invoice invoiceDoc }
	require.NoError(t, json.Unmarshal(body, &converted))
	f = e.forecast(t, asOf)
	sum = requireRollsForward(t, f)
	_, quoted := undatedKinds(f)["quote"]
	require.False(t, quoted, "a converted quote is no longer undated")
	requireAmount(t, "113", f.Weeks[3].ExpectedReceipts, "draft due 05-10")
	requireAmount(t, "3503", sum.expectedReceipts, "retainer runs and the draft")

	// Sending the draft books it: it leaves expected business and ties to aging.
	e.invoiceAction(t, converted.Invoice.ID, "send", http.StatusOK)
	f = e.forecast(t, asOf)
	sum = requireRollsForward(t, f)
	requireAmount(t, "113", f.Weeks[3].Receipts, "the sent invoice is booked in its due week")
	require.True(t, f.Weeks[3].ExpectedReceipts.IsZero())
	requireAmount(t, "3390", sum.expectedReceipts, "the sent invoice is booked, not expected")
	requireAmount(t, "380.7", sum.receipts, "booked receipts include the sent invoice")

	// Generating a run makes a draft for today's run and advances the schedule: no double count.
	e.generateRecurring(t, retainer.ID, http.StatusOK)
	f = e.forecast(t, asOf)
	sum = requireRollsForward(t, f)
	requireAmount(t, "2260", sum.expectedReceipts, "the 05-20 and 06-20 runs remain")
	requireAmount(t, "1130", f.BeyondHorizon.ExpectedReceipts, "the generated draft is due after the horizon")

	// Posting the expense and settling cash remove them from the forecast inputs.
	e.expenseAction(t, expense.ID, "post", "", http.StatusOK)
	e.createPayment(t, fmt.Sprintf(`{"payment_type":"RECEIVED","payment_date":"2026-04-10","amount":"226","allocations":[{"invoice_id":%q,"amount":"226"}]}`, later.ID), http.StatusCreated)
	f = e.forecast(t, asOf)
	sum = requireRollsForward(t, f)
	require.Empty(t, f.Undated)
	requireAmount(t, "286", f.OpeningCash, "the payment is cash at the cutoff")
	require.True(t, f.Weeks[2].Receipts.IsZero(), "the settled invoice leaves its week")
	requireAmount(t, "440.7", f.Weeks[12].ClosingCash, "settling moves cash between opening and receipts only")

	// Downloads use the same rows.
	status, body = e.do(http.MethodGet, "/reports/cash-forecast?as_of_date="+asOf+"&format=table", "")
	require.Equal(t, http.StatusOK, status, string(body))
	require.Contains(t, string(body), "13-week cash forecast")
	require.Contains(t, string(body), "Beyond horizon")
	status, _ = e.do(http.MethodGet, "/reports/cash-forecast?as_of_date="+asOf+"&format=csv", "")
	require.Equal(t, http.StatusOK, status)
	status, _ = e.do(http.MethodGet, "/reports/cash-forecast?as_of_date=April", "")
	require.Equal(t, http.StatusBadRequest, status)
}

func TestCashForecastRefusesRestrictedSourcesWithoutDisclosure(t *testing.T) {
	e := newLedgerEnv(t)
	restricted := true
	visible, _ := e.seedClient(t, "CUSTOMER", nil)
	hiddenCustomer, matter := e.seedClient(t, "CUSTOMER", &restricted)
	e.sentInvoice(t, "SALES", visible, "", "50")
	quote := e.createQuote(t, hiddenCustomer, matter, "4321")
	e.quoteAction(t, quote.ID, "send", http.StatusOK)
	e.quoteAction(t, quote.ID, "accept", http.StatusOK)

	require.Len(t, e.forecast(t, "2026-04-15").Undated, 1, "the owner sees restricted matters")
	refused := func() {
		t.Helper()
		status, body := e.as("accountant").do(http.MethodGet, "/reports/cash-forecast?as_of_date=2026-04-15", "")
		require.Equal(t, http.StatusForbidden, status, string(body))
		for _, secret := range []string{hiddenCustomer, matter, quote.ID, quote.QuoteNumber, "4882", "4321", visible} {
			require.NotContains(t, string(body), secret)
		}
		status, _ = e.as("accountant").do(http.MethodGet, "/reports/cash-forecast?as_of_date=2026-04-15&format=csv", "")
		require.Equal(t, http.StatusForbidden, status)
	}
	refused()

	// Without the restricted quote the accountant sees the forecast.
	require.NoError(t, e.db.Exec("UPDATE "+e.schema+".quotes SET status='REJECTED' WHERE id=?", quote.ID).Error)
	status, body := e.as("accountant").do(http.MethodGet, "/reports/cash-forecast?as_of_date=2026-04-15", "")
	require.Equal(t, http.StatusOK, status, string(body))
	require.NotContains(t, string(body), hiddenCustomer)

	// A recurring template on a restricted matter also refuses, scheduled or not.
	ri := e.createRecurring(t, hiddenCustomer, "2026-04-20")
	require.NoError(t, e.db.Exec("UPDATE "+e.schema+".recurring_invoices SET matter_id=? WHERE id=?", matter, ri.ID).Error)
	refused()
}

// Recurring runs are forecast at the tax rate generation will use on each run's issue date, and a
// template the scheduler cannot generate is not dated.
func TestCashForecastRecurringTaxFollowsRunDates(t *testing.T) {
	e := newLedgerEnv(t)
	const asOf = "2026-04-15"
	customer, _ := e.seedClient(t, "CUSTOMER", nil)
	status, body := e.do(http.MethodPost, "/tax-codes", `{"code":"TST10","name":"Test tax","kind":"TAXABLE","rate":"10"}`)
	require.Equal(t, http.StatusCreated, status, string(body))
	var code struct{ ID string }
	require.NoError(t, json.Unmarshal(body, &code))
	status, body = e.do(http.MethodPost, "/recurring-invoices", fmt.Sprintf(`{"name":"Retainer","contact_id":%q,"invoice_type":"SALES","frequency":"MONTHLY",
		"start_date":"2026-04-20","payment_terms_days":14,"lines":[{"description":"Fee","quantity":"1","unit_price":"1000.00","tax_code":"TST10"}]}`, customer))
	require.Equal(t, http.StatusCreated, status, string(body))

	// Runs issue 04-20, 05-20 and 06-20 and fall due 14 days later.
	sum := requireRollsForward(t, e.forecast(t, asOf))
	requireAmount(t, "3300", sum.expectedReceipts, "three runs at 10%")

	// The rate rises to 12% from 06-01: only the 06-20 run uses it.
	status, body = e.do(http.MethodPut, "/tax-codes/"+code.ID, `{"rate":"12","rate_effective_from":"2026-06-01"}`)
	require.Equal(t, http.StatusOK, status, string(body))
	f := e.forecast(t, asOf)
	sum = requireRollsForward(t, f)
	requireAmount(t, "3320", sum.expectedReceipts, "1100 + 1100 + 1120")
	requireAmount(t, "1120", f.Weeks[11].ExpectedReceipts, "the 06-20 run, due 07-04")

	// An inactive code stops generation, so the template is undated at its stored rate.
	status, body = e.do(http.MethodPut, "/tax-codes/"+code.ID, `{"is_active":false}`)
	require.Equal(t, http.StatusOK, status, string(body))
	f = e.forecast(t, asOf)
	sum = requireRollsForward(t, f)
	require.True(t, sum.expectedReceipts.IsZero(), "no dated runs")
	requireAmount(t, "1100", undatedKinds(f)["recurring"], "listed undated at the stored 10%")
}

// An invoice sent with an issue date after the cutoff is not open in aging at the cutoff, so it
// stays in expected business instead of disappearing.
func TestCashForecastKeepsInvoicesIssuedAfterTheCutoff(t *testing.T) {
	e := newLedgerEnv(t)
	const asOf = "2026-04-15"
	customer, _ := e.seedClient(t, "CUSTOMER", nil)
	quote := e.createQuote(t, customer, "", "100") // 113
	e.quoteAction(t, quote.ID, "send", http.StatusOK)
	e.quoteAction(t, quote.ID, "accept", http.StatusOK)
	status, body := e.do(http.MethodPost, "/quotes/"+quote.ID+"/convert", `{"issue_date":"2026-04-20","due_date":"2026-05-10"}`)
	require.Equal(t, http.StatusCreated, status, string(body))
	var converted struct{ Invoice invoiceDoc }
	require.NoError(t, json.Unmarshal(body, &converted))

	f := e.forecast(t, asOf)
	requireRollsForward(t, f)
	requireAmount(t, "113", f.Weeks[3].ExpectedReceipts, "the draft, due 05-10")

	e.invoiceAction(t, converted.Invoice.ID, "send", http.StatusOK)
	f = e.forecast(t, asOf)
	sum := requireRollsForward(t, f)
	require.True(t, f.Receivables.Aging.IsZero(), "issued after the cutoff, so not open at it")
	require.True(t, sum.receipts.IsZero())
	requireAmount(t, "113", f.Weeks[3].ExpectedReceipts, "still expected once sent")

	// At a cutoff on or after the issue date it is booked, not expected.
	f = e.forecast(t, "2026-04-20")
	sum = requireRollsForward(t, f)
	requireAmount(t, "113", sum.receipts, "booked")
	require.True(t, sum.expectedReceipts.IsZero(), "not counted twice")
}
