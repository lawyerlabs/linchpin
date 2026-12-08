package taxcodes

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// LineQuery describes the tax a document line asks for.
type LineQuery struct {
	// CodeID or Code names a tax code. CodeID wins when both are set.
	CodeID string
	Code   string
	// Rate is a bare percentage given without a code, for example from an import or an older
	// API client. It is matched to a code, never used on its own.
	Rate *decimal.Decimal
	// ContactID and AccountID supply default codes when the line names none.
	ContactID string
	AccountID string
	// Purchase is true for supplier documents and expenses.
	Purchase bool
	// Date is the document date; it picks the rate in effect.
	Date time.Time
}

// LineResolver resolves the tax code of a document line. Service implements it; document
// services depend on this instead of the whole service.
type LineResolver interface {
	ResolveLine(ctx context.Context, schemaName, tenantID string, q LineQuery) (*LineTax, error)
}

// Requested turns what an API line says about its tax into a query: a code by ID or by its
// short code, or else a bare rate. A named code sets the rate, so a rate sent beside it is
// ignored (clients send the current rate, which may be stale for a back-dated document). A rate
// of zero cannot be told apart from "not given", and fits several codes anyway, so it is not
// passed on. The caller fills in the contact, account, side and date.
func Requested(codeID *string, code string, rate decimal.Decimal) LineQuery {
	q := LineQuery{Code: strings.TrimSpace(code)}
	if codeID != nil {
		q.CodeID = *codeID
	}
	if q.CodeID == "" && q.Code == "" && !rate.IsZero() {
		q.Rate = &rate
	}
	return q
}

// LineTax is the resolved tax of a line: the code and the rate in effect on the document date.
// The rate is stored on the line as a snapshot.
type LineTax struct {
	Code *TaxCode
	Rate decimal.Decimal
}

// ErrNoTaxCode means a line named no tax code, gave no rate, and no default applies.
var ErrNoTaxCode = fmt.Errorf("%w: tax_code is required, and no default tax code applies", ErrInvalid)

// ResolveLine picks a line's tax code. It is the only place a document line gets its tax.
//
//  1. A named code must exist, be active and be usable on this kind of document. A rate given
//     alongside it must equal the code's rate on the document date.
//  2. Otherwise the contact's default code, then the account's, when usable. With a bare rate,
//     a default is taken only if its rate on the document date matches.
//  3. Otherwise a bare rate is matched to the one active, usable code with that rate. No match,
//     or several (0% fits zero-rated, exempt and out of scope alike), is an error: the treatment
//     cannot be told from the number.
func (s *Service) ResolveLine(ctx context.Context, schemaName, tenantID string, q LineQuery) (*LineTax, error) {
	usable := func(code *TaxCode) bool { return code != nil && code.IsActive && code.UsableOn(q.Purchase) }

	if q.CodeID != "" || strings.TrimSpace(q.Code) != "" {
		var code *TaxCode
		var err error
		if q.CodeID != "" {
			code, err = s.Get(ctx, schemaName, tenantID, q.CodeID)
		} else {
			code, err = s.GetByCode(ctx, schemaName, tenantID, strings.TrimSpace(q.Code))
		}
		if err != nil {
			return nil, fmt.Errorf("tax code: %w", err)
		}
		if !code.IsActive {
			return nil, fmt.Errorf("%w: "+"tax code %s is inactive", ErrInvalid, code.Code)
		}
		if !code.UsableOn(q.Purchase) {
			return nil, fmt.Errorf("%w: "+"tax code %s cannot be used on this kind of document", ErrInvalid, code.Code)
		}
		rate := code.RateOn(q.Date)
		if q.Rate != nil && !q.Rate.Equal(rate) {
			return nil, fmt.Errorf("%w: "+"rate %s%% conflicts with tax code %s (%s%%)", ErrInvalid, q.Rate, code.Code, rate)
		}
		return &LineTax{Code: code, Rate: rate}, nil
	}

	defaults := make([]*TaxCode, 0, 2)
	if q.ContactID != "" {
		code, err := s.ContactDefault(ctx, schemaName, tenantID, q.ContactID)
		if err != nil {
			return nil, fmt.Errorf("contact default tax code: %w", err)
		}
		defaults = append(defaults, code)
	}
	if q.AccountID != "" {
		code, err := s.AccountDefault(ctx, schemaName, tenantID, q.AccountID)
		if err != nil {
			return nil, fmt.Errorf("account default tax code: %w", err)
		}
		defaults = append(defaults, code)
	}
	for _, code := range defaults {
		if usable(code) && (q.Rate == nil || q.Rate.Equal(code.RateOn(q.Date))) {
			return &LineTax{Code: code, Rate: code.RateOn(q.Date)}, nil
		}
	}
	if q.Rate == nil {
		return nil, ErrNoTaxCode
	}

	all, err := s.List(ctx, schemaName, tenantID, false)
	if err != nil {
		return nil, err
	}
	var matches []*TaxCode
	for i := range all {
		if usable(&all[i]) && all[i].RateOn(q.Date).Equal(*q.Rate) {
			matches = append(matches, &all[i])
		}
	}
	switch len(matches) {
	case 1:
		return &LineTax{Code: matches[0], Rate: *q.Rate}, nil
	case 0:
		return nil, fmt.Errorf("%w: "+"no active tax code has a rate of %s%%; name a tax code", ErrInvalid, q.Rate)
	default:
		names := make([]string, len(matches))
		for i, code := range matches {
			names[i] = code.Code
		}
		return nil, fmt.Errorf("%w: "+"a rate of %s%% matches tax codes %s; name the tax code", ErrInvalid, q.Rate, strings.Join(names, ", "))
	}
}
