//go:build ee && integration

package finance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/expenses"
)

// seedReceipt inserts a PENDING core upload on a new matter, as core /files stores it, and returns
// the document and matter IDs.
func (e *ledgerEnv) seedReceipt(t *testing.T, restricted bool) (docID, matterID string) {
	t.Helper()
	_, matterID = e.seedClient(t, "CUSTOMER", &restricted)
	docID = uuid.NewString()
	require.NoError(t, e.db.Exec(fmt.Sprintf(`INSERT INTO %s.documents
		(id, tenant_id, entity_type, entity_id, document_type, file_name, content_type, file_size, storage_key, review_status, uploaded_by, lifecycle_status)
		VALUES (?,?,'matter',?,'supporting_document','secret-receipt.pdf','application/pdf',1,?,'PENDING',?,'ACTIVE')`, e.schema),
		docID, e.tenant.ID, matterID, "k-"+docID, e.user).Error)
	return docID, matterID
}

func (e *ledgerEnv) draftExpense(t *testing.T) expenseDoc {
	t.Helper()
	expAcct, payAcct := e.seedExpenseAccounts(t)
	return e.createExpenseRaw(t, fmt.Sprintf(`{"expense_date":"2026-11-01","merchant":"Staples","amount":"120.00",`+
		`"expense_account_id":%q,"payment_account_id":%q,"requires_receipt":true}`, expAcct, payAcct), http.StatusCreated)
}

func (e *ledgerEnv) receipts(t *testing.T, expenseID string) []expenses.Receipt {
	t.Helper()
	status, body := e.do(http.MethodGet, "/expenses/"+expenseID+"/receipts", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var out []expenses.Receipt
	require.NoError(t, json.Unmarshal(body, &out))
	return out
}

func TestExpenseReceiptAttachListDetach(t *testing.T) {
	e := newLedgerEnv(t)
	exp := e.draftExpense(t)
	docID, matterID := e.seedReceipt(t, false)

	status, body := e.do(http.MethodPost, "/expenses/"+exp.ID+"/receipts", fmt.Sprintf(`{"document_id":%q}`, docID))
	require.Equal(t, http.StatusCreated, status, string(body))
	status, body = e.do(http.MethodPost, "/expenses/"+exp.ID+"/receipts", fmt.Sprintf(`{"document_id":%q}`, docID))
	require.Equal(t, http.StatusConflict, status, "one link per (expense, document): %s", body)

	list := e.receipts(t, exp.ID)
	require.Len(t, list, 1)
	require.Equal(t, docID, list[0].DocumentID)
	require.Equal(t, matterID, list[0].MatterID)
	require.Equal(t, "secret-receipt.pdf", list[0].FileName)
	require.Equal(t, e.user, list[0].LinkedBy)

	status, body = e.do(http.MethodDelete, "/expenses/"+exp.ID+"/receipts/"+docID, "")
	require.Equal(t, http.StatusNoContent, status, string(body))
	require.Empty(t, e.receipts(t, exp.ID))
	status, _ = e.do(http.MethodDelete, "/expenses/"+exp.ID+"/receipts/"+docID, "")
	require.Equal(t, http.StatusNotFound, status)

	status, _ = e.do(http.MethodPost, "/expenses/"+exp.ID+"/receipts", `{"document_id":"nope"}`)
	require.Equal(t, http.StatusBadRequest, status)
}

func TestExpenseReceiptViewerRefused(t *testing.T) {
	e := newLedgerEnv(t)
	exp := e.draftExpense(t)
	docID, _ := e.seedReceipt(t, false)

	// Viewers lack create_entries at the host; the domain also refuses them the matter write lock.
	viewer := e.as("viewer")
	status, body := viewer.do(http.MethodPost, "/expenses/"+exp.ID+"/receipts", fmt.Sprintf(`{"document_id":%q}`, docID))
	require.Equal(t, http.StatusNotFound, status, string(body))
	require.Empty(t, e.receipts(t, exp.ID))

	e.do(http.MethodPost, "/expenses/"+exp.ID+"/receipts", fmt.Sprintf(`{"document_id":%q}`, docID))
	status, body = viewer.do(http.MethodDelete, "/expenses/"+exp.ID+"/receipts/"+docID, "")
	require.Equal(t, http.StatusNotFound, status, string(body))
	require.Len(t, e.receipts(t, exp.ID), 1)
}

func TestExpenseReceiptRestrictedDocumentRefusedWithoutLeak(t *testing.T) {
	e := newLedgerEnv(t)
	exp := e.draftExpense(t)
	hiddenDoc, hiddenMatter := e.seedReceipt(t, true)
	accountant := e.as("accountant")

	status, body := accountant.do(http.MethodPost, "/expenses/"+exp.ID+"/receipts", fmt.Sprintf(`{"document_id":%q}`, hiddenDoc))
	require.Equal(t, http.StatusNotFound, status, string(body))
	// The refusal matches a document that does not exist at all.
	missing, missingBody := accountant.do(http.MethodPost, "/expenses/"+exp.ID+"/receipts", fmt.Sprintf(`{"document_id":%q}`, uuid.NewString()))
	require.Equal(t, missing, status)
	require.JSONEq(t, string(missingBody), string(body))
	for _, secret := range []string{hiddenMatter, "secret-receipt.pdf"} {
		require.NotContains(t, string(body), secret)
	}
	require.Empty(t, e.receipts(t, exp.ID))

	// A document in another workspace is equally unknown.
	other := newLedgerEnv(t)
	otherDoc, _ := other.seedReceipt(t, false)
	status, _ = e.do(http.MethodPost, "/expenses/"+exp.ID+"/receipts", fmt.Sprintf(`{"document_id":%q}`, otherDoc))
	require.Equal(t, http.StatusNotFound, status)
}

func TestExpenseReceiptPostedKeepsLinksAndRefusesDetach(t *testing.T) {
	e := newLedgerEnv(t)
	exp := e.draftExpense(t)
	first, _ := e.seedReceipt(t, false)
	second, _ := e.seedReceipt(t, false)
	status, body := e.do(http.MethodPost, "/expenses/"+exp.ID+"/receipts", fmt.Sprintf(`{"document_id":%q}`, first))
	require.Equal(t, http.StatusCreated, status, string(body))
	e.expenseAction(t, exp.ID, "submit", "", http.StatusOK)
	e.expenseAction(t, exp.ID, "approve", "", http.StatusOK)
	// PENDING receipts do not block posting: posting never runs the journal evidence check.
	exp = e.expenseAction(t, exp.ID, "post", "", http.StatusOK)
	require.NotNil(t, exp.JournalEntryID)

	status, body = e.do(http.MethodDelete, "/expenses/"+exp.ID+"/receipts/"+first, "")
	require.Equal(t, http.StatusConflict, status, string(body))
	// Attaching to a posted expense is allowed.
	status, body = e.do(http.MethodPost, "/expenses/"+exp.ID+"/receipts", fmt.Sprintf(`{"document_id":%q}`, second))
	require.Equal(t, http.StatusCreated, status, string(body))
	require.Len(t, e.receipts(t, exp.ID), 2)
}

func TestExpenseReceiptRestrictedMatterHidesExpense(t *testing.T) {
	e := newLedgerEnv(t)
	exp := e.draftExpense(t)
	hiddenDoc, hiddenMatter := e.seedReceipt(t, true)
	status, body := e.do(http.MethodPost, "/expenses/"+exp.ID+"/receipts", fmt.Sprintf(`{"document_id":%q}`, hiddenDoc))
	require.Equal(t, http.StatusCreated, status, string(body))
	accountant := e.as("accountant")
	granted := e.as("accountant")
	require.NoError(t, e.db.Exec(fmt.Sprintf(`INSERT INTO %s.matter_access (tenant_id, matter_id, user_id) VALUES (?,?,?)`, e.schema),
		e.tenant.ID, hiddenMatter, granted.user).Error)

	hidden := func(env *ledgerEnv) {
		t.Helper()
		status, body := env.do(http.MethodGet, "/expenses", "")
		require.Equal(t, http.StatusOK, status, string(body))
		require.NotContains(t, string(body), exp.ID)
		for _, path := range []string{"/expenses/" + exp.ID, "/expenses/" + exp.ID + "/receipts"} {
			status, body = env.do(http.MethodGet, path, "")
			require.Equal(t, http.StatusNotFound, status, path)
			require.NotContains(t, string(body), hiddenDoc)
		}
		status, _ = env.do(http.MethodPost, "/expenses/"+exp.ID+"/submit", "{}")
		require.Equal(t, http.StatusNotFound, status)
	}
	hidden(accountant)
	require.Equal(t, exp.ID, granted.getExpenseDoc(t, exp.ID).ID)
	require.Len(t, granted.receipts(t, exp.ID), 1)

	// Approved: the forecast lists it, so a caller who cannot see it is refused the forecast.
	e.expenseAction(t, exp.ID, "submit", "", http.StatusOK)
	e.expenseAction(t, exp.ID, "approve", "", http.StatusOK)
	status, body = accountant.do(http.MethodGet, "/reports/cash-forecast?as_of_date=2026-11-15", "")
	require.Equal(t, http.StatusForbidden, status, string(body))
	require.NotContains(t, string(body), exp.ExpenseNumber)
	status, body = granted.do(http.MethodGet, "/reports/cash-forecast?as_of_date=2026-11-15", "")
	require.Equal(t, http.StatusOK, status, string(body))

	// Posted: the journal entry carries the receipt's matter, so ledger reports refuse it too.
	exp = e.expenseAction(t, exp.ID, "post", "", http.StatusOK)
	hidden(accountant)
	status, _ = accountant.do(http.MethodGet, "/journal-entries/"+*exp.JournalEntryID, "")
	require.Equal(t, http.StatusNotFound, status)
	status, body = accountant.do(http.MethodGet, "/reports/trial-balance?as_of_date=2026-11-30", "")
	require.Equal(t, http.StatusForbidden, status, string(body))
	status, body = granted.do(http.MethodGet, "/reports/trial-balance?as_of_date=2026-11-30", "")
	require.Equal(t, http.StatusOK, status, string(body))
}

func TestExpenseApprovalRequiresReceipt(t *testing.T) {
	e := newLedgerEnv(t)
	expAcct, payAcct := e.seedExpenseAccounts(t)
	expense := func(merchant string, requiresReceipt bool) expenseDoc {
		return e.createExpenseRaw(t, fmt.Sprintf(`{"expense_date":"2026-11-01","merchant":%q,"amount":"8.00",`+
			`"expense_account_id":%q,"payment_account_id":%q,"requires_receipt":%t}`, merchant, expAcct, payAcct, requiresReceipt), http.StatusCreated)
	}
	exp := expense("Staples", true)
	e.expenseAction(t, exp.ID, "submit", "", http.StatusOK)
	e.expenseAction(t, exp.ID, "approve", "", http.StatusConflict)

	// A receipt whose document has been archived does not count.
	docID, _ := e.seedReceipt(t, false)
	status, body := e.do(http.MethodPost, "/expenses/"+exp.ID+"/receipts", fmt.Sprintf(`{"document_id":%q}`, docID))
	require.Equal(t, http.StatusCreated, status, string(body))
	require.NoError(t, e.db.Exec(fmt.Sprintf(`UPDATE %s.documents SET lifecycle_status = 'ARCHIVED' WHERE id = ?`, e.schema), docID).Error)
	e.expenseAction(t, exp.ID, "approve", "", http.StatusConflict)

	require.NoError(t, e.db.Exec(fmt.Sprintf(`UPDATE %s.documents SET lifecycle_status = 'ACTIVE' WHERE id = ?`, e.schema), docID).Error)
	exp = e.expenseAction(t, exp.ID, "approve", "", http.StatusOK)
	require.Equal(t, string(expenses.StatusApproved), exp.Status)

	// An expense that does not require a receipt is approved without one.
	free := expense("Parking", false)
	e.expenseAction(t, free.ID, "submit", "", http.StatusOK)
	e.expenseAction(t, free.ID, "approve", "", http.StatusOK)
}
