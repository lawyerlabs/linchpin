//go:build ee && integration

package finance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

// doH is like do but adds extra headers (key/value pairs).
func (e *ledgerEnv) doH(method, path, body string, headers ...string) (int, []byte) {
	e.t.Helper()
	var r *http.Request
	if body != "" {
		r = httptest.NewRequest(method, path, bytes.NewBufferString(body))
	} else {
		r = httptest.NewRequest(method, path, nil)
	}
	r.Header.Set("Content-Type", "application/json")
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	e.router.ServeHTTP(w, r)
	return w.Code, w.Body.Bytes()
}

// ---- bank account helpers ----

type bankAccountDoc struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	AccountNumber string  `json:"account_number"`
	BankName      string  `json:"bank_name"`
	Currency      string  `json:"currency"`
	IsActive      bool    `json:"is_active"`
	IsDefault     bool    `json:"is_default"`
	GLAccountID   *string `json:"gl_account_id"`
}

func (e *ledgerEnv) createBankAcct(t *testing.T, name, number, currency string, glAcctID *string) bankAccountDoc {
	t.Helper()
	body := fmt.Sprintf(`{"name":%q,"account_number":%q,"currency":%q}`, name, number, currency)
	if glAcctID != nil {
		body = fmt.Sprintf(`{"name":%q,"account_number":%q,"currency":%q,"gl_account_id":%q}`, name, number, currency, *glAcctID)
	}
	status, out := e.do(http.MethodPost, "/bank-accounts", body)
	require.Equal(t, http.StatusCreated, status, string(out))
	var a bankAccountDoc
	require.NoError(t, json.Unmarshal(out, &a))
	return a
}

type bankTransactionDoc struct {
	ID             string          `json:"id"`
	BankAccountID  string          `json:"bank_account_id"`
	Amount         decimal.Decimal `json:"amount"`
	Currency       string          `json:"currency"`
	Description    string          `json:"description"`
	Status         string          `json:"status"`
	JournalEntryID *string         `json:"journal_entry_id"`
}

func importTxns(e *ledgerEnv, t *testing.T, acctID string, rows []map[string]any) []bankTransactionDoc {
	t.Helper()
	raw, _ := json.Marshal(rows)
	body := fmt.Sprintf(`{"file_name":"test.csv","transactions":%s}`, string(raw))
	status, out := e.do(http.MethodPost, "/bank-accounts/"+acctID+"/import", body)
	require.Equal(t, http.StatusOK, status, string(out))

	status2, out2 := e.do(http.MethodGet, "/bank-accounts/"+acctID+"/transactions", "")
	require.Equal(t, http.StatusOK, status2, string(out2))
	var list []bankTransactionDoc
	require.NoError(t, json.Unmarshal(out2, &list))
	return list
}

func txnRow(date, amount, currency, extID string) map[string]any {
	return map[string]any{
		"date":        date,
		"amount":      amount,
		"currency":    currency,
		"description": "txn " + extID,
		"external_id": extID,
	}
}

// ---- tests ----

func TestBankAccountCRUD(t *testing.T) {
	e := newLedgerEnv(t)
	glID := e.account("1900", "ASSET")

	// create
	a := e.createBankAcct(t, "Main Chequing", "123-456-789", "CAD", &glID)
	require.NotEmpty(t, a.ID)
	require.Equal(t, "Main Chequing", a.Name)
	require.Equal(t, "CAD", a.Currency)
	require.True(t, a.IsActive)
	require.Equal(t, &glID, a.GLAccountID)

	// get
	status, body := e.do(http.MethodGet, "/bank-accounts/"+a.ID, "")
	require.Equal(t, http.StatusOK, status, string(body))
	var got bankAccountDoc
	require.NoError(t, json.Unmarshal(body, &got))
	require.Equal(t, a.ID, got.ID)

	// list
	status, body = e.do(http.MethodGet, "/bank-accounts", "")
	require.Equal(t, http.StatusOK, status, string(body))
	require.Contains(t, string(body), a.ID)

	// update
	status, body = e.do(http.MethodPut, "/bank-accounts/"+a.ID, `{"name":"Payroll Acct"}`)
	require.Equal(t, http.StatusOK, status, string(body))
	var updated bankAccountDoc
	require.NoError(t, json.Unmarshal(body, &updated))
	require.Equal(t, "Payroll Acct", updated.Name)

	// delete
	status, body = e.do(http.MethodDelete, "/bank-accounts/"+a.ID, "")
	require.Equal(t, http.StatusNoContent, status, string(body))

	// get after delete → 404
	status, body = e.do(http.MethodGet, "/bank-accounts/"+a.ID, "")
	require.Equal(t, http.StatusNotFound, status, string(body))
}

func TestBankAccountValidation(t *testing.T) {
	e := newLedgerEnv(t)
	// missing required fields
	status, body := e.do(http.MethodPost, "/bank-accounts", `{"currency":"CAD"}`)
	require.Equal(t, http.StatusBadRequest, status, string(body))

	status, body = e.do(http.MethodPost, "/bank-accounts", `{"name":"x","account_number":"1"}`)
	require.Equal(t, http.StatusCreated, status, string(body)) // currency defaults from finance settings
	require.Contains(t, string(body), `"currency":"CAD"`)

	// get unknown
	status, body = e.do(http.MethodGet, "/bank-accounts/"+uuid.NewString(), "")
	require.Equal(t, http.StatusNotFound, status, string(body))
}

func TestBankImportAndDedupe(t *testing.T) {
	e := newLedgerEnv(t)
	glID := e.account("1901", "ASSET")
	a := e.createBankAcct(t, "Import Acct", "11-22-33", "CAD", &glID)

	// import 3 rows
	rows := []map[string]any{
		txnRow("2026-10-01", "100.00", "CAD", "EXT-001"),
		txnRow("2026-10-02", "200.00", "CAD", "EXT-002"),
		txnRow("2026-10-03", "-50.00", "CAD", "EXT-003"),
	}
	status, out := e.do(http.MethodPost, "/bank-accounts/"+a.ID+"/import",
		fmt.Sprintf(`{"file_name":"oct.csv","transactions":%s}`, mustJSON(rows)))
	require.Equal(t, http.StatusOK, status, string(out))
	var res struct {
		TransactionsImported int `json:"transactions_imported"`
	}
	require.NoError(t, json.Unmarshal(out, &res))
	require.Equal(t, 3, res.TransactionsImported)

	// re-import same external_ids with skip_duplicates=true → 0 imported
	status, out = e.do(http.MethodPost, "/bank-accounts/"+a.ID+"/import",
		fmt.Sprintf(`{"file_name":"oct2.csv","skip_duplicates":true,"transactions":%s}`, mustJSON(rows)))
	require.Equal(t, http.StatusOK, status, string(out))
	var res2 struct {
		TransactionsImported int `json:"transactions_imported"`
		DuplicatesSkipped    int `json:"duplicates_skipped"`
	}
	require.NoError(t, json.Unmarshal(out, &res2))
	require.Equal(t, 0, res2.TransactionsImported)
	require.Equal(t, 3, res2.DuplicatesSkipped)

	// import history
	status, out = e.do(http.MethodGet, "/bank-accounts/"+a.ID+"/import-history", "")
	require.Equal(t, http.StatusOK, status, string(out))
	var hist []map[string]any
	require.NoError(t, json.Unmarshal(out, &hist))
	require.GreaterOrEqual(t, len(hist), 1)
}

func TestBankTransactionListAndGet(t *testing.T) {
	e := newLedgerEnv(t)
	glID := e.account("1902", "ASSET")
	a := e.createBankAcct(t, "List Acct", "55-66-77", "CAD", &glID)

	rows := []map[string]any{txnRow("2026-11-01", "75.00", "CAD", "EXT-LIST-1")}
	txns := importTxns(e, t, a.ID, rows)
	require.Len(t, txns, 1)
	require.Equal(t, "75", txns[0].Amount.String())

	// get single
	status, body := e.do(http.MethodGet, "/bank-transactions/"+txns[0].ID, "")
	require.Equal(t, http.StatusOK, status, string(body))
	var single bankTransactionDoc
	require.NoError(t, json.Unmarshal(body, &single))
	require.Equal(t, txns[0].ID, single.ID)

	// unknown → 404
	status, body = e.do(http.MethodGet, "/bank-transactions/"+uuid.NewString(), "")
	require.Equal(t, http.StatusNotFound, status, string(body))
}

func TestBankCategorizePostsBalancedEntry(t *testing.T) {
	e := newLedgerEnv(t)
	bankGLID := e.account("1903", "ASSET") // bank's ledger account
	revGLID := e.account("4900", "REVENUE")
	a := e.createBankAcct(t, "Cat Acct", "88-99-00", "CAD", &bankGLID)

	txns := importTxns(e, t, a.ID, []map[string]any{txnRow("2026-11-10", "300.00", "CAD", "EXT-CAT-1")})
	require.Len(t, txns, 1)
	txID := txns[0].ID

	body := fmt.Sprintf(`{"bank_account_id":%q,"transaction_ids":[%q],"gl_account_id":%q}`, a.ID, txID, revGLID)
	status, out := e.do(http.MethodPost, "/bank-transactions/categorize", body)
	require.Equal(t, http.StatusOK, status, string(out))

	var results []struct {
		TransactionID  string `json:"transaction_id"`
		JournalEntryID string `json:"journal_entry_id"`
	}
	require.NoError(t, json.Unmarshal(out, &results))
	require.Len(t, results, 1)
	require.Equal(t, txID, results[0].TransactionID)
	require.NotEmpty(t, results[0].JournalEntryID)

	// transaction is now MATCHED
	status2, body2 := e.do(http.MethodGet, "/bank-transactions/"+txID, "")
	require.Equal(t, http.StatusOK, status2, string(body2))
	var tx bankTransactionDoc
	require.NoError(t, json.Unmarshal(body2, &tx))
	require.Equal(t, "MATCHED", tx.Status)
	require.NotNil(t, tx.JournalEntryID)

	// trial balance must stay balanced after the posting
	_, balanced := e.trialBalance(t)
	require.True(t, balanced)
}

func TestBankCategorizeIdempotentReplay(t *testing.T) {
	e := newLedgerEnv(t)
	bankGLID := e.account("1904", "ASSET")
	revGLID := e.account("4901", "REVENUE")
	a := e.createBankAcct(t, "Idem Acct", "11-22-44", "CAD", &bankGLID)

	txns := importTxns(e, t, a.ID, []map[string]any{txnRow("2026-11-11", "150.00", "CAD", "EXT-IDEM-1")})
	require.Len(t, txns, 1)
	txID := txns[0].ID
	idemKey := "test-idem-" + uuid.NewString()

	reqBody := fmt.Sprintf(`{"bank_account_id":%q,"transaction_ids":[%q],"gl_account_id":%q}`, a.ID, txID, revGLID)

	// first call
	status, out := e.doH(http.MethodPost, "/bank-transactions/categorize", reqBody, "Idempotency-Key", idemKey)
	require.Equal(t, http.StatusOK, status, string(out))
	var r1 []struct {
		JournalEntryID string `json:"journal_entry_id"`
	}
	require.NoError(t, json.Unmarshal(out, &r1))
	require.Len(t, r1, 1)
	entryID := r1[0].JournalEntryID

	// replay with same key — should return same response, no double-posting
	status2, out2 := e.doH(http.MethodPost, "/bank-transactions/categorize", reqBody, "Idempotency-Key", idemKey)
	require.Equal(t, http.StatusOK, status2, string(out2))
	var r2 []struct {
		JournalEntryID string `json:"journal_entry_id"`
	}
	require.NoError(t, json.Unmarshal(out2, &r2))
	require.Len(t, r2, 1)
	require.Equal(t, entryID, r2[0].JournalEntryID)
}

func TestBankUncategorizeReverses(t *testing.T) {
	e := newLedgerEnv(t)
	bankGLID := e.account("1905", "ASSET")
	revGLID := e.account("4902", "REVENUE")
	a := e.createBankAcct(t, "Uncat Acct", "33-44-55", "CAD", &bankGLID)

	txns := importTxns(e, t, a.ID, []map[string]any{txnRow("2026-11-12", "200.00", "CAD", "EXT-UNCAT-1")})
	txID := txns[0].ID

	// categorize first
	catBody := fmt.Sprintf(`{"bank_account_id":%q,"transaction_ids":[%q],"gl_account_id":%q}`, a.ID, txID, revGLID)
	status, out := e.do(http.MethodPost, "/bank-transactions/categorize", catBody)
	require.Equal(t, http.StatusOK, status, string(out))

	// uncategorize
	uncatBody := fmt.Sprintf(`{"transaction_ids":[%q],"reason":"wrong account"}`, txID)
	status, out = e.do(http.MethodPost, "/bank-transactions/uncategorize", uncatBody)
	require.Equal(t, http.StatusOK, status, string(out))

	// transaction is back to UNMATCHED
	status, out = e.do(http.MethodGet, "/bank-transactions/"+txID, "")
	require.Equal(t, http.StatusOK, status, string(out))
	var tx bankTransactionDoc
	require.NoError(t, json.Unmarshal(out, &tx))
	require.Equal(t, "UNMATCHED", tx.Status)
	require.Nil(t, tx.JournalEntryID)

	// trial balance stays balanced after void/reversal
	_, balanced := e.trialBalance(t)
	require.True(t, balanced)
}

func TestBankReviewUpdateFields(t *testing.T) {
	e := newLedgerEnv(t)
	glID := e.account("1906", "ASSET")
	a := e.createBankAcct(t, "Review Acct", "66-77-88", "CAD", &glID)

	txns := importTxns(e, t, a.ID, []map[string]any{txnRow("2026-11-15", "50.00", "CAD", "EXT-REV-1")})
	txID := txns[0].ID

	note := "needs second look"
	followUp := "EVIDENCE_REQUIRED"
	reviewBody := fmt.Sprintf(`{"follow_up_status":%q,"review_note":%q}`, followUp, note)
	status, out := e.do(http.MethodPost, "/bank-transactions/"+txID+"/review", reviewBody)
	require.Equal(t, http.StatusOK, status, string(out))
	require.Contains(t, string(out), note)
	require.Contains(t, strings.ToUpper(string(out)), followUp)
}

func TestBankHiddenMatterDoesNotLeak(t *testing.T) {
	e := newLedgerEnv(t)
	bankGLID := e.account("1907", "ASSET")
	revGLID := e.account("4903", "REVENUE")
	a := e.createBankAcct(t, "Hidden Acct", "77-88-99", "CAD", &bankGLID)

	// import and categorize a transaction (creates a journal entry)
	txns := importTxns(e, t, a.ID, []map[string]any{txnRow("2026-11-20", "400.00", "CAD", "EXT-HIDDEN-1")})
	txID := txns[0].ID

	catBody := fmt.Sprintf(`{"bank_account_id":%q,"transaction_ids":[%q],"gl_account_id":%q}`, a.ID, txID, revGLID)
	status, out := e.do(http.MethodPost, "/bank-transactions/categorize", catBody)
	require.Equal(t, http.StatusOK, status, string(out))

	// owner can see the transaction
	status, out = e.do(http.MethodGet, "/bank-transactions/"+txID, "")
	require.Equal(t, http.StatusOK, status, string(out))
	require.Contains(t, string(out), txID)

	// seed a restricted matter and manually link the journal entry to it via evidence
	restricted := true
	_, matterID := e.seedClient(t, "CUSTOMER", &restricted)
	status2, out2 := e.do(http.MethodGet, "/bank-transactions/"+txID, "")
	require.Equal(t, http.StatusOK, status2, string(out2))
	var tx bankTransactionDoc
	require.NoError(t, json.Unmarshal(out2, &tx))
	require.NotNil(t, tx.JournalEntryID)
	entryID := *tx.JournalEntryID

	// link the entry to the restricted matter via finance_journal_evidence
	require.NoError(t, e.db.Exec(
		fmt.Sprintf(`INSERT INTO %s.finance_journal_evidence (journal_entry_id, matter_id, tenant_id, document_id, linked_by) VALUES (?,?,?,?,?)`, e.schema),
		entryID, matterID, e.tenant.ID, uuid.NewString(), e.user,
	).Error)

	// an "accountant" who cannot see the restricted matter cannot see this transaction
	other := e.as("accountant")
	// owner can still see it; other cannot access the matter, so the transaction is hidden
	status3, out3 := other.do(http.MethodGet, "/bank-accounts/"+a.ID+"/transactions", "")
	require.Equal(t, http.StatusOK, status3, string(out3))
	// the hidden transaction must NOT appear in the list for the restricted user
	require.NotContains(t, string(out3), txID)
	// the owner, who can see the matter, still sees it
	status4, out4 := e.do(http.MethodGet, "/bank-accounts/"+a.ID+"/transactions", "")
	require.Equal(t, http.StatusOK, status4, string(out4))
	require.Contains(t, string(out4), txID)
	status5, out5 := other.do(http.MethodGet, "/bank-transactions/"+txID, "")
	require.Equal(t, http.StatusNotFound, status5, string(out5))
}

func TestBankCategorizeValidationErrors(t *testing.T) {
	e := newLedgerEnv(t)
	bankGLID := e.account("1908", "ASSET")
	a := e.createBankAcct(t, "Val Acct", "10-20-30", "CAD", &bankGLID)

	txns := importTxns(e, t, a.ID, []map[string]any{txnRow("2026-11-25", "100.00", "CAD", "EXT-VAL-1")})
	txID := txns[0].ID

	// wrong account type (ASSET instead of REVENUE for inflow) → 400
	assetGLID := e.account("1909", "ASSET")
	body := fmt.Sprintf(`{"bank_account_id":%q,"transaction_ids":[%q],"gl_account_id":%q}`, a.ID, txID, assetGLID)
	status, out := e.do(http.MethodPost, "/bank-transactions/categorize", body)
	require.Equal(t, http.StatusBadRequest, status, string(out))

	// empty transaction_ids → 400
	status, out = e.do(http.MethodPost, "/bank-transactions/categorize",
		fmt.Sprintf(`{"bank_account_id":%q,"transaction_ids":[],"gl_account_id":%q}`, a.ID, assetGLID))
	require.Equal(t, http.StatusBadRequest, status, string(out))

	// duplicate transaction_ids in request → 400
	revGLID := e.account("4904", "REVENUE")
	body2 := fmt.Sprintf(`{"bank_account_id":%q,"transaction_ids":[%q,%q],"gl_account_id":%q}`, a.ID, txID, txID, revGLID)
	status, out = e.do(http.MethodPost, "/bank-transactions/categorize", body2)
	require.Equal(t, http.StatusBadRequest, status, string(out))
}

func TestBankCategorizeAlreadyMatchedConflict(t *testing.T) {
	e := newLedgerEnv(t)
	bankGLID := e.account("1110", "ASSET")
	revGLID := e.account("4905", "REVENUE")
	a := e.createBankAcct(t, "Conflict Acct", "40-50-60", "CAD", &bankGLID)

	txns := importTxns(e, t, a.ID, []map[string]any{txnRow("2026-11-26", "50.00", "CAD", "EXT-CONF-1")})
	txID := txns[0].ID

	body := fmt.Sprintf(`{"bank_account_id":%q,"transaction_ids":[%q],"gl_account_id":%q}`, a.ID, txID, revGLID)
	// first categorize succeeds
	status, out := e.do(http.MethodPost, "/bank-transactions/categorize", body)
	require.Equal(t, http.StatusOK, status, string(out))

	// second categorize (no idempotency key) → 409
	status, out = e.do(http.MethodPost, "/bank-transactions/categorize", body)
	require.Equal(t, http.StatusConflict, status, string(out))
}

// mustJSON marshals v or panics — test helper only.
func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}
