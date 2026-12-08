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

type completedProof struct {
	e       *ledgerEnv
	recID   string
	bankGL  string
	payment paymentDoc
	txnID   string
}

// completedStatement completes a one-row statement: a $100 bank receipt matched to its payment.
func completedStatement(t *testing.T) completedProof {
	t.Helper()
	e := newLedgerEnv(t)
	bank := e.defaultPaymentBank(t)
	txns := importTxns(e, t, bank.ID, []map[string]any{txnRow("2026-11-10", "100.00", "CAD", "proof-1")})
	require.Len(t, txns, 1)
	payment := e.unallocatedPayment(t, "100.00", "2026-11-10")
	require.NotNil(t, payment.JournalEntryID)
	status, body := e.do(http.MethodPost, "/bank-transactions/"+txns[0].ID+"/match", fmt.Sprintf(`{"payment_id":%q}`, payment.ID))
	require.Equal(t, http.StatusNoContent, status, string(body))
	rec := e.createReconciliation(t, fmt.Sprintf(`{"bank_account_id":%q,"statement_date":"2026-11-30","opening_balance":"0","closing_balance":"100"}`, bank.ID), http.StatusCreated)
	status, body = e.do(http.MethodPost, "/bank-reconciliations/"+rec.ID+"/complete", `{"outstanding_line_ids":[]}`)
	require.Equal(t, http.StatusOK, status, string(body))
	return completedProof{e: e, recID: rec.ID, bankGL: *bank.GLAccountID, payment: payment, txnID: txns[0].ID}
}

type proofView struct {
	Status         string `json:"status"`
	ProofReview    string `json:"proof_review"`
	StatementProof struct {
		LedgerBalance string `json:"ledger_balance"`
		Transactions  []struct {
			ID          string `json:"id"`
			Description string `json:"description"`
		} `json:"transactions"`
	} `json:"statement_proof"`
}

func (p completedProof) view(t *testing.T, as *ledgerEnv) proofView {
	t.Helper()
	status, body := as.do(http.MethodGet, "/bank-reconciliations/"+p.recID, "")
	require.Equal(t, http.StatusOK, status, string(body))
	var v proofView
	require.NoError(t, json.Unmarshal(body, &v))
	require.Equal(t, "COMPLETED", v.Status)
	// The frozen proof is served unchanged.
	require.Equal(t, "100", v.StatementProof.LedgerBalance)
	require.Len(t, v.StatementProof.Transactions, 1)
	require.Equal(t, p.txnID, v.StatementProof.Transactions[0].ID)
	require.Equal(t, "txn proof-1", v.StatementProof.Transactions[0].Description)
	return v
}

// postBankEntry posts a manual entry dated date that debits the bank GL account.
func (p completedProof) postBankEntry(t *testing.T, date string) string {
	t.Helper()
	e := p.e
	status, body := e.do(http.MethodPost, "/journal-entries", fmt.Sprintf(`{"entry_date":%q,"description":"late deposit","lines":[
		{"account_id":%q,"debit_amount":"5","credit_amount":"0"},
		{"account_id":%q,"debit_amount":"0","credit_amount":"5"}]}`, date, p.bankGL, e.rev))
	require.Equal(t, http.StatusCreated, status, string(body))
	var entry struct{ ID string }
	require.NoError(t, json.Unmarshal(body, &entry))
	status, body = e.do(http.MethodPost, "/journal-entries/"+entry.ID+"/post", `{"reason":"late"}`)
	require.Equal(t, http.StatusOK, status, string(body))
	return entry.ID
}

func (p completedProof) restrict(t *testing.T, journalID string) {
	t.Helper()
	restricted := true
	_, matter := p.e.seedClient(t, "CUSTOMER", &restricted)
	require.NoError(t, p.e.db.Exec("INSERT INTO "+p.e.schema+".finance_journal_evidence (journal_entry_id,matter_id,tenant_id,document_id,linked_by) VALUES (?,?,?,?,?)",
		journalID, matter, p.e.tenant.ID, uuid.NewString(), p.e.user).Error)
}

func TestCompletedReconciliationServesFrozenProof(t *testing.T) {
	t.Run("unchanged ledger is current", func(t *testing.T) {
		p := completedStatement(t)
		require.Equal(t, "CURRENT", p.view(t, p.e).ProofReview)
		require.Equal(t, "CURRENT", p.view(t, p.e.as("accountant")).ProofReview)
	})

	triggers := map[string]func(t *testing.T, p completedProof){
		"backdated bank GL entry": func(t *testing.T, p completedProof) {
			p.postBankEntry(t, "2026-11-15")
		},
		"changed allocation on matched payment": func(t *testing.T, p completedProof) {
			contact, _ := p.e.seedClient(t, "CUSTOMER", nil)
			inv := p.e.sentInvoice(t, "SALES", contact, "", "10")
			require.NoError(t, p.e.db.Exec("INSERT INTO "+p.e.schema+".payment_allocations (tenant_id,payment_id,invoice_id,amount) VALUES (?,?,?,10)",
				p.e.tenant.ID, p.payment.ID, inv.ID).Error)
		},
		"edited reconciled statement row": func(t *testing.T, p completedProof) {
			require.NoError(t, p.e.db.Exec("UPDATE "+p.e.schema+".bank_transactions SET description = 'edited' WHERE id = ?", p.txnID).Error)
		},
		"journal description change": func(t *testing.T, p completedProof) {
			require.NoError(t, p.e.db.Exec("UPDATE "+p.e.schema+".journal_entries SET description = 'relabelled' WHERE id = ?", *p.payment.JournalEntryID).Error)
		},
	}
	for name, change := range triggers {
		t.Run(name, func(t *testing.T) {
			p := completedStatement(t)
			change(t, p)
			require.Equal(t, "CHANGED", p.view(t, p.e).ProofReview)
		})
	}

	t.Run("completed before fingerprints", func(t *testing.T) {
		p := completedStatement(t)
		require.NoError(t, p.e.db.Exec("UPDATE "+p.e.schema+".bank_reconciliations SET statement_proof = statement_proof - 'ledger_fingerprint' WHERE id = ?", p.recID).Error)
		require.Equal(t, "UNVERIFIED", p.view(t, p.e).ProofReview)
		require.Equal(t, "UNVERIFIED", p.view(t, p.e.as("accountant")).ProofReview)
	})

	t.Run("later entry on a hidden matter is a difference, not a source", func(t *testing.T) {
		p := completedStatement(t)
		late := p.postBankEntry(t, "2026-11-20")
		p.restrict(t, late)
		status, body := p.e.as("accountant").do(http.MethodGet, "/bank-reconciliations/"+p.recID, "")
		require.Equal(t, http.StatusOK, status, string(body))
		require.NotContains(t, string(body), late)
		require.Contains(t, string(body), `"proof_review":"CHANGED"`)
	})

	t.Run("hidden contributing source refuses", func(t *testing.T) {
		p := completedStatement(t)
		p.restrict(t, *p.payment.JournalEntryID)
		// The new matter link is itself a later change for viewers who can see it.
		require.Equal(t, "CHANGED", p.view(t, p.e).ProofReview)
		status, body := p.e.as("accountant").do(http.MethodGet, "/bank-reconciliations/"+p.recID, "")
		require.Equal(t, http.StatusForbidden, status, string(body))
		require.NotContains(t, string(body), p.txnID)
		require.NotContains(t, string(body), "100")
	})

	t.Run("hidden payment allocation refuses", func(t *testing.T) {
		p := completedStatement(t)
		restricted := true
		contact, matter := p.e.seedClient(t, "CUSTOMER", &restricted)
		inv := p.e.sentInvoice(t, "SALES", contact, matter, "10")
		require.NoError(t, p.e.db.Exec("INSERT INTO "+p.e.schema+".payment_allocations (tenant_id,payment_id,invoice_id,amount) VALUES (?,?,?,10)",
			p.e.tenant.ID, p.payment.ID, inv.ID).Error)
		status, body := p.e.as("accountant").do(http.MethodGet, "/bank-reconciliations/"+p.recID, "")
		require.Equal(t, http.StatusForbidden, status, string(body))
		require.NotContains(t, string(body), p.txnID)
	})
}
