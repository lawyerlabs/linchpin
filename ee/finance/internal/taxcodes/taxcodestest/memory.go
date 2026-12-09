// Package taxcodestest provides an in-memory tax code repository so other packages can test
// against the real taxcodes.Service and its line resolver.
package taxcodestest

import (
	"context"
	"sort"
	"strings"
	"sync"

	"github.com/shopspring/decimal"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/taxcodes"
)

// Repository is an in-memory taxcodes.Repository for one tenant.
type Repository struct {
	mu       sync.Mutex
	codes    map[string]*taxcodes.TaxCode
	defaults map[string]map[string]string // owner table -> owner ID -> code ID
}

var _ taxcodes.Repository = (*Repository)(nil)

// New returns an empty repository.
func New() *Repository {
	return &Repository{codes: map[string]*taxcodes.TaxCode{}, defaults: map[string]map[string]string{"accounts": {}, "contacts": {}}}
}

// Standard returns a service over the codes every tenant is seeded with, plus a sales-only and
// a purchase-only 13% code, with fixed IDs: tc-hst, tc-zero, tc-exempt, tc-out, tc-sales,
// tc-purchase.
func Standard() (*taxcodes.Service, *Repository) {
	r := New()
	r.Add("tc-hst", "HST13", taxcodes.KindTaxable, "13", taxcodes.AppliesToBoth)
	r.Add("tc-zero", "ZERO", taxcodes.KindZeroRated, "0", taxcodes.AppliesToBoth)
	r.Add("tc-exempt", "EXEMPT", taxcodes.KindExempt, "0", taxcodes.AppliesToBoth)
	r.Add("tc-out", "OUT", taxcodes.KindOutOfScope, "0", taxcodes.AppliesToBoth)
	r.Add("tc-sales", "SALESONLY", taxcodes.KindTaxable, "13", taxcodes.AppliesToSales)
	r.Add("tc-purchase", "PURCHASEONLY", taxcodes.KindTaxable, "13", taxcodes.AppliesToPurchase)
	return taxcodes.NewServiceWithRepository(r), r
}

// Add stores an active code with full input tax credits and returns it for further changes.
func (r *Repository) Add(id, code string, kind taxcodes.Kind, rate string, applies taxcodes.AppliesTo) *taxcodes.TaxCode {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := &taxcodes.TaxCode{ID: id, TenantID: "tenant-1", Code: code, Name: code, Kind: kind, Rate: decimal.RequireFromString(rate),
		AppliesTo: applies, ITCPercent: decimal.NewFromInt(100), IsActive: true}
	r.codes[id] = c
	return c
}

// SetContactDefault and SetAccountDefault attach a default code to an owner.
func (r *Repository) SetContactDefault(contactID, codeID string) {
	r.setDefault("contacts", contactID, codeID)
}
func (r *Repository) SetAccountDefault(accountID, codeID string) {
	r.setDefault("accounts", accountID, codeID)
}

func (r *Repository) setDefault(table, owner, codeID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.defaults[table][owner] = codeID
}

func clone(c *taxcodes.TaxCode) *taxcodes.TaxCode {
	out := *c
	out.RateHistory = append([]taxcodes.RatePeriod(nil), c.RateHistory...)
	return &out
}

func (r *Repository) List(_ context.Context, _, _ string, includeInactive bool) ([]taxcodes.TaxCode, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]taxcodes.TaxCode, 0, len(r.codes))
	for _, c := range r.codes {
		if includeInactive || c.IsActive {
			out = append(out, *clone(c))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out, nil
}

func (r *Repository) Find(_ context.Context, _, _, column, value string) (*taxcodes.TaxCode, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, c := range r.codes {
		if (column == "id" && c.ID == value) || (column == "code" && strings.EqualFold(c.Code, value)) {
			return clone(c), nil
		}
	}
	return nil, taxcodes.ErrNotFound
}

func (r *Repository) Create(_ context.Context, _ string, code *taxcodes.TaxCode) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.codes[code.ID] = clone(code)
	return nil
}

func (r *Repository) Update(_ context.Context, _ string, code *taxcodes.TaxCode, _ *taxcodes.RatePeriod) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.codes[code.ID]; !ok {
		return taxcodes.ErrNotFound
	}
	r.codes[code.ID] = clone(code)
	return nil
}

func (r *Repository) SetDefault(_ context.Context, _, _, table, owner string, codeID *string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if codeID == nil {
		delete(r.defaults[table], owner)
	} else {
		r.defaults[table][owner] = *codeID
	}
	return true, nil
}

func (r *Repository) DefaultCodeID(_ context.Context, _, _, table, owner string) (*string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if id, ok := r.defaults[table][owner]; ok {
		return &id, nil
	}
	return nil, nil
}

func (r *Repository) ListDefaults(_ context.Context, _, _, table string) (map[string]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]string, len(r.defaults[table]))
	for k, v := range r.defaults[table] {
		out[k] = v
	}
	return out, nil
}

// Code returns the stored code itself, so a test can change it (for example its ITC percent)
// after documents were prepared.
func (r *Repository) Code(id string) *taxcodes.TaxCode {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.codes[id]
}
