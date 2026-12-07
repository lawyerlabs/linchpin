//go:build ee && integration

package finance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

type invoiceDoc struct {
	ID             string          `json:"id"`
	InvoiceNumber  string          `json:"invoice_number"`
	Status         string          `json:"status"`
	Subtotal       decimal.Decimal `json:"subtotal"`
	TaxAmount      decimal.Decimal `json:"tax_amount"`
	Total          decimal.Decimal `json:"total"`
	AmountPaid     decimal.Decimal `json:"amount_paid"`
	DueDate        string          `json:"due_date"`
	JournalEntryID *string         `json:"journal_entry_id"`
}

// seedClient inserts a contact and, unless restricted is nil, a matter of it.
func (e *ledgerEnv) seedClient(t *testing.T, contactType string, restricted *bool) (contactID, matterID string) {
	t.Helper()
	contactID = uuid.NewString()
	require.NoError(t, e.db.Exec(fmt.Sprintf(`INSERT INTO %s.contacts (id, tenant_id, name, contact_type) VALUES (?,?,'Client',?)`, e.schema), contactID, e.tenant.ID, contactType).Error)
	if restricted != nil {
		matterID = uuid.NewString()
		require.NoError(t, e.db.Exec(fmt.Sprintf(`INSERT INTO %s.matters (id, tenant_id, contact_id, name, restricted) VALUES (?,?,?,'Matter',?)`, e.schema), matterID, e.tenant.ID, contactID, *restricted).Error)
	}
	return contactID, matterID
}

func (e *ledgerEnv) createInvoice(t *testing.T, typ, contactID, matterID, price string) invoiceDoc {
	t.Helper()
	matter := ""
	if matterID != "" {
		matter = fmt.Sprintf(`"matter_id":%q,`, matterID)
	}
	status, body := e.do(http.MethodPost, "/invoices", fmt.Sprintf(`{"invoice_type":%q,"contact_id":%q,%s"issue_date":"2026-03-01",
		"lines":[{"description":"Advice","quantity":"2","unit_price":%q,"tax_code":"HST13"}]}`, typ, contactID, matter, price))
	require.Equal(t, http.StatusCreated, status, string(body))
	var inv invoiceDoc
	require.NoError(t, json.Unmarshal(body, &inv))
	return inv
}

func (e *ledgerEnv) invoiceAction(t *testing.T, id, action string, want int) invoiceDoc {
	t.Helper()
	status, body := e.do(http.MethodPost, "/invoices/"+id+"/"+action, "")
	require.Equal(t, want, status, string(body))
	var inv invoiceDoc
	_ = json.Unmarshal(body, &inv)
	return inv
}

type tbRow struct {
	AccountCode string          `json:"account_code"`
	Debits      decimal.Decimal `json:"debit_balance"`
	Credits     decimal.Decimal `json:"credit_balance"`
}

func (e *ledgerEnv) trialBalance(t *testing.T) (map[string]tbRow, bool) {
	t.Helper()
	status, body := e.do(http.MethodGet, "/reports/trial-balance?as_of_date=2026-12-31", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var tb struct {
		IsBalanced bool    `json:"is_balanced"`
		Accounts   []tbRow `json:"accounts"`
	}
	require.NoError(t, json.Unmarshal(body, &tb))
	out := map[string]tbRow{}
	for _, a := range tb.Accounts {
		out[a.AccountCode] = a
	}
	return out, tb.IsBalanced
}

func TestInvoiceSendPostsAndVoidReverses(t *testing.T) {
	e := newLedgerEnv(t)
	contact, _ := e.seedClient(t, "CUSTOMER", nil)
	inv := e.createInvoice(t, "SALES", contact, "", "50.00")
	require.Equal(t, "DRAFT", inv.Status)
	require.Equal(t, "INV-00001", inv.InvoiceNumber)
	require.Equal(t, "100", inv.Subtotal.String())
	require.Equal(t, "13", inv.TaxAmount.String())
	require.Equal(t, "2026-03-15T00:00:00Z", inv.DueDate, "default 14-day terms")

	sent := e.invoiceAction(t, inv.ID, "send", http.StatusOK)
	require.Equal(t, "SENT", sent.Status)
	require.NotNil(t, sent.JournalEntryID)

	tb, balanced := e.trialBalance(t)
	require.True(t, balanced)
	require.Equal(t, "113", tb["1200"].Debits.String())
	require.Equal(t, "100", tb["4100"].Credits.String())
	require.Equal(t, "13", tb["2200"].Credits.String())

	// The generic journal routes may not touch an invoice's entry.
	status, body := e.do(http.MethodPost, "/journal-entries/"+*sent.JournalEntryID+"/void", `{"reason":"x"}`)
	require.Equal(t, http.StatusConflict, status, string(body))

	e.invoiceAction(t, inv.ID, "send", http.StatusConflict)
	voided := e.invoiceAction(t, inv.ID, "void", http.StatusOK)
	require.Equal(t, "VOIDED", voided.Status)
	tb, balanced = e.trialBalance(t)
	require.True(t, balanced)
	require.True(t, tb["1200"].Debits.IsZero() && tb["1200"].Credits.IsZero(), "receivable nets to zero after void")
	e.invoiceAction(t, inv.ID, "void", http.StatusConflict)
}

func TestPurchaseBillPostsToPayablesAndITC(t *testing.T) {
	e := newLedgerEnv(t)
	supplier, _ := e.seedClient(t, "SUPPLIER", nil)
	bill := e.createInvoice(t, "PURCHASE", supplier, "", "100.00")
	require.Equal(t, "BILL-00001", bill.InvoiceNumber)
	e.invoiceAction(t, bill.ID, "send", http.StatusOK)
	tb, balanced := e.trialBalance(t)
	require.True(t, balanced)
	require.Equal(t, "226", tb["2100"].Credits.String())
	require.Equal(t, "26", tb["1210"].Debits.String())
	require.Equal(t, "200", tb["5900"].Debits.String())
}

func TestInvoiceRejectsBadInput(t *testing.T) {
	e := newLedgerEnv(t)
	supplier, _ := e.seedClient(t, "SUPPLIER", nil)
	cases := map[string]string{
		"no lines":        fmt.Sprintf(`{"invoice_type":"SALES","contact_id":%q,"lines":[]}`, supplier),
		"bad type":        fmt.Sprintf(`{"invoice_type":"GIFT","contact_id":%q,"lines":[{"description":"x","quantity":"1","unit_price":"1","tax_code":"HST13"}]}`, supplier),
		"unknown contact": fmt.Sprintf(`{"invoice_type":"SALES","contact_id":%q,"lines":[{"description":"x","quantity":"1","unit_price":"1","tax_code":"HST13"}]}`, uuid.NewString()),
		"supplier credit": fmt.Sprintf(`{"invoice_type":"CREDIT_NOTE","contact_id":%q,"lines":[{"description":"x","quantity":"1","unit_price":"1","tax_code":"HST13"}]}`, supplier),
		"bad date":        fmt.Sprintf(`{"invoice_type":"SALES","contact_id":%q,"issue_date":"03/01/2026","lines":[{"description":"x","quantity":"1","unit_price":"1","tax_code":"HST13"}]}`, supplier),
		"no tax code":     fmt.Sprintf(`{"invoice_type":"SALES","contact_id":%q,"lines":[{"description":"x","quantity":"1","unit_price":"1"}]}`, supplier),
		"zero quantity":   fmt.Sprintf(`{"invoice_type":"SALES","contact_id":%q,"lines":[{"description":"x","quantity":"0","unit_price":"1","tax_code":"HST13"}]}`, supplier),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			status, out := e.do(http.MethodPost, "/invoices", body)
			require.Equal(t, http.StatusBadRequest, status, string(out))
		})
	}
	status, out := e.do(http.MethodPost, "/journal-entries", fmt.Sprintf(`{"entry_date":"2026-03-01","description":"x","source_type":"INVOICE","lines":[
		{"account_id":%q,"debit_amount":"1","credit_amount":"0"},{"account_id":%q,"debit_amount":"0","credit_amount":"1"}]}`, e.cash, e.rev))
	require.Equal(t, http.StatusBadRequest, status, string(out))
}

func TestInvoiceMatterVisibility(t *testing.T) {
	e := newLedgerEnv(t)
	restricted := true
	contact, matter := e.seedClient(t, "CUSTOMER", &restricted)
	inv := e.createInvoice(t, "SALES", contact, matter, "10.00")
	e.invoiceAction(t, inv.ID, "send", http.StatusOK)

	other := e.as("accountant")
	status, body := other.do(http.MethodGet, "/invoices/"+inv.ID, "")
	require.Equal(t, http.StatusNotFound, status, string(body))
	status, body = other.do(http.MethodGet, "/invoices", "")
	require.Equal(t, http.StatusOK, status, string(body))
	require.NotContains(t, string(body), inv.ID)
	other.invoiceAction(t, inv.ID, "void", http.StatusNotFound)
	// The invoice's entry is hidden with its matter, so totals that include it are refused.
	status, body = other.do(http.MethodGet, "/reports/trial-balance?as_of_date=2026-12-31", "")
	require.Equal(t, http.StatusForbidden, status, string(body))

	// An unrestricted invoice stays visible to the same actor.
	open, _ := e.seedClient(t, "CUSTOMER", nil)
	visible := e.createInvoice(t, "SALES", open, "", "10.00")
	status, body = other.do(http.MethodGet, "/invoices/"+visible.ID, "")
	require.Equal(t, http.StatusOK, status, string(body))
}

func TestConcurrentSendPostsOnce(t *testing.T) {
	e := newLedgerEnv(t)
	contact, _ := e.seedClient(t, "CUSTOMER", nil)
	inv := e.createInvoice(t, "SALES", contact, "", "10.00")
	var wg sync.WaitGroup
	codes := make([]int, 4)
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i], _ = e.do(http.MethodPost, "/invoices/"+inv.ID+"/send", "")
		}()
	}
	wg.Wait()
	ok := 0
	for _, c := range codes {
		if c == http.StatusOK {
			ok++
		} else {
			require.Equal(t, http.StatusConflict, c)
		}
	}
	require.Equal(t, 1, ok)
	var n int64
	require.NoError(t, e.db.Table(e.schema+".journal_entries").Where("source_type = 'INVOICE' AND source_id = ?", inv.ID).Count(&n).Error)
	require.EqualValues(t, 1, n)
}

func TestCreditNoteApplyUnapplyAndIdempotency(t *testing.T) {
	e := newLedgerEnv(t)
	contact, _ := e.seedClient(t, "CUSTOMER", nil)
	inv := e.createInvoice(t, "SALES", contact, "", "50.00")      // total 113
	cn := e.createInvoice(t, "CREDIT_NOTE", contact, "", "10.00") // total 22.60
	require.Equal(t, "CN-00001", cn.InvoiceNumber)
	e.invoiceAction(t, inv.ID, "send", http.StatusOK)

	apply := fmt.Sprintf(`{"request_id":%q,"allocations":[{"invoice_id":%q,"amount":"20.00"}]}`, uuid.NewString(), inv.ID)
	status, body := e.do(http.MethodPost, "/invoices/"+cn.ID+"/credit-applications", apply)
	require.Equal(t, http.StatusConflict, status, "draft credit note cannot be applied: "+string(body))

	e.invoiceAction(t, cn.ID, "send", http.StatusOK)
	tb, balanced := e.trialBalance(t)
	require.True(t, balanced)
	require.Equal(t, "90.4", tb["1200"].Debits.String(), "113 receivable less the 22.60 credit")

	status, body = e.do(http.MethodPost, "/invoices/"+cn.ID+"/credit-applications", apply)
	require.Equal(t, http.StatusCreated, status, string(body))
	var apps []struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(body, &apps))
	require.Len(t, apps, 1)

	// Replay returns the first response without applying twice; a changed body is refused.
	status, replay := e.do(http.MethodPost, "/invoices/"+cn.ID+"/credit-applications", apply)
	require.Equal(t, http.StatusCreated, status, string(replay))
	require.JSONEq(t, string(body), string(replay))
	var reused struct {
		RequestID string `json:"request_id"`
	}
	require.NoError(t, json.Unmarshal([]byte(apply), &reused))
	status, _ = e.do(http.MethodPost, "/invoices/"+cn.ID+"/credit-applications",
		fmt.Sprintf(`{"request_id":%q,"allocations":[{"invoice_id":%q,"amount":"1.00"}]}`, reused.RequestID, inv.ID))
	require.Equal(t, http.StatusConflict, status)

	got := e.getInvoice(t, inv.ID)
	require.Equal(t, "20", got.AmountPaid.String())
	require.Equal(t, "PARTIALLY_PAID", got.Status)

	// Over-application and voiding a credited document are refused.
	status, _ = e.do(http.MethodPost, "/invoices/"+cn.ID+"/credit-applications", fmt.Sprintf(`{"allocations":[{"invoice_id":%q,"amount":"5.00"}]}`, inv.ID))
	require.Equal(t, http.StatusConflict, status)
	e.invoiceAction(t, inv.ID, "void", http.StatusConflict)

	status, body = e.do(http.MethodDelete, "/credit-applications/"+apps[0].ID, "")
	require.Equal(t, http.StatusOK, status, string(body))
	status, _ = e.do(http.MethodDelete, "/credit-applications/"+apps[0].ID, "")
	require.Equal(t, http.StatusConflict, status)
	got = e.getInvoice(t, inv.ID)
	require.True(t, got.AmountPaid.IsZero())
	require.Equal(t, "OVERDUE", got.Status, "past its due date once the credit is gone")

	status, body = e.do(http.MethodGet, "/invoices/"+inv.ID+"/credit-applications?include_reversed=true", "")
	require.Equal(t, http.StatusOK, status, string(body))
	require.Contains(t, string(body), apps[0].ID)
}

func (e *ledgerEnv) getInvoice(t *testing.T, id string) invoiceDoc {
	t.Helper()
	status, body := e.do(http.MethodGet, "/invoices/"+id, "")
	require.Equal(t, http.StatusOK, status, string(body))
	var inv invoiceDoc
	require.NoError(t, json.Unmarshal(body, &inv))
	return inv
}

func TestGetInvoicePDF(t *testing.T) {
	e := newLedgerEnv(t)
	contact, _ := e.seedClient(t, "CUSTOMER", nil)
	inv := e.createInvoice(t, "SALES", contact, "", "100")
	e.invoiceAction(t, inv.ID, "send", http.StatusOK)

	status, body := e.do(http.MethodGet, "/invoices/"+inv.ID+"/pdf", "")
	require.Equal(t, http.StatusOK, status, string(body))
	require.True(t, len(body) > 4 && string(body[:4]) == "%PDF", "expected PDF bytes")
}

func TestGetInvoicePDF_RestrictedMatter404(t *testing.T) {
	e := newLedgerEnv(t)
	restricted := true
	contact, matter := e.seedClient(t, "CUSTOMER", &restricted)
	inv := e.createInvoice(t, "SALES", contact, matter, "100")

	other := e.as("accountant")
	status, _ := other.do(http.MethodGet, "/invoices/"+inv.ID+"/pdf", "")
	require.Equal(t, http.StatusNotFound, status)
}

// Two spellings of one invoice ID are one allocation, not two.
func TestApplyCreditRejectsSameInvoiceTwiceInOtherCase(t *testing.T) {
	e := newLedgerEnv(t)
	contact, _ := e.seedClient(t, "CUSTOMER", nil)
	inv := e.createInvoice(t, "SALES", contact, "", "50.00")
	cn := e.createInvoice(t, "CREDIT_NOTE", contact, "", "10.00")
	e.invoiceAction(t, inv.ID, "send", http.StatusOK)
	e.invoiceAction(t, cn.ID, "send", http.StatusOK)

	status, body := e.do(http.MethodPost, "/invoices/"+cn.ID+"/credit-applications",
		fmt.Sprintf(`{"allocations":[{"invoice_id":%q,"amount":"5.00"},{"invoice_id":%q,"amount":"5.00"}]}`, inv.ID, strings.ToUpper(inv.ID)))
	require.Equal(t, http.StatusBadRequest, status, string(body))
	require.True(t, e.getInvoice(t, inv.ID).AmountPaid.IsZero())
}

// An application is listed only when both of its documents are visible to the actor.
func TestCreditApplicationsHideRestrictedCounterpart(t *testing.T) {
	e := newLedgerEnv(t)
	restricted := true
	contact, matter := e.seedClient(t, "CUSTOMER", &restricted)
	inv := e.createInvoice(t, "SALES", contact, matter, "50.00")
	cn := e.createInvoice(t, "CREDIT_NOTE", contact, "", "10.00")
	e.invoiceAction(t, inv.ID, "send", http.StatusOK)
	e.invoiceAction(t, cn.ID, "send", http.StatusOK)
	status, body := e.do(http.MethodPost, "/invoices/"+cn.ID+"/credit-applications",
		fmt.Sprintf(`{"allocations":[{"invoice_id":%q,"amount":"5.00"}]}`, inv.ID))
	require.Equal(t, http.StatusCreated, status, string(body))

	status, body = e.do(http.MethodGet, "/invoices/"+cn.ID+"/credit-applications", "")
	require.Equal(t, http.StatusOK, status)
	require.Contains(t, string(body), inv.ID)

	other := e.as("accountant")
	status, body = other.do(http.MethodGet, "/invoices/"+cn.ID+"/credit-applications", "")
	require.Equal(t, http.StatusOK, status, string(body))
	require.JSONEq(t, `[]`, string(body))
}

// A free line in its own tax group must not block sending; it posts no journal line.
func TestSendWithFreeLineInOwnGroup(t *testing.T) {
	e := newLedgerEnv(t)
	contact, _ := e.seedClient(t, "CUSTOMER", nil)
	status, body := e.do(http.MethodPost, "/invoices", fmt.Sprintf(`{"invoice_type":"SALES","contact_id":%q,"issue_date":"2026-03-01",
		"lines":[{"description":"Advice","quantity":"1","unit_price":"100","tax_code":"HST13"},
		         {"description":"Courtesy","quantity":"1","unit_price":"0","tax_code":"ZERO"}]}`, contact))
	require.Equal(t, http.StatusCreated, status, string(body))
	var inv invoiceDoc
	require.NoError(t, json.Unmarshal(body, &inv))
	e.invoiceAction(t, inv.ID, "send", http.StatusOK)
	_, balanced := e.trialBalance(t)
	require.True(t, balanced)
}

// Per-line base rounding at a fractional rate leaves a cent; the posting absorbs it.
func TestSendForeignCurrencyBalancesInBase(t *testing.T) {
	e := newLedgerEnv(t)
	contact, _ := e.seedClient(t, "CUSTOMER", nil)
	for _, typ := range []string{"SALES", "PURCHASE", "CREDIT_NOTE", "PURCHASE_CREDIT_NOTE"} {
		status, body := e.do(http.MethodPost, "/invoices", fmt.Sprintf(`{"invoice_type":%q,"contact_id":%q,"issue_date":"2026-03-01",
			"currency":"USD","exchange_rate":"1.25","lines":[{"description":"Fee","quantity":"1","unit_price":"0.05","tax_code":"HST13"}]}`, typ, contact))
		require.Equal(t, http.StatusCreated, status, string(body))
		var inv invoiceDoc
		require.NoError(t, json.Unmarshal(body, &inv))
		e.invoiceAction(t, inv.ID, "send", http.StatusOK)
	}
	_, balanced := e.trialBalance(t)
	require.True(t, balanced)
}
