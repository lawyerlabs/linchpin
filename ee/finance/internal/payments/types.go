// Package payments records money received from customers and paid to suppliers, posts it to the
// ledger, and settles it against invoices.
package payments

import (
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
)

var (
	// ErrNotFound means the payment does not exist or the actor cannot see a matter it is allocated to.
	ErrNotFound = errors.New("payment not found")
	// ErrInvalid wraps a request the caller must correct. Its message is safe to show.
	ErrInvalid = errors.New("invalid payment request")
	// ErrStateConflict means the payment's state forbids the action. Its message is safe to show.
	ErrStateConflict = errors.New("payment state conflict")
	// ErrRequestReuse means a request_id was replayed with a different body or by another user.
	ErrRequestReuse = errors.New("request_id has already been used for a different payment")
)

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, args...)...)
}

func conflict(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrStateConflict}, args...)...)
}

// PaymentType is the direction of a payment.
type PaymentType string

const (
	PaymentTypeReceived PaymentType = "RECEIVED" // from a customer, settles sales invoices
	PaymentTypeMade     PaymentType = "MADE"     // to a supplier, settles purchase bills
)

func (t PaymentType) valid() bool { return t == PaymentTypeReceived || t == PaymentTypeMade }

func (t PaymentType) opposite() PaymentType {
	if t == PaymentTypeMade {
		return PaymentTypeReceived
	}
	return PaymentTypeMade
}

// Payment is money received or paid. A reversal is a payment of the opposite type that offsets one.
type Payment struct {
	ID                  string          `json:"id"`
	TenantID            string          `json:"tenant_id"`
	PaymentNumber       string          `json:"payment_number"`
	PaymentType         PaymentType     `json:"payment_type"`
	ContactID           *string         `json:"contact_id,omitempty"`
	PaymentDate         time.Time       `json:"payment_date"`
	Amount              decimal.Decimal `json:"amount"`
	Currency            string          `json:"currency"`
	ExchangeRate        decimal.Decimal `json:"exchange_rate"`
	BaseAmount          decimal.Decimal `json:"base_amount"`
	PaymentMethod       string          `json:"payment_method,omitempty"`
	BankAccount         string          `json:"bank_account,omitempty"`
	Reference           string          `json:"reference,omitempty"`
	Notes               string          `json:"notes,omitempty"`
	JournalEntryID      *string         `json:"journal_entry_id,omitempty"`
	ReversalOfPaymentID *string         `json:"reversal_of_payment_id,omitempty"`
	ReversedByPaymentID *string         `json:"reversed_by_payment_id,omitempty"`
	ReversedAt          *time.Time      `json:"reversed_at,omitempty"`
	ReversedBy          *string         `json:"reversed_by,omitempty"`
	ReversalReason      string          `json:"reversal_reason,omitempty"`
	CreatedAt           time.Time       `json:"created_at"`
	CreatedBy           string          `json:"created_by"`
	Allocations         []Allocation    `gorm:"-" json:"allocations"`
}

// Unallocated is the part of the payment not yet settled against an invoice.
func (p *Payment) Unallocated() decimal.Decimal {
	left := p.Amount
	for _, a := range p.Allocations {
		left = left.Sub(a.Amount)
	}
	return left
}

// Allocation settles part of a payment against one invoice.
type Allocation struct {
	ID            string          `json:"id"`
	TenantID      string          `json:"tenant_id"`
	PaymentID     string          `json:"payment_id"`
	InvoiceID     string          `json:"invoice_id"`
	Amount        decimal.Decimal `json:"amount"`
	CreatedAt     time.Time       `json:"created_at"`
	EffectiveDate *time.Time      `json:"effective_date,omitempty"`
}

// TableName keeps GORM's table name for Allocation in step with the migration.
func (Allocation) TableName() string { return "payment_allocations" }

// AllocationRequest is one invoice a payment settles.
type AllocationRequest struct {
	InvoiceID string          `json:"invoice_id"`
	Amount    decimal.Decimal `json:"amount"`
}

// CreateRequest records a payment. A repeated RequestID returns the first payment.
type CreateRequest struct {
	RequestID     string              `json:"request_id,omitempty"`
	PaymentType   PaymentType         `json:"payment_type"`
	ContactID     *string             `json:"contact_id,omitempty"`
	PaymentDate   time.Time           `json:"payment_date"`
	Amount        decimal.Decimal     `json:"amount"`
	Currency      string              `json:"currency,omitempty"`
	ExchangeRate  decimal.Decimal     `json:"exchange_rate,omitempty"`
	PaymentMethod string              `json:"payment_method,omitempty"`
	BankAccount   string              `json:"bank_account,omitempty"` // ledger account ID or code; default 1100
	Reference     string              `json:"reference,omitempty"`
	Notes         string              `json:"notes,omitempty"`
	Allocations   []AllocationRequest `json:"allocations,omitempty"`
}

// ReverseRequest offsets a payment with an auditable reversal.
type ReverseRequest struct {
	PaymentDate time.Time `json:"payment_date"`
	Reason      string    `json:"reason"`
	Reference   string    `json:"reference,omitempty"`
	Notes       string    `json:"notes,omitempty"`
}

// ReversalResult is the original payment and the reversal that offsets it.
type ReversalResult struct {
	OriginalPayment *Payment `json:"original_payment"`
	ReversalPayment *Payment `json:"reversal_payment"`
}

// Filter narrows a payment list.
type Filter struct {
	PaymentType PaymentType
	ContactID   string
	InvoiceID   string
	FromDate    *time.Time
	ToDate      *time.Time
}

// checkAmount accepts positive amounts with at most 2 decimal places.
func checkAmount(what string, amount decimal.Decimal) error {
	if !amount.IsPositive() {
		return invalid("%s must be greater than zero", what)
	}
	if !amount.Equal(amount.Round(2)) {
		return invalid("%s must have at most 2 decimal places", what)
	}
	return nil
}
