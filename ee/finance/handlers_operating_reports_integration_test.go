//go:build ee && integration

package finance

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/reportfile"
)

func TestOperatingReportsAsOfSettlementsAndReversals(t *testing.T) {
	e := newLedgerEnv(t)
	customer, _ := e.seedClient(t, "CUSTOMER", nil)
	supplier, _ := e.seedClient(t, "SUPPLIER", nil)
	invoice := e.sentInvoice(t, "SALES", customer, "", "50")
	e.sentInvoice(t, "PURCHASE", supplier, "", "25")
	payment := e.createPayment(t, fmt.Sprintf(`{"payment_type":"RECEIVED","payment_date":"2026-04-02","amount":"60","allocations":[{"invoice_id":%q,"amount":"60"}]}`, invoice.ID), http.StatusCreated)
	status, body := e.do("POST", "/payments/"+payment.ID+"/reverse", `{"reason":"Returned payment","payment_date":"2026-04-20"}`)
	require.Equal(t, http.StatusCreated, status, string(body))

	for _, tc := range []struct{ endpoint, day, total, bucket string }{
		{"aged-receivables", "2026-03-15", "113", "current"},
		{"aged-receivables", "2026-03-31", "113", "days_1_30"},
		{"aged-receivables", "2026-04-15", "53", "days_31_60"},
		{"aged-receivables", "2026-04-20", "113", "days_31_60"},
		{"aged-payables", "2026-06-14", "56.5", "days_over_90"},
	} {
		t.Run(tc.endpoint+"/"+tc.day, func(t *testing.T) {
			status, body := e.do("GET", "/reports/"+tc.endpoint+"?as_of_date="+tc.day, "")
			require.Equal(t, http.StatusOK, status, string(body))
			var report struct {
				Currency string
				Totals   map[string]string
			}
			require.NoError(t, json.Unmarshal(body, &report))
			require.Equal(t, "CAD", report.Currency)
			require.Equal(t, tc.total, report.Totals["total"])
			require.Equal(t, tc.total, report.Totals[tc.bucket])
		})
	}

	status, body = e.do("GET", "/reports/cash-flow?start_date=2026-04-10&end_date=2026-04-20", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var cash accounting.CashFlowReport
	require.NoError(t, json.Unmarshal(body, &cash))
	require.Equal(t, "60", cash.OpeningCash.String())
	require.Equal(t, "0", cash.ClosingCash.String())
	require.Equal(t, "-60", cash.NetChange.String())
	require.Len(t, cash.Rows, 1)
	require.Equal(t, "60", cash.Rows[0].Outflow.String())
}

func TestOperatingReportVisibilityAndDownloadParity(t *testing.T) {
	e := newLedgerEnv(t)
	restricted := true
	customer, matter := e.seedClient(t, "CUSTOMER", &restricted)
	inv := e.sentInvoice(t, "SALES", customer, matter, "50")
	e.createPayment(t, fmt.Sprintf(`{"payment_type":"RECEIVED","payment_date":"2026-03-20","amount":"30","allocations":[{"invoice_id":%q,"amount":"30"}]}`, inv.ID), http.StatusCreated)
	accountant := e.as("accountant")
	for _, path := range []string{
		"/reports/aged-receivables?as_of_date=2026-03-31",
		"/reports/cash-flow?start_date=2026-03-01&end_date=2026-03-31",
	} {
		for _, format := range []string{"json", "table", "csv", "pdf", "xlsx"} {
			status, body := accountant.do("GET", path+"&format="+format, "")
			require.Equal(t, http.StatusForbidden, status, string(body))
			require.NotContains(t, string(body), customer)
		}
	}
	for _, path := range []string{
		"/reports/aged-receivables?as_of_date=2026-03-31",
		"/reports/aged-payables?as_of_date=2026-03-31",
		"/reports/trial-balance?as_of_date=2026-03-31",
		"/reports/balance-sheet?as_of_date=2026-03-31",
		"/reports/income-statement?start_date=2026-03-01&end_date=2026-03-31",
		"/reports/general-ledger?start_date=2026-03-01&end_date=2026-03-31",
		"/reports/cash-flow?start_date=2026-03-01&end_date=2026-03-31",
	} {
		t.Run(path, func(t *testing.T) {
			status, body := e.do("GET", path+"&format=table", "")
			require.Equal(t, http.StatusOK, status, string(body))
			var table reportfile.Table
			require.NoError(t, json.Unmarshal(body, &table))
			require.NotEmpty(t, table.Columns)
			require.Equal(t, "CAD", table.Currency)

			status, body = e.do("GET", path+"&format=csv", "")
			require.Equal(t, http.StatusOK, status, string(body))
			csvRows, err := csv.NewReader(bytes.NewReader(body)).ReadAll()
			require.NoError(t, err)
			require.Equal(t, table.Columns, csvRows[1])
			require.Equal(t, table.Rows, csvRows[2:])

			status, body = e.do("GET", path+"&format=pdf", "")
			require.Equal(t, http.StatusOK, status, string(body))
			require.True(t, bytes.HasPrefix(body, []byte("%PDF-")))

			status, body = e.do("GET", path+"&format=xlsx", "")
			require.Equal(t, http.StatusOK, status, string(body))
			workbook, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
			require.NoError(t, err)
			cells, err := workbook.Open("xl/worksheets/sheet1.xml")
			require.NoError(t, err)
			require.NoError(t, cells.Close())
		})
	}
}

func TestOperatingReportsProtectSharedSettlementsAndHistoricalVoids(t *testing.T) {
	e := newLedgerEnv(t)
	customer, _ := e.seedClient(t, "CUSTOMER", nil)

	sent := e.sentInvoice(t, "SALES", customer, "", "50")
	e.invoiceAction(t, sent.ID, "void", http.StatusOK)
	// Imported accounting reversals can carry a later effective date than the original.
	require.NoError(t, e.db.Exec("UPDATE "+e.schema+".journal_entries SET entry_date='2026-04-01' WHERE source_type='VOID' AND source_id=?", *sent.JournalEntryID).Error)
	age := func(day string, caller *ledgerEnv) (int, string) {
		status, body := caller.do("GET", "/reports/aged-receivables?as_of_date="+day, "")
		return status, string(body)
	}
	status, body := age("2026-03-31", e)
	require.Equal(t, http.StatusOK, status, body)
	require.Contains(t, body, `"total":"113"`)
	status, body = age("2026-04-01", e)
	require.Equal(t, http.StatusOK, status, body)
	require.Contains(t, body, `"total":"0"`)

	restricted := true
	customer, matter := e.seedClient(t, "CUSTOMER", &restricted)
	visible := e.sentInvoice(t, "SALES", customer, "", "50")
	hidden := e.sentInvoice(t, "SALES", customer, matter, "50")
	e.createPayment(t, fmt.Sprintf(`{"payment_type":"RECEIVED","payment_date":"2026-04-02","amount":"123","allocations":[{"invoice_id":%q,"amount":"113"},{"invoice_id":%q,"amount":"10"}]}`, hidden.ID, visible.ID), http.StatusCreated)
	require.Equal(t, "PAID", e.getInvoice(t, hidden.ID).Status)
	status, body = age("2026-04-03", e.as("accountant"))
	require.Equal(t, http.StatusForbidden, status, body)
	require.NotContains(t, body, hidden.ID)

	credit := e.sentInvoice(t, "CREDIT_NOTE", customer, matter, "25")
	require.NoError(t, e.db.Exec("INSERT INTO "+e.schema+".credit_note_applications (tenant_id,credit_note_id,invoice_id,amount,applied_at) VALUES (?,?,?,56.50,'2026-04-02')", e.tenant.ID, credit.ID, visible.ID).Error)
	require.NoError(t, e.db.Exec("DELETE FROM "+e.schema+".payment_allocations WHERE invoice_id IN (?,?)", visible.ID, hidden.ID).Error)
	// The payment source contributes nothing and the remaining hidden invoice
	// is moved out of the reporting window. The credit itself is fully applied.
	require.NoError(t, e.db.Exec("UPDATE "+e.schema+".invoices SET issue_date='2026-12-01' WHERE id=?", hidden.ID).Error)
	status, body = age("2026-04-03", e.as("accountant"))
	require.Equal(t, http.StatusForbidden, status, body)
	require.NotContains(t, body, credit.ID)
}

func TestCashFlowIgnoresReceivablesBankLink(t *testing.T) {
	e := newLedgerEnv(t)
	customer, _ := e.seedClient(t, "CUSTOMER", nil)
	e.sentInvoice(t, "SALES", customer, "", "50")
	require.NoError(t, e.db.Exec("INSERT INTO "+e.schema+".bank_accounts (tenant_id,name,account_number,currency,gl_account_id) SELECT tenant_id,'Incorrect legacy link','1','CAD',id FROM "+e.schema+".accounts WHERE tenant_id=? AND code='1200'", e.tenant.ID).Error)
	status, body := e.do("GET", "/reports/cash-flow?start_date=2026-03-01&end_date=2026-03-31", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var cash accounting.CashFlowReport
	require.NoError(t, json.Unmarshal(body, &cash))
	require.Empty(t, cash.Rows)
	require.True(t, cash.ClosingCash.IsZero())
}

func TestCashFlowIncludesCustomPaymentCashAndRemittance(t *testing.T) {
	e := newLedgerEnv(t)
	received := e.createPayment(t, fmt.Sprintf(
		`{"payment_type":"RECEIVED","payment_date":"2026-04-02","amount":"100","bank_account":%q}`, e.cash), http.StatusCreated)
	e.createPayment(t, fmt.Sprintf(
		`{"payment_type":"MADE","payment_date":"2026-04-08","amount":"30","bank_account":%q}`, e.cash), http.StatusCreated)
	var taxID string
	require.NoError(t, e.db.Raw("SELECT id FROM "+e.schema+".accounts WHERE tenant_id=? AND code='2200'", e.tenant.ID).Scan(&taxID).Error)
	require.NotEmpty(t, taxID)
	status, body := e.do("POST", "/journal-entries", fmt.Sprintf(
		`{"entry_date":"2026-04-10","description":"HST remittance","lines":[
			{"account_id":%q,"debit_amount":"25","credit_amount":"0"},
			{"account_id":%q,"debit_amount":"0","credit_amount":"25"}]}`, taxID, e.cash))
	require.Equal(t, http.StatusCreated, status, string(body))
	var remittance accounting.JournalEntry
	require.NoError(t, json.Unmarshal(body, &remittance))
	status, body = e.do("POST", "/journal-entries/"+remittance.ID+"/post", `{"reason":"Approved remittance"}`)
	require.Equal(t, http.StatusOK, status, string(body))

	status, body = e.do("POST", "/payments/"+received.ID+"/reverse", `{"reason":"Returned payment","payment_date":"2026-04-20"}`)
	require.Equal(t, http.StatusCreated, status, string(body))

	status, body = e.do("GET", "/reports/cash-flow?start_date=2026-04-03&end_date=2026-04-20", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var cash accounting.CashFlowReport
	require.NoError(t, json.Unmarshal(body, &cash))
	require.Len(t, cash.Rows, 1)
	require.Equal(t, e.cash, cash.Rows[0].AccountID)
	require.Equal(t, "100", cash.OpeningCash.String())
	require.Equal(t, "155", cash.Rows[0].Outflow.String())
	require.Equal(t, "-55", cash.ClosingCash.String())
}

func TestFormattedGeneralLedgerRejectsOversizedReportsWithoutChangingJSON(t *testing.T) {
	e := newLedgerEnv(t)
	id := e.createEntry("2026-03-05", "10")
	status, body := e.do("POST", "/journal-entries/"+id+"/post", `{"reason":"Approved"}`)
	require.Equal(t, http.StatusOK, status, string(body))
	require.NoError(t, e.db.Exec("UPDATE "+e.schema+".journal_entry_lines SET description=repeat('A', ?) WHERE journal_entry_id=?", reportfile.MaxTextBytes+1, id).Error)

	path := "/reports/general-ledger?start_date=2026-03-01&end_date=2026-03-31"
	for _, format := range []string{"table", "csv", "pdf", "xlsx"} {
		status, body := e.do("GET", path+"&format="+format, "")
		require.Equal(t, http.StatusRequestEntityTooLarge, status, string(body))
		require.Contains(t, string(body), "narrow the date range or filter to one account")
	}
	status, body = e.do("GET", path+"&format=json", "")
	require.Equal(t, http.StatusOK, status)
	var entries []accounting.JournalEntry
	require.NoError(t, json.Unmarshal(body, &entries))
	require.Len(t, entries, 1)
	require.Len(t, entries[0].Lines, 2)
	require.Len(t, entries[0].Lines[0].Description, reportfile.MaxTextBytes+1)
}
