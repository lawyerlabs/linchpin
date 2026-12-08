//go:build ee && integration

package main

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

// Checkpoint B (#78): invoice -> payment -> bank import -> match -> reconcile -> reports, on fresh
// synthetic books, through the production router with real bearer tokens and module receipts.
// docs/checkpoints/finance-checkpoint-b.md records the amounts and dates asserted here.

const (
	cpbIssue     = "2026-03-02"
	cpbDue       = "2026-03-31"
	cpbPaid      = "2026-03-16"
	cpbStatement = "2026-03-31"
	cpbBefore    = "2026-03-15" // the day before the receipt
)

func (e *financeRouterEnv) cpbJSON(token, method, path, body string, want int) []byte {
	e.t.Helper()
	status, out := e.call(token, method, path, body)
	require.Equal(e.t, want, status, "%s %s: %s", method, path, out)
	return out
}

func (e *financeRouterEnv) cpbDecode(token, path string, v any) {
	e.t.Helper()
	require.NoError(e.t, json.Unmarshal(e.cpbJSON(token, http.MethodGet, path, "", http.StatusOK), v))
}

func cpbID(t *testing.T, body []byte) string {
	t.Helper()
	var doc struct{ ID string }
	require.NoError(t, json.Unmarshal(body, &doc))
	require.NotEmpty(t, doc.ID)
	return doc.ID
}

// download returns the file and its content type; it fails unless the request succeeds.
func (e *financeRouterEnv) download(token, path string) ([]byte, string) {
	e.t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	require.Equal(e.t, http.StatusOK, rec.Code, "%s: %s", path, rec.Body.String())
	require.Contains(e.t, rec.Header().Get("Content-Disposition"), "attachment")
	require.Equal(e.t, "private, no-store", rec.Header().Get("Cache-Control"))
	return rec.Body.Bytes(), rec.Header().Get("Content-Type")
}

func csvRows(t *testing.T, body []byte) [][]string {
	t.Helper()
	rows, err := csv.NewReader(bytes.NewReader(body)).ReadAll()
	require.NoError(t, err)
	return rows
}

func xlsxSheet(t *testing.T, body []byte) string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	require.NoError(t, err)
	f, err := zr.Open("xl/worksheets/sheet1.xml")
	require.NoError(t, err)
	defer f.Close()
	sheet, err := io.ReadAll(f)
	require.NoError(t, err)
	return string(sheet)
}

func requireDec(t *testing.T, want string, got decimal.Decimal, msg string) {
	t.Helper()
	require.True(t, decimal.RequireFromString(want).Equal(got), "%s: got %s, want %s", msg, got, want)
}

type cpbAging struct {
	AsOfDate string `json:"as_of_date"`
	Rows     []struct {
		ContactID   string          `json:"contact_id"`
		ContactName string          `json:"contact_name"`
		Current     decimal.Decimal `json:"current"`
		Total       decimal.Decimal `json:"total"`
	} `json:"rows"`
	Totals struct {
		Current decimal.Decimal `json:"current"`
		Total   decimal.Decimal `json:"total"`
	} `json:"totals"`
}

type cpbBalanceSheet struct {
	Assets []struct {
		AccountCode string          `json:"account_code"`
		NetBalance  decimal.Decimal `json:"net_balance"`
	} `json:"assets"`
	Liabilities []struct {
		AccountCode string          `json:"account_code"`
		NetBalance  decimal.Decimal `json:"net_balance"`
	} `json:"liabilities"`
	TotalAssets      decimal.Decimal `json:"total_assets"`
	TotalLiabilities decimal.Decimal `json:"total_liabilities"`
	TotalEquity      decimal.Decimal `json:"total_equity"`
	RetainedEarnings decimal.Decimal `json:"retained_earnings"`
	IsBalanced       bool            `json:"is_balanced"`
}

func (b cpbBalanceSheet) asset(code string) decimal.Decimal {
	for _, a := range b.Assets {
		if a.AccountCode == code {
			return a.NetBalance
		}
	}
	return decimal.Zero
}

type cpbCashFlow struct {
	OpeningCash decimal.Decimal `json:"opening_cash"`
	ClosingCash decimal.Decimal `json:"closing_cash"`
	NetChange   decimal.Decimal `json:"net_change"`
}

type cpbStatementDoc struct {
	ContactName string `json:"contact_name"`
	Sections    []struct {
		Side    string          `json:"side"`
		Opening decimal.Decimal `json:"opening_balance"`
		Closing decimal.Decimal `json:"closing_balance"`
		Lines   []struct {
			Date      string          `json:"date"`
			Kind      string          `json:"kind"`
			Reference string          `json:"reference"`
			Amount    decimal.Decimal `json:"amount"`
			Balance   decimal.Decimal `json:"balance"`
		} `json:"lines"`
	} `json:"sections"`
}

type cpbDashboard struct {
	AsOfDate string `json:"as_of_date"`
	Cards    struct {
		Cash               *decimal.Decimal `json:"cash"`
		Receivables        *decimal.Decimal `json:"receivables"`
		Payables           *decimal.Decimal `json:"payables"`
		OverdueReceivables *decimal.Decimal `json:"overdue_receivables"`
		NetIncomeMTD       *decimal.Decimal `json:"net_income_mtd"`
	} `json:"cards"`
	Months []struct {
		Month   string           `json:"month"`
		Revenue *decimal.Decimal `json:"revenue"`
		NetCash *decimal.Decimal `json:"net_cash"`
	} `json:"months"`
	TopCustomers []struct {
		ContactID string          `json:"contact_id"`
		Sales     decimal.Decimal `json:"sales"`
	} `json:"top_customers"`
	RecentActivity []json.RawMessage `json:"recent_activity"`
	Restricted     []string          `json:"restricted"`
}

type cpbForecast struct {
	OpeningCash decimal.Decimal `json:"opening_cash"`
	Weeks       []struct {
		Receipts    decimal.Decimal `json:"receipts"`
		ClosingCash decimal.Decimal `json:"closing_cash"`
	} `json:"weeks"`
	Receivables struct {
		Aging decimal.Decimal `json:"aging"`
	} `json:"receivables"`
}

func TestFinanceCheckpointB(t *testing.T) {
	env := newFinanceRouterEnv(t)
	tn := env.tenant
	owner := env.signIn(tn.ID, "owner")
	api := "/api/v1/tenants/" + tn.ID
	fin := api + "/modules/finance"

	// --- 1. Customer and invoice: 10 x 100.00 + 13% HST = 1,130.00, issued 03-02, due 03-31. ---
	customer := cpbID(t, env.cpbJSON(owner, http.MethodPost, api+"/contacts", `{"name":"Checkpoint Client Ltd","contact_type":"CUSTOMER"}`, http.StatusCreated))
	inv := cpbID(t, env.cpbJSON(owner, http.MethodPost, fin+"/invoices", fmt.Sprintf(`{"invoice_type":"SALES","contact_id":%q,"issue_date":%q,"due_date":%q,
		"lines":[{"description":"Advice","quantity":"10","unit_price":"100.00","tax_code":"HST13"}]}`, customer, cpbIssue, cpbDue), http.StatusCreated))
	var sent struct {
		InvoiceNumber  string          `json:"invoice_number"`
		Status         string          `json:"status"`
		Subtotal       decimal.Decimal `json:"subtotal"`
		TaxAmount      decimal.Decimal `json:"tax_amount"`
		Total          decimal.Decimal `json:"total"`
		JournalEntryID *string         `json:"journal_entry_id"`
	}
	require.NoError(t, json.Unmarshal(env.cpbJSON(owner, http.MethodPost, fin+"/invoices/"+inv+"/send", "", http.StatusOK), &sent))
	require.NotEqual(t, "DRAFT", sent.Status)
	require.NotNil(t, sent.JournalEntryID)
	requireDec(t, "1000", sent.Subtotal, "subtotal")
	requireDec(t, "130", sent.TaxAmount, "HST")
	requireDec(t, "1130", sent.Total, "total")

	// Before the receipt: receivable 1,130 current, no cash.
	var aging cpbAging
	env.cpbDecode(owner, fin+"/reports/aged-receivables?as_of_date="+cpbBefore, &aging)
	require.Len(t, aging.Rows, 1)
	require.Equal(t, customer, aging.Rows[0].ContactID)
	requireDec(t, "1130", aging.Totals.Current, "aging current before receipt")
	requireDec(t, "1130", aging.Totals.Total, "aging before receipt")
	var bsBefore cpbBalanceSheet
	env.cpbDecode(owner, fin+"/reports/balance-sheet?as_of_date="+cpbBefore, &bsBefore)
	require.True(t, bsBefore.IsBalanced)
	requireDec(t, "0", bsBefore.asset("1100"), "cash before receipt")
	requireDec(t, "1130", bsBefore.asset("1200"), "receivables before receipt")

	// --- 2. Receive 1,130.00 on 03-16, allocated in full on receipt. A later POST /payments/{id}/allocate
	// is dated the day it is made, so it would fall outside the March statement. ---
	var payment struct {
		ID             string          `json:"id"`
		PaymentNumber  string          `json:"payment_number"`
		BankAccount    string          `json:"bank_account"`
		Amount         decimal.Decimal `json:"amount"`
		JournalEntryID *string         `json:"journal_entry_id"`
	}
	require.NoError(t, json.Unmarshal(env.cpbJSON(owner, http.MethodPost, fin+"/payments", fmt.Sprintf(`{"payment_type":"RECEIVED","contact_id":%q,"payment_date":%q,"amount":"1130.00",
		"allocations":[{"invoice_id":%q,"amount":"1130.00"}]}`, customer, cpbPaid, inv), http.StatusCreated), &payment))
	require.Equal(t, "1100", payment.BankAccount)
	require.NotNil(t, payment.JournalEntryID)
	var paid struct {
		Status     string          `json:"status"`
		AmountPaid decimal.Decimal `json:"amount_paid"`
	}
	env.cpbDecode(owner, fin+"/invoices/"+inv, &paid)
	require.Equal(t, "PAID", paid.Status)
	requireDec(t, "1130", paid.AmountPaid, "amount paid")

	// --- 3. Import the bank statement fixture into a bank account on Cash and Bank (1100). ---
	var accounts []struct {
		ID   string `json:"id"`
		Code string `json:"code"`
	}
	env.cpbDecode(owner, fin+"/accounts", &accounts)
	var cashGL string
	for _, a := range accounts {
		if a.Code == "1100" {
			cashGL = a.ID
		}
	}
	require.NotEmpty(t, cashGL)
	bank := cpbID(t, env.cpbJSON(owner, http.MethodPost, fin+"/bank-accounts", fmt.Sprintf(`{"name":"Operating","account_number":"CPB-001","currency":"CAD","gl_account_id":%q}`, cashGL), http.StatusCreated))
	statement, err := os.ReadFile("testdata/finance-checkpoint-b-statement.csv")
	require.NoError(t, err)
	status, body := env.postStatement(owner, fin+"/bank-accounts/"+bank+"/import", "statement.csv", string(statement))
	require.Equal(t, http.StatusOK, status, string(body))
	var imported struct {
		Committed            bool `json:"committed"`
		TransactionsImported int  `json:"transactions_imported"`
	}
	require.NoError(t, json.Unmarshal(body, &imported))
	require.True(t, imported.Committed)
	require.Equal(t, 1, imported.TransactionsImported)
	// Re-importing the same file skips the duplicate.
	status, body = env.postStatement(owner, fin+"/bank-accounts/"+bank+"/import", "statement.csv", string(statement))
	require.Equal(t, http.StatusOK, status, string(body))
	require.Contains(t, string(body), `"duplicates_skipped":1`)
	type txnDoc struct {
		ID               string          `json:"id"`
		TransactionDate  string          `json:"transaction_date"`
		Amount           decimal.Decimal `json:"amount"`
		Status           string          `json:"status"`
		MatchedPaymentID *string         `json:"matched_payment_id"`
		ReconciliationID *string         `json:"reconciliation_id"`
	}
	var txns []txnDoc
	env.cpbDecode(owner, fin+"/bank-accounts/"+bank+"/transactions", &txns)
	require.Len(t, txns, 1)
	txn := txns[0]
	require.True(t, strings.HasPrefix(txn.TransactionDate, cpbPaid), txn.TransactionDate)
	requireDec(t, "1130", txn.Amount, "statement receipt")
	require.Equal(t, "UNMATCHED", txn.Status)

	// --- 4. Match it to the payment and reconcile the March statement (0 -> 1,130). ---
	var suggestions []struct {
		PaymentID string `json:"payment_id"`
	}
	env.cpbDecode(owner, fin+"/bank-transactions/"+txn.ID+"/match-suggestions", &suggestions)
	require.NotEmpty(t, suggestions)
	require.Equal(t, payment.ID, suggestions[0].PaymentID)
	env.cpbJSON(owner, http.MethodPost, fin+"/bank-transactions/"+txn.ID+"/match", fmt.Sprintf(`{"payment_id":%q}`, payment.ID), http.StatusNoContent)
	rec := cpbID(t, env.cpbJSON(owner, http.MethodPost, fin+"/bank-reconciliations", fmt.Sprintf(`{"bank_account_id":%q,"statement_date":%q,"opening_balance":"0","closing_balance":"1130.00"}`, bank, cpbStatement), http.StatusCreated))
	env.cpbJSON(owner, http.MethodPost, fin+"/bank-reconciliations/"+rec+"/complete", `{"outstanding_line_ids":[]}`, http.StatusOK)
	type proofDoc struct {
		Status         string `json:"status"`
		ProofReview    string `json:"proof_review"`
		StatementProof struct {
			LedgerBalance    decimal.Decimal   `json:"ledger_balance"`
			Activity         decimal.Decimal   `json:"activity"`
			Transactions     []json.RawMessage `json:"transactions"`
			OutstandingLines []json.RawMessage `json:"outstanding_lines"`
		} `json:"statement_proof"`
	}
	var proof proofDoc
	env.cpbDecode(owner, fin+"/bank-reconciliations/"+rec, &proof)
	require.Equal(t, "COMPLETED", proof.Status)
	require.Equal(t, "CURRENT", proof.ProofReview)
	requireDec(t, "1130", proof.StatementProof.LedgerBalance, "reconciled ledger balance")
	require.Len(t, proof.StatementProof.Transactions, 1)
	require.Empty(t, proof.StatementProof.OutstandingLines)
	env.cpbDecode(owner, fin+"/bank-accounts/"+bank+"/transactions", &txns)
	require.Equal(t, "RECONCILED", txns[0].Status)
	require.Equal(t, payment.ID, *txns[0].MatchedPaymentID)
	require.Equal(t, rec, *txns[0].ReconciliationID)

	// --- 5. Reports: receivable down 1,130, cash up 1,130. ---
	var stmt cpbStatementDoc
	env.cpbDecode(owner, fin+"/contacts/"+customer+"/statement?start_date=2026-03-01&end_date=2026-03-31", &stmt)
	require.Equal(t, "Checkpoint Client Ltd", stmt.ContactName)
	require.Len(t, stmt.Sections, 1)
	section := stmt.Sections[0]
	require.Equal(t, "receivables", section.Side)
	requireDec(t, "0", section.Opening, "statement opening")
	require.Len(t, section.Lines, 2)
	require.Equal(t, []string{cpbIssue, "invoice", sent.InvoiceNumber}, []string{section.Lines[0].Date, section.Lines[0].Kind, section.Lines[0].Reference})
	requireDec(t, "1130", section.Lines[0].Amount, "statement invoice")
	requireDec(t, "1130", section.Lines[0].Balance, "statement balance after invoice")
	require.Equal(t, []string{cpbPaid, "payment", payment.PaymentNumber}, []string{section.Lines[1].Date, section.Lines[1].Kind, section.Lines[1].Reference})
	requireDec(t, "-1130", section.Lines[1].Amount, "statement payment")
	requireDec(t, "0", section.Closing, "statement closing")

	env.cpbDecode(owner, fin+"/reports/aged-receivables?as_of_date="+cpbStatement, &aging)
	require.Empty(t, aging.Rows)
	requireDec(t, "0", aging.Totals.Total, "aging after receipt")

	var flow cpbCashFlow
	env.cpbDecode(owner, fin+"/reports/cash-flow?start_date=2026-03-01&end_date=2026-03-31", &flow)
	requireDec(t, "0", flow.OpeningCash, "cash-flow opening")
	requireDec(t, "1130", flow.NetChange, "cash-flow net change")
	requireDec(t, "1130", flow.ClosingCash, "cash-flow closing")

	var bsAfter cpbBalanceSheet
	env.cpbDecode(owner, fin+"/reports/balance-sheet?as_of_date="+cpbStatement, &bsAfter)
	require.True(t, bsAfter.IsBalanced)
	requireDec(t, "1130", bsAfter.asset("1100"), "cash after receipt")
	requireDec(t, "0", bsAfter.asset("1200"), "receivables after receipt")
	requireDec(t, "1130", bsAfter.TotalAssets, "total assets")
	requireDec(t, "130", bsAfter.TotalLiabilities, "HST payable")
	requireDec(t, "1000", bsAfter.RetainedEarnings, "earnings")
	// The movement: cash +1,130, receivables -1,130, total assets unchanged.
	requireDec(t, "1130", bsAfter.asset("1100").Sub(bsBefore.asset("1100")), "cash movement")
	requireDec(t, "-1130", bsAfter.asset("1200").Sub(bsBefore.asset("1200")), "receivables movement")
	require.True(t, bsAfter.TotalAssets.Equal(bsBefore.TotalAssets))

	var dash cpbDashboard
	env.cpbDecode(owner, fin+"/dashboard?as_of_date="+cpbStatement, &dash)
	require.Empty(t, dash.Restricted)
	requireDec(t, "1130", *dash.Cards.Cash, "dashboard cash")
	requireDec(t, "0", *dash.Cards.Receivables, "dashboard receivables")
	requireDec(t, "0", *dash.Cards.OverdueReceivables, "dashboard overdue")
	requireDec(t, "1000", *dash.Cards.NetIncomeMTD, "dashboard net income MTD")
	march := dash.Months[len(dash.Months)-1]
	require.Equal(t, "2026-03", march.Month)
	requireDec(t, "1000", *march.Revenue, "March revenue")
	requireDec(t, "1130", *march.NetCash, "March net cash")
	require.Len(t, dash.TopCustomers, 1)
	require.Equal(t, customer, dash.TopCustomers[0].ContactID)
	requireDec(t, "1000", dash.TopCustomers[0].Sales, "top customer sales")
	require.Len(t, dash.RecentActivity, 2, "invoice and payment entries")
	var early cpbDashboard
	env.cpbDecode(owner, fin+"/dashboard?as_of_date="+cpbBefore, &early)
	requireDec(t, "0", *early.Cards.Cash, "dashboard cash before receipt")
	requireDec(t, "1130", *early.Cards.Receivables, "dashboard receivables before receipt")

	var forecast cpbForecast
	env.cpbDecode(owner, fin+"/reports/cash-forecast?as_of_date="+cpbStatement, &forecast)
	requireDec(t, "1130", forecast.OpeningCash, "forecast opening cash")
	requireDec(t, "0", forecast.Receivables.Aging, "forecast receivables")
	require.Len(t, forecast.Weeks, 13)
	requireDec(t, "1130", forecast.Weeks[12].ClosingCash, "forecast closing cash")
	var forecastBefore cpbForecast
	env.cpbDecode(owner, fin+"/reports/cash-forecast?as_of_date="+cpbBefore, &forecastBefore)
	requireDec(t, "0", forecastBefore.OpeningCash, "forecast opening cash before receipt")
	requireDec(t, "1130", forecastBefore.Receivables.Aging, "forecast receivables before receipt")
	requireDec(t, "1130", forecastBefore.Weeks[2].Receipts, "invoice due 03-31 falls in week 3 (03-30..04-05)")

	// --- 6. Downloads carry the same figures and need authentication. ---
	downloads := []struct{ path, want string }{
		{fin + "/reports/aged-receivables?as_of_date=" + cpbBefore, "1130.00"},
		{fin + "/reports/cash-flow?start_date=2026-03-01&end_date=2026-03-31", "1130.00"},
		{fin + "/reports/balance-sheet?as_of_date=" + cpbStatement, "1130.00"},
		{fin + "/contacts/" + customer + "/statement?start_date=2026-03-01&end_date=2026-03-31", "-1130.00"},
		{fin + "/reports/cash-forecast?as_of_date=" + cpbStatement, "1130.00"},
	}
	for _, d := range downloads {
		var table struct {
			Columns []string   `json:"columns"`
			Rows    [][]string `json:"rows"`
		}
		env.cpbDecode(owner, d.path+"&format=table", &table)
		raw, mime := env.download(owner, d.path+"&format=csv")
		require.True(t, strings.HasPrefix(mime, "text/csv"), mime)
		rows := csvRows(t, raw)
		require.Equal(t, table.Columns, rows[1], d.path)
		require.Equal(t, table.Rows, rows[2:], d.path)
		require.Contains(t, string(raw), d.want, d.path)
		raw, mime = env.download(owner, d.path+"&format=xlsx")
		require.Equal(t, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", mime)
		require.Contains(t, xlsxSheet(t, raw), d.want, d.path)
		raw, mime = env.download(owner, d.path+"&format=pdf")
		require.Equal(t, "application/pdf", mime)
		require.True(t, bytes.HasPrefix(raw, []byte("%PDF-")), d.path)

		for _, token := range []string{"", "not-a-token"} {
			status, body := env.call(token, http.MethodGet, d.path+"&format=csv", "")
			require.Equal(t, http.StatusUnauthorized, status, "%s: %s", d.path, body)
			require.NotContains(t, string(body), "1130")
		}
		status, body := env.call(env.signIn(env.other.ID, "owner"), http.MethodGet, d.path+"&format=csv", "")
		require.Equal(t, http.StatusForbidden, status, "%s: %s", d.path, body)
		require.NotContains(t, string(body), "1130")
	}
	status, raw := env.call(owner, http.MethodGet, fin+"/invoices/"+inv+"/pdf", "")
	require.Equal(t, http.StatusOK, status)
	require.True(t, bytes.HasPrefix(raw, []byte("%PDF-")))
	status, _ = env.call("", http.MethodGet, fin+"/invoices/"+inv+"/pdf", "")
	require.Equal(t, http.StatusUnauthorized, status)

	// --- 7. Restricted user: a second invoice (500 + 65 HST = 565.00) on a restricted matter. ---
	sealed := cpbID(t, env.cpbJSON(owner, http.MethodPost, api+"/contacts", `{"name":"Sealed Client Inc","contact_type":"CUSTOMER"}`, http.StatusCreated))
	matter := cpbID(t, env.cpbJSON(owner, http.MethodPost, api+"/contacts/"+sealed+"/matters", `{"name":"Sealed Estate Matter"}`, http.StatusCreated))
	env.cpbJSON(owner, http.MethodPut, api+"/matters/"+matter+"/access", `{"restricted":true,"user_ids":[]}`, http.StatusNoContent)
	hidden := cpbID(t, env.cpbJSON(owner, http.MethodPost, fin+"/invoices", fmt.Sprintf(`{"invoice_type":"SALES","contact_id":%q,"matter_id":%q,"issue_date":"2026-03-05","due_date":"2026-04-04",
		"lines":[{"description":"Sealed work","quantity":"1","unit_price":"500.00","tax_code":"HST13"}]}`, sealed, matter), http.StatusCreated))
	var hiddenSent struct {
		InvoiceNumber string `json:"invoice_number"`
	}
	require.NoError(t, json.Unmarshal(env.cpbJSON(owner, http.MethodPost, fin+"/invoices/"+hidden+"/send", "", http.StatusOK), &hiddenSent))

	// The owner sees it.
	env.cpbDecode(owner, fin+"/reports/aged-receivables?as_of_date="+cpbStatement, &aging)
	require.Len(t, aging.Rows, 1)
	require.Equal(t, sealed, aging.Rows[0].ContactID)
	requireDec(t, "565", aging.Totals.Total, "owner aging with the restricted invoice")

	accountant := env.signIn(tn.ID, "accountant")
	secrets := []string{sealed, matter, hidden, hiddenSent.InvoiceNumber, "Sealed"}
	// Amounts are matched as whole numbers: a plain substring check also hits random
	// UUIDs and timestamps in the visible rows (for example "…-4565-…" or ":19.565Z").
	// A preceding "." is excluded so fractions and milliseconds do not match.
	hiddenAmounts := regexp.MustCompile(`(^|[^0-9A-Za-z.])(565|500|65)(\.0+)?([^0-9A-Za-z]|$)`)
	noLeak := func(what string, body []byte) {
		t.Helper()
		for _, s := range secrets {
			require.NotContains(t, string(body), s, what)
		}
		require.Nil(t, hiddenAmounts.Find(body), "%s: %s", what, hiddenAmounts.Find(body))
	}
	refused := func(path string) {
		t.Helper()
		for _, format := range []string{"json", "table", "csv", "pdf", "xlsx"} {
			status, body := env.call(accountant, http.MethodGet, path+"&format="+format, "")
			require.Equal(t, http.StatusForbidden, status, "%s %s: %s", path, format, body)
			noLeak(path, body)
		}
	}
	refused(fin + "/reports/aged-receivables?as_of_date=" + cpbStatement)
	refused(fin + "/reports/balance-sheet?as_of_date=" + cpbStatement)
	refused(fin + "/reports/income-statement?start_date=2026-03-01&end_date=2026-03-31")
	refused(fin + "/reports/contact-balances?as_of_date=" + cpbStatement)
	refused(fin + "/contacts/" + sealed + "/statement?start_date=2026-03-01&end_date=2026-03-31")
	refused(fin + "/reports/cash-forecast?as_of_date=" + cpbStatement)
	status, body = env.call(accountant, http.MethodGet, fin+"/invoices/"+hidden, "")
	require.NotEqual(t, http.StatusOK, status, string(body))
	noLeak("hidden invoice", body)
	status, body = env.call(accountant, http.MethodGet, fin+"/invoices", "")
	require.Equal(t, http.StatusOK, status, string(body))
	noLeak("invoice list", body)

	// Sources the restricted invoice does not reach stay available with the same figures.
	var accFlow cpbCashFlow
	env.cpbDecode(accountant, fin+"/reports/cash-flow?start_date=2026-03-01&end_date=2026-03-31", &accFlow)
	requireDec(t, "1130", accFlow.ClosingCash, "accountant cash flow")
	var accStmt cpbStatementDoc
	env.cpbDecode(accountant, fin+"/contacts/"+customer+"/statement?start_date=2026-03-01&end_date=2026-03-31", &accStmt)
	requireDec(t, "0", accStmt.Sections[0].Closing, "accountant statement of the visible customer")
	var accProof proofDoc
	env.cpbDecode(accountant, fin+"/bank-reconciliations/"+rec, &accProof)
	require.Equal(t, "CURRENT", accProof.ProofReview)

	// The dashboard withholds only the affected sections.
	status, body = env.call(accountant, http.MethodGet, fin+"/dashboard?as_of_date="+cpbStatement, "")
	require.Equal(t, http.StatusOK, status, string(body))
	noLeak("dashboard", body)
	var accDash cpbDashboard
	require.NoError(t, json.Unmarshal(body, &accDash))
	require.Equal(t, []string{"income", "receivables", "top_customers", "recent_activity"}, accDash.Restricted)
	require.Nil(t, accDash.Cards.Receivables)
	require.Nil(t, accDash.Cards.OverdueReceivables)
	require.Nil(t, accDash.Cards.NetIncomeMTD)
	require.Nil(t, accDash.TopCustomers)
	require.Nil(t, accDash.RecentActivity)
	requireDec(t, "1130", *accDash.Cards.Cash, "accountant dashboard cash")
	requireDec(t, "0", *accDash.Cards.Payables, "accountant dashboard payables")
	accMarch := accDash.Months[len(accDash.Months)-1]
	require.Nil(t, accMarch.Revenue)
	requireDec(t, "1130", *accMarch.NetCash, "accountant March net cash")

	// Granting the accountant the matter restores the reports.
	accountantID := env.userIDFromToken(t, accountant)
	env.cpbJSON(owner, http.MethodPut, api+"/matters/"+matter+"/access", fmt.Sprintf(`{"restricted":true,"user_ids":[%q]}`, accountantID), http.StatusNoContent)
	env.cpbDecode(accountant, fin+"/reports/aged-receivables?as_of_date="+cpbStatement, &aging)
	requireDec(t, "565", aging.Totals.Total, "granted accountant aging")
}

// postStatement uploads a statement file through the production router's multipart import path.
func (e *financeRouterEnv) postStatement(token, path, name, content string) (int, []byte) {
	e.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile("file", name)
	require.NoError(e.t, err)
	_, err = io.WriteString(part, content)
	require.NoError(e.t, err)
	require.NoError(e.t, mw.Close())
	req := httptest.NewRequest(http.MethodPost, path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}
