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

	"github.com/lawyerlabs/linchpin/ee/finance/internal/expenses"
)

// expenseDoc mirrors the JSON shape of Expense for test assertions.
type expenseDoc struct {
	ID              string          `json:"id"`
	ExpenseNumber   string          `json:"expense_number"`
	Status          string          `json:"status"`
	Merchant        string          `json:"merchant"`
	Amount          decimal.Decimal `json:"amount"`
	Currency        string          `json:"currency"`
	ExchangeRate    decimal.Decimal `json:"exchange_rate"`
	BaseAmount      decimal.Decimal `json:"base_amount"`
	JournalEntryID  *string         `json:"journal_entry_id"`
	RequiresReceipt bool            `json:"requires_receipt"`
	RejectionReason string          `json:"rejection_reason"`
}

func (e *ledgerEnv) createExpenseRaw(t *testing.T, body string, want int) expenseDoc {
	t.Helper()
	status, out := e.do(http.MethodPost, "/expenses", body)
	require.Equal(t, want, status, string(out))
	var d expenseDoc
	_ = json.Unmarshal(out, &d)
	return d
}

func (e *ledgerEnv) expenseAction(t *testing.T, id, action string, body string, want int) expenseDoc {
	t.Helper()
	if body == "" {
		body = "{}"
	}
	status, out := e.do(http.MethodPost, "/expenses/"+id+"/"+action, body)
	require.Equal(t, want, status, string(out))
	var d expenseDoc
	_ = json.Unmarshal(out, &d)
	return d
}

func (e *ledgerEnv) getExpenseDoc(t *testing.T, id string) expenseDoc {
	t.Helper()
	status, out := e.do(http.MethodGet, "/expenses/"+id, "")
	require.Equal(t, http.StatusOK, status, string(out))
	var d expenseDoc
	require.NoError(t, json.Unmarshal(out, &d))
	return d
}

// seedExpenseAccounts returns (expenseAccountID, paymentAccountID).
// Uses codes 6100/1900; 5900 is pre-seeded by migration 003 and must not be re-created.
func (e *ledgerEnv) seedExpenseAccounts(t *testing.T) (string, string) {
	t.Helper()
	pay := e.account("1900", "ASSET")
	exp := e.account("6100", "EXPENSE")
	return exp, pay
}

// TestExpenseHappyPath exercises create→submit→approve→post and checks the balanced journal entry.
func TestExpenseHappyPath(t *testing.T) {
	e := newLedgerEnv(t)
	expAcct, payAcct := e.seedExpenseAccounts(t)

	// Create
	body := fmt.Sprintf(`{"expense_date":"2026-11-01","merchant":"Staples","amount":"120.00",`+
		`"currency":"CAD","expense_account_id":%q,"payment_account_id":%q,"requires_receipt":false}`,
		expAcct, payAcct)
	exp := e.createExpenseRaw(t, body, http.StatusCreated)
	require.Equal(t, "EXP-00001", exp.ExpenseNumber)
	require.Equal(t, "DRAFT", exp.Status)
	require.Equal(t, "120", exp.Amount.String())

	// Submit
	exp = e.expenseAction(t, exp.ID, "submit", "", http.StatusOK)
	require.Equal(t, "SUBMITTED", exp.Status)

	// Approve
	exp = e.expenseAction(t, exp.ID, "approve", "", http.StatusOK)
	require.Equal(t, "APPROVED", exp.Status)

	// Post
	exp = e.expenseAction(t, exp.ID, "post", "", http.StatusOK)
	require.Equal(t, "POSTED", exp.Status)
	require.NotNil(t, exp.JournalEntryID, "journal entry must be set after posting")

	// Trial balance must be balanced
	_, balanced := e.trialBalance(t)
	require.True(t, balanced, "trial balance must be balanced after expense posting")

	// Verify via GET
	got := e.getExpenseDoc(t, exp.ID)
	require.Equal(t, "POSTED", got.Status)
}

// TestExpenseIllegalTransitions checks 409 for bad status moves.
func TestExpenseIllegalTransitions(t *testing.T) {
	e := newLedgerEnv(t)
	expAcct, payAcct := e.seedExpenseAccounts(t)

	body := fmt.Sprintf(`{"expense_date":"2026-11-01","merchant":"Office Depot","amount":"50.00",`+
		`"expense_account_id":%q,"payment_account_id":%q,"requires_receipt":false}`, expAcct, payAcct)
	exp := e.createExpenseRaw(t, body, http.StatusCreated)

	// Cannot approve while DRAFT
	e.expenseAction(t, exp.ID, "approve", "", http.StatusConflict)

	// Cannot post while DRAFT
	e.expenseAction(t, exp.ID, "post", "", http.StatusConflict)

	// Cannot reject while DRAFT
	e.expenseAction(t, exp.ID, "reject", `{"reason":"nope"}`, http.StatusConflict)

	// Submit succeeds
	exp = e.expenseAction(t, exp.ID, "submit", "", http.StatusOK)

	// Cannot submit again from SUBMITTED
	e.expenseAction(t, exp.ID, "submit", "", http.StatusConflict)

	// Approve succeeds
	exp = e.expenseAction(t, exp.ID, "approve", "", http.StatusOK)

	// Post succeeds
	exp = e.expenseAction(t, exp.ID, "post", "", http.StatusOK)

	// Cannot post again (already POSTED)
	e.expenseAction(t, exp.ID, "post", "", http.StatusConflict)
}

// TestExpenseValidation checks 400 for missing/invalid fields.
func TestExpenseValidation(t *testing.T) {
	e := newLedgerEnv(t)
	expAcct, payAcct := e.seedExpenseAccounts(t)

	cases := []struct {
		name string
		body string
	}{
		{"missing merchant", fmt.Sprintf(`{"amount":"10","expense_account_id":%q,"payment_account_id":%q}`, expAcct, payAcct)},
		{"missing expense_account_id", fmt.Sprintf(`{"merchant":"x","amount":"10","payment_account_id":%q}`, payAcct)},
		{"missing payment_account_id", fmt.Sprintf(`{"merchant":"x","amount":"10","expense_account_id":%q}`, expAcct)},
		{"zero amount", fmt.Sprintf(`{"merchant":"x","amount":"0","expense_account_id":%q,"payment_account_id":%q}`, expAcct, payAcct)},
		{"bad currency", fmt.Sprintf(`{"merchant":"x","amount":"10","currency":"TOOLONG","expense_account_id":%q,"payment_account_id":%q}`, expAcct, payAcct)},
		{"reject missing reason", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "reject missing reason" {
				body := fmt.Sprintf(`{"merchant":"Acme","amount":"10","expense_account_id":%q,"payment_account_id":%q,"requires_receipt":false}`, expAcct, payAcct)
				exp := e.createExpenseRaw(t, body, http.StatusCreated)
				e.expenseAction(t, exp.ID, "submit", "", http.StatusOK)
				e.expenseAction(t, exp.ID, "reject", `{"reason":""}`, http.StatusBadRequest)
				return
			}
			e.createExpenseRaw(t, tc.body, http.StatusBadRequest)
		})
	}
}

// TestExpenseRejectAndResubmit exercises the REJECTED→SUBMITTED re-flow.
func TestExpenseRejectAndResubmit(t *testing.T) {
	e := newLedgerEnv(t)
	expAcct, payAcct := e.seedExpenseAccounts(t)

	body := fmt.Sprintf(`{"expense_date":"2026-11-01","merchant":"Amazon","amount":"75.00",`+
		`"expense_account_id":%q,"payment_account_id":%q,"requires_receipt":false}`, expAcct, payAcct)
	exp := e.createExpenseRaw(t, body, http.StatusCreated)
	e.expenseAction(t, exp.ID, "submit", "", http.StatusOK)
	exp = e.expenseAction(t, exp.ID, "reject", `{"reason":"missing info"}`, http.StatusOK)
	require.Equal(t, "REJECTED", exp.Status)
	require.Equal(t, "missing info", exp.RejectionReason)

	// Resubmit from REJECTED
	exp = e.expenseAction(t, exp.ID, "submit", "", http.StatusOK)
	require.Equal(t, "SUBMITTED", exp.Status)
}

// TestExpenseWrongAccountType ensures 400 at create for wrong or unknown accounts and unknown contacts.
func TestExpenseWrongAccountType(t *testing.T) {
	e := newLedgerEnv(t)
	// Use a REVENUE account as expense_account_id — wrong type
	wrongAcct := e.account("4900", "REVENUE")
	payAcct := e.account("1950", "ASSET")

	body := fmt.Sprintf(`{"expense_date":"2026-11-01","merchant":"Bad Type","amount":"10.00",`+
		`"expense_account_id":%q,"payment_account_id":%q,"requires_receipt":false}`, wrongAcct, payAcct)
	// Create must fail: expense account is REVENUE, not EXPENSE.
	e.createExpenseRaw(t, body, http.StatusBadRequest)

	// Unknown account and unknown contact are 400, and the response does not echo the ID.
	missing := "00000000-0000-0000-0000-000000000001"
	expAcct := e.account("6150", "EXPENSE")
	status, out := e.do(http.MethodPost, "/expenses", fmt.Sprintf(`{"expense_date":"2026-11-01","merchant":"X","amount":"10.00",`+
		`"expense_account_id":%q,"payment_account_id":%q}`, missing, payAcct))
	require.Equal(t, http.StatusBadRequest, status, string(out))
	require.NotContains(t, string(out), missing)
	status, out = e.do(http.MethodPost, "/expenses", fmt.Sprintf(`{"expense_date":"2026-11-01","merchant":"X","amount":"10.00",`+
		`"expense_account_id":%q,"payment_account_id":%q,"contact_id":%q}`, expAcct, payAcct, missing))
	require.Equal(t, http.StatusBadRequest, status, string(out))
	require.NotContains(t, string(out), missing)
}

// TestExpenseList verifies list filtering by status.
func TestExpenseList(t *testing.T) {
	e := newLedgerEnv(t)
	expAcct, payAcct := e.seedExpenseAccounts(t)

	for i := 0; i < 3; i++ {
		body := fmt.Sprintf(`{"expense_date":"%s","merchant":"Vendor %d","amount":"10.00",`+
			`"expense_account_id":%q,"payment_account_id":%q,"requires_receipt":false}`,
			time.Now().Format("2006-01-02"), i, expAcct, payAcct)
		e.createExpenseRaw(t, body, http.StatusCreated)
	}

	status, out := e.do(http.MethodGet, "/expenses", "")
	require.Equal(t, http.StatusOK, status, string(out))
	var list []expenseDoc
	require.NoError(t, json.Unmarshal(out, &list))
	require.Len(t, list, 3)

	status, out = e.do(http.MethodGet, "/expenses?status=SUBMITTED", "")
	require.Equal(t, http.StatusOK, status)
	require.NoError(t, json.Unmarshal(out, &list))
	require.Empty(t, list)
}

// TestExpenseNotFound verifies 404 for unknown expense.
func TestExpenseNotFound(t *testing.T) {
	e := newLedgerEnv(t)
	status, _ := e.do(http.MethodGet, "/expenses/"+uuid.NewString(), "")
	require.Equal(t, http.StatusNotFound, status)
}

// TestExpenseNumberSequential verifies sequential numbering.
func TestExpenseNumberSequential(t *testing.T) {
	e := newLedgerEnv(t)
	expAcct, payAcct := e.seedExpenseAccounts(t)
	body := fmt.Sprintf(`{"merchant":"A","amount":"5","expense_account_id":%q,"payment_account_id":%q,"requires_receipt":false}`, expAcct, payAcct)
	a := e.createExpenseRaw(t, body, http.StatusCreated)
	b := e.createExpenseRaw(t, body, http.StatusCreated)
	require.Equal(t, "EXP-00001", a.ExpenseNumber)
	require.Equal(t, "EXP-00002", b.ExpenseNumber)
}

// TestExpenseJournalEntryOwnedByExpense ensures generic journal routes cannot touch the entry.
func TestExpenseJournalEntryOwnedByExpense(t *testing.T) {
	e := newLedgerEnv(t)
	expAcct, payAcct := e.seedExpenseAccounts(t)

	body := fmt.Sprintf(`{"expense_date":"2026-11-01","merchant":"Test Co","amount":"50.00",`+
		`"expense_account_id":%q,"payment_account_id":%q,"requires_receipt":false}`, expAcct, payAcct)
	exp := e.createExpenseRaw(t, body, http.StatusCreated)
	e.expenseAction(t, exp.ID, "submit", "", http.StatusOK)
	e.expenseAction(t, exp.ID, "approve", "", http.StatusOK)
	posted := e.expenseAction(t, exp.ID, "post", "", http.StatusOK)
	require.NotNil(t, posted.JournalEntryID)

	// Generic void route must reject EXPENSE-owned entry
	status, out := e.do(http.MethodPost, "/journal-entries/"+*posted.JournalEntryID+"/void", `{"reason":"test"}`)
	require.Equal(t, http.StatusConflict, status, string(out))

	// Generic journal create must reject source_type EXPENSE
	status, out = e.do(http.MethodPost, "/journal-entries", `{"description":"x","source_type":"EXPENSE","lines":[]}`)
	require.Equal(t, http.StatusBadRequest, status, string(out))
}

// Compile-time guard: ErrNotFound is used by tests via the expenses package symbol.
var _ = expenses.ErrNotFound
