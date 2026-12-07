// Package invoicing holds sales invoices, purchase bills and credit notes, and keeps the ledger in
// step with them. Every call runs inside the host's ledger transaction for one actor.
package invoicing

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

var (
	// ErrNotFound means the document does not exist or the actor cannot see its matter.
	ErrNotFound = errors.New("invoice not found")
	// ErrInvalid wraps a request the caller must correct. Its message is safe to show.
	ErrInvalid = errors.New("invalid invoice request")
	// ErrStateConflict means the document's state forbids the action. Its message is safe to show.
	ErrStateConflict = errors.New("invoice state conflict")
	// ErrCreditConflict means a document changed while a credit change was prepared.
	ErrCreditConflict = errors.New("an invoice changed while the credit was being applied; try again")
	// ErrCreditRequestReuse means a request_id was replayed with a different body.
	ErrCreditRequestReuse = errors.New("request_id has already been used for a different credit application")
)

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, args...)...)
}

func conflict(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrStateConflict}, args...)...)
}

// InvoiceType is the kind of document.
type InvoiceType string

const (
	InvoiceTypeSales      InvoiceType = "SALES"
	InvoiceTypePurchase   InvoiceType = "PURCHASE"
	InvoiceTypeCreditNote InvoiceType = "CREDIT_NOTE"
	// InvoiceTypePurchaseCreditNote is a credit from a supplier against one or more purchase bills.
	InvoiceTypePurchaseCreditNote InvoiceType = "PURCHASE_CREDIT_NOTE"
)

func (t InvoiceType) valid() bool {
	switch t {
	case InvoiceTypeSales, InvoiceTypePurchase, InvoiceTypeCreditNote, InvoiceTypePurchaseCreditNote:
		return true
	}
	return false
}

// IsCreditNote reports whether the type is a customer or supplier credit note.
func (t InvoiceType) IsCreditNote() bool {
	return t == InvoiceTypeCreditNote || t == InvoiceTypePurchaseCreditNote
}

// IsPayablesSide reports whether documents of this type sit on the supplier side (payables).
func (t InvoiceType) IsPayablesSide() bool {
	return t == InvoiceTypePurchase || t == InvoiceTypePurchaseCreditNote
}

// InvoiceStatus is the document's lifecycle state.
type InvoiceStatus string

const (
	StatusDraft         InvoiceStatus = "DRAFT"
	StatusSent          InvoiceStatus = "SENT"
	StatusPartiallyPaid InvoiceStatus = "PARTIALLY_PAID"
	StatusPaid          InvoiceStatus = "PAID"
	StatusOverdue       InvoiceStatus = "OVERDUE"
	StatusVoided        InvoiceStatus = "VOIDED"
)

// TaxTreatment controls whether tax is charged on the line or self-assessed (reverse charge).
type TaxTreatment string

const (
	TaxTreatmentStandard      TaxTreatment = "STANDARD"
	TaxTreatmentReverseCharge TaxTreatment = "REVERSE_CHARGE"
)

// NormalizeTaxTreatment validates and normalizes a tax treatment. Empty means STANDARD.
func NormalizeTaxTreatment(value string) (TaxTreatment, error) {
	v := strings.ToUpper(strings.TrimSpace(value))
	v = strings.NewReplacer("-", "_", " ", "_").Replace(v)
	switch TaxTreatment(v) {
	case "":
		return TaxTreatmentStandard, nil
	case TaxTreatmentStandard, TaxTreatmentReverseCharge:
		return TaxTreatment(v), nil
	}
	return "", invalid("invalid tax treatment")
}

// Invoice is a sales invoice, purchase bill or credit note. It is also the GORM row of invoices.
type Invoice struct {
	ID             string          `json:"id"`
	TenantID       string          `json:"tenant_id"`
	InvoiceNumber  string          `json:"invoice_number"`
	InvoiceType    InvoiceType     `json:"invoice_type"`
	ContactID      string          `json:"contact_id"`
	MatterID       *string         `json:"matter_id,omitempty"`
	IssueDate      time.Time       `json:"issue_date"`
	DueDate        time.Time       `json:"due_date"`
	Currency       string          `json:"currency"`
	ExchangeRate   decimal.Decimal `json:"exchange_rate"`
	Subtotal       decimal.Decimal `json:"subtotal"`
	TaxAmount      decimal.Decimal `json:"tax_amount"`
	Total          decimal.Decimal `json:"total"`
	BaseSubtotal   decimal.Decimal `json:"base_subtotal"`
	BaseTaxAmount  decimal.Decimal `json:"base_tax_amount"`
	BaseTotal      decimal.Decimal `json:"base_total"`
	AmountPaid     decimal.Decimal `json:"amount_paid"`
	Status         InvoiceStatus   `json:"status"`
	Reference      string          `json:"reference,omitempty"`
	Notes          string          `json:"notes,omitempty"`
	JournalEntryID *string         `json:"journal_entry_id,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
	CreatedBy      string          `json:"created_by"`
	UpdatedAt      time.Time       `json:"updated_at"`
	Lines          []InvoiceLine   `gorm:"-" json:"lines"`
}

// InvoiceLine is a line item. It is also the GORM row of invoice_lines.
type InvoiceLine struct {
	ID              string          `json:"id"`
	TenantID        string          `json:"tenant_id"`
	InvoiceID       string          `json:"invoice_id"`
	LineNumber      int             `json:"line_number"`
	Description     string          `json:"description"`
	Quantity        decimal.Decimal `json:"quantity"`
	Unit            string          `json:"unit,omitempty"`
	UnitPrice       decimal.Decimal `json:"unit_price"`
	DiscountPercent decimal.Decimal `json:"discount_percent"`
	TaxRate         decimal.Decimal `json:"tax_rate"`
	TaxTreatment    TaxTreatment    `json:"tax_treatment"`
	LineSubtotal    decimal.Decimal `json:"line_subtotal"`
	LineTax         decimal.Decimal `json:"line_tax"`
	LineTotal       decimal.Decimal `json:"line_total"`
	AccountID       *string         `json:"account_id,omitempty"`
	TaxCodeID       *string         `json:"tax_code_id,omitempty"`
	// ITCPercent snapshots the purchase tax code's recoverable share when the document is prepared.
	ITCPercent *decimal.Decimal `gorm:"column:itc_percent" json:"itc_percent,omitempty"`
}

var hundred = decimal.NewFromInt(100)

// Calculate computes the line totals. Reverse-charge lines carry no tax on the document.
func (l *InvoiceLine) Calculate() {
	gross := l.Quantity.Mul(l.UnitPrice)
	l.LineSubtotal = gross.Sub(gross.Mul(l.DiscountPercent).Div(hundred)).Round(2)
	if l.TaxTreatment == "" {
		l.TaxTreatment = TaxTreatmentStandard
	}
	if l.TaxTreatment == TaxTreatmentReverseCharge {
		l.LineTax = decimal.Zero
	} else {
		l.LineTax = l.LineSubtotal.Mul(l.TaxRate).Div(hundred).Round(2)
	}
	l.LineTotal = l.LineSubtotal.Add(l.LineTax)
}

// Calculate computes the document totals from its lines, and the base-currency amounts.
func (inv *Invoice) Calculate() {
	inv.Subtotal, inv.TaxAmount, inv.Total = decimal.Zero, decimal.Zero, decimal.Zero
	for i := range inv.Lines {
		inv.Lines[i].Calculate()
		inv.Subtotal = inv.Subtotal.Add(inv.Lines[i].LineSubtotal)
		inv.TaxAmount = inv.TaxAmount.Add(inv.Lines[i].LineTax)
		inv.Total = inv.Total.Add(inv.Lines[i].LineTotal)
	}
	inv.BaseSubtotal = inv.Subtotal.Mul(inv.ExchangeRate).Round(2)
	inv.BaseTaxAmount = inv.TaxAmount.Mul(inv.ExchangeRate).Round(2)
	inv.BaseTotal = inv.Total.Mul(inv.ExchangeRate).Round(2)
}

// Validate checks the document and renumbers its lines from 1.
func (inv *Invoice) Validate() error {
	if !inv.InvoiceType.valid() {
		return invalid("invoice_type must be SALES, PURCHASE, CREDIT_NOTE or PURCHASE_CREDIT_NOTE")
	}
	if len(inv.Lines) == 0 {
		return invalid("invoice must have at least one line")
	}
	if inv.ContactID == "" {
		return invalid("contact is required")
	}
	if inv.MatterID != nil {
		if _, err := uuid.Parse(*inv.MatterID); err != nil {
			return invalid("matter_id must be a valid UUID")
		}
	}
	if inv.IssueDate.IsZero() {
		return invalid("issue date is required")
	}
	if inv.DueDate.Before(inv.IssueDate) {
		return invalid("due date cannot be before issue date")
	}
	if !inv.ExchangeRate.IsPositive() {
		return invalid("exchange rate must be positive")
	}
	for i, line := range inv.Lines {
		if strings.TrimSpace(line.Description) == "" {
			return invalid("line %d: description is required", i+1)
		}
		if !line.Quantity.IsPositive() {
			return invalid("line %d: quantity must be positive", i+1)
		}
		if line.UnitPrice.IsNegative() {
			return invalid("line %d: unit price cannot be negative", i+1)
		}
		if line.TaxRate.IsNegative() {
			return invalid("line %d: tax rate cannot be negative", i+1)
		}
		treatment, err := NormalizeTaxTreatment(string(line.TaxTreatment))
		if err != nil {
			return err
		}
		inv.Lines[i].TaxTreatment = treatment
		if treatment == TaxTreatmentReverseCharge && !line.TaxRate.IsPositive() {
			return invalid("line %d: reverse charge tax rate must be positive", i+1)
		}
		if line.DiscountPercent.IsNegative() || line.DiscountPercent.GreaterThan(hundred) {
			return invalid("line %d: discount must be between 0 and 100", i+1)
		}
		inv.Lines[i].LineNumber = i + 1
	}
	return nil
}

// CreateInvoiceRequest is the request to create a draft document.
type CreateInvoiceRequest struct {
	InvoiceType  InvoiceType                `json:"invoice_type"`
	ContactID    string                     `json:"contact_id"`
	MatterID     *string                    `json:"matter_id,omitempty"`
	IssueDate    time.Time                  `json:"-"`
	DueDate      time.Time                  `json:"-"`
	Currency     string                     `json:"currency,omitempty"`
	ExchangeRate decimal.Decimal            `json:"exchange_rate,omitempty"`
	Reference    string                     `json:"reference,omitempty"`
	Notes        string                     `json:"notes,omitempty"`
	Lines        []CreateInvoiceLineRequest `json:"lines"`
}

// CreateInvoiceLineRequest is a line in the create request.
type CreateInvoiceLineRequest struct {
	Description     string          `json:"description"`
	Quantity        decimal.Decimal `json:"quantity"`
	Unit            string          `json:"unit,omitempty"`
	UnitPrice       decimal.Decimal `json:"unit_price"`
	DiscountPercent decimal.Decimal `json:"discount_percent,omitempty"`
	TaxRate         decimal.Decimal `json:"tax_rate"`
	TaxTreatment    TaxTreatment    `json:"tax_treatment,omitempty"`
	AccountID       *string         `json:"account_id,omitempty"`
	// TaxCodeID or TaxCode (the short code, such as HST13) names the line's tax code.
	TaxCodeID *string `json:"tax_code_id,omitempty"`
	TaxCode   string  `json:"tax_code,omitempty"`
}

// InvoiceFilter narrows a list. Visibility is always applied for the actor.
type InvoiceFilter struct {
	InvoiceType InvoiceType
	Status      InvoiceStatus
	MatterID    string
	ContactID   string
	FromDate    *time.Time
	ToDate      *time.Time
	Search      string
}

// CreditApplication records that part of a credit note was used against an invoice.
type CreditApplication struct {
	ID           string          `json:"id"`
	TenantID     string          `json:"tenant_id"`
	CreditNoteID string          `json:"credit_note_id"`
	InvoiceID    string          `json:"invoice_id"`
	Amount       decimal.Decimal `json:"amount"`
	AppliedAt    time.Time       `json:"applied_at"`
	AppliedBy    *string         `json:"applied_by,omitempty"`
	ReversedAt   *time.Time      `json:"reversed_at,omitempty"`
	ReversedBy   *string         `json:"reversed_by,omitempty"`
}

// CreditAllocation is one invoice a credit note is applied to.
type CreditAllocation struct {
	InvoiceID string          `json:"invoice_id"`
	Amount    decimal.Decimal `json:"amount"`
}

// ApplyCreditRequest applies a credit note across one or more invoices. RequestID, when set,
// makes a retried request return the first response instead of applying twice.
type ApplyCreditRequest struct {
	RequestID   string             `json:"request_id,omitempty"`
	Allocations []CreditAllocation `json:"allocations"`
}
