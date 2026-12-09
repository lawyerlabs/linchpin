package quotes

import (
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
)

type QuoteStatus string

const (
	QuoteStatusDraft     QuoteStatus = "DRAFT"
	QuoteStatusSent      QuoteStatus = "SENT"
	QuoteStatusAccepted  QuoteStatus = "ACCEPTED"
	QuoteStatusRejected  QuoteStatus = "REJECTED"
	QuoteStatusExpired   QuoteStatus = "EXPIRED"
	QuoteStatusConverted QuoteStatus = "CONVERTED"
)

var (
	ErrNotFound         = errors.New("quote not found")
	ErrInvalid          = errors.New("invalid quote")
	ErrStateConflict    = errors.New("quote state does not allow this action")
	ErrAlreadyConverted = errors.New("quote has already been converted to an invoice")
	ErrNotAccepted      = errors.New("quote must be accepted before conversion")
)

func invalid(msg string) error { return fmt.Errorf("%w: %s", ErrInvalid, msg) }

// Quote is the domain object (column names match the migration).
type Quote struct {
	ID                   string          `json:"id"                              gorm:"column:id;primaryKey"`
	TenantID             string          `json:"tenant_id"                       gorm:"column:tenant_id"`
	QuoteNumber          string          `json:"quote_number"                    gorm:"column:quote_number"`
	ContactID            string          `json:"contact_id"                      gorm:"column:contact_id"`
	MatterID             *string         `json:"matter_id,omitempty"             gorm:"column:matter_id"`
	QuoteDate            time.Time       `json:"quote_date"                      gorm:"column:quote_date"`
	ValidUntil           *time.Time      `json:"valid_until,omitempty"           gorm:"column:valid_until"`
	Status               QuoteStatus     `json:"status"                          gorm:"column:status"`
	Currency             string          `json:"currency"                        gorm:"column:currency"`
	ExchangeRate         decimal.Decimal `json:"exchange_rate"                   gorm:"column:exchange_rate"`
	Subtotal             decimal.Decimal `json:"subtotal"                        gorm:"column:subtotal"`
	TaxAmount            decimal.Decimal `json:"vat_amount"                      gorm:"column:vat_amount"`
	Total                decimal.Decimal `json:"total"                           gorm:"column:total"`
	Notes                string          `json:"notes,omitempty"                 gorm:"column:notes"`
	ConvertedToInvoiceID *string         `json:"converted_to_invoice_id,omitempty" gorm:"column:converted_to_invoice_id"`
	CreatedAt            time.Time       `json:"created_at"                      gorm:"column:created_at;autoCreateTime"`
	CreatedBy            string          `json:"created_by"                      gorm:"column:created_by"`
	UpdatedAt            time.Time       `json:"updated_at"                      gorm:"column:updated_at;autoUpdateTime"`
	Lines                []QuoteLine     `json:"lines"                           gorm:"-"`
}

type QuoteLine struct {
	ID              string          `json:"id"               gorm:"column:id;primaryKey"`
	TenantID        string          `json:"tenant_id"        gorm:"column:tenant_id"`
	QuoteID         string          `json:"quote_id"         gorm:"column:quote_id"`
	LineNumber      int             `json:"line_number"      gorm:"column:line_number"`
	Description     string          `json:"description"      gorm:"column:description"`
	Quantity        decimal.Decimal `json:"quantity"         gorm:"column:quantity"`
	Unit            string          `json:"unit,omitempty"   gorm:"column:unit"`
	UnitPrice       decimal.Decimal `json:"unit_price"       gorm:"column:unit_price"`
	DiscountPercent decimal.Decimal `json:"discount_percent" gorm:"column:discount_percent"`
	TaxRate         decimal.Decimal `json:"tax_rate"         gorm:"column:vat_rate"`
	LineSubtotal    decimal.Decimal `json:"line_subtotal"    gorm:"column:line_subtotal"`
	LineTax         decimal.Decimal `json:"line_tax"         gorm:"column:line_vat"`
	LineTotal       decimal.Decimal `json:"line_total"       gorm:"column:line_total"`
	TaxCodeID       *string         `json:"tax_code_id,omitempty" gorm:"column:tax_code_id"`
}

var hundred = decimal.NewFromInt(100)

func (l *QuoteLine) Calculate() {
	gross := l.Quantity.Mul(l.UnitPrice)
	discount := gross.Mul(l.DiscountPercent).Div(hundred)
	l.LineSubtotal = gross.Sub(discount).Round(2)
	l.LineTax = l.LineSubtotal.Mul(l.TaxRate).Div(hundred).Round(2)
	l.LineTotal = l.LineSubtotal.Add(l.LineTax)
}

func (q *Quote) Calculate() {
	q.Subtotal = decimal.Zero
	q.TaxAmount = decimal.Zero
	q.Total = decimal.Zero
	for i := range q.Lines {
		q.Lines[i].Calculate()
		q.Subtotal = q.Subtotal.Add(q.Lines[i].LineSubtotal)
		q.TaxAmount = q.TaxAmount.Add(q.Lines[i].LineTax)
		q.Total = q.Total.Add(q.Lines[i].LineTotal)
	}
}

func (q *Quote) Validate() error {
	if q.ContactID == "" {
		return invalid("contact is required")
	}
	if q.QuoteDate.IsZero() {
		return invalid("quote date is required")
	}
	if q.ValidUntil != nil && q.ValidUntil.Before(q.QuoteDate) {
		return invalid("valid_until cannot be before quote_date")
	}
	if len(q.Lines) == 0 {
		return invalid("quote must have at least one line")
	}
	for _, l := range q.Lines {
		if l.Description == "" {
			return invalid("line description is required")
		}
		if l.Quantity.LessThanOrEqual(decimal.Zero) {
			return invalid("line quantity must be positive")
		}
		if l.UnitPrice.LessThan(decimal.Zero) {
			return invalid("line unit_price cannot be negative")
		}
		if l.TaxRate.LessThan(decimal.Zero) {
			return invalid("line tax_rate cannot be negative")
		}
		if l.DiscountPercent.LessThan(decimal.Zero) || l.DiscountPercent.GreaterThan(decimal.NewFromInt(100)) {
			return invalid("line discount_percent must be 0–100")
		}
	}
	return nil
}

// --- request/filter types ---

type CreateQuoteRequest struct {
	ContactID    string                   `json:"contact_id"`
	MatterID     *string                  `json:"matter_id,omitempty"`
	QuoteDate    time.Time                `json:"-"` // set by handler from string field
	ValidUntil   *time.Time               `json:"valid_until,omitempty"`
	Currency     string                   `json:"currency,omitempty"`
	ExchangeRate decimal.Decimal          `json:"exchange_rate,omitempty"`
	Notes        string                   `json:"notes,omitempty"`
	Lines        []CreateQuoteLineRequest `json:"lines"`
}

type CreateQuoteLineRequest struct {
	Description     string          `json:"description"`
	Quantity        decimal.Decimal `json:"quantity"`
	Unit            string          `json:"unit,omitempty"`
	UnitPrice       decimal.Decimal `json:"unit_price"`
	DiscountPercent decimal.Decimal `json:"discount_percent,omitempty"`
	TaxRate         decimal.Decimal `json:"tax_rate"`
	TaxCodeID       *string         `json:"tax_code_id,omitempty"`
	TaxCode         string          `json:"tax_code,omitempty"`
}

type UpdateQuoteRequest = CreateQuoteRequest

type QuoteFilter struct {
	Status    QuoteStatus
	ContactID string
	MatterID  string
}
