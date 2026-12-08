package pdf

import (
	"bytes"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/invoicing"
	"github.com/lawyerlabs/linchpin/internal/contacts"
)

func testInvoice(typ invoicing.InvoiceType) *invoicing.Invoice {
	return &invoicing.Invoice{
		ID:            "inv-1",
		InvoiceNumber: "INV-001",
		InvoiceType:   typ,
		ContactID:     "c-1",
		IssueDate:     time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		DueDate:       time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC),
		Currency:      "CAD",
		Subtotal:      decimal.NewFromFloat(100),
		TaxAmount:     decimal.NewFromFloat(13),
		Total:         decimal.NewFromFloat(113),
		Status:        invoicing.StatusSent,
		Lines: []invoicing.InvoiceLine{
			{
				LineNumber:  1,
				Description: "Legal services",
				Quantity:    decimal.NewFromInt(2),
				UnitPrice:   decimal.NewFromFloat(50),
				TaxRate:     decimal.NewFromFloat(13),
				LineTotal:   decimal.NewFromFloat(113),
			},
		},
	}
}

func TestGenerateInvoicePDF_SalesInvoice(t *testing.T) {
	firm := FirmInfo{Name: "Acme Law", Email: "info@acme.ca"}
	c := &contacts.Contact{Name: "Client Co"}
	settings := DefaultPDFSettings()

	got, err := GenerateInvoicePDF(testInvoice(invoicing.InvoiceTypeSales), firm, c, settings)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !bytes.HasPrefix(got, []byte("%PDF")) {
		t.Fatalf("expected PDF bytes, got prefix %q", got[:min(8, len(got))])
	}
}

func TestGenerateInvoicePDF_CreditNote(t *testing.T) {
	firm := FirmInfo{Name: "Acme Law"}
	settings := DefaultPDFSettings()

	got, err := GenerateInvoicePDF(testInvoice(invoicing.InvoiceTypeCreditNote), firm, nil, settings)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !bytes.HasPrefix(got, []byte("%PDF")) {
		t.Fatalf("expected PDF bytes, got prefix %q", got[:min(8, len(got))])
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
