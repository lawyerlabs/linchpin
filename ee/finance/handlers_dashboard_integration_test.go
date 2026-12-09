//go:build ee && integration

package finance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
)

func (e *ledgerEnv) dashboard(t *testing.T, query string) dashboard {
	t.Helper()
	status, body := e.do(http.MethodGet, "/dashboard"+query, "")
	require.Equal(t, http.StatusOK, status, string(body))
	var d dashboard
	require.NoError(t, json.Unmarshal(body, &d))
	return d
}

func TestDashboardTiesToReports(t *testing.T) {
	e := newLedgerEnv(t)
	small, _ := e.seedClient(t, "CUSTOMER", nil)
	large, _ := e.seedClient(t, "CUSTOMER", nil)
	supplier, _ := e.seedClient(t, "SUPPLIER", nil)
	invoice := e.sentInvoice(t, "SALES", small, "", "50") // 100 + HST, 2026-03-01
	e.sentInvoice(t, "CREDIT_NOTE", small, "", "10")      // -20 + HST
	e.sentInvoice(t, "SALES", large, "", "100")           // 200 + HST
	e.sentInvoice(t, "PURCHASE", supplier, "", "25")      // 50 + HST
	e.createPayment(t, fmt.Sprintf(`{"payment_type":"RECEIVED","payment_date":"2026-04-02","amount":"60","allocations":[{"invoice_id":%q,"amount":"60"}]}`, invoice.ID), http.StatusCreated)

	d := e.dashboard(t, "?as_of_date=2026-04-15")
	require.Equal(t, "2026-04-15", d.AsOfDate)
	require.Equal(t, "2025-05-01", d.StartDate)
	require.Equal(t, "CAD", d.Currency)
	require.Empty(t, d.Restricted)
	require.Len(t, d.Months, 12)
	for i, month := range d.Months {
		require.Equal(t, i == 11, month.Partial, month.Month)
	}
	last := d.Months[11]
	require.Equal(t, "2026-04", last.Month)
	require.Equal(t, "2026-04-15", last.EndDate)
	require.Equal(t, "2026-02-28", d.Months[9].EndDate)

	// Each month ties to the income statement and cash flow for the same dates.
	for _, month := range d.Months {
		query := "?start_date=" + month.StartDate + "&end_date=" + month.EndDate
		status, body := e.do(http.MethodGet, "/reports/income-statement"+query, "")
		require.Equal(t, http.StatusOK, status, string(body))
		var income accounting.IncomeStatement
		require.NoError(t, json.Unmarshal(body, &income))
		require.True(t, income.TotalRevenue.Equal(*month.Revenue), month.Month)
		require.True(t, income.TotalExpenses.Equal(*month.Expenses), month.Month)
		require.True(t, income.NetIncome.Equal(*month.NetIncome), month.Month)
		status, body = e.do(http.MethodGet, "/reports/cash-flow"+query, "")
		require.Equal(t, http.StatusOK, status, string(body))
		var cash accounting.CashFlowReport
		require.NoError(t, json.Unmarshal(body, &cash))
		require.True(t, cash.NetChange.Equal(*month.NetCash), month.Month)
	}
	march := d.Months[10]
	require.Equal(t, "280", march.Revenue.String(), "sales net of the credit note")
	require.Equal(t, "50", march.Expenses.String())
	require.Equal(t, "60", last.NetCash.String())

	aged := func(endpoint string) accounting.AgingReport {
		status, body := e.do(http.MethodGet, "/reports/"+endpoint+"?as_of_date=2026-04-15", "")
		require.Equal(t, http.StatusOK, status, string(body))
		var report accounting.AgingReport
		require.NoError(t, json.Unmarshal(body, &report))
		return report
	}
	receivables, payables := aged("aged-receivables"), aged("aged-payables")
	require.Equal(t, "60", d.Cards.Cash.String())
	require.True(t, receivables.Totals.Total.Equal(*d.Cards.Receivables))
	require.Equal(t, "256.4", d.Cards.Receivables.String(), "53 + 226 - 22.6")
	require.True(t, receivables.Totals.Total.Sub(receivables.Totals.Current).Equal(*d.Cards.OverdueReceivables))
	require.True(t, payables.Totals.Total.Equal(*d.Cards.Payables))
	require.True(t, last.NetIncome.Equal(*d.Cards.NetIncomeMTD))

	require.Len(t, d.TopCustomers, 2)
	require.Equal(t, large, d.TopCustomers[0].ContactID)
	require.Equal(t, "200", d.TopCustomers[0].Sales.String())
	require.Equal(t, small, d.TopCustomers[1].ContactID)
	require.Equal(t, "80", d.TopCustomers[1].Sales.String(), "credit note nets against the customer's sales")

	require.Len(t, d.RecentActivity, 5)
	require.Equal(t, "2026-04-02", d.RecentActivity[0].EntryDate)
	require.True(t, slices.IsSortedFunc(d.RecentActivity, func(a, b accounting.Activity) int {
		if a.EntryDate != b.EntryDate {
			return -cmpString(a.EntryDate, b.EntryDate)
		}
		return -cmpString(a.EntryNumber, b.EntryNumber)
	}))

	// An earlier cutoff moves every section together: March becomes the partial month.
	early := e.dashboard(t, "?as_of_date=2026-03-15")
	require.True(t, early.Months[11].Partial)
	require.Equal(t, "2026-03", early.Months[11].Month)
	require.True(t, early.Cards.Cash.IsZero())
	require.Len(t, early.RecentActivity, 4)
}

func cmpString(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func TestDashboardEmptyBooksAndRecentActivityLimit(t *testing.T) {
	e := newLedgerEnv(t)
	d := e.dashboard(t, "?as_of_date=2026-04-30")
	require.Len(t, d.Months, 12)
	require.False(t, d.Months[11].Partial, "the cutoff is the month's last day")
	for _, month := range d.Months {
		require.True(t, month.Revenue.IsZero() && month.Expenses.IsZero() && month.NetCash.IsZero(), month.Month)
	}
	require.True(t, d.Cards.Cash.IsZero() && d.Cards.Receivables.IsZero() && d.Cards.Payables.IsZero())
	status, body := e.do(http.MethodGet, "/dashboard?as_of_date=2026-04-30", "")
	require.Equal(t, http.StatusOK, status)
	require.Contains(t, string(body), `"top_customers":[]`)
	require.Contains(t, string(body), `"recent_activity":[]`)

	for range 12 {
		id := e.createEntry("2026-04-01", "10")
		status, body := e.do(http.MethodPost, "/journal-entries/"+id+"/post", `{"reason":"test"}`)
		require.Equal(t, http.StatusOK, status, string(body))
	}
	d = e.dashboard(t, "?as_of_date=2026-04-30")
	require.Len(t, d.RecentActivity, 10)
	// Same date, so entry number decides: newest first.
	require.Equal(t, "JE-00012", d.RecentActivity[0].EntryNumber)
	require.Equal(t, "JE-00003", d.RecentActivity[9].EntryNumber)
	require.Equal(t, "120", d.Months[11].Revenue.String())

	status, _ = e.do(http.MethodGet, "/dashboard?as_of_date=April", "")
	require.Equal(t, http.StatusBadRequest, status)
}

// A restricted invoice withholds only the sections it reaches; the rest of the dashboard still loads.
func TestDashboardHidesOnlyRestrictedSections(t *testing.T) {
	e := newLedgerEnv(t)
	restricted := true
	visible, _ := e.seedClient(t, "CUSTOMER", nil)
	supplier, _ := e.seedClient(t, "SUPPLIER", nil)
	hiddenCustomer, matter := e.seedClient(t, "CUSTOMER", &restricted)
	e.sentInvoice(t, "SALES", visible, "", "50")
	e.sentInvoice(t, "PURCHASE", supplier, "", "25")
	hidden := e.sentInvoice(t, "SALES", hiddenCustomer, matter, "4321")

	owner := e.dashboard(t, "?as_of_date=2026-04-15")
	require.Empty(t, owner.Restricted, "the owner sees restricted matters")
	require.Len(t, owner.TopCustomers, 2)

	status, body := e.as("accountant").do(http.MethodGet, "/dashboard?as_of_date=2026-04-15", "")
	require.Equal(t, http.StatusOK, status, string(body))
	for _, secret := range []string{hiddenCustomer, matter, hidden.ID, hidden.InvoiceNumber, "8642", "9765", visible} {
		require.NotContains(t, string(body), secret)
	}
	var d dashboard
	require.NoError(t, json.Unmarshal(body, &d))
	require.Equal(t, []string{sectionIncome, sectionReceivables, sectionTopCustomers, sectionRecentActivity}, d.Restricted)
	require.Nil(t, d.Cards.Receivables)
	require.Nil(t, d.Cards.OverdueReceivables)
	require.Nil(t, d.Cards.NetIncomeMTD)
	require.Nil(t, d.TopCustomers)
	require.Nil(t, d.RecentActivity)
	require.Len(t, d.Months, 12)
	for _, month := range d.Months {
		require.Nil(t, month.Revenue, month.Month)
		require.Nil(t, month.Expenses, month.Month)
		require.Nil(t, month.NetIncome, month.Month)
		require.NotNil(t, month.NetCash, month.Month)
	}
	// Sections the restricted invoice doesn't reach match the owner's.
	require.True(t, owner.Cards.Cash.Equal(*d.Cards.Cash))
	require.Equal(t, owner.Cards.Payables.String(), d.Cards.Payables.String())
	require.False(t, d.Cards.Payables.IsZero())

	// A hidden entry dated after the cutoff contributes nothing, so nothing is withheld.
	require.NoError(t, e.db.Exec("UPDATE "+e.schema+".journal_entries SET entry_date='2026-05-01' WHERE id=?", *hidden.JournalEntryID).Error)
	require.NoError(t, e.db.Exec("UPDATE "+e.schema+".invoices SET issue_date='2026-05-01' WHERE id=?", hidden.ID).Error)
	status, body = e.as("accountant").do(http.MethodGet, "/dashboard?as_of_date=2026-04-15", "")
	require.Equal(t, http.StatusOK, status, string(body))
	require.NotContains(t, string(body), hiddenCustomer)
	require.Contains(t, string(body), `"restricted":[]`)
}

// A hidden entry older than the charted months, on non-cash accounts, reaches only the activity list.
func TestDashboardActivityHidesOnlyActivity(t *testing.T) {
	e := newLedgerEnv(t)
	restricted := true
	_, matter := e.seedClient(t, "CUSTOMER", &restricted)
	expense := e.account("5000", "EXPENSE")
	status, body := e.do(http.MethodPost, "/journal-entries", fmt.Sprintf(`{"entry_date":"2024-01-10","description":"Confidential settlement","lines":[
		{"account_id":%q,"debit_amount":"77","credit_amount":"0"},
		{"account_id":%q,"debit_amount":"0","credit_amount":"77"}]}`, expense, e.rev))
	require.Equal(t, http.StatusCreated, status, string(body))
	var entry struct{ ID string }
	require.NoError(t, json.Unmarshal(body, &entry))
	status, body = e.do(http.MethodPost, "/journal-entries/"+entry.ID+"/post", `{"reason":"test"}`)
	require.Equal(t, http.StatusOK, status, string(body))
	require.NoError(t, e.db.Exec("INSERT INTO "+e.schema+".finance_journal_evidence (tenant_id,matter_id,journal_entry_id,document_id,linked_by) VALUES (?,?,?,gen_random_uuid(),?)", e.tenant.ID, matter, entry.ID, e.user).Error)

	status, body = e.as("accountant").do(http.MethodGet, "/dashboard?as_of_date=2026-04-15", "")
	require.Equal(t, http.StatusOK, status, string(body))
	require.NotContains(t, string(body), "Confidential")
	require.NotContains(t, string(body), "77")
	var d dashboard
	require.NoError(t, json.Unmarshal(body, &d))
	require.Equal(t, []string{sectionRecentActivity}, d.Restricted)
	require.Nil(t, d.RecentActivity)
	require.NotNil(t, d.Cards.Cash)
	require.NotNil(t, d.Cards.NetIncomeMTD)
	require.NotNil(t, d.TopCustomers)
	require.Len(t, e.dashboard(t, "?as_of_date=2026-04-15").RecentActivity, 1)
}
