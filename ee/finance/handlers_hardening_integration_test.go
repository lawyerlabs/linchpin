//go:build ee && integration

package finance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

func (e *ledgerEnv) post(t *testing.T, body string) {
	t.Helper()
	status, out := e.do(http.MethodPost, "/journal-entries", body)
	require.Equal(t, http.StatusCreated, status, string(out))
	var entry struct{ ID string }
	require.NoError(t, json.Unmarshal(out, &entry))
	status, out = e.do(http.MethodPost, "/journal-entries/"+entry.ID+"/post", `{"reason":"test"}`)
	require.Equal(t, http.StatusOK, status, string(out))
}

func TestYearEndClosingKeepsEquity(t *testing.T) {
	e := newLedgerEnv(t)
	retained := e.account("3900", "EQUITY")
	e.post(t, e.entryJSON("2026-06-30", "100"))
	// Hand-posted closing entry: revenue into retained earnings.
	e.post(t, fmt.Sprintf(`{"entry_date":"2026-12-31","description":"year-end close","lines":[
		{"account_id":%q,"debit_amount":"100","credit_amount":"0"},
		{"account_id":%q,"debit_amount":"0","credit_amount":"100"}]}`, e.rev, retained))
	e.post(t, e.entryJSON("2027-01-15", "25"))

	for asOf, want := range map[string]string{"2026-12-30": "100", "2026-12-31": "100", "2027-01-31": "125"} {
		status, body := e.do(http.MethodGet, "/reports/balance-sheet?as_of_date="+asOf, "")
		require.Equal(t, http.StatusOK, status, string(body))
		var bs struct {
			TotalAssets decimal.Decimal `json:"total_assets"`
			TotalEquity decimal.Decimal `json:"total_equity"`
			IsBalanced  bool            `json:"is_balanced"`
		}
		require.NoError(t, json.Unmarshal(body, &bs))
		require.Equal(t, want, bs.TotalEquity.String(), asOf)
		require.Equal(t, want, bs.TotalAssets.String(), asOf)
		require.True(t, bs.IsBalanced, asOf)
	}
}

func TestConcurrentDefaultBankAccountLeavesOneDefault(t *testing.T) {
	e := newLedgerEnv(t)
	a := e.createBankAcct(t, "A", "A-1", "CAD", nil)
	b := e.createBankAcct(t, "B", "B-1", "CAD", nil)
	start := make(chan struct{})
	done := make(chan int, 2)
	for _, id := range []string{a.ID, b.ID} {
		go func() {
			<-start
			status, _ := e.do(http.MethodPut, "/bank-accounts/"+id, `{"is_default":true}`)
			done <- status
		}()
	}
	close(start)
	require.Equal(t, []int{http.StatusOK, http.StatusOK}, []int{<-done, <-done})
	var defaults int
	require.NoError(t, e.db.Raw("SELECT count(*) FROM "+e.schema+".bank_accounts WHERE tenant_id = ? AND is_default", e.tenant.ID).Scan(&defaults).Error)
	require.Equal(t, 1, defaults)
}

func TestQuoteConvertRetryAfterContentionLinksOneInvoice(t *testing.T) {
	e := newLedgerEnv(t)
	restricted := false
	contactID, matterID := e.seedClient(t, "CUSTOMER", &restricted)
	q := e.createQuote(t, contactID, matterID, "300")
	e.quoteAction(t, q.ID, "send", http.StatusOK)
	e.quoteAction(t, q.ID, "accept", http.StatusOK)

	// Two converts race a plain invoice on the same matter: quote, matter and numbering locks
	// are taken in one order on every path, so nothing deadlocks.
	start := make(chan struct{})
	done := make(chan int, 2)
	other := make(chan int, 1)
	for range 2 {
		go func() {
			<-start
			status, _ := e.do(http.MethodPost, "/quotes/"+q.ID+"/convert", "")
			done <- status
		}()
	}
	go func() {
		<-start
		status, _ := e.do(http.MethodPost, "/invoices", fmt.Sprintf(`{"invoice_type":"SALES","contact_id":%q,"matter_id":%q,"issue_date":"2026-03-01","due_date":"2026-03-31",`+
			`"lines":[{"description":"Other","quantity":"1","unit_price":"10","tax_code":"HST13"}]}`, contactID, matterID))
		other <- status
	}()
	close(start)
	require.ElementsMatch(t, []int{http.StatusCreated, http.StatusConflict}, []int{<-done, <-done})
	require.Equal(t, http.StatusCreated, <-other)
	// The losing client retries; the quote stays linked to the first invoice.
	status, body := e.do(http.MethodPost, "/quotes/"+q.ID+"/convert", "")
	require.Equal(t, http.StatusConflict, status, string(body))

	var invoices []string
	require.NoError(t, e.db.Raw("SELECT id FROM "+e.schema+".invoices WHERE tenant_id = ? AND contact_id = ? AND total > 300", e.tenant.ID, contactID).Scan(&invoices).Error)
	require.Len(t, invoices, 1)
	var linked string
	require.NoError(t, e.db.Raw("SELECT converted_to_invoice_id FROM "+e.schema+".quotes WHERE id = ? AND status = 'CONVERTED'", q.ID).Scan(&linked).Error)
	require.Equal(t, invoices[0], linked)
}
