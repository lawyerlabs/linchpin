// Package recurring manages recurring invoice templates.
package recurring

import (
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/invoicing"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/recurrence"
)

// Frequency represents how often an invoice is generated.
type Frequency string

const (
	FrequencyWeekly    Frequency = "WEEKLY"
	FrequencyBiweekly  Frequency = "BIWEEKLY"
	FrequencyMonthly   Frequency = "MONTHLY"
	FrequencyQuarterly Frequency = "QUARTERLY"
	FrequencyYearly    Frequency = "YEARLY"
)

func isValidFrequency(f Frequency) bool {
	switch f {
	case FrequencyWeekly, FrequencyBiweekly, FrequencyMonthly, FrequencyQuarterly, FrequencyYearly:
		return true
	}
	return false
}

// ErrNotFound is returned when a template does not exist or is hidden.
var ErrNotFound = errors.New("recurring invoice not found")

// ErrInactive is returned when generation is requested for a paused template.
var ErrInactive = errors.New("recurring invoice is not active")

// ErrInvalid is returned for validation failures (maps to 400).
var ErrInvalid = errors.New("invalid recurring invoice")

// ErrSourceManager is returned when verify-source requires owner/admin.
var ErrSourceManager = errors.New("an active tenant owner or admin is required")

// RecurringInvoice is the template row.
type RecurringInvoice struct {
	ID                 string                 `json:"id"`
	TenantID           string                 `json:"tenant_id"`
	Name               string                 `json:"name"`
	ContactID          string                 `json:"contact_id"`
	ContactName        string                 `gorm:"-" json:"contact_name,omitempty"`
	MatterID           *string                `json:"matter_id,omitempty"`
	SourceInvoiceID    *string                `json:"source_invoice_id,omitempty"`
	SourceState        string                 `json:"source_state,omitempty"`
	InvoiceType        string                 `json:"invoice_type"`
	Currency           string                 `json:"currency"`
	ExchangeRate       decimal.Decimal        `json:"exchange_rate,omitempty"`
	Frequency          Frequency              `json:"frequency"`
	StartDate          time.Time              `json:"start_date"`
	EndDate            *time.Time             `json:"end_date,omitempty"`
	NextGenerationDate time.Time              `json:"next_generation_date"`
	PaymentTermsDays   int                    `json:"payment_terms_days"`
	Reference          string                 `json:"reference,omitempty"`
	Notes              string                 `json:"notes,omitempty"`
	IsActive           bool                   `json:"is_active"`
	LastGeneratedAt    *time.Time             `json:"last_generated_at,omitempty"`
	GeneratedCount     int                    `json:"generated_count"`
	CreatedAt          time.Time              `json:"created_at"`
	CreatedBy          string                 `json:"created_by"`
	UpdatedAt          time.Time              `json:"updated_at"`
	Lines              []RecurringInvoiceLine `gorm:"-" json:"lines"`

	PricingReviewRequired    bool       `json:"pricing_review_required,omitempty"`
	MatterScheduleApprovedBy *string    `json:"-"`
	LastScheduledDate        *time.Time `json:"-"`

	// Email fields stored but not yet sent; kept for future use.
	SendEmailOnGeneration  bool   `json:"send_email_on_generation"`
	EmailTemplateType      string `json:"email_template_type,omitempty"`
	RecipientEmailOverride string `json:"recipient_email_override,omitempty"`
	AttachPDFToEmail       bool   `json:"attach_pdf_to_email"`
	EmailSubjectOverride   string `json:"email_subject_override,omitempty"`
	EmailMessage           string `json:"email_message,omitempty"`
}

// RecurringInvoiceLine is one line on a template.
type RecurringInvoiceLine struct {
	ID                 string                 `json:"id"`
	RecurringInvoiceID string                 `json:"recurring_invoice_id"`
	LineNumber         int                    `json:"line_number"`
	Description        string                 `json:"description"`
	Quantity           decimal.Decimal        `json:"quantity"`
	Unit               string                 `json:"unit,omitempty"`
	UnitPrice          decimal.Decimal        `json:"unit_price"`
	DiscountPercent    decimal.Decimal        `json:"discount_percent"`
	TaxRate            decimal.Decimal        `json:"tax_rate"`
	TaxTreatment       invoicing.TaxTreatment `json:"tax_treatment,omitempty"`
	AccountID          *string                `json:"account_id,omitempty"`
	TaxCodeID          *string                `json:"tax_code_id,omitempty"`
}

// LineError reports a failure on one template line. Line is 1-based, in request order.
// Err is the underlying cause and stays matchable with errors.Is.
type LineError struct {
	Line int
	Err  error
}

func (e *LineError) Error() string { return fmt.Sprintf("line %d: %v", e.Line, e.Err) }

func (e *LineError) Unwrap() error { return e.Err }

// Validate returns a validation error or nil. A line failure is a *LineError.
func (r *RecurringInvoice) Validate() error {
	if r.Name == "" {
		return fmt.Errorf("%w: name is required", ErrInvalid)
	}
	if r.ContactID == "" {
		return fmt.Errorf("%w: contact is required", ErrInvalid)
	}
	if r.StartDate.IsZero() {
		return fmt.Errorf("%w: start date is required", ErrInvalid)
	}
	if r.EndDate != nil && r.EndDate.Before(r.StartDate) {
		return fmt.Errorf("%w: end date cannot be before start date", ErrInvalid)
	}
	if !isValidFrequency(r.Frequency) {
		return fmt.Errorf("%w: invalid frequency", ErrInvalid)
	}
	if r.PaymentTermsDays < 0 {
		return fmt.Errorf("%w: payment terms days cannot be negative", ErrInvalid)
	}
	if len(r.Lines) == 0 {
		return fmt.Errorf("%w: at least one line item is required", ErrInvalid)
	}
	for i, line := range r.Lines {
		if err := line.validate(); err != nil {
			return &LineError{Line: i + 1, Err: err}
		}
	}
	return nil
}

func (l RecurringInvoiceLine) validate() error {
	if l.Description == "" {
		return fmt.Errorf("%w: line description is required", ErrInvalid)
	}
	if l.Quantity.LessThanOrEqual(decimal.Zero) {
		return fmt.Errorf("%w: line quantity must be positive", ErrInvalid)
	}
	if l.DiscountPercent.IsNegative() || l.DiscountPercent.GreaterThan(decimal.NewFromInt(100)) {
		return fmt.Errorf("%w: line discount must be between 0 and 100", ErrInvalid)
	}
	if l.UnitPrice.LessThan(decimal.Zero) {
		return fmt.Errorf("%w: line unit price cannot be negative", ErrInvalid)
	}
	return nil
}

// CalculateNextDate returns the next occurrence after from, keeping the start day of month.
func (r *RecurringInvoice) CalculateNextDate(from time.Time) time.Time {
	anchorDay := r.StartDate.Day()
	if r.StartDate.IsZero() {
		anchorDay = from.Day()
	}
	switch r.Frequency {
	case FrequencyWeekly:
		return from.AddDate(0, 0, 7)
	case FrequencyBiweekly:
		return from.AddDate(0, 0, 14)
	case FrequencyMonthly:
		return recurrence.AddMonths(from, 1, anchorDay)
	case FrequencyQuarterly:
		return recurrence.AddMonths(from, 3, anchorDay)
	case FrequencyYearly:
		return recurrence.AddMonths(from, 12, anchorDay)
	default:
		return recurrence.AddMonths(from, 1, anchorDay)
	}
}

// IsDue reports whether this template should generate now.
func (r *RecurringInvoice) IsDue(asOf time.Time) bool {
	if !r.IsActive {
		return false
	}
	if r.EndDate != nil && asOf.After(*r.EndDate) {
		return false
	}
	return !asOf.Before(r.NextGenerationDate)
}

// CreateRecurringInvoiceRequest is the payload to create a template.
type CreateRecurringInvoiceRequest struct {
	// set internally for from-invoice and held flows
	sourceInvoiceID *string
	matterID        *string

	Name             string                              `json:"name"`
	ContactID        string                              `json:"contact_id"`
	InvoiceType      string                              `json:"invoice_type"`
	Currency         string                              `json:"currency,omitempty"`
	ExchangeRate     decimal.Decimal                     `json:"exchange_rate,omitempty"`
	Frequency        Frequency                           `json:"frequency"`
	StartDate        time.Time                           `json:"start_date"`
	EndDate          *time.Time                          `json:"end_date,omitempty"`
	PaymentTermsDays int                                 `json:"payment_terms_days"`
	Reference        string                              `json:"reference,omitempty"`
	Notes            string                              `json:"notes,omitempty"`
	Lines            []CreateRecurringInvoiceLineRequest `json:"lines"`
	UserID           string                              `json:"-"`

	SendEmailOnGeneration  bool   `json:"send_email_on_generation"`
	EmailTemplateType      string `json:"email_template_type,omitempty"`
	RecipientEmailOverride string `json:"recipient_email_override,omitempty"`
	AttachPDFToEmail       *bool  `json:"attach_pdf_to_email,omitempty"`
	EmailSubjectOverride   string `json:"email_subject_override,omitempty"`
	EmailMessage           string `json:"email_message,omitempty"`
}

// CreateRecurringInvoiceLineRequest is one line in the create request.
type CreateRecurringInvoiceLineRequest struct {
	Description     string                 `json:"description"`
	Quantity        decimal.Decimal        `json:"quantity"`
	Unit            string                 `json:"unit,omitempty"`
	UnitPrice       decimal.Decimal        `json:"unit_price"`
	DiscountPercent decimal.Decimal        `json:"discount_percent,omitempty"`
	TaxRate         decimal.Decimal        `json:"tax_rate"`
	TaxTreatment    invoicing.TaxTreatment `json:"tax_treatment,omitempty"`
	AccountID       *string                `json:"account_id,omitempty"`
	TaxCodeID       *string                `json:"tax_code_id,omitempty"`
	TaxCode         string                 `json:"tax_code,omitempty"`
}

// UpdateRecurringInvoiceRequest patches a template. All fields are optional.
type UpdateRecurringInvoiceRequest struct {
	ExchangeRate     *decimal.Decimal                    `json:"exchange_rate,omitempty"`
	Name             *string                             `json:"name,omitempty"`
	ContactID        *string                             `json:"contact_id,omitempty"`
	Frequency        *Frequency                          `json:"frequency,omitempty"`
	EndDate          *time.Time                          `json:"end_date,omitempty"`
	PaymentTermsDays *int                                `json:"payment_terms_days,omitempty"`
	Reference        *string                             `json:"reference,omitempty"`
	Notes            *string                             `json:"notes,omitempty"`
	Lines            []CreateRecurringInvoiceLineRequest `json:"lines,omitempty"`

	SendEmailOnGeneration  *bool   `json:"send_email_on_generation,omitempty"`
	EmailTemplateType      *string `json:"email_template_type,omitempty"`
	RecipientEmailOverride *string `json:"recipient_email_override,omitempty"`
	AttachPDFToEmail       *bool   `json:"attach_pdf_to_email,omitempty"`
	EmailSubjectOverride   *string `json:"email_subject_override,omitempty"`
	EmailMessage           *string `json:"email_message,omitempty"`
}

// SetMatterID binds a matter to this request (called from the HTTP handler).
func (r *CreateRecurringInvoiceRequest) SetMatterID(id *string) { r.matterID = id }

// CreateFromInvoiceRequest creates a template from an existing invoice.
type CreateFromInvoiceRequest struct {
	InvoiceID        string     `json:"invoice_id"`
	Name             string     `json:"name"`
	Frequency        Frequency  `json:"frequency"`
	StartDate        time.Time  `json:"start_date"`
	EndDate          *time.Time `json:"end_date,omitempty"`
	PaymentTermsDays int        `json:"payment_terms_days"`
	UserID           string     `json:"-"`
}

// TableName pins the GORM table name for the template header.
func (RecurringInvoice) TableName() string { return "recurring_invoices" }

// TableName pins the GORM table name for the template lines.
func (RecurringInvoiceLine) TableName() string { return "recurring_invoice_lines" }

// HeldTemplate holds only the identifiers needed to list/verify held templates.
type HeldTemplate struct {
	ID        string `json:"id"`
	ContactID string `json:"contact_id"`
}

// Generation result statuses.
const (
	GenerationStatusGenerated = "generated"
	GenerationStatusError     = "error"
)

// GenerationResult reports one template's generation outcome.
type GenerationResult struct {
	RecurringInvoiceID     string `json:"recurring_invoice_id"`
	GeneratedInvoiceID     string `json:"generated_invoice_id,omitempty"`
	GeneratedInvoiceNumber string `json:"generated_invoice_number,omitempty"`
	Status                 string `json:"status"`
	Error                  string `json:"error,omitempty"`

	// Email fields kept for API compat; always SKIPPED in this release.
	EmailSent   bool   `json:"email_sent"`
	EmailStatus string `json:"email_status,omitempty"`
}
