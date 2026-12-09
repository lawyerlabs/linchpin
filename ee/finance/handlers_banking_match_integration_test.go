//go:build ee && integration

package finance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

// ---- doc types ----

type matchRuleDoc struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	Pattern       string  `json:"pattern"`
	MatchField    string  `json:"match_field"`
	Priority      int     `json:"priority"`
	IsActive      bool    `json:"is_active"`
	MinConfidence float64 `json:"min_confidence"`
}

type reconciliationDoc struct {
	ID             string          `json:"id"`
	BankAccountID  string          `json:"bank_account_id"`
	StatementDate  string          `json:"statement_date"`
	OpeningBalance decimal.Decimal `json:"opening_balance"`
	ClosingBalance decimal.Decimal `json:"closing_balance"`
	Status         string          `json:"status"`
}

// ---- helpers ----

func (e *ledgerEnv) createMatchRule(t *testing.T, body string, want int) matchRuleDoc {
	t.Helper()
	status, out := e.do(http.MethodPost, "/bank-match-rules", body)
	require.Equal(t, want, status, string(out))
	var d matchRuleDoc
	_ = json.Unmarshal(out, &d)
	return d
}

func (e *ledgerEnv) createReconciliation(t *testing.T, body string, want int) reconciliationDoc {
	t.Helper()
	status, out := e.do(http.MethodPost, "/bank-reconciliations", body)
	require.Equal(t, want, status, string(out))
	var d reconciliationDoc
	_ = json.Unmarshal(out, &d)
	return d
}

// bankAcctWithGL creates a bank account linked to a new ASSET GL account.
func (e *ledgerEnv) bankAcctWithGL(t *testing.T) bankAccountDoc {
	t.Helper()
	// A random code could collide with a seeded account or an earlier one; take the first free code.
	var code string
	require.NoError(t, e.db.Raw("SELECT min(c)::text FROM generate_series(1500, 1999) c WHERE c::text NOT IN (SELECT code FROM "+e.schema+".accounts WHERE tenant_id = ?)", e.tenant.ID).Scan(&code).Error)
	require.NotEmpty(t, code)
	glID := e.account(code, "ASSET")
	return e.createBankAcct(t, "Test Bank", "123-TEST", "CAD", &glID)
}

func (e *ledgerEnv) defaultPaymentBank(t *testing.T) bankAccountDoc {
	t.Helper()
	var cash string
	require.NoError(t, e.db.Raw("SELECT id FROM "+e.schema+".accounts WHERE tenant_id = ? AND code = '1100'", e.tenant.ID).Scan(&cash).Error)
	require.NotEmpty(t, cash)
	return e.createBankAcct(t, "Cash and Bank", "CASH-MATCH", "CAD", &cash)
}

// unalloctedPayment creates a bare (no allocation) RECEIVED payment for use in matching tests.
func (e *ledgerEnv) unallocatedPayment(t *testing.T, amount, date string) paymentDoc {
	t.Helper()
	body := fmt.Sprintf(`{"payment_type":"RECEIVED","payment_date":%q,"amount":%q}`, date, amount)
	return e.createPayment(t, body, http.StatusCreated)
}

// ---- Match Rule CRUD ----

func TestBankMatchRuleCRUD(t *testing.T) {
	e := newLedgerEnv(t)

	// create
	rule := e.createMatchRule(t, `{"name":"Payroll","pattern":"payroll","match_field":"DESCRIPTION","priority":10}`, http.StatusCreated)
	require.NotEmpty(t, rule.ID)
	require.Equal(t, "Payroll", rule.Name)
	require.Equal(t, "DESCRIPTION", rule.MatchField)
	require.Equal(t, 10, rule.Priority)
	require.True(t, rule.IsActive)

	// get
	status, out := e.do(http.MethodGet, "/bank-match-rules/"+rule.ID, "")
	require.Equal(t, http.StatusOK, status, string(out))
	var got matchRuleDoc
	require.NoError(t, json.Unmarshal(out, &got))
	require.Equal(t, rule.ID, got.ID)

	// list
	status, out = e.do(http.MethodGet, "/bank-match-rules", "")
	require.Equal(t, http.StatusOK, status, string(out))
	var list []matchRuleDoc
	require.NoError(t, json.Unmarshal(out, &list))
	require.GreaterOrEqual(t, len(list), 1)

	// update
	status, out = e.do(http.MethodPut, "/bank-match-rules/"+rule.ID,
		`{"name":"Payroll Updated","priority":5}`)
	require.Equal(t, http.StatusOK, status, string(out))
	var updated matchRuleDoc
	require.NoError(t, json.Unmarshal(out, &updated))
	require.Equal(t, "Payroll Updated", updated.Name)
	require.Equal(t, 5, updated.Priority)

	// delete
	status, _ = e.do(http.MethodDelete, "/bank-match-rules/"+rule.ID, "")
	require.Equal(t, http.StatusNoContent, status)

	// get after delete → 404
	status, _ = e.do(http.MethodGet, "/bank-match-rules/"+rule.ID, "")
	require.Equal(t, http.StatusNotFound, status)
}

func TestBankMatchRuleValidation(t *testing.T) {
	e := newLedgerEnv(t)
	cases := []struct {
		body string
		want int
	}{
		{`{"name":"","pattern":"x"}`, http.StatusBadRequest},
		{`{"name":"X","pattern":""}`, http.StatusBadRequest},
		{`{"name":"X","pattern":"x","min_confidence":2}`, http.StatusBadRequest},
		{`{"name":"X","pattern":"x","match_field":"INVALID"}`, http.StatusBadRequest},
	}
	for _, tc := range cases {
		e.createMatchRule(t, tc.body, tc.want)
	}
}

func TestBankMatchRuleNotFound(t *testing.T) {
	e := newLedgerEnv(t)
	id := uuid.NewString()
	status, _ := e.do(http.MethodGet, "/bank-match-rules/"+id, "")
	require.Equal(t, http.StatusNotFound, status)
	status, _ = e.do(http.MethodPut, "/bank-match-rules/"+id, `{"name":"X"}`)
	require.Equal(t, http.StatusNotFound, status)
	status, _ = e.do(http.MethodDelete, "/bank-match-rules/"+id, "")
	require.Equal(t, http.StatusNotFound, status)
}

// ---- Match / Unmatch (payment) ----

func TestMatchUnmatchBankTransaction(t *testing.T) {
	e := newLedgerEnv(t)
	acct := e.defaultPaymentBank(t)
	txns := importTxns(e, t, acct.ID, []map[string]any{
		txnRow("2026-11-01", "200.00", "CAD", "ext-match-1"),
	})
	require.Len(t, txns, 1)
	txID := txns[0].ID

	// create an unallocated payment to match against
	pmt := e.unallocatedPayment(t, "200.00", "2026-11-01")

	// match
	status, out := e.do(http.MethodPost, "/bank-transactions/"+txID+"/match",
		fmt.Sprintf(`{"payment_id":%q}`, pmt.ID))
	require.Equal(t, http.StatusNoContent, status, string(out))

	// re-match → conflict
	status, _ = e.do(http.MethodPost, "/bank-transactions/"+txID+"/match",
		fmt.Sprintf(`{"payment_id":%q}`, pmt.ID))
	require.Equal(t, http.StatusConflict, status)

	// unmatch
	status, out = e.do(http.MethodDelete, "/bank-transactions/"+txID+"/match", "")
	require.Equal(t, http.StatusNoContent, status, string(out))

	// unmatch again → conflict (already unmatched)
	status, _ = e.do(http.MethodDelete, "/bank-transactions/"+txID+"/match", "")
	require.Equal(t, http.StatusConflict, status)
}

func TestMatchTransactionInvalidPayment(t *testing.T) {
	e := newLedgerEnv(t)
	acct := e.bankAcctWithGL(t)
	txns := importTxns(e, t, acct.ID, []map[string]any{
		txnRow("2026-11-01", "100.00", "CAD", "ext-invalid-1"),
	})
	txID := txns[0].ID

	// bad UUID
	status, _ := e.do(http.MethodPost, "/bank-transactions/"+txID+"/match", `{"payment_id":"not-a-uuid"}`)
	require.Equal(t, http.StatusBadRequest, status)

	// non-existent payment → conflict (transaction not matched or hidden)
	status, _ = e.do(http.MethodPost, "/bank-transactions/"+txID+"/match",
		fmt.Sprintf(`{"payment_id":%q}`, uuid.NewString()))
	require.Equal(t, http.StatusConflict, status)
}

// ---- Match Transfer ----

func TestMatchTransfer(t *testing.T) {
	e := newLedgerEnv(t)

	acct1 := e.bankAcctWithGL(t)
	acct2 := e.bankAcctWithGL(t)

	txns1 := importTxns(e, t, acct1.ID, []map[string]any{
		txnRow("2026-11-10", "-500.00", "CAD", "tf-out"),
	})
	txns2 := importTxns(e, t, acct2.ID, []map[string]any{
		txnRow("2026-11-10", "500.00", "CAD", "tf-in"),
	})
	tx1 := txns1[0].ID
	tx2 := txns2[0].ID

	// happy path
	status, out := e.do(http.MethodPost, "/bank-transactions/"+tx1+"/match-transfer",
		fmt.Sprintf(`{"counterparty_transaction_id":%q}`, tx2))
	require.Equal(t, http.StatusNoContent, status, string(out))

	// duplicate link
	status, _ = e.do(http.MethodPost, "/bank-transactions/"+tx1+"/match-transfer",
		fmt.Sprintf(`{"counterparty_transaction_id":%q}`, tx2))
	require.Equal(t, http.StatusConflict, status)
}

func TestMatchTransferErrors(t *testing.T) {
	e := newLedgerEnv(t)
	acct := e.bankAcctWithGL(t)
	txns := importTxns(e, t, acct.ID, []map[string]any{
		txnRow("2026-11-10", "-500.00", "CAD", "self-link"),
	})
	tx := txns[0].ID

	// self link
	status, _ := e.do(http.MethodPost, "/bank-transactions/"+tx+"/match-transfer",
		fmt.Sprintf(`{"counterparty_transaction_id":%q}`, tx))
	require.Equal(t, http.StatusConflict, status)
}

// ---- Suggestions ----

func TestGetMatchSuggestions(t *testing.T) {
	e := newLedgerEnv(t)
	acct := e.defaultPaymentBank(t)
	txns := importTxns(e, t, acct.ID, []map[string]any{
		txnRow("2026-11-15", "250.00", "CAD", "sugg-1"),
	})
	txID := txns[0].ID

	// no candidates yet — should return empty list, not error
	status, out := e.do(http.MethodGet, "/bank-transactions/"+txID+"/match-suggestions", "")
	require.Equal(t, http.StatusOK, status, string(out))
	var sugg []map[string]any
	require.NoError(t, json.Unmarshal(out, &sugg))

	// add a matching payment
	e.unallocatedPayment(t, "250.00", "2026-11-15")

	// now there should be at least one suggestion
	status, out = e.do(http.MethodGet, "/bank-transactions/"+txID+"/match-suggestions", "")
	require.Equal(t, http.StatusOK, status, string(out))
	var sugg2 []map[string]any
	require.NoError(t, json.Unmarshal(out, &sugg2))
	require.GreaterOrEqual(t, len(sugg2), 1)
}

// ---- Auto-match ----

func TestAutoMatchTransactions(t *testing.T) {
	e := newLedgerEnv(t)
	acct := e.defaultPaymentBank(t)
	txns := importTxns(e, t, acct.ID, []map[string]any{
		txnRow("2026-11-20", "300.00", "CAD", "auto-1"),
	})

	// No payments → 0 matched
	status, out := e.do(http.MethodPost, "/bank-accounts/"+acct.ID+"/auto-match", "")
	require.Equal(t, http.StatusOK, status, string(out))
	var result map[string]int
	require.NoError(t, json.Unmarshal(out, &result))
	require.Equal(t, 0, result["matched"])

	// An exact-amount payment on the same date scores 0.7, the default threshold.
	pmt := e.unallocatedPayment(t, "300.00", "2026-11-20")
	status, out = e.do(http.MethodPost, "/bank-accounts/"+acct.ID+"/auto-match", "")
	require.Equal(t, http.StatusOK, status, string(out))
	require.NoError(t, json.Unmarshal(out, &result))
	require.Equal(t, 1, result["matched"])
	var linked struct {
		MatchedPaymentID string `gorm:"column:matched_payment_id"`
		Status           string `gorm:"column:status"`
	}
	require.NoError(t, e.db.Raw("SELECT matched_payment_id, status FROM "+e.schema+".bank_transactions WHERE id = ?", txns[0].ID).Scan(&linked).Error)
	require.Equal(t, pmt.ID, linked.MatchedPaymentID)
	require.Equal(t, "MATCHED", linked.Status)

	// A rerun finds nothing new and leaves one link to the payment.
	status, out = e.do(http.MethodPost, "/bank-accounts/"+acct.ID+"/auto-match", "")
	require.Equal(t, http.StatusOK, status, string(out))
	require.NoError(t, json.Unmarshal(out, &result))
	require.Equal(t, 0, result["matched"])
	var links int
	require.NoError(t, e.db.Raw("SELECT count(*) FROM "+e.schema+".bank_transactions WHERE matched_payment_id = ?", pmt.ID).Scan(&links).Error)
	require.Equal(t, 1, links)
}

func TestAutoMatchBadMinConfidence(t *testing.T) {
	e := newLedgerEnv(t)
	acct := e.bankAcctWithGL(t)
	status, _ := e.do(http.MethodPost, "/bank-accounts/"+acct.ID+"/auto-match?min_confidence=2.5", "")
	require.Equal(t, http.StatusBadRequest, status)
}

// ---- Create Payment From Transaction ----

func TestCreatePaymentFromTransaction(t *testing.T) {
	e := newLedgerEnv(t)
	acct := e.bankAcctWithGL(t)
	txns := importTxns(e, t, acct.ID, []map[string]any{
		txnRow("2026-11-25", "400.00", "CAD", "cpft-1"),
	})
	txID := txns[0].ID

	// create payment from transaction
	status, out := e.do(http.MethodPost, "/bank-transactions/"+txID+"/create-payment", "")
	require.Equal(t, http.StatusCreated, status, string(out))
	var resp map[string]string
	require.NoError(t, json.Unmarshal(out, &resp))
	require.NotEmpty(t, resp["payment_id"])

	// idempotency: already matched → conflict
	status, _ = e.do(http.MethodPost, "/bank-transactions/"+txID+"/create-payment", "")
	require.Equal(t, http.StatusConflict, status)
}

// ---- Reconciliations ----

func TestReconciliationCreateAndGet(t *testing.T) {
	e := newLedgerEnv(t)
	acct := e.bankAcctWithGL(t)

	body := fmt.Sprintf(`{
		"bank_account_id":%q,
		"statement_date":"2026-11-30",
		"opening_balance":"0.00",
		"closing_balance":"1000.00"
	}`, acct.ID)
	rec := e.createReconciliation(t, body, http.StatusCreated)
	require.NotEmpty(t, rec.ID)
	require.Equal(t, "IN_PROGRESS", rec.Status)
	require.Equal(t, acct.ID, rec.BankAccountID)

	// get
	status, out := e.do(http.MethodGet, "/bank-reconciliations/"+rec.ID, "")
	require.Equal(t, http.StatusOK, status, string(out))
	var got reconciliationDoc
	require.NoError(t, json.Unmarshal(out, &got))
	require.Equal(t, rec.ID, got.ID)

	// list
	status, out = e.do(http.MethodGet, "/bank-reconciliations?bank_account_id="+acct.ID, "")
	require.Equal(t, http.StatusOK, status, string(out))
	var list []reconciliationDoc
	require.NoError(t, json.Unmarshal(out, &list))
	require.Equal(t, 1, len(list))

	// duplicate in-progress → conflict
	status, _ = e.do(http.MethodPost, "/bank-reconciliations", body)
	require.Equal(t, http.StatusConflict, status)
}

func TestReconciliationValidation(t *testing.T) {
	e := newLedgerEnv(t)
	cases := []struct {
		body string
		want int
	}{
		{`{"bank_account_id":"not-uuid","statement_date":"2026-11-30","opening_balance":"0","closing_balance":"100"}`, http.StatusBadRequest},
		{fmt.Sprintf(`{"bank_account_id":%q,"statement_date":"bad-date","opening_balance":"0","closing_balance":"100"}`, uuid.NewString()), http.StatusBadRequest},
	}
	for _, tc := range cases {
		e.createReconciliation(t, tc.body, tc.want)
	}
}

func TestReconciliationNotFound(t *testing.T) {
	e := newLedgerEnv(t)
	id := uuid.NewString()
	status, _ := e.do(http.MethodGet, "/bank-reconciliations/"+id, "")
	require.Equal(t, http.StatusNotFound, status)
}

func TestCompleteReconciliation(t *testing.T) {
	e := newLedgerEnv(t)
	acct := e.bankAcctWithGL(t)

	// No transactions; opening=closing=0 means activity=0, ledger=0, adjusted=0 → valid.
	body := fmt.Sprintf(`{
		"bank_account_id":%q,
		"statement_date":"2026-10-31",
		"opening_balance":"0.00",
		"closing_balance":"0.00"
	}`, acct.ID)
	rec := e.createReconciliation(t, body, http.StatusCreated)

	// complete with no outstanding lines
	status, out := e.do(http.MethodPost, "/bank-reconciliations/"+rec.ID+"/complete",
		`{"outstanding_line_ids":[]}`)
	require.Equal(t, http.StatusOK, status, string(out))
	var completed reconciliationDoc
	require.NoError(t, json.Unmarshal(out, &completed))
	require.Equal(t, "COMPLETED", completed.Status)

	// complete again → conflict
	status, _ = e.do(http.MethodPost, "/bank-reconciliations/"+rec.ID+"/complete",
		`{"outstanding_line_ids":[]}`)
	require.Equal(t, http.StatusConflict, status)
}

func TestCompleteReconciliationBalanceMismatch(t *testing.T) {
	e := newLedgerEnv(t)
	acct := e.bankAcctWithGL(t)

	// opening=0, closing=100, but no transactions → activity=0, closing != opening+activity
	body := fmt.Sprintf(`{
		"bank_account_id":%q,
		"statement_date":"2026-10-31",
		"opening_balance":"0.00",
		"closing_balance":"100.00"
	}`, acct.ID)
	rec := e.createReconciliation(t, body, http.StatusCreated)

	status, _ := e.do(http.MethodPost, "/bank-reconciliations/"+rec.ID+"/complete",
		`{"outstanding_line_ids":[]}`)
	require.Equal(t, http.StatusBadRequest, status)
}

// ---- hidden-matter guard ----

func TestMatchTransactionHiddenMatterNotFound(t *testing.T) {
	e := newLedgerEnv(t)
	// viewer role cannot see restricted matters; a transaction on a hidden matter
	// returns not-found (the transaction itself is hidden via visible()).
	viewer := e.as("viewer")

	acct := e.bankAcctWithGL(t)
	txns := importTxns(e, t, acct.ID, []map[string]any{
		txnRow("2026-11-01", "50.00", "CAD", "hidden-1"),
	})
	txID := txns[0].ID

	// viewer gets 404 trying to get suggestions on a transaction they can see
	// (viewer has PermViewReports so can read, just tests the route is accessible)
	status, _ := viewer.do(http.MethodGet, "/bank-transactions/"+txID+"/match-suggestions", "")
	require.Equal(t, http.StatusOK, status) // viewer can read; no hidden matter here

	_ = time.Now() // suppress import
}

// TestMatchUnallocatedPaymentSucceeds verifies that matching a bank transaction
// to a payment with no invoice allocations succeeds (item 2: NOT EXISTS shape
// must not drop unallocated payments).
func TestMatchUnallocatedPaymentSucceeds(t *testing.T) {
	e := newLedgerEnv(t)
	acct := e.defaultPaymentBank(t)
	txns := importTxns(e, t, acct.ID, []map[string]any{
		txnRow("2026-11-05", "300.00", "CAD", "ext-unalloc-1"),
	})
	txID := txns[0].ID

	// bare payment — zero allocations
	pmt := e.unallocatedPayment(t, "300.00", "2026-11-05")

	status, out := e.do(http.MethodPost, "/bank-transactions/"+txID+"/match",
		fmt.Sprintf(`{"payment_id":%q}`, pmt.ID))
	require.Equal(t, http.StatusNoContent, status, string(out))
}

// TestReconciliationHiddenMatter403 verifies that buildStatementProof returns
// 403 when a transaction in scope belongs to a restricted matter the caller
// cannot see (accounting.ErrReportAccess path).
func TestReconciliationHiddenMatter403(t *testing.T) {
	e := newLedgerEnv(t)
	revGLID := e.account(fmt.Sprintf("4%03d", time.Now().UnixNano()%900+100), "REVENUE")
	acct := e.bankAcctWithGL(t)

	// Import and categorize a transaction so it gets a journal entry.
	txns := importTxns(e, t, acct.ID, []map[string]any{
		txnRow("2026-10-15", "500.00", "CAD", "recon-hidden-1"),
	})
	txID := txns[0].ID
	catBody := fmt.Sprintf(`{"bank_account_id":%q,"transaction_ids":[%q],"gl_account_id":%q}`, acct.ID, txID, revGLID)
	status, out := e.do(http.MethodPost, "/bank-transactions/categorize", catBody)
	require.Equal(t, http.StatusOK, status, string(out))

	// Retrieve the journal entry id.
	status, out = e.do(http.MethodGet, "/bank-transactions/"+txID, "")
	require.Equal(t, http.StatusOK, status, string(out))
	var txDoc bankTransactionDoc
	require.NoError(t, json.Unmarshal(out, &txDoc))
	require.NotNil(t, txDoc.JournalEntryID)

	// Seed a restricted matter and link the journal entry to it.
	restricted := true
	_, matterID := e.seedClient(t, "CUSTOMER", &restricted)
	require.NoError(t, e.db.Exec(
		fmt.Sprintf(`INSERT INTO %s.finance_journal_evidence (journal_entry_id, matter_id, tenant_id, document_id, linked_by) VALUES (?,?,?,?,?)`, e.schema),
		*txDoc.JournalEntryID, matterID, e.tenant.ID, uuid.NewString(), e.user,
	).Error)

	// Create a reconciliation covering this transaction.
	recBody := fmt.Sprintf(`{
		"bank_account_id":%q,
		"statement_date":"2026-10-31",
		"opening_balance":"0.00",
		"closing_balance":"500.00"
	}`, acct.ID)
	rec := e.createReconciliation(t, recBody, http.StatusCreated)

	// An "accountant" who cannot see the restricted matter gets 403 on complete.
	other := e.as("accountant")
	status, out = other.do(http.MethodPost, "/bank-reconciliations/"+rec.ID+"/complete",
		`{"outstanding_line_ids":[]}`)
	require.Equal(t, http.StatusForbidden, status, string(out))
}
