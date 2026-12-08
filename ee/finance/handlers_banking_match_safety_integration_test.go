//go:build ee && integration

package finance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestBankPaymentMatchRequiresEligibleJournalAndSerializesReuse(t *testing.T) {
	e := newLedgerEnv(t)
	bank := e.defaultPaymentBank(t)
	stmts := importTxns(e, t, bank.ID, []map[string]any{
		txnRow("2026-09-01", "40", "CAD", "statement-one"),
		txnRow("2026-09-01", "40", "CAD", "statement-two"),
	})
	require.Len(t, stmts, 2)

	create := func(kind, amount, currency, gl string) paymentDoc {
		t.Helper()
		return e.createPayment(t, fmt.Sprintf(`{"payment_type":%q,"payment_date":"2026-09-01","amount":%q,"currency":%q,"bank_account":%q}`, kind, amount, currency, gl), http.StatusCreated)
	}
	valid := create("RECEIVED", "40", "CAD", "")
	require.NotNil(t, valid.JournalEntryID)
	// Older payments retain the posted journal even if the optional bank reference is unset.
	require.NoError(t, e.db.Exec("UPDATE "+e.schema+".payments SET bank_account = NULL WHERE id = ?", valid.ID).Error)
	wrongAmount := create("RECEIVED", "39.99", "CAD", "")
	wrongSign := create("MADE", "40", "CAD", "")
	wrongCurrency := create("RECEIVED", "40", "USD", "")
	wrongLedger := create("RECEIVED", "40", "CAD", e.account("1157", "ASSET"))
	noJournal := create("RECEIVED", "40", "CAD", "")
	require.NoError(t, e.db.Exec("UPDATE "+e.schema+".payments SET journal_entry_id = NULL WHERE id = ?", noJournal.ID).Error)
	reversed := create("RECEIVED", "40", "CAD", "")
	status, body := e.do("POST", "/payments/"+reversed.ID+"/reverse", `{"payment_date":"2026-09-02","reason":"Returned payment"}`)
	require.Equal(t, http.StatusCreated, status, string(body))

	endpoint := "/bank-transactions/" + stmts[0].ID
	for _, payment := range []paymentDoc{wrongAmount, wrongSign, wrongCurrency, wrongLedger, noJournal, reversed} {
		status, body := e.do("POST", endpoint+"/match", fmt.Sprintf(`{"payment_id":%q}`, payment.ID))
		require.Equal(t, http.StatusConflict, status, string(body))
	}
	status, body = e.do("GET", endpoint+"/match-suggestions", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var suggestions []struct {
		PaymentID string `json:"payment_id"`
	}
	require.NoError(t, json.Unmarshal(body, &suggestions))
	require.Len(t, suggestions, 1)
	require.Equal(t, valid.ID, suggestions[0].PaymentID)

	start := make(chan struct{})
	done := make(chan int, 2)
	for _, stmt := range stmts {
		go func() {
			<-start
			status, _ := e.do("POST", "/bank-transactions/"+stmt.ID+"/match", fmt.Sprintf(`{"payment_id":%q}`, valid.ID))
			done <- status
		}()
	}
	close(start)
	require.ElementsMatch(t, []int{http.StatusNoContent, http.StatusConflict}, []int{<-done, <-done})
	var matched int
	require.NoError(t, e.db.Raw("SELECT count(*) FROM "+e.schema+".bank_transactions WHERE matched_payment_id = ?", valid.ID).Scan(&matched).Error)
	require.Equal(t, 1, matched)
}

func TestBankJournalMatchRespectsMatterWriteAccess(t *testing.T) {
	e := newLedgerEnv(t)
	bank := e.createBankAcct(t, "Cash and Bank", "CASH-JOURNAL", "CAD", &e.cash)
	stmts := importTxns(e, t, bank.ID, []map[string]any{txnRow("2026-09-01", "41", "CAD", "cash-statement")})
	entryID := e.createEntry("2026-09-01", "41")
	status, body := e.do("POST", "/journal-entries/"+entryID+"/post", `{"reason":"Verified payment"}`)
	require.Equal(t, http.StatusOK, status, string(body))
	var entry struct {
		EntryNumber string `json:"entry_number"`
	}
	require.NoError(t, json.Unmarshal(body, &entry))
	restricted := true
	_, matter := e.seedClient(t, "CUSTOMER", &restricted)
	require.NoError(t, e.db.Exec("INSERT INTO "+e.schema+".finance_journal_evidence (journal_entry_id,matter_id,tenant_id,document_id,linked_by) VALUES (?,?,?,?,?)", entryID, matter, e.tenant.ID, uuid.NewString(), e.user).Error)

	path := "/bank-transactions/" + stmts[0].ID + "/match-journal"
	accountant := e.as("accountant")
	status, hidden := accountant.do("POST", path, fmt.Sprintf(`{"journal_number":%q}`, entry.EntryNumber))
	require.Equal(t, http.StatusBadRequest, status, string(hidden))
	status, missing := accountant.do("POST", path, `{"journal_number":"MISSING"}`)
	require.Equal(t, http.StatusBadRequest, status, string(missing))
	require.JSONEq(t, string(missing), string(hidden))

	status, body = e.do("POST", path, fmt.Sprintf(`{"journal_number":%q}`, entry.EntryNumber))
	require.Equal(t, http.StatusNoContent, status, string(body))
}
