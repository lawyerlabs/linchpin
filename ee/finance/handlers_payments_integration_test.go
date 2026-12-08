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

type paymentDoc struct {
	ID                  string          `json:"id"`
	PaymentNumber       string          `json:"payment_number"`
	PaymentType         string          `json:"payment_type"`
	ContactID           *string         `json:"contact_id"`
	Amount              decimal.Decimal `json:"amount"`
	BankAccount         string          `json:"bank_account"`
	JournalEntryID      *string         `json:"journal_entry_id"`
	ReversalOfPaymentID *string         `json:"reversal_of_payment_id"`
	ReversedByPaymentID *string         `json:"reversed_by_payment_id"`
	Allocations         []struct {
		InvoiceID string          `json:"invoice_id"`
		Amount    decimal.Decimal `json:"amount"`
	} `json:"allocations"`
}

func (e *ledgerEnv) createPayment(t *testing.T, body string, want int) paymentDoc {
	t.Helper()
	status, out := e.do(http.MethodPost, "/payments", body)
	require.Equal(t, want, status, string(out))
	var p paymentDoc
	_ = json.Unmarshal(out, &p)
	return p
}

// sentInvoice creates and sends a document of typ for 2 x price + 13% HST.
func (e *ledgerEnv) sentInvoice(t *testing.T, typ, contactID, matterID, price string) invoiceDoc {
	t.Helper()
	inv := e.createInvoice(t, typ, contactID, matterID, price)
	return e.invoiceAction(t, inv.ID, "send", http.StatusOK)
}

func TestPaymentReceivedSettlesInvoiceAndPosts(t *testing.T) {
	e := newLedgerEnv(t)
	contact, _ := e.seedClient(t, "CUSTOMER", nil)
	inv := e.sentInvoice(t, "SALES", contact, "", "50.00") // 113.00

	p := e.createPayment(t, fmt.Sprintf(`{"payment_type":"RECEIVED","payment_date":"2026-03-10","amount":"100.00",
		"allocations":[{"invoice_id":%q,"amount":"60.00"}]}`, inv.ID), http.StatusCreated)
	require.Equal(t, "PMT-00001", p.PaymentNumber)
	require.Equal(t, "1100", p.BankAccount)
	require.NotNil(t, p.ContactID, "contact taken from the allocated invoice")
	require.Equal(t, contact, *p.ContactID)
	got := e.getInvoice(t, inv.ID)
	require.Equal(t, "PARTIALLY_PAID", got.Status)
	require.Equal(t, "60", got.AmountPaid.String())

	tb, balanced := e.trialBalance(t)
	require.True(t, balanced)
	require.Equal(t, "100", tb["1100"].Debits.String())
	require.Equal(t, "13", tb["1200"].Debits.String(), "113 invoiced less 100 received")

	// The rest goes on later; over-allocation is refused.
	status, body := e.do(http.MethodPost, "/payments/"+p.ID+"/allocate", fmt.Sprintf(`{"invoice_id":%q,"amount":"40.01"}`, inv.ID))
	require.Equal(t, http.StatusConflict, status, string(body))
	status, body = e.do(http.MethodPost, "/payments/"+p.ID+"/allocate", fmt.Sprintf(`{"invoice_id":%q,"amount":"40.00"}`, inv.ID))
	require.Equal(t, http.StatusOK, status, string(body))
	got = e.getInvoice(t, inv.ID)
	require.Equal(t, "PARTIALLY_PAID", got.Status)
	require.Equal(t, "100", got.AmountPaid.String())

	status, body = e.do(http.MethodGet, "/payments/unallocated?type=RECEIVED", "")
	require.Equal(t, http.StatusOK, status, string(body))
	require.JSONEq(t, `[]`, string(body))

	// A paid invoice cannot be voided, and the generic journal routes may not touch the payment entry.
	e.invoiceAction(t, inv.ID, "void", http.StatusConflict)
	status, body = e.do(http.MethodPost, "/journal-entries/"+*p.JournalEntryID+"/void", `{"reason":"x"}`)
	require.Equal(t, http.StatusConflict, status, string(body))
	status, body = e.do(http.MethodPost, "/journal-entries", `{"description":"x","source_type":"PAYMENT","lines":[]}`)
	require.Equal(t, http.StatusBadRequest, status, string(body))
}

func TestPaymentMadePaysBill(t *testing.T) {
	e := newLedgerEnv(t)
	supplier, _ := e.seedClient(t, "SUPPLIER", nil)
	bill := e.sentInvoice(t, "PURCHASE", supplier, "", "50.00")
	p := e.createPayment(t, fmt.Sprintf(`{"payment_type":"MADE","contact_id":%q,"payment_date":"2026-03-10","amount":"113.00",
		"allocations":[{"invoice_id":%q,"amount":"113.00"}]}`, supplier, bill.ID), http.StatusCreated)
	require.Equal(t, "OUT-00001", p.PaymentNumber)
	require.Equal(t, "PAID", e.getInvoice(t, bill.ID).Status)
	tb, balanced := e.trialBalance(t)
	require.True(t, balanced)
	require.Equal(t, "113", tb["1100"].Credits.String())
	require.True(t, tb["2100"].Debits.IsZero() && tb["2100"].Credits.IsZero(), "payable settled")
}

func TestPaymentRejectsMismatchedAllocations(t *testing.T) {
	e := newLedgerEnv(t)
	contact, _ := e.seedClient(t, "CUSTOMER", nil)
	other, _ := e.seedClient(t, "CUSTOMER", nil)
	inv := e.sentInvoice(t, "SALES", contact, "", "50.00")
	draft := e.createInvoice(t, "SALES", contact, "", "50.00")
	cases := map[string]struct {
		body string
		want int
	}{
		"bill side":         {fmt.Sprintf(`{"payment_type":"MADE","amount":"10","allocations":[{"invoice_id":%q,"amount":"10"}]}`, inv.ID), http.StatusConflict},
		"other contact":     {fmt.Sprintf(`{"payment_type":"RECEIVED","contact_id":%q,"amount":"10","allocations":[{"invoice_id":%q,"amount":"10"}]}`, other, inv.ID), http.StatusConflict},
		"other currency":    {fmt.Sprintf(`{"payment_type":"RECEIVED","currency":"USD","exchange_rate":"1.3","amount":"10","allocations":[{"invoice_id":%q,"amount":"10"}]}`, inv.ID), http.StatusConflict},
		"draft invoice":     {fmt.Sprintf(`{"payment_type":"RECEIVED","amount":"10","allocations":[{"invoice_id":%q,"amount":"10"}]}`, draft.ID), http.StatusConflict},
		"over invoice":      {fmt.Sprintf(`{"payment_type":"RECEIVED","amount":"200","allocations":[{"invoice_id":%q,"amount":"114"}]}`, inv.ID), http.StatusConflict},
		"over payment":      {fmt.Sprintf(`{"payment_type":"RECEIVED","amount":"10","allocations":[{"invoice_id":%q,"amount":"11"}]}`, inv.ID), http.StatusBadRequest},
		"duplicate invoice": {fmt.Sprintf(`{"payment_type":"RECEIVED","amount":"10","allocations":[{"invoice_id":%q,"amount":"1"},{"invoice_id":%q,"amount":"1"}]}`, inv.ID, strings.ToUpper(inv.ID)), http.StatusBadRequest},
		"zero amount":       {`{"payment_type":"RECEIVED","amount":"0"}`, http.StatusBadRequest},
		"sub-cent":          {`{"payment_type":"RECEIVED","amount":"1.001"}`, http.StatusBadRequest},
		"bad type":          {`{"payment_type":"SIDEWAYS","amount":"1"}`, http.StatusBadRequest},
		"bank not asset":    {`{"payment_type":"RECEIVED","amount":"1","bank_account":"4100"}`, http.StatusBadRequest},
		"unknown bank":      {`{"payment_type":"RECEIVED","amount":"1","bank_account":"9999"}`, http.StatusBadRequest},
	}
	for name, tc := range cases {
		e.createPayment(t, tc.body, tc.want)
		require.True(t, e.getInvoice(t, inv.ID).AmountPaid.IsZero(), name)
	}
	var n int64
	require.NoError(t, e.db.Table(e.schema+".payments").Count(&n).Error)
	require.Zero(t, n, "refused payments leave nothing behind")
}

func TestPaymentReverseRestoresInvoiceAndLedger(t *testing.T) {
	e := newLedgerEnv(t)
	contact, _ := e.seedClient(t, "CUSTOMER", nil)
	inv := e.sentInvoice(t, "SALES", contact, "", "50.00")
	p := e.createPayment(t, fmt.Sprintf(`{"payment_type":"RECEIVED","payment_date":"2026-03-10","amount":"113.00",
		"allocations":[{"invoice_id":%q,"amount":"113.00"}]}`, inv.ID), http.StatusCreated)
	require.Equal(t, "PAID", e.getInvoice(t, inv.ID).Status)

	status, body := e.do(http.MethodPost, "/payments/"+p.ID+"/reverse", `{"payment_date":"2026-03-12"}`)
	require.Equal(t, http.StatusBadRequest, status, "reason required: %s", body)
	status, body = e.do(http.MethodPost, "/payments/"+p.ID+"/reverse", `{"payment_date":"2026-03-12","reason":"bounced"}`)
	require.Equal(t, http.StatusCreated, status, string(body))
	var res struct {
		Original paymentDoc `json:"original_payment"`
		Reversal paymentDoc `json:"reversal_payment"`
	}
	require.NoError(t, json.Unmarshal(body, &res))
	require.Equal(t, "OUT-00001", res.Reversal.PaymentNumber)
	require.Equal(t, p.ID, *res.Reversal.ReversalOfPaymentID)
	require.Equal(t, res.Reversal.ID, *res.Original.ReversedByPaymentID)
	require.NotNil(t, res.Reversal.JournalEntryID)

	got := e.getInvoice(t, inv.ID)
	require.True(t, got.AmountPaid.IsZero())
	require.Contains(t, []string{"SENT", "OVERDUE"}, got.Status)
	tb, balanced := e.trialBalance(t)
	require.True(t, balanced)
	require.True(t, tb["1100"].Debits.IsZero() && tb["1100"].Credits.IsZero(), "bank nets to zero")
	require.Equal(t, "113", tb["1200"].Debits.String())

	status, _ = e.do(http.MethodPost, "/payments/"+p.ID+"/reverse", `{"reason":"again"}`)
	require.Equal(t, http.StatusConflict, status)
	status, _ = e.do(http.MethodPost, "/payments/"+res.Reversal.ID+"/reverse", `{"reason":"undo"}`)
	require.Equal(t, http.StatusConflict, status)
	status, _ = e.do(http.MethodPost, "/payments/"+p.ID+"/allocate", fmt.Sprintf(`{"invoice_id":%q,"amount":"1"}`, inv.ID))
	require.Equal(t, http.StatusConflict, status)
}

func TestPaymentRequestIDIsIdempotent(t *testing.T) {
	e := newLedgerEnv(t)
	contact, _ := e.seedClient(t, "CUSTOMER", nil)
	inv := e.sentInvoice(t, "SALES", contact, "", "50.00")
	key := uuid.NewString()
	body := fmt.Sprintf(`{"request_id":%q,"payment_type":"RECEIVED","payment_date":"2026-03-10","amount":"50.00",
		"allocations":[{"invoice_id":%q,"amount":"50.00"}]}`, key, inv.ID)

	var wg sync.WaitGroup
	ids := make([]string, 4)
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			status, out := e.do(http.MethodPost, "/payments", body)
			if status == http.StatusCreated {
				var p paymentDoc
				_ = json.Unmarshal(out, &p)
				ids[i] = p.ID
			}
		}()
	}
	wg.Wait()
	for _, id := range ids {
		require.Equal(t, ids[0], id, "every replay returns the first payment")
	}
	require.Equal(t, "50", e.getInvoice(t, inv.ID).AmountPaid.String())

	e.createPayment(t, fmt.Sprintf(`{"request_id":%q,"payment_type":"RECEIVED","amount":"49.00"}`, key), http.StatusConflict)
	e.as("accountant").createPayment(t, body, http.StatusConflict)
}

func TestPaymentMatterVisibility(t *testing.T) {
	e := newLedgerEnv(t)
	restricted := true
	contact, matter := e.seedClient(t, "CUSTOMER", &restricted)
	inv := e.sentInvoice(t, "SALES", contact, matter, "50.00")
	p := e.createPayment(t, fmt.Sprintf(`{"payment_type":"RECEIVED","amount":"113.00",
		"allocations":[{"invoice_id":%q,"amount":"10.00"}]}`, inv.ID), http.StatusCreated)

	other := e.as("accountant")
	status, body := other.do(http.MethodGet, "/payments/"+p.ID, "")
	require.Equal(t, http.StatusNotFound, status, string(body))
	status, body = other.do(http.MethodGet, "/payments", "")
	require.Equal(t, http.StatusOK, status, string(body))
	require.NotContains(t, string(body), p.ID)
	status, body = other.do(http.MethodPost, "/payments/"+p.ID+"/reverse", `{"reason":"x"}`)
	require.Equal(t, http.StatusNotFound, status, string(body))
	// The payment's entry is hidden with the invoice's matter, so totals that include it are refused.
	status, body = other.do(http.MethodGet, "/journal-entries/"+*p.JournalEntryID, "")
	require.Equal(t, http.StatusNotFound, status, string(body))

	// An unallocated payment has no matter and stays visible; allocating it to a hidden invoice is refused.
	open := e.createPayment(t, `{"payment_type":"RECEIVED","amount":"5.00"}`, http.StatusCreated)
	status, body = other.do(http.MethodGet, "/payments/"+open.ID, "")
	require.Equal(t, http.StatusOK, status, string(body))
	status, body = other.do(http.MethodPost, "/payments/"+open.ID+"/allocate", fmt.Sprintf(`{"invoice_id":%q,"amount":"1"}`, inv.ID))
	require.Equal(t, http.StatusNotFound, status, string(body))
}

func TestConcurrentAllocationsCannotOverspend(t *testing.T) {
	e := newLedgerEnv(t)
	contact, _ := e.seedClient(t, "CUSTOMER", nil)
	a := e.sentInvoice(t, "SALES", contact, "", "50.00")
	b := e.sentInvoice(t, "SALES", contact, "", "50.00")
	p := e.createPayment(t, `{"payment_type":"RECEIVED","amount":"100.00"}`, http.StatusCreated)
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i, inv := range []string{a.ID, b.ID} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i], _ = e.do(http.MethodPost, "/payments/"+p.ID+"/allocate", fmt.Sprintf(`{"invoice_id":%q,"amount":"60.00"}`, inv))
		}()
	}
	wg.Wait()
	require.ElementsMatch(t, []int{http.StatusOK, http.StatusConflict}, codes)
	paid := e.getInvoice(t, a.ID).AmountPaid.Add(e.getInvoice(t, b.ID).AmountPaid)
	require.Equal(t, "60", paid.String())
}
