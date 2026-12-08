package expenses

import (
	"errors"
	"time"

	"github.com/shopspring/decimal"
)

// ExpenseStatus is the lifecycle state of an expense claim.
type ExpenseStatus string

const (
	StatusDraft     ExpenseStatus = "DRAFT"
	StatusSubmitted ExpenseStatus = "SUBMITTED"
	StatusApproved  ExpenseStatus = "APPROVED"
	StatusRejected  ExpenseStatus = "REJECTED"
	StatusPosted    ExpenseStatus = "POSTED"
)

var (
	ErrNotFound                = errors.New("expense not found")
	ErrInvalidStatusTransition = errors.New("invalid expense status transition")
	ErrAccountingInvalid       = errors.New("expense accounting configuration is invalid")
)

// Expense is an employee expense claim stored in the tenant schema.
type Expense struct {
	ID               string          `json:"id"`
	TenantID         string          `json:"tenant_id"`
	ExpenseNumber    string          `json:"expense_number"`
	ExpenseDate      time.Time       `json:"expense_date"`
	Merchant         string          `json:"merchant"`
	Description      string          `json:"description,omitempty"`
	EmployeeID       *string         `json:"employee_id,omitempty"`
	ContactID        *string         `json:"contact_id,omitempty"`
	ExpenseAccountID string          `json:"expense_account_id"`
	PaymentAccountID string          `json:"payment_account_id"`
	Amount           decimal.Decimal `json:"amount"`
	Currency         string          `json:"currency"`
	ExchangeRate     decimal.Decimal `json:"exchange_rate"`
	BaseAmount       decimal.Decimal `json:"base_amount"`
	RequiresReceipt  bool            `json:"requires_receipt"`
	Status           ExpenseStatus   `json:"status"`
	JournalEntryID   *string         `json:"journal_entry_id,omitempty"`
	SubmittedAt      *time.Time      `json:"submitted_at,omitempty"`
	SubmittedBy      *string         `json:"submitted_by,omitempty"`
	ApprovedAt       *time.Time      `json:"approved_at,omitempty"`
	ApprovedBy       *string         `json:"approved_by,omitempty"`
	RejectedAt       *time.Time      `json:"rejected_at,omitempty"`
	RejectedBy       *string         `json:"rejected_by,omitempty"`
	RejectionReason  string          `json:"rejection_reason,omitempty"`
	PostedAt         *time.Time      `json:"posted_at,omitempty"`
	PostedBy         *string         `json:"posted_by,omitempty"`
	CreatedAt        time.Time       `json:"created_at"`
	CreatedBy        string          `json:"created_by"`
	UpdatedAt        time.Time       `json:"updated_at"`
}

// CreateRequest holds the fields supplied by the caller for a new expense.
type CreateRequest struct {
	ExpenseDate      time.Time       `json:"expense_date"`
	Merchant         string          `json:"merchant"`
	Description      string          `json:"description,omitempty"`
	EmployeeID       *string         `json:"employee_id,omitempty"`
	ContactID        *string         `json:"contact_id,omitempty"`
	ExpenseAccountID string          `json:"expense_account_id"`
	PaymentAccountID string          `json:"payment_account_id"`
	Amount           decimal.Decimal `json:"amount"`
	Currency         string          `json:"currency,omitempty"`
	ExchangeRate     decimal.Decimal `json:"exchange_rate,omitempty"`
	RequiresReceipt  *bool           `json:"requires_receipt,omitempty"`
}

// Filter for ListExpenses.
type Filter struct {
	Status ExpenseStatus `json:"status,omitempty"`
	Limit  int           `json:"limit,omitempty"`
}

// ActionRequest carries the user for approve/submit/post actions.
type ActionRequest struct {
	UserID string `json:"-"`
}

// RejectRequest carries the user and reason for a rejection.
type RejectRequest struct {
	Reason string `json:"reason"`
	UserID string `json:"-"`
}
