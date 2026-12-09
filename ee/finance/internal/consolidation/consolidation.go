// Package consolidation keeps group-report arithmetic independent from SQL and HTTP.
package consolidation

import (
	"sort"

	"github.com/shopspring/decimal"
)

type Source struct {
	FirmID, Code, Type string
	Amount             decimal.Decimal
}
type Rate struct {
	FirmID string
	Value  decimal.Decimal
	ID     string
}
type Elimination struct {
	Code, Type, ID string
	Amount         decimal.Decimal
}
type Adjustment struct {
	Code, Type, ID string
	Amount         decimal.Decimal
}
type Line struct {
	Code        string                     `json:"code"`
	Type        string                     `json:"type"`
	Source      map[string]decimal.Decimal `json:"source"`
	Translated  map[string]decimal.Decimal `json:"translated"`
	Elimination decimal.Decimal            `json:"elimination"`
	Adjustment  decimal.Decimal            `json:"adjustment"`
	Total       decimal.Decimal            `json:"total"`
}
type Result struct {
	Lines   []Line   `json:"lines"`
	Final   bool     `json:"final"`
	Reasons []string `json:"reasons"`
}

// Build combines mapped source lines. A missing rate or an elimination that would over-eliminate
// remains visible and makes the result draft; callers never silently label it consolidated.
func Build(sources []Source, rates map[string]Rate, eliminations []Elimination, adjustments []Adjustment) Result {
	type key struct{ code, typ string }
	lines := map[key]*Line{}
	reasons := map[string]bool{}
	line := func(k key) *Line {
		if x := lines[k]; x != nil {
			return x
		}
		x := &Line{Code: k.code, Type: k.typ, Source: map[string]decimal.Decimal{}, Translated: map[string]decimal.Decimal{}}
		lines[k] = x
		return x
	}
	for _, s := range sources {
		k := key{s.Code, s.Type}
		x := line(k)
		x.Source[s.FirmID] = x.Source[s.FirmID].Add(s.Amount)
		r, ok := rates[s.FirmID]
		if !ok {
			reasons["missing translation rate"] = true
			continue
		}
		x.Translated[s.FirmID] = x.Translated[s.FirmID].Add(s.Amount.Mul(r.Value))
	}
	for _, e := range eliminations {
		x := line(key{e.Code, e.Type})
		x.Elimination = x.Elimination.Add(e.Amount)
	}
	for _, a := range adjustments {
		x := line(key{a.Code, a.Type})
		x.Adjustment = x.Adjustment.Add(a.Amount)
	}
	out := Result{Final: len(reasons) == 0}
	for _, x := range lines {
		for _, v := range x.Translated {
			x.Total = x.Total.Add(v)
		}
		x.Total = x.Total.Add(x.Elimination).Add(x.Adjustment)
		out.Lines = append(out.Lines, *x)
	}
	sort.Slice(out.Lines, func(i, j int) bool {
		return out.Lines[i].Code < out.Lines[j].Code || out.Lines[i].Code == out.Lines[j].Code && out.Lines[i].Type < out.Lines[j].Type
	})
	for r := range reasons {
		out.Reasons = append(out.Reasons, r)
	}
	sort.Strings(out.Reasons)
	return out
}
