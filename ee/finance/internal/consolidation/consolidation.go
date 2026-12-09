// Package consolidation keeps group-report arithmetic independent from SQL and HTTP. It
// implements the rules in ADR-014 "Implementation". Every amount is signed debit-positive
// (debit minus credit); statements flip credit-normal sections for display.
package consolidation

import (
	"cmp"
	"slices"
	"time"

	"github.com/shopspring/decimal"
)

// Account types, as in the firm ledgers.
const (
	Asset     = "ASSET"
	Liability = "LIABILITY"
	Equity    = "EQUITY"
	Revenue   = "REVENUE"
	Expense   = "EXPENSE"
)

// Rate types and statuses.
const (
	Closing    = "closing"
	Average    = "average"
	Historical = "historical"

	StatusOK           = "ok"
	StatusMissingRate  = "missing_rate"
	StatusMatched      = "matched"
	StatusUnmatched    = "unmatched"
	StatusUnbalanced   = "unbalanced"
	StatusApplied      = "applied"
	StatusTypeConflict = "account_type_conflict"

	ReportConsolidated = "consolidated"
	ReportDraft        = "draft"

	KindAccount         = "account"
	KindOpeningEarnings = "opening_retained_earnings"
	KindCTA             = "cta"
)

// Balance is one account's debit-positive amount in the firm's base currency.
type Balance struct {
	AccountID, Code, Name, Type string
	Amount                      decimal.Decimal
}

// FirmInput is one firm's per-firm reports: the trial balance at the end date and the revenue
// and expense activity for the period.
type FirmInput struct {
	FirmID, Currency string
	TrialBalance     []Balance
	Period           []Balance
}

type Rate struct {
	ID, From, To, Type, Source string
	Date                       time.Time
	Value                      decimal.Decimal
}

// IntercompanyAccount marks a firm account as intercompany of one kind: receivable, payable,
// revenue, expense, investment or equity.
type IntercompanyAccount struct{ FirmID, AccountID, Kind string }

// ContactMap says a firm contact represents another group firm.
type ContactMap struct{ FirmID, CounterpartyFirmID string }

// AccountMap moves a firm account to another group code.
type AccountMap struct{ FirmID, AccountID, GroupCode string }

type Adjustment struct {
	ID    string
	Date  time.Time
	Lines []AdjustmentLine
}
type AdjustmentLine struct {
	Code, Type    string
	Debit, Credit decimal.Decimal
}

type Input struct {
	ReportingCurrency string
	Start, End        time.Time
	Firms             []FirmInput
	Rates             []Rate
	AccountMaps       []AccountMap
	ContactMaps       []ContactMap
	Intercompany      []IntercompanyAccount
	Adjustments       []Adjustment
}

// Line is one consolidated row. Translated and Consolidated are nil where a rate is missing.
type Line struct {
	Kind          string                      `json:"kind"`
	Code          string                      `json:"code"`
	Name          string                      `json:"name"`
	Type          string                      `json:"type"`
	Accounts      map[string][]string         `json:"accounts"`
	Source        map[string]decimal.Decimal  `json:"source"`
	Translated    map[string]*decimal.Decimal `json:"translated"`
	Elimination   decimal.Decimal             `json:"elimination"`
	Adjustment    decimal.Decimal             `json:"adjustment"`
	AdjustmentIDs []string                    `json:"adjustment_ids,omitempty"`
	Consolidated  *decimal.Decimal            `json:"consolidated"`
}

type RateUse struct {
	FirmID string           `json:"firm_id"`
	From   string           `json:"from_currency"`
	To     string           `json:"to_currency"`
	Type   string           `json:"rate_type"`
	Date   string           `json:"rate_date"`
	Value  *decimal.Decimal `json:"rate"`
	Source string           `json:"source,omitempty"`
	ID     string           `json:"rate_id,omitempty"`
	Status string           `json:"status"`
}

// Pair is one reciprocal intercompany check. B fields are empty when no counterparty account exists.
type Pair struct {
	Mapping    string           `json:"mapping"`
	FirmA      string           `json:"firm_a"`
	AccountA   string           `json:"account_a"`
	AmountA    *decimal.Decimal `json:"amount_a"`
	FirmB      string           `json:"firm_b,omitempty"`
	AccountB   string           `json:"account_b,omitempty"`
	AmountB    *decimal.Decimal `json:"amount_b"`
	Difference *decimal.Decimal `json:"difference"`
	Status     string           `json:"status"`
}

// Elimination is one line reversing an intercompany balance in full.
type Elimination struct {
	FirmID             string          `json:"firm_id"`
	AccountID          string          `json:"account_id"`
	Code               string          `json:"code"`
	Type               string          `json:"type"`
	CounterpartyFirmID string          `json:"counterparty_firm_id"`
	Amount             decimal.Decimal `json:"amount"`
	Mapping            string          `json:"mapping"`
}

type AdjustmentUse struct {
	ID     string          `json:"id"`
	Debit  decimal.Decimal `json:"debit"`
	Credit decimal.Decimal `json:"credit"`
	Status string          `json:"status"`
}

type Issue struct {
	Kind   string `json:"kind"`
	FirmID string `json:"firm_id,omitempty"`
	Detail string `json:"detail"`
}

type Result struct {
	Status       string          `json:"status"`
	Issues       []Issue         `json:"issues"`
	Rates        []RateUse       `json:"rates"`
	Lines        []Line          `json:"lines"`
	Pairs        []Pair          `json:"pairs"`
	Eliminations []Elimination   `json:"eliminations"`
	Adjustments  []AdjustmentUse `json:"adjustments"`
}

var pairs = []struct{ a, b, mapping string }{
	{"receivable", "payable", "receivable/payable"},
	{"revenue", "expense", "revenue/expense"},
	{"investment", "equity", "investment/equity"},
}

type lineKey struct{ kind, code, typ string }

// rateType is the ADR-014 rate for an account type; opening retained earnings and CTA are equity.
func rateType(typ string) string {
	switch typ {
	case Asset, Liability:
		return Closing
	case Revenue, Expense:
		return Average
	}
	return Historical
}

func isPL(typ string) bool { return typ == Revenue || typ == Expense }

// Build consolidates the firms. It never substitutes a rate and never drops a difference: each
// one is an issue that makes the result draft.
func Build(in Input) Result {
	out := Result{Issues: []Issue{}, Rates: []RateUse{}, Lines: []Line{}, Pairs: []Pair{}, Eliminations: []Elimination{}, Adjustments: []AdjustmentUse{}}
	lines := map[lineKey]*Line{}
	line := func(k lineKey, name string) *Line {
		if x := lines[k]; x != nil {
			return x
		}
		x := &Line{Kind: k.kind, Code: k.code, Name: name, Type: k.typ, Accounts: map[string][]string{}, Source: map[string]decimal.Decimal{}, Translated: map[string]*decimal.Decimal{}}
		lines[k] = x
		return x
	}
	groupCode := map[[2]string]string{}
	for _, m := range in.AccountMaps {
		groupCode[[2]string{m.FirmID, m.AccountID}] = m.GroupCode
	}
	// translatedAccount is each firm account's translated amount, for eliminations.
	translatedAccount := map[[2]string]*decimal.Decimal{}
	accountLine := map[[2]string]lineKey{}
	ids := make([]string, 0, len(in.Firms))
	for _, f := range in.Firms {
		ids = append(ids, f.FirmID)
		rates := firmRates(in, f, &out)
		add := func(k lineKey, name, accountID string, amount decimal.Decimal) {
			x := line(k, name)
			if accountID != "" {
				x.Accounts[f.FirmID] = append(x.Accounts[f.FirmID], accountID)
			}
			x.Source[f.FirmID] = x.Source[f.FirmID].Add(amount)
			t := translate(amount, rates[rateType(k.typ)], f.Currency == in.ReportingCurrency)
			if accountID != "" {
				translatedAccount[[2]string{f.FirmID, accountID}] = t
				accountLine[[2]string{f.FirmID, accountID}] = k
			}
			prev, seen := x.Translated[f.FirmID]
			switch {
			case t == nil || seen && prev == nil:
				x.Translated[f.FirmID] = nil
			case seen:
				sum := prev.Add(*t)
				x.Translated[f.FirmID] = &sum
			default:
				x.Translated[f.FirmID] = t
			}
		}
		// Revenue and expense before the period collapse into opening retained earnings.
		var opening decimal.Decimal
		for _, b := range f.TrialBalance {
			if isPL(b.Type) {
				opening = opening.Add(b.Amount)
				continue
			}
			add(lineKey{KindAccount, code(groupCode, f.FirmID, b), b.Type}, b.Name, b.AccountID, b.Amount)
		}
		for _, b := range f.Period {
			opening = opening.Sub(b.Amount)
			add(lineKey{KindAccount, code(groupCode, f.FirmID, b), b.Type}, b.Name, b.AccountID, b.Amount)
		}
		if !opening.IsZero() {
			add(lineKey{KindOpeningEarnings, "", Equity}, "Opening retained earnings", "", opening)
		}
	}
	// CTA balances each firm's translated column and absorbs rounding.
	for _, id := range ids {
		var sum decimal.Decimal
		missing := false
		for _, x := range lines {
			if t, ok := x.Translated[id]; ok {
				if t == nil {
					missing = true
					break
				}
				sum = sum.Add(*t)
			}
		}
		x := line(lineKey{KindCTA, "", Equity}, "Cumulative translation adjustment")
		x.Source[id] = decimal.Zero
		if missing {
			x.Translated[id] = nil
		} else {
			cta := sum.Neg()
			x.Translated[id] = &cta
		}
	}
	eliminate(in, translatedAccount, accountLine, lines, &out)
	adjust(in, line, &out)
	// After adjustments: an adjustment can also introduce a conflicting type.
	typesByCode := map[string]map[string]bool{}
	for k := range lines {
		if k.kind == KindAccount {
			if typesByCode[k.code] == nil {
				typesByCode[k.code] = map[string]bool{}
			}
			typesByCode[k.code][k.typ] = true
		}
	}
	for c, types := range typesByCode {
		if len(types) > 1 {
			out.Issues = append(out.Issues, Issue{Kind: StatusTypeConflict, Detail: "group code " + c + " has more than one account type"})
		}
	}
	for _, x := range lines {
		total := x.Elimination.Add(x.Adjustment)
		ok := true
		for _, t := range x.Translated {
			if t == nil {
				ok = false
				break
			}
			total = total.Add(*t)
		}
		if ok {
			x.Consolidated = &total
		}
		out.Lines = append(out.Lines, *x)
	}
	slices.SortFunc(out.Lines, func(a, b Line) int {
		return cmp.Or(cmp.Compare(typeRank(a.Type), typeRank(b.Type)), cmp.Compare(kindRank(a.Kind), kindRank(b.Kind)), cmp.Compare(a.Code, b.Code))
	})
	slices.SortFunc(out.Issues, func(a, b Issue) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.FirmID, b.FirmID), cmp.Compare(a.Detail, b.Detail))
	})
	out.Status = ReportConsolidated
	if len(out.Issues) > 0 {
		out.Status = ReportDraft
	}
	return out
}

func code(m map[[2]string]string, firm string, b Balance) string {
	if c, ok := m[[2]string{firm, b.AccountID}]; ok {
		return c
	}
	return b.Code
}

func typeRank(t string) int {
	return slices.Index([]string{Asset, Liability, Equity, Revenue, Expense}, t)
}
func kindRank(k string) int {
	return slices.Index([]string{KindAccount, KindOpeningEarnings, KindCTA}, k)
}

// firmRates finds the exact-date rates a firm needs; a firm in the reporting currency uses 1.
func firmRates(in Input, f FirmInput, out *Result) map[string]*decimal.Decimal {
	need := map[string]bool{}
	var opening decimal.Decimal
	for _, b := range f.TrialBalance {
		if isPL(b.Type) {
			opening = opening.Add(b.Amount)
		} else {
			need[rateType(b.Type)] = true
		}
	}
	for _, b := range f.Period {
		opening = opening.Sub(b.Amount)
		need[Average] = true
	}
	if !opening.IsZero() {
		need[Historical] = true
	}
	dates := map[string]time.Time{Closing: in.End, Average: in.End, Historical: in.Start.AddDate(0, 0, -1)}
	rates := map[string]*decimal.Decimal{}
	for _, typ := range []string{Closing, Average, Historical} {
		if !need[typ] {
			continue
		}
		use := RateUse{FirmID: f.FirmID, From: f.Currency, To: in.ReportingCurrency, Type: typ, Date: dates[typ].Format(time.DateOnly), Status: StatusOK}
		if f.Currency == in.ReportingCurrency {
			one := decimal.NewFromInt(1)
			use.Value, use.Source = &one, "identity"
		} else {
			for _, r := range in.Rates {
				if r.From == f.Currency && r.To == in.ReportingCurrency && r.Type == typ && r.Date.Format(time.DateOnly) == use.Date {
					v := r.Value
					use.Value, use.Source, use.ID = &v, r.Source, r.ID
					break
				}
			}
		}
		if use.Value == nil {
			use.Status = StatusMissingRate
			out.Issues = append(out.Issues, Issue{Kind: StatusMissingRate, FirmID: f.FirmID, Detail: typ + " rate " + f.Currency + "/" + in.ReportingCurrency + " on " + use.Date})
		}
		rates[typ] = use.Value
		out.Rates = append(out.Rates, use)
	}
	return rates
}

// translate rounds per line to 2 places, half away from zero; identity amounts are unchanged.
func translate(amount decimal.Decimal, rate *decimal.Decimal, identity bool) *decimal.Decimal {
	if rate == nil {
		return nil
	}
	if identity {
		return &amount
	}
	t := amount.Mul(*rate).Round(2)
	return &t
}

func eliminate(in Input, translated map[[2]string]*decimal.Decimal, accountLine map[[2]string]lineKey, lines map[lineKey]*Line, out *Result) {
	counterparties := map[string]map[string]bool{}
	for _, c := range in.ContactMaps {
		if counterparties[c.FirmID] == nil {
			counterparties[c.FirmID] = map[string]bool{}
		}
		counterparties[c.FirmID][c.CounterpartyFirmID] = true
	}
	counterparty := func(firm string) string {
		if len(counterparties[firm]) != 1 {
			return ""
		}
		for id := range counterparties[firm] {
			return id
		}
		return ""
	}
	marked := map[[2]string]string{}
	for _, a := range in.Intercompany {
		marked[[2]string{a.FirmID, a.Kind}] = a.AccountID
	}
	// amount is an account's translated amount; an account with no balance is zero, a missing rate nil.
	amount := func(firm, acc string) *decimal.Decimal {
		if t, ok := translated[[2]string{firm, acc}]; ok {
			return t
		}
		z := decimal.Zero
		return &z
	}
	issue := func(p Pair) {
		out.Pairs = append(out.Pairs, p)
		if p.Status != StatusMatched {
			out.Issues = append(out.Issues, Issue{Kind: p.Status, FirmID: p.FirmA, Detail: p.Mapping + " intercompany pair"})
		}
	}
	for _, f := range in.Firms {
		for _, pr := range pairs {
			// Left side: evaluate the pair.
			if acc, ok := marked[[2]string{f.FirmID, pr.a}]; ok {
				p := Pair{Mapping: pr.mapping, FirmA: f.FirmID, AccountA: acc, AmountA: amount(f.FirmID, acc), Status: StatusUnmatched}
				b := counterparty(f.FirmID)
				accB, okB := marked[[2]string{b, pr.b}]
				if b != "" && okB && counterparty(b) == f.FirmID {
					p.FirmB, p.AccountB, p.AmountB = b, accB, amount(b, accB)
					if p.AmountA == nil || p.AmountB == nil {
						p.Status = StatusMissingRate
					} else {
						diff := p.AmountA.Add(*p.AmountB)
						p.Difference = &diff
						p.Status = StatusUnbalanced
						if diff.IsZero() {
							p.Status = StatusMatched
							for _, side := range []struct{ firm, acc, cp string }{{f.FirmID, acc, b}, {b, accB, f.FirmID}} {
								k, ok := accountLine[[2]string{side.firm, side.acc}]
								if !ok {
									continue // no balance to eliminate
								}
								e := amount(side.firm, side.acc).Neg()
								lines[k].Elimination = lines[k].Elimination.Add(e)
								out.Eliminations = append(out.Eliminations, Elimination{FirmID: side.firm, AccountID: side.acc, Code: k.code, Type: k.typ, CounterpartyFirmID: side.cp, Amount: e, Mapping: pr.mapping})
							}
						}
					}
				}
				issue(p)
			}
			// Right side with no left side evaluating it: unmatched, never dropped.
			if acc, ok := marked[[2]string{f.FirmID, pr.b}]; ok {
				a := counterparty(f.FirmID)
				if _, okA := marked[[2]string{a, pr.a}]; a != "" && okA && counterparty(a) == f.FirmID {
					continue
				}
				issue(Pair{Mapping: pr.mapping, FirmA: f.FirmID, AccountA: acc, AmountA: amount(f.FirmID, acc), Status: StatusUnmatched})
			}
		}
	}
}

func adjust(in Input, line func(lineKey, string) *Line, out *Result) {
	for _, a := range in.Adjustments {
		if a.Date.After(in.End) {
			continue
		}
		use := AdjustmentUse{ID: a.ID, Status: StatusApplied}
		for _, l := range a.Lines {
			use.Debit, use.Credit = use.Debit.Add(l.Debit), use.Credit.Add(l.Credit)
		}
		if !use.Debit.Equal(use.Credit) {
			use.Status = StatusUnbalanced
			out.Issues = append(out.Issues, Issue{Kind: StatusUnbalanced, Detail: "adjustment " + a.ID + " debits and credits differ"})
			out.Adjustments = append(out.Adjustments, use)
			continue
		}
		for _, l := range a.Lines {
			k := lineKey{KindAccount, l.Code, l.Type}
			if isPL(l.Type) && a.Date.Before(in.Start) {
				k = lineKey{KindOpeningEarnings, "", Equity}
			}
			x := line(k, "")
			x.Adjustment = x.Adjustment.Add(l.Debit.Sub(l.Credit))
			if !slices.Contains(x.AdjustmentIDs, a.ID) {
				x.AdjustmentIDs = append(x.AdjustmentIDs, a.ID)
			}
		}
		out.Adjustments = append(out.Adjustments, use)
	}
}
