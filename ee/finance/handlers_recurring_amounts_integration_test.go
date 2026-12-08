//go:build ee && integration

package finance

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

func TestRecurringCopyPreservesPricingTerms(t *testing.T) {
	e := newLedgerEnv(t)
	contact, _ := e.seedClient(t, "SUPPLIER", nil)
	status, body := e.do("POST", "/invoices", fmt.Sprintf(`{"invoice_type":"PURCHASE","contact_id":%q,"issue_date":"2026-03-01","currency":"USD","exchange_rate":"1.35","lines":[{"description":"Imported services","quantity":"1","unit_price":"100","tax_treatment":"REVERSE_CHARGE","tax_code":"HST13"}]}`, contact))
	require.Equal(t, 201, status, string(body))
	type invoiceAmounts struct {
		ID           string
		ExchangeRate decimal.Decimal `json:"exchange_rate"`
		BaseTotal    decimal.Decimal `json:"base_total"`
		Lines        []struct {
			TaxTreatment string `json:"tax_treatment"`
		}
	}
	var source invoiceAmounts
	require.NoError(t, json.Unmarshal(body, &source))
	status, body = e.do("POST", "/recurring-invoices/from-invoice/"+source.ID, `{"name":"Imported services","frequency":"MONTHLY","start_date":"2026-04-01"}`)
	require.Equal(t, 201, status, string(body))
	var template recurringDoc
	require.NoError(t, json.Unmarshal(body, &template))
	id := e.generateRecurring(t, template.ID, 200).GeneratedInvoiceID
	status, body = e.do("GET", "/invoices/"+id, "")
	require.Equal(t, 200, status, string(body))
	var generated invoiceAmounts
	require.NoError(t, json.Unmarshal(body, &generated))
	require.True(t, source.BaseTotal.Equal(generated.BaseTotal))
	require.True(t, source.ExchangeRate.Equal(generated.ExchangeRate))
	require.Len(t, generated.Lines, 1)
	require.Equal(t, "REVERSE_CHARGE", generated.Lines[0].TaxTreatment)
}
