//go:build ee && integration

package finance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"testing"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
	"github.com/stretchr/testify/require"
)

func TestStatementUpload(t *testing.T) {
	e := newLedgerEnv(t)
	acc := e.createBankAcct(t, "Statement", "1234", "CAD", nil)
	upload := func(data, query string) (int, []byte) {
		var buf bytes.Buffer
		writer := multipart.NewWriter(&buf)
		file, err := writer.CreateFormFile("file", "statement.csv")
		require.NoError(t, err)
		_, err = file.Write([]byte(data))
		require.NoError(t, err)
		require.NoError(t, writer.Close())
		return e.doH(http.MethodPost, "/bank-accounts/"+acc.ID+"/import"+query, buf.String(), "Content-Type", writer.FormDataContentType())
	}
	const csv = "date,amount,description,external_id\n2026-01-10,12.34,Deposit,ext-1\n"
	status, body := upload(csv, "?dry_run=true")
	require.Equal(t, 200, status, string(body))
	require.Contains(t, string(body), `"committed":false`)
	status, body = upload(csv, "")
	require.Equal(t, 200, status, string(body))
	require.Contains(t, string(body), `"transactions_imported":1`)
	status, body = upload(csv, "")
	require.Equal(t, 200, status, string(body))
	require.Contains(t, string(body), `"duplicates_skipped":1`)
	status, body = upload("bad file", "")
	require.Equal(t, 400, status, string(body))
}

func TestFinanceBackfill(t *testing.T) {
	e := newLedgerEnv(t)
	contact, _ := e.seedClient(t, "CUSTOMER", nil)
	inv := e.createInvoice(t, "SALES", contact, "", "42")
	require.NoError(t, e.db.Exec(fmt.Sprintf("UPDATE %s.invoices SET status='SENT' WHERE id=?", e.schema), inv.ID).Error)
	// Use an imported payment without an entry, independent of allocation.
	require.NoError(t, e.db.Exec(fmt.Sprintf("INSERT INTO %s.payments (id,tenant_id,payment_number,payment_type,payment_date,amount,currency,exchange_rate,base_amount,created_by) VALUES(gen_random_uuid(),?,'OLD','RECEIVED','2026-03-01',20,'CAD',1,20,?)", e.schema), e.tenant.ID, e.user).Error)
	type response struct{ Invoices, Payments accounting.BackfillResult }
	run := func(actor *ledgerEnv, apply bool) (int, response) {
		status, body := actor.do("POST", "/ledger/backfill", fmt.Sprintf(`{"apply":%t}`, apply))
		var out response
		if status == 200 {
			require.NoError(t, json.Unmarshal(body, &out))
		} else {
			t.Logf("backfill %d: %s", status, body)
		}
		return status, out
	}
	status, _ := run(e.as("accountant"), true)
	require.Equal(t, 403, status)
	status, body := e.do("POST", "/periods/close", `{"lock_date":"2026-03-01","note":"Test closed period"}`)
	require.Equal(t, 200, status, string(body))
	status, out := run(e, true)
	require.Equal(t, 200, status)
	require.Equal(t, 1, out.Invoices.Skipped)
	require.Equal(t, 1, out.Payments.Skipped)
	status, body = e.do("POST", "/periods/reopen", `{"note":"Test reopened period"}`)
	require.Equal(t, 200, status, string(body))
	status, out = run(e, false)
	require.Equal(t, 200, status)
	require.Equal(t, 1, out.Invoices.WouldPost)
	require.Equal(t, 1, out.Payments.WouldPost)
	require.Nil(t, e.getInvoice(t, inv.ID).JournalEntryID)
	// A failure posting the payment rolls the earlier invoice posting back too.
	require.NoError(t, e.db.Exec("UPDATE "+e.schema+".payments SET bank_account='MISSING'").Error)
	status, _ = run(e, true)
	require.NotEqual(t, 200, status)
	require.Nil(t, e.getInvoice(t, inv.ID).JournalEntryID)
	require.NoError(t, e.db.Exec("UPDATE "+e.schema+".payments SET bank_account='1100'").Error)
	status, out = run(e, true)
	require.Equal(t, 200, status)
	require.Equal(t, 1, out.Invoices.Posted)
	require.Equal(t, 1, out.Payments.Posted)
	status, out = run(e, true)
	require.Equal(t, 200, status)
	require.Zero(t, out.Invoices.Posted)
	require.Zero(t, out.Payments.Posted)
	// An imported source with a broken backlink already has a posting and needs reconciliation.
	require.NoError(t, e.db.Exec("UPDATE "+e.schema+".invoices SET journal_entry_id=NULL WHERE id=?", inv.ID).Error)
	status, out = run(e, true)
	require.Equal(t, 200, status)
	require.Equal(t, 1, out.Invoices.Skipped)
	require.Zero(t, out.Invoices.Posted)
}

func TestLedgerCheckHiddenUnposted(t *testing.T) {
	e := newLedgerEnv(t)
	restricted := true
	contact, matter := e.seedClient(t, "CUSTOMER", &restricted)
	inv := e.createInvoice(t, "SALES", contact, matter, "15")
	require.NoError(t, e.db.Exec("UPDATE "+e.schema+".invoices SET status='SENT' WHERE id=?", inv.ID).Error)
	status, body := e.as("viewer").do("GET", "/ledger-checks", "")
	require.Equal(t, 403, status, string(body))
	require.NotContains(t, string(body), inv.InvoiceNumber)
}
