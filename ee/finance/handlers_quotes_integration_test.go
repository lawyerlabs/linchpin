//go:build ee && integration

package finance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

// quoteDoc mirrors the JSON the API returns for a quote.
type quoteDoc struct {
	ID                   string          `json:"id"`
	QuoteNumber          string          `json:"quote_number"`
	Status               string          `json:"status"`
	ContactID            string          `json:"contact_id"`
	MatterID             *string         `json:"matter_id,omitempty"`
	Subtotal             decimal.Decimal `json:"subtotal"`
	TaxAmount            decimal.Decimal `json:"vat_amount"`
	Total                decimal.Decimal `json:"total"`
	ConvertedToInvoiceID *string         `json:"converted_to_invoice_id,omitempty"`
}

// createQuoteBody builds the minimal JSON the create endpoint expects.
func (e *ledgerEnv) createQuoteBody(contactID, matterID, price string) string {
	matter := ""
	if matterID != "" {
		matter = fmt.Sprintf(`"matter_id":%q,`, matterID)
	}
	return fmt.Sprintf(`{"contact_id":%q,%s"quote_date":"2026-03-01",`+
		`"lines":[{"description":"Legal advice","quantity":"1","unit_price":%q,"tax_code":"HST13"}]}`,
		contactID, matter, price)
}

func (e *ledgerEnv) createQuote(t *testing.T, contactID, matterID, price string) quoteDoc {
	t.Helper()
	status, body := e.do(http.MethodPost, "/quotes", e.createQuoteBody(contactID, matterID, price))
	require.Equal(t, http.StatusCreated, status, string(body))
	var q quoteDoc
	require.NoError(t, json.Unmarshal(body, &q))
	return q
}

func (e *ledgerEnv) quoteAction(t *testing.T, id, action string, want int) quoteDoc {
	t.Helper()
	status, body := e.do(http.MethodPost, "/quotes/"+id+"/"+action, "")
	require.Equal(t, want, status, string(body))
	var q quoteDoc
	_ = json.Unmarshal(body, &q)
	return q
}

// --- tests ---

func TestQuoteHappyPath(t *testing.T) {
	e := newLedgerEnv(t)
	contactID, _ := e.seedClient(t, "CUSTOMER", nil)

	// create draft
	q := e.createQuote(t, contactID, "", "500")
	require.Equal(t, "DRAFT", q.Status)
	require.NotEmpty(t, q.QuoteNumber)
	require.True(t, q.Total.Equal(decimal.RequireFromString("565")), "total 500 + 13pct HST")

	// send
	q = e.quoteAction(t, q.ID, "send", http.StatusOK)
	require.Equal(t, "SENT", q.Status)

	// accept
	q = e.quoteAction(t, q.ID, "accept", http.StatusOK)
	require.Equal(t, "ACCEPTED", q.Status)

	// convert to invoice
	status, body := e.do(http.MethodPost, "/quotes/"+q.ID+"/convert",
		`{"issue_date":"2026-04-01","due_date":"2026-04-30"}`)
	require.Equal(t, http.StatusCreated, status, string(body))
	var result struct {
		Quote   quoteDoc   `json:"quote"`
		Invoice invoiceDoc `json:"invoice"`
	}
	require.NoError(t, json.Unmarshal(body, &result))
	require.Equal(t, "CONVERTED", result.Quote.Status)
	require.NotNil(t, result.Quote.ConvertedToInvoiceID)
	require.NotEmpty(t, result.Invoice.ID)
	require.Equal(t, *result.Quote.ConvertedToInvoiceID, result.Invoice.ID)

	// converted invoice is a DRAFT SALES invoice
	require.Equal(t, "DRAFT", result.Invoice.Status)

	// list reflects converted status
	listStatus, listBody := e.do(http.MethodGet, "/quotes", "")
	require.Equal(t, http.StatusOK, listStatus)
	var list []quoteDoc
	require.NoError(t, json.Unmarshal(listBody, &list))
	require.Len(t, list, 1)
	require.Equal(t, "CONVERTED", list[0].Status)
}

func TestQuoteRejectBadInput(t *testing.T) {
	e := newLedgerEnv(t)
	contactID, _ := e.seedClient(t, "CUSTOMER", nil)

	tests := []struct {
		name string
		body string
	}{
		{"missing contact", `{"quote_date":"2026-03-01","lines":[{"description":"x","quantity":"1","unit_price":"10","tax_code":"HST13"}]}`},
		{"no lines", fmt.Sprintf(`{"contact_id":%q,"quote_date":"2026-03-01","lines":[]}`, contactID)},
		{"bad valid_until", fmt.Sprintf(`{"contact_id":%q,"quote_date":"2026-03-01","valid_until":"2026-01-01","lines":[{"description":"x","quantity":"1","unit_price":"10","tax_code":"HST13"}]}`, contactID)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			status, body := e.do(http.MethodPost, "/quotes", tc.body)
			require.Equal(t, http.StatusBadRequest, status, string(body))
		})
	}
}

// TestQuoteViewerSeesList verifies a viewer role can read quotes (write permission
// is enforced by the host router, not the finance handler layer, so is not tested here).
func TestQuoteViewerSeesList(t *testing.T) {
	e := newLedgerEnv(t)
	contactID, _ := e.seedClient(t, "CUSTOMER", nil)
	_ = e.createQuote(t, contactID, "", "100")

	viewer := e.as("accountant") // accountant can read but canWrite guard is in Svelte
	status, body := viewer.do(http.MethodGet, "/quotes", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var list []quoteDoc
	require.NoError(t, json.Unmarshal(body, &list))
	require.Len(t, list, 1)
}

func TestQuoteHiddenMatterNotLeaked(t *testing.T) {
	e := newLedgerEnv(t)
	restricted := true
	contactID, matterID := e.seedClient(t, "CUSTOMER", &restricted)

	// owner can create quote on a restricted matter
	q := e.createQuote(t, contactID, matterID, "200")
	require.Equal(t, "DRAFT", q.Status)

	// viewer has no access to the matter → list returns nothing
	viewer := e.as("viewer")
	listStatus, listBody := viewer.do(http.MethodGet, "/quotes", "")
	require.Equal(t, http.StatusOK, listStatus)
	var list []quoteDoc
	require.NoError(t, json.Unmarshal(listBody, &list))
	require.Empty(t, list, "restricted matter quote must not appear to viewer")

	// get also returns 404
	getStatus, _ := viewer.do(http.MethodGet, "/quotes/"+q.ID, "")
	require.Equal(t, http.StatusNotFound, getStatus)
}

func TestQuoteConvertCreatesInvoiceExactlyOnce(t *testing.T) {
	e := newLedgerEnv(t)
	contactID, _ := e.seedClient(t, "CUSTOMER", nil)

	q := e.createQuote(t, contactID, "", "300")
	e.quoteAction(t, q.ID, "send", http.StatusOK)
	e.quoteAction(t, q.ID, "accept", http.StatusOK)

	// fire two concurrent convert requests
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			codes[idx], _ = e.do(http.MethodPost, "/quotes/"+q.ID+"/convert", "")
		}(i)
	}
	wg.Wait()

	// exactly one must succeed (201), the other must conflict (409)
	created := 0
	conflict := 0
	for _, code := range codes {
		switch code {
		case http.StatusCreated:
			created++
		case http.StatusConflict:
			conflict++
		}
	}
	require.Equal(t, 1, created, "exactly one convert should succeed")
	require.Equal(t, 1, conflict, "concurrent convert should return 409")

	// only one invoice was created: list invoices and filter by contact
	listStatus, listBody := e.do(http.MethodGet, "/invoices?contact_id="+contactID, "")
	require.Equal(t, http.StatusOK, listStatus)
	var invList []invoiceDoc
	require.NoError(t, json.Unmarshal(listBody, &invList))
	require.Len(t, invList, 1, "exactly one invoice must exist after concurrent converts")

	// quote ends up CONVERTED
	getStatus, getBody := e.do(http.MethodGet, "/quotes/"+q.ID, "")
	require.Equal(t, http.StatusOK, getStatus)
	var final quoteDoc
	require.NoError(t, json.Unmarshal(getBody, &final))
	require.Equal(t, "CONVERTED", final.Status)
	require.NotNil(t, final.ConvertedToInvoiceID)
}

func TestQuoteUpdateDraftOnly(t *testing.T) {
	e := newLedgerEnv(t)
	contactID, _ := e.seedClient(t, "CUSTOMER", nil)

	q := e.createQuote(t, contactID, "", "100")
	e.quoteAction(t, q.ID, "send", http.StatusOK)

	// cannot update SENT quote
	status, body := e.do(http.MethodPut, "/quotes/"+q.ID, e.createQuoteBody(contactID, "", "200"))
	require.Equal(t, http.StatusConflict, status, string(body))
}

func TestQuoteRejectAndSendWorkflow(t *testing.T) {
	e := newLedgerEnv(t)
	contactID, _ := e.seedClient(t, "CUSTOMER", nil)

	q := e.createQuote(t, contactID, "", "150")
	q = e.quoteAction(t, q.ID, "send", http.StatusOK)
	q = e.quoteAction(t, q.ID, "reject", http.StatusOK)
	require.Equal(t, "REJECTED", q.Status)

	// cannot convert rejected quote
	status, _ := e.do(http.MethodPost, "/quotes/"+q.ID+"/convert", "")
	require.Equal(t, http.StatusConflict, status)
}

func TestQuoteConvertRejectsMalformedBody(t *testing.T) {
	e := newLedgerEnv(t)
	contactID, _ := e.seedClient(t, "CUSTOMER", nil)
	q := e.createQuote(t, contactID, "", "100")
	status, body := e.do(http.MethodPost, "/quotes/"+q.ID+"/convert", `{"issue_date":123}`)
	require.Equal(t, http.StatusBadRequest, status, string(body))
}
