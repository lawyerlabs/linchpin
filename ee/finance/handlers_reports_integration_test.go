//go:build ee && integration

package finance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// --- balance sheet ---

func TestBalanceSheetHappyPath(t *testing.T) {
	e := newLedgerEnv(t)
	id := e.createEntry("2026-03-01", "200.00")
	status, body := e.do(http.MethodPost, "/journal-entries/"+id+"/post", `{"reason":"test"}`)
	require.Equal(t, http.StatusOK, status, string(body))

	status, body = e.do(http.MethodGet, "/reports/balance-sheet?as_of_date=2026-12-31", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var bs struct {
		TotalAssets decimal.Decimal `json:"total_assets"`
		IsBalanced  bool            `json:"is_balanced"`
	}
	require.NoError(t, json.Unmarshal(body, &bs))
	assert.True(t, bs.IsBalanced)
	assert.True(t, bs.TotalAssets.GreaterThan(decimal.Zero), "debit to asset account appears")
}

func TestBalanceSheetDefaultsToToday(t *testing.T) {
	e := newLedgerEnv(t)
	status, body := e.do(http.MethodGet, "/reports/balance-sheet", "")
	require.Equal(t, http.StatusOK, status, string(body))
}

func TestBalanceSheetBadDate(t *testing.T) {
	e := newLedgerEnv(t)
	status, _ := e.do(http.MethodGet, "/reports/balance-sheet?as_of_date=not-a-date", "")
	require.Equal(t, http.StatusBadRequest, status)
}

func TestBalanceSheetViewerAllowed(t *testing.T) {
	e := newLedgerEnv(t)
	status, body := e.as("viewer").do(http.MethodGet, "/reports/balance-sheet?as_of_date=2026-12-31", "")
	// viewer role has PermViewReports; fakeHost does not enforce permissions but the domain
	// must not refuse. Confirm 200.
	require.Equal(t, http.StatusOK, status, string(body))
}

func TestBalanceSheetHiddenMatterRefused(t *testing.T) {
	e := newLedgerEnv(t)
	restricted := true
	contact, matter := e.seedClient(t, "CUSTOMER", &restricted)
	inv := e.createInvoice(t, "SALES", contact, matter, "500")
	e.invoiceAction(t, inv.ID, "send", http.StatusOK)

	// viewer cannot see the matter — scopeFor excludes it, restrictedExpr fires → ErrReportAccess
	viewer := e.as("viewer")
	// grant viewer access to the tenant but NOT to the restricted matter
	status, body := viewer.do(http.MethodGet, "/reports/balance-sheet?as_of_date=2026-12-31", "")
	assert.Equal(t, http.StatusForbidden, status, string(body))
}

// --- income statement ---

func TestIncomeStatementHappyPath(t *testing.T) {
	e := newLedgerEnv(t)
	id := e.createEntry("2026-05-01", "300.00")
	status, body := e.do(http.MethodPost, "/journal-entries/"+id+"/post", `{"reason":"test"}`)
	require.Equal(t, http.StatusOK, status, string(body))

	status, body = e.do(http.MethodGet, "/reports/income-statement?start_date=2026-01-01&end_date=2026-12-31", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var is struct {
		TotalRevenue decimal.Decimal `json:"total_revenue"`
		NetIncome    decimal.Decimal `json:"net_income"`
	}
	require.NoError(t, json.Unmarshal(body, &is))
	assert.True(t, is.TotalRevenue.GreaterThan(decimal.Zero), "credit to revenue appears")
}

func TestIncomeStatementBadDates(t *testing.T) {
	e := newLedgerEnv(t)
	cases := []struct{ qs string }{
		{""},
		{"?start_date=2026-01-01"},
		{"?end_date=2026-12-31"},
		{"?start_date=bad&end_date=2026-12-31"},
		{"?start_date=2026-12-31&end_date=2026-01-01"}, // end before start
	}
	for _, tc := range cases {
		status, _ := e.do(http.MethodGet, "/reports/income-statement"+tc.qs, "")
		assert.Equal(t, http.StatusBadRequest, status, "qs=%q", tc.qs)
	}
}

func TestIncomeStatementViewerAllowed(t *testing.T) {
	e := newLedgerEnv(t)
	status, body := e.as("viewer").do(http.MethodGet, "/reports/income-statement?start_date=2026-01-01&end_date=2026-12-31", "")
	require.Equal(t, http.StatusOK, status, string(body))
}

func TestIncomeStatementHiddenMatterRefused(t *testing.T) {
	e := newLedgerEnv(t)
	restricted := true
	contact, matter := e.seedClient(t, "CUSTOMER", &restricted)
	inv := e.createInvoice(t, "SALES", contact, matter, "400")
	e.invoiceAction(t, inv.ID, "send", http.StatusOK)

	viewer := e.as("viewer")
	status, body := viewer.do(http.MethodGet, "/reports/income-statement?start_date=2026-01-01&end_date=2026-12-31", "")
	assert.Equal(t, http.StatusForbidden, status, string(body))
}

// --- general ledger ---

func TestGeneralLedgerHappyPath(t *testing.T) {
	e := newLedgerEnv(t)
	id := e.createEntry("2026-07-15", "100.00")
	status, body := e.do(http.MethodPost, "/journal-entries/"+id+"/post", `{"reason":"test"}`)
	require.Equal(t, http.StatusOK, status, string(body))

	status, body = e.do(http.MethodGet, "/reports/general-ledger?start_date=2026-01-01&end_date=2026-12-31", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var entries []struct {
		ID    string `json:"id"`
		Lines []struct {
			AccountID string `json:"account_id"`
		} `json:"lines"`
	}
	require.NoError(t, json.Unmarshal(body, &entries))
	assert.Len(t, entries, 1)
	assert.Equal(t, id, entries[0].ID)
	assert.Len(t, entries[0].Lines, 2)
}

func TestGeneralLedgerFilterByAccount(t *testing.T) {
	e := newLedgerEnv(t)
	id := e.createEntry("2026-07-15", "100.00")
	status, body := e.do(http.MethodPost, "/journal-entries/"+id+"/post", `{"reason":"test"}`)
	require.Equal(t, http.StatusOK, status, string(body))

	// Filter to cash account only — should still find the entry.
	status, body = e.do(http.MethodGet, fmt.Sprintf("/reports/general-ledger?start_date=2026-01-01&end_date=2026-12-31&account_id=%s", e.cash), "")
	require.Equal(t, http.StatusOK, status, string(body))
	var entries []struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(body, &entries))
	assert.Len(t, entries, 1)
	assert.Equal(t, id, entries[0].ID)

	// Filter to an unrelated account — no entries.
	other := e.account("5000", "EXPENSE")
	status, body = e.do(http.MethodGet, fmt.Sprintf("/reports/general-ledger?start_date=2026-01-01&end_date=2026-12-31&account_id=%s", other), "")
	require.Equal(t, http.StatusOK, status, string(body))
	var empty []struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(body, &empty))
	assert.Empty(t, empty)
}

func TestGeneralLedgerEmptyRangeReturnsArray(t *testing.T) {
	e := newLedgerEnv(t)
	status, body := e.do(http.MethodGet, "/reports/general-ledger?start_date=2020-01-01&end_date=2020-12-31", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var empty []struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(body, &empty))
	assert.Empty(t, empty)
}

func TestGeneralLedgerBadDates(t *testing.T) {
	e := newLedgerEnv(t)
	cases := []struct{ qs string }{
		{""},
		{"?start_date=2026-01-01"},
		{"?end_date=2026-12-31"},
		{"?start_date=bad&end_date=2026-12-31"},
		{"?start_date=2026-12-31&end_date=2026-01-01"},
	}
	for _, tc := range cases {
		status, _ := e.do(http.MethodGet, "/reports/general-ledger"+tc.qs, "")
		assert.Equal(t, http.StatusBadRequest, status, "qs=%q", tc.qs)
	}
}

func TestGeneralLedgerViewerAllowed(t *testing.T) {
	e := newLedgerEnv(t)
	status, body := e.as("viewer").do(http.MethodGet, "/reports/general-ledger?start_date=2026-01-01&end_date=2026-12-31", "")
	require.Equal(t, http.StatusOK, status, string(body))
}

// --- ledger-checks ---

func TestLedgerChecksConsistent(t *testing.T) {
	e := newLedgerEnv(t)
	// Fresh tenant has no invoices or payments; should be consistent with zero balances.
	status, body := e.do(http.MethodGet, "/ledger-checks", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var report struct {
		Consistent  bool                             `json:"consistent"`
		Receivables struct{ Ledger decimal.Decimal } `json:"receivables"`
		Payables    struct{ Ledger decimal.Decimal } `json:"payables"`
		Findings    []any                            `json:"findings"`
	}
	require.NoError(t, json.Unmarshal(body, &report))
	assert.True(t, report.Consistent)
	assert.Nil(t, report.Findings)
}

func TestLedgerChecksFindsUnpostedDocument(t *testing.T) {
	e := newLedgerEnv(t)
	contact, _ := e.seedClient(t, "CUSTOMER", nil)

	// Insert an invoice directly in SENT status with no journal_entry_id (simulates a legacy import).
	require.NoError(t, e.db.Exec(fmt.Sprintf(
		`INSERT INTO %s.invoices (id, tenant_id, invoice_number, invoice_type, contact_id, issue_date, due_date, currency, subtotal, tax_amount, total, base_subtotal, base_tax_amount, base_total, amount_paid, status, created_by)
		 VALUES (gen_random_uuid(), ?, 'LEGACY-1', 'SALES', ?, '2025-01-10', '2025-02-09', 'CAD', 100, 13, 113, 100, 13, 113, 0, 'SENT', ?)`,
		e.schema), e.tenant.ID, contact, e.user).Error)

	status, body := e.do(http.MethodGet, "/ledger-checks", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var report struct {
		Consistent bool `json:"consistent"`
		Findings   []struct {
			Code  string `json:"code"`
			Count int    `json:"count"`
		} `json:"findings"`
	}
	require.NoError(t, json.Unmarshal(body, &report))
	assert.False(t, report.Consistent)
	require.Len(t, report.Findings, 1)
	assert.Equal(t, "UNPOSTED_DOCUMENTS", report.Findings[0].Code)
	assert.Equal(t, 1, report.Findings[0].Count)
}

func TestLedgerChecksViewerAllowed(t *testing.T) {
	e := newLedgerEnv(t)
	status, body := e.as("viewer").do(http.MethodGet, "/ledger-checks", "")
	require.Equal(t, http.StatusOK, status, string(body))
}

func TestLedgerChecksHiddenMatterRefused(t *testing.T) {
	e := newLedgerEnv(t)
	restricted := true
	contact, matter := e.seedClient(t, "CUSTOMER", &restricted)
	inv := e.createInvoice(t, "SALES", contact, matter, "300")
	e.invoiceAction(t, inv.ID, "send", http.StatusOK)

	// The posted invoice's journal entry touches a restricted matter.
	// The trial balance used by ledger-checks returns ErrReportAccess for a viewer.
	viewer := e.as("viewer")
	status, body := viewer.do(http.MethodGet, "/ledger-checks", "")
	assert.Equal(t, http.StatusForbidden, status, string(body))
}

func TestGeneralLedgerHiddenMatterRefused(t *testing.T) {
	e := newLedgerEnv(t)
	restricted := true
	contact, matter := e.seedClient(t, "CUSTOMER", &restricted)
	inv := e.createInvoice(t, "SALES", contact, matter, "400")
	e.invoiceAction(t, inv.ID, "send", http.StatusOK)

	// The ledger must refuse rather than silently omit the restricted entry.
	status, body := e.as("viewer").do(http.MethodGet, "/reports/general-ledger?start_date=2000-01-01&end_date=2100-12-31", "")
	assert.Equal(t, http.StatusForbidden, status, string(body))
}
