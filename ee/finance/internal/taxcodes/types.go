// Package taxcodes defines the tax codes a tenant uses (taxable, zero-rated, exempt, out of
// scope) and the defaults attached to GL accounts and contacts.
package taxcodes

import (
	"errors"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// Kind classifies how a code is reported on a GST/HST return.
type Kind string

const (
	KindTaxable    Kind = "TAXABLE"
	KindZeroRated  Kind = "ZERO_RATED"
	KindExempt     Kind = "EXEMPT"
	KindOutOfScope Kind = "OUT_OF_SCOPE"
)

// AppliesTo says which documents a code may be used on.
type AppliesTo string

const (
	AppliesToSales    AppliesTo = "SALES"
	AppliesToPurchase AppliesTo = "PURCHASE"
	AppliesToBoth     AppliesTo = "BOTH"
)

// TaxCode is one tax treatment. Rate is the current percentage and is zero for every kind
// except TAXABLE. RateHistory holds the rates that applied before the current one; use RateOn
// for the rate on a document's date.
type TaxCode struct {
	ID          string          `json:"id"`
	TenantID    string          `json:"tenant_id"`
	Code        string          `json:"code"`
	Name        string          `json:"name"`
	Kind        Kind            `json:"kind"`
	Rate        decimal.Decimal `json:"rate"`
	RateHistory []RatePeriod    `json:"rate_history,omitempty"`
	AppliesTo   AppliesTo       `json:"applies_to"`
	ITCPercent  decimal.Decimal `json:"itc_percent"`
	IsActive    bool            `json:"is_active"`
	IsSystem    bool            `json:"is_system"`
	CreatedAt   time.Time       `json:"created_at"`
}

// RatePeriod is a rate that applied from ValidFrom (open-ended when nil) through ValidTo,
// both inclusive dates. Periods never overlap; the code's Rate applies after the last one.
type RatePeriod struct {
	Rate      decimal.Decimal `json:"rate"`
	ValidFrom *time.Time      `json:"valid_from,omitempty"`
	ValidTo   time.Time       `json:"valid_to"`
}

// RateOn returns the rate in effect on a document date.
func (t *TaxCode) RateOn(date time.Time) decimal.Decimal {
	day := dateOnly(date)
	for _, p := range t.RateHistory {
		if (p.ValidFrom == nil || !day.Before(dateOnly(*p.ValidFrom))) && !day.After(dateOnly(p.ValidTo)) {
			return p.Rate
		}
	}
	return t.Rate
}

// dateOnly drops the time of day so a period boundary compares by calendar date.
func dateOnly(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// Defaults lists the default tax code ID set on each account and each contact. Owners with no
// default are left out.
type Defaults struct {
	Accounts map[string]string `json:"accounts"`
	Contacts map[string]string `json:"contacts"`
}

// CreateRequest creates a tenant-defined tax code.
type CreateRequest struct {
	Code       string           `json:"code"`
	Name       string           `json:"name"`
	Kind       Kind             `json:"kind"`
	Rate       decimal.Decimal  `json:"rate"`
	AppliesTo  AppliesTo        `json:"applies_to,omitempty"`
	ITCPercent *decimal.Decimal `json:"itc_percent,omitempty"`
}

// UpdateRequest changes a code. The code and kind are fixed once created. A rate change needs
// RateEffectiveFrom (YYYY-MM-DD): documents dated before it keep the old rate.
type UpdateRequest struct {
	Name              *string          `json:"name,omitempty"`
	Rate              *decimal.Decimal `json:"rate,omitempty"`
	RateEffectiveFrom *string          `json:"rate_effective_from,omitempty"`
	AppliesTo         *AppliesTo       `json:"applies_to,omitempty"`
	ITCPercent        *decimal.Decimal `json:"itc_percent,omitempty"`
	IsActive          *bool            `json:"is_active,omitempty"`
}

// SetDefaultRequest sets or clears a default tax code. A nil TaxCodeID clears it.
type SetDefaultRequest struct {
	TaxCodeID *string `json:"tax_code_id"`
}

var (
	ErrNotFound = errors.New("tax code not found")
	// ErrInvalid marks a caller-fixable request: bad fields, an unusable code, an ambiguous rate.
	ErrInvalid = errors.New("invalid tax code request")
	// ErrRateChanged means the code's rate changed between reading it and saving a new rate.
	ErrRateChanged = errors.New("the tax code's rate was changed by someone else; reload it and try again")
	ErrInactive    = errors.New("tax code is inactive")
)

var hundred = decimal.NewFromInt(100)

// RecoverableTax rounds the input tax credit once per billed line, in document currency.
func RecoverableTax(billedTax, percent decimal.Decimal) decimal.Decimal {
	return billedTax.Mul(percent).Div(hundred).Round(2)
}

func (k Kind) valid() bool {
	switch k {
	case KindTaxable, KindZeroRated, KindExempt, KindOutOfScope:
		return true
	}
	return false
}

func (a AppliesTo) valid() bool {
	return a == AppliesToSales || a == AppliesToPurchase || a == AppliesToBoth
}

// Validate checks a tax code definition.
func (t *TaxCode) Validate() error {
	t.Code = strings.ToUpper(strings.TrimSpace(t.Code))
	t.Name = strings.TrimSpace(t.Name)
	if t.Code == "" || t.Name == "" {
		return errors.New("code and name are required")
	}
	if len(t.Code) > 30 {
		return errors.New("code must be at most 30 characters")
	}
	if !t.Kind.valid() {
		return errors.New("kind must be TAXABLE, ZERO_RATED, EXEMPT or OUT_OF_SCOPE")
	}
	if !t.AppliesTo.valid() {
		return errors.New("applies_to must be SALES, PURCHASE or BOTH")
	}
	if t.Rate.IsNegative() || t.Rate.GreaterThan(hundred) {
		return errors.New("rate must be between 0 and 100")
	}
	if t.Kind != KindTaxable && !t.Rate.IsZero() {
		return errors.New("only a TAXABLE code can have a rate above zero")
	}
	if t.Kind == KindTaxable && t.Rate.IsZero() {
		return errors.New("a TAXABLE code needs a rate above zero")
	}
	if t.ITCPercent.IsNegative() || t.ITCPercent.GreaterThan(hundred) {
		return errors.New("itc_percent must be between 0 and 100")
	}
	return nil
}

// UsableOn reports whether the code may be used on a sales or purchase document.
func (t *TaxCode) UsableOn(purchase bool) bool {
	switch t.AppliesTo {
	case AppliesToSales:
		return !purchase
	case AppliesToPurchase:
		return purchase
	}
	return true
}
