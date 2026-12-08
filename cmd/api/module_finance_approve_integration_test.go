//go:build ee && integration

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

// approveEnv wraps financeRouterEnv with one token per role on the same workspace.
type approveEnv struct {
	*financeRouterEnv
	base                          string
	owner, admin, accountant      string
	cash, revenue, expense, payGL string
}

func newApproveEnv(t *testing.T) *approveEnv {
	env := newFinanceRouterEnv(t)
	e := &approveEnv{financeRouterEnv: env, base: "/api/v1/tenants/" + env.tenant.ID + "/modules/finance"}
	e.owner = env.signIn(env.tenant.ID, "owner")
	e.admin = env.signIn(env.tenant.ID, "admin")
	e.accountant = env.signIn(env.tenant.ID, "accountant")
	e.cash = env.createAccount(e.owner, e.base, "1000", "ASSET")
	e.revenue = env.createAccount(e.owner, e.base, "4000", "REVENUE")
	e.expense = env.createAccount(e.owner, e.base, "6100", "EXPENSE")
	e.payGL = env.createAccount(e.owner, e.base, "1900", "ASSET")
	return e
}

// must sends body as token, requires status want, and returns the decoded "id" if any.
func (e *approveEnv) must(token, method, path, body string, want int) string {
	e.t.Helper()
	status, out := e.call(token, method, e.base+path, body)
	require.Equal(e.t, want, status, "%s %s: %s", method, path, out)
	var doc struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(out, &doc)
	return doc.ID
}

func (e *approveEnv) entryBody() string {
	return fmt.Sprintf(`{"entry_date":"2026-11-02","description":"sale","lines":[
		{"account_id":%q,"debit_amount":"10","credit_amount":"0"},
		{"account_id":%q,"debit_amount":"0","credit_amount":"10"}]}`, e.cash, e.revenue)
}

// Manual journal entries: accountants draft, only owners and admins post and void.
func TestApproveEntriesJournalPostAndVoid(t *testing.T) {
	e := newApproveEnv(t)
	id := e.must(e.accountant, http.MethodPost, "/journal-entries", e.entryBody(), http.StatusCreated)
	e.must(e.accountant, http.MethodPost, "/journal-entries/"+id+"/post", `{"reason":"ok"}`, http.StatusForbidden)
	e.must(e.owner, http.MethodPost, "/journal-entries/"+id+"/post", `{"reason":"ok"}`, http.StatusOK)
	e.must(e.accountant, http.MethodPost, "/journal-entries/"+id+"/void", `{"reason":"duplicate"}`, http.StatusForbidden)
	e.must(e.admin, http.MethodPost, "/journal-entries/"+id+"/void", `{"reason":"duplicate"}`, http.StatusOK)

	other := e.must(e.accountant, http.MethodPost, "/journal-entries", e.entryBody(), http.StatusCreated)
	e.must(e.admin, http.MethodPost, "/journal-entries/"+other+"/post", `{"reason":"ok"}`, http.StatusOK)
	e.must(e.owner, http.MethodPost, "/journal-entries/"+other+"/void", `{"reason":"duplicate"}`, http.StatusOK)
}

// Templates create drafts with create_entries; asking them to post as well needs approve_entries.
func TestApproveEntriesTemplatePostFlag(t *testing.T) {
	e := newApproveEnv(t)
	lines := fmt.Sprintf(`[{"account_id":%q,"debit_amount":"5","credit_amount":"0"},{"account_id":%q,"debit_amount":"0","credit_amount":"5"}]`, e.cash, e.revenue)
	tpl := e.must(e.accountant, http.MethodPost, "/journal-entry-templates", `{"name":"Rent","description":"rent","lines":`+lines+`}`, http.StatusCreated)
	e.must(e.accountant, http.MethodPost, "/journal-entry-templates/"+tpl+"/apply", `{"entry_date":"2026-11-03"}`, http.StatusCreated)
	e.must(e.accountant, http.MethodPost, "/journal-entry-templates/"+tpl+"/apply", `{"entry_date":"2026-11-03","post":true}`, http.StatusForbidden)
	e.must(e.owner, http.MethodPost, "/journal-entry-templates/"+tpl+"/apply", `{"entry_date":"2026-11-03","post":true}`, http.StatusCreated)

	rec := e.must(e.accountant, http.MethodPost, "/journal-entry-templates", `{"name":"Fee","description":"fee","frequency":"MONTHLY","start_date":"2026-01-01","lines":`+lines+`}`, http.StatusCreated)
	e.must(e.accountant, http.MethodPost, "/journal-entry-templates/"+rec+"/generate", `{"post":true}`, http.StatusForbidden)
	e.must(e.accountant, http.MethodPost, "/journal-entry-templates/generate-due", `{"as_of_date":"2026-12-31","post":true}`, http.StatusForbidden)
	e.must(e.accountant, http.MethodPost, "/journal-entry-templates/"+rec+"/generate", `{}`, http.StatusOK)
	e.must(e.admin, http.MethodPost, "/journal-entry-templates/"+rec+"/generate", `{"post":true}`, http.StatusOK)
	e.must(e.owner, http.MethodPost, "/journal-entry-templates/generate-due", `{"as_of_date":"2026-04-30","post":true}`, http.StatusOK)
}

// Expenses: accountants create and submit; approving and posting need approve_entries.
func TestApproveEntriesExpenses(t *testing.T) {
	e := newApproveEnv(t)
	body := fmt.Sprintf(`{"expense_date":"2026-11-01","merchant":"Staples","amount":"12.00","expense_account_id":%q,"payment_account_id":%q,"requires_receipt":false}`, e.expense, e.payGL)
	for _, approver := range []string{e.owner, e.admin} {
		id := e.must(e.accountant, http.MethodPost, "/expenses", body, http.StatusCreated)
		e.must(e.accountant, http.MethodPost, "/expenses/"+id+"/submit", `{}`, http.StatusOK)
		e.must(e.accountant, http.MethodPost, "/expenses/"+id+"/approve", `{}`, http.StatusForbidden)
		e.must(approver, http.MethodPost, "/expenses/"+id+"/approve", `{}`, http.StatusOK)
		e.must(e.accountant, http.MethodPost, "/expenses/"+id+"/post", `{}`, http.StatusForbidden)
		e.must(approver, http.MethodPost, "/expenses/"+id+"/post", `{}`, http.StatusOK)
	}
}

// Reconciliations: accountants save drafts; completing one needs approve_entries.
func TestApproveEntriesReconciliation(t *testing.T) {
	e := newApproveEnv(t)
	for i, approver := range []string{e.owner, e.admin} {
		gl := e.createAccount(e.owner, e.base, fmt.Sprintf("123%d", i), "ASSET")
		bank := e.must(e.accountant, http.MethodPost, "/bank-accounts", fmt.Sprintf(`{"name":"Bank %d","account_number":"%d","currency":"CAD","gl_account_id":%q}`, i, i, gl), http.StatusCreated)
		rec := e.must(e.accountant, http.MethodPost, "/bank-reconciliations", fmt.Sprintf(`{"bank_account_id":%q,"statement_date":"2026-10-31","opening_balance":"0.00","closing_balance":"0.00"}`, bank), http.StatusCreated)
		e.must(e.accountant, http.MethodPut, "/bank-reconciliations/"+rec, fmt.Sprintf(`{"bank_account_id":%q,"statement_date":"2026-10-31","opening_balance":"0.00","closing_balance":"0.00","notes":"draft"}`, bank), http.StatusOK)
		e.must(e.accountant, http.MethodPost, "/bank-reconciliations/"+rec+"/complete", `{"outstanding_line_ids":[]}`, http.StatusForbidden)
		e.must(approver, http.MethodPost, "/bank-reconciliations/"+rec+"/complete", `{"outstanding_line_ids":[]}`, http.StatusOK)
	}
}

// Period close and reopen, and applying the ledger backfill, need approve_entries.
func TestApproveEntriesPeriodsAndBackfill(t *testing.T) {
	e := newApproveEnv(t)
	e.must(e.accountant, http.MethodPost, "/periods/close", `{"lock_date":"2026-01-31","note":"jan"}`, http.StatusForbidden)
	e.must(e.owner, http.MethodPost, "/periods/close", `{"lock_date":"2026-01-31","note":"jan"}`, http.StatusOK)
	e.must(e.admin, http.MethodPost, "/periods/close", `{"lock_date":"2026-02-28","note":"feb"}`, http.StatusOK)
	e.must(e.accountant, http.MethodPost, "/periods/reopen", `{"lock_date":"2026-01-31","note":"fix"}`, http.StatusForbidden)
	e.must(e.admin, http.MethodPost, "/periods/reopen", `{"lock_date":"2026-01-31","note":"fix"}`, http.StatusOK)
	e.must(e.owner, http.MethodPost, "/periods/reopen", `{"note":"open"}`, http.StatusOK)

	e.must(e.accountant, http.MethodPost, "/ledger/backfill", `{"apply":true}`, http.StatusForbidden)
	e.must(e.owner, http.MethodPost, "/ledger/backfill", `{"apply":false}`, http.StatusOK)
	e.must(e.owner, http.MethodPost, "/ledger/backfill", `{"apply":true}`, http.StatusOK)
	e.must(e.admin, http.MethodPost, "/ledger/backfill", `{"apply":true}`, http.StatusOK)
}
