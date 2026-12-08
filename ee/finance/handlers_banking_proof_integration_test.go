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
	bankID  string
	payment paymentDoc
	txnID   string
}

// completedStatement completes a one-row statement: a $100 bank receipt matched to its payment.
func completedStatement(t *testing.T) completedProof {
	t.Helper()
	return completedStatementWith(t, func(completedProof) []string { return nil })
}

// completedStatementWith runs extra before completion; the line IDs it returns stay outstanding.
func completedStatementWith(t *testing.T, extra func(completedProof) []string) completedProof {
	t.Helper()
	e := newLedgerEnv(t)
	bank := e.defaultPaymentBank(t)
	txns := importTxns(e, t, bank.ID, []map[string]any{txnRow("2026-11-10", "100.00", "CAD", "proof-1")})
	require.Len(t, txns, 1)
	payment := e.unallocatedPayment(t, "100.00", "2026-11-10")
	require.NotNil(t, payment.JournalEntryID)
	status, body := e.do(http.MethodPost, "/bank-transactions/"+txns[0].ID+"/match", fmt.Sprintf(`{"payment_id":%q}`, payment.ID))
	require.Equal(t, http.StatusNoContent, status, string(body))
	p := completedProof{e: e, bankGL: *bank.GLAccountID, bankID: bank.ID, payment: payment, txnID: txns[0].ID}
	outstanding, _ := json.Marshal(append([]string{}, extra(p)...))
	rec := e.createReconciliation(t, fmt.Sprintf(`{"bank_account_id":%q,"statement_date":"2026-11-30","opening_balance":"0","closing_balance":"100"}`, bank.ID), http.StatusCreated)
	status, body = e.do(http.MethodPost, "/bank-reconciliations/"+rec.ID+"/complete", fmt.Sprintf(`{"outstanding_line_ids":%s}`, outstanding))
	require.Equal(t, http.StatusOK, status, string(body))
	p.recID = rec.ID
	return p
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
		require.NoError(t, p.e.db.Exec("UPDATE "+p.e.schema+".bank_reconciliations SET statement_proof = statement_proof - 'ledger_fingerprint' - 'gl_account_id' - 'source_line_ids' WHERE id = ?", p.recID).Error)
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

	// Sources are authorized from the frozen proof, not from dates, links or the GL account
	// that may change after completion.
	t.Run("re-dated outstanding entry on a hidden matter refuses", func(t *testing.T) {
		var late string
		p := completedStatementWith(t, func(p completedProof) []string {
			late = p.postBankEntry(t, "2026-11-15")
			return []string{p.bankLine(t, late)}
		})
		p.restrict(t, late)
		require.NoError(t, p.e.db.Exec("UPDATE "+p.e.schema+".journal_entries SET entry_date = '2027-02-01' WHERE id = ?", late).Error)
		status, body := p.e.as("accountant").do(http.MethodGet, "/bank-reconciliations/"+p.recID, "")
		require.Equal(t, http.StatusForbidden, status, string(body))
		require.NotContains(t, string(body), late)
	})

	t.Run("unlinked row and moved GL account still refuse", func(t *testing.T) {
		p := completedStatement(t)
		p.restrict(t, *p.payment.JournalEntryID)
		other := p.e.account("1999", "ASSET")
		require.NoError(t, p.e.db.Exec("UPDATE "+p.e.schema+".bank_transactions SET matched_payment_id = NULL WHERE id = ?", p.txnID).Error)
		require.NoError(t, p.e.db.Exec("UPDATE "+p.e.schema+".bank_accounts SET gl_account_id = ? WHERE id = ?", other, p.bankID).Error)
		status, body := p.e.as("accountant").do(http.MethodGet, "/bank-reconciliations/"+p.recID, "")
		require.Equal(t, http.StatusForbidden, status, string(body))
		require.NotContains(t, string(body), p.txnID)
	})

	t.Run("unlinked row with a hidden allocation still refuses", func(t *testing.T) {
		p := completedStatement(t)
		restricted := true
		contact, matter := p.e.seedClient(t, "CUSTOMER", &restricted)
		inv := p.e.sentInvoice(t, "SALES", contact, matter, "10")
		require.NoError(t, p.e.db.Exec("INSERT INTO "+p.e.schema+".payment_allocations (tenant_id,payment_id,invoice_id,amount) VALUES (?,?,?,10)",
			p.e.tenant.ID, p.payment.ID, inv.ID).Error)
		require.NoError(t, p.e.db.Exec("UPDATE "+p.e.schema+".bank_transactions SET matched_payment_id = NULL WHERE id = ?", p.txnID).Error)
		status, body := p.e.as("accountant").do(http.MethodGet, "/bank-reconciliations/"+p.recID, "")
		require.Equal(t, http.StatusForbidden, status, string(body))
	})

	t.Run("unnamed earlier hidden entry still refuses after GL reassignment", func(t *testing.T) {
		var hidden string
		// +5 and -5 net to zero, so neither is named in the proof yet both are summed into it.
		p := completedStatementWith(t, func(p completedProof) []string {
			hidden = p.postBankEntry(t, "2026-11-12")
			p.postBankCredit(t, "2026-11-13")
			return nil
		})
		p.restrict(t, hidden)
		other := p.e.account("1998", "ASSET")
		require.NoError(t, p.e.db.Exec("UPDATE "+p.e.schema+".bank_accounts SET gl_account_id = ? WHERE id = ?", other, p.bankID).Error)
		status, body := p.e.as("accountant").do(http.MethodGet, "/bank-reconciliations/"+p.recID, "")
		require.Equal(t, http.StatusForbidden, status, string(body))
		require.NotContains(t, string(body), hidden)
	})

	t.Run("re-dated unnamed hidden entry still refuses", func(t *testing.T) {
		var hidden string
		p := completedStatementWith(t, func(p completedProof) []string {
			hidden = p.postBankEntry(t, "2026-11-12")
			p.postBankCredit(t, "2026-11-13")
			return nil
		})
		p.restrict(t, hidden)
		require.NoError(t, p.e.db.Exec("UPDATE "+p.e.schema+".journal_entries SET entry_date = '2027-02-01' WHERE id = ?", hidden).Error)
		status, body := p.e.as("accountant").do(http.MethodGet, "/bank-reconciliations/"+p.recID, "")
		require.Equal(t, http.StatusForbidden, status, string(body))
	})

	// A deleted source can no longer be authorized, even if its matter link went with it.
	t.Run("missing frozen source fails closed", func(t *testing.T) {
		var late string
		p := completedStatementWith(t, func(p completedProof) []string {
			late = p.postBankEntry(t, "2026-11-15")
			return []string{p.bankLine(t, late)}
		})
		p.restrict(t, late)
		for _, stmt := range []string{
			"DELETE FROM " + p.e.schema + ".finance_journal_evidence WHERE journal_entry_id = ?",
			"DELETE FROM " + p.e.schema + ".journal_entry_lines WHERE journal_entry_id = ?",
			"DELETE FROM " + p.e.schema + ".journal_entries WHERE id = ?",
		} {
			require.NoError(t, p.e.db.Exec(stmt, late).Error)
		}
		status, body := p.e.do(http.MethodGet, "/bank-reconciliations/"+p.recID, "")
		require.Equal(t, http.StatusOK, status, "a viewer who sees every matter keeps the record: %s", body)
		require.Contains(t, string(body), `"proof_review":"CHANGED"`)
		status, body = p.e.as("accountant").do(http.MethodGet, "/bank-reconciliations/"+p.recID, "")
		require.Equal(t, http.StatusForbidden, status, string(body))
		require.NotContains(t, string(body), "late deposit")
	})

	t.Run("moved GL account on an empty statement is a change", func(t *testing.T) {
		e := newLedgerEnv(t)
		gl := e.account("1997", "ASSET")
		bank := e.createBankAcct(t, "Empty", "EMPTY-1", "CAD", &gl)
		rec := e.createReconciliation(t, fmt.Sprintf(`{"bank_account_id":%q,"statement_date":"2026-11-30","opening_balance":"0","closing_balance":"0"}`, bank.ID), http.StatusCreated)
		status, body := e.do(http.MethodPost, "/bank-reconciliations/"+rec.ID+"/complete", "{}")
		require.Equal(t, http.StatusOK, status, string(body))
		review := func() string {
			t.Helper()
			status, body := e.do(http.MethodGet, "/bank-reconciliations/"+rec.ID, "")
			require.Equal(t, http.StatusOK, status, string(body))
			var v struct {
				ProofReview string `json:"proof_review"`
			}
			require.NoError(t, json.Unmarshal(body, &v))
			return v.ProofReview
		}
		require.Equal(t, "CURRENT", review())
		require.NoError(t, e.db.Exec("UPDATE "+e.schema+".bank_accounts SET gl_account_id = ? WHERE id = ?", e.account("1996", "ASSET"), bank.ID).Error)
		require.Equal(t, "CHANGED", review())
	})

	t.Run("legacy proof fails closed for a viewer with hidden matters", func(t *testing.T) {
		p := completedStatement(t)
		require.NoError(t, p.e.db.Exec("UPDATE "+p.e.schema+".bank_reconciliations SET statement_proof = statement_proof - 'ledger_fingerprint' - 'gl_account_id' - 'source_line_ids' WHERE id = ?", p.recID).Error)
		restricted := true
		p.e.seedClient(t, "CUSTOMER", &restricted)
		require.Equal(t, "UNVERIFIED", p.view(t, p.e).ProofReview)
		status, body := p.e.as("accountant").do(http.MethodGet, "/bank-reconciliations/"+p.recID, "")
		require.Equal(t, http.StatusForbidden, status, string(body))
	})
}

// bankLine returns the bank GL line of a journal entry.
func (p completedProof) bankLine(t *testing.T, entryID string) string {
	t.Helper()
	var id string
	require.NoError(t, p.e.db.Raw("SELECT id FROM "+p.e.schema+".journal_entry_lines WHERE journal_entry_id = ? AND account_id = ?", entryID, p.bankGL).Scan(&id).Error)
	require.NotEmpty(t, id)
	return id
}

// postBankCredit posts a manual entry dated date that credits the bank GL account by 5.
func (p completedProof) postBankCredit(t *testing.T, date string) {
	t.Helper()
	p.e.post(t, fmt.Sprintf(`{"entry_date":%q,"description":"late fee","lines":[
		{"account_id":%q,"debit_amount":"5","credit_amount":"0"},
		{"account_id":%q,"debit_amount":"0","credit_amount":"5"}]}`, date, p.e.rev, p.bankGL))
}
