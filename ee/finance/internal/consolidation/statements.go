package consolidation

import "github.com/shopspring/decimal"

// Row is a statement row in display sign: debit-normal sections positive for debits,
// credit-normal sections positive for credits. Nil amounts mean a missing rate.
type Row struct {
	Section       string                      `json:"section"`
	Kind          string                      `json:"kind"`
	Code          string                      `json:"code"`
	Name          string                      `json:"name"`
	Type          string                      `json:"type,omitempty"`
	Accounts      map[string][]string         `json:"accounts,omitempty"`
	Source        map[string]decimal.Decimal  `json:"source"`
	Translated    map[string]*decimal.Decimal `json:"translated"`
	Elimination   decimal.Decimal             `json:"elimination"`
	Adjustment    decimal.Decimal             `json:"adjustment"`
	AdjustmentIDs []string                    `json:"adjustment_ids,omitempty"`
	Consolidated  *decimal.Decimal            `json:"consolidated"`
}

const (
	KindTotal          = "total"
	KindPeriodEarnings = "current_period_earnings"
)

func rowOf(section string, l Line, negate bool) Row {
	r := Row{Section: section, Kind: l.Kind, Code: l.Code, Name: l.Name, Type: l.Type, Accounts: l.Accounts, Source: map[string]decimal.Decimal{}, Translated: map[string]*decimal.Decimal{},
		Elimination: l.Elimination, Adjustment: l.Adjustment, AdjustmentIDs: l.AdjustmentIDs, Consolidated: l.Consolidated}
	for k, v := range l.Source {
		r.Source[k] = v
	}
	for k, v := range l.Translated {
		r.Translated[k] = v
	}
	if negate {
		r = r.neg()
	}
	return r
}

func negPtr(d *decimal.Decimal) *decimal.Decimal {
	if d == nil {
		return nil
	}
	n := d.Neg()
	return &n
}

func (r Row) neg() Row {
	src, tr := map[string]decimal.Decimal{}, map[string]*decimal.Decimal{}
	for k, v := range r.Source {
		src[k] = v.Neg()
	}
	for k, v := range r.Translated {
		tr[k] = negPtr(v)
	}
	r.Source, r.Translated, r.Elimination, r.Adjustment, r.Consolidated = src, tr, r.Elimination.Neg(), r.Adjustment.Neg(), negPtr(r.Consolidated)
	return r
}

// sum adds rows column by column; a nil cell in any input stays nil.
func sum(section, kind, name string, rows ...Row) Row {
	z := decimal.Zero
	t := Row{Section: section, Kind: kind, Name: name, Source: map[string]decimal.Decimal{}, Translated: map[string]*decimal.Decimal{}, Consolidated: &z}
	add := func(a, b *decimal.Decimal, seen bool) *decimal.Decimal {
		if b == nil || seen && a == nil {
			return nil
		}
		if a == nil {
			v := *b
			return &v
		}
		v := a.Add(*b)
		return &v
	}
	for _, r := range rows {
		for k, v := range r.Source {
			t.Source[k] = t.Source[k].Add(v)
		}
		for k, v := range r.Translated {
			prev, seen := t.Translated[k]
			t.Translated[k] = add(prev, v, seen)
		}
		t.Elimination, t.Adjustment = t.Elimination.Add(r.Elimination), t.Adjustment.Add(r.Adjustment)
		t.Consolidated = add(t.Consolidated, r.Consolidated, true)
	}
	return t
}

// TrialBalance rows are debit-positive; the totals split the consolidated column by side.
type TrialBalance struct {
	Rows         []Row            `json:"rows"`
	TotalDebits  *decimal.Decimal `json:"total_debits"`
	TotalCredits *decimal.Decimal `json:"total_credits"`
	Balanced     bool             `json:"balanced"`
}

func (res Result) TrialBalance() TrialBalance {
	z1, z2 := decimal.Zero, decimal.Zero
	tb := TrialBalance{Rows: []Row{}, TotalDebits: &z1, TotalCredits: &z2}
	for _, l := range res.Lines {
		r := rowOf(l.Type, l, false)
		tb.Rows = append(tb.Rows, r)
		if r.Consolidated == nil || tb.TotalDebits == nil {
			tb.TotalDebits, tb.TotalCredits = nil, nil
			continue
		}
		d, c := r.Consolidated.Add(*tb.TotalDebits), r.Consolidated.Neg().Add(*tb.TotalCredits)
		if r.Consolidated.IsPositive() {
			tb.TotalDebits = &d
		} else {
			tb.TotalCredits = &c
		}
	}
	tb.Balanced = tb.TotalDebits != nil && tb.TotalDebits.Equal(*tb.TotalCredits)
	return tb
}

// IncomeStatement shows the period's revenue and expenses; NetIncome is revenue less expenses.
type IncomeStatement struct {
	Revenue       []Row `json:"revenue"`
	TotalRevenue  Row   `json:"total_revenue"`
	Expenses      []Row `json:"expenses"`
	TotalExpenses Row   `json:"total_expenses"`
	NetIncome     Row   `json:"net_income"`
}

func (res Result) IncomeStatement() IncomeStatement {
	is := IncomeStatement{Revenue: []Row{}, Expenses: []Row{}}
	for _, l := range res.Lines {
		switch l.Type {
		case Revenue:
			is.Revenue = append(is.Revenue, rowOf("Revenue", l, true))
		case Expense:
			is.Expenses = append(is.Expenses, rowOf("Expenses", l, false))
		}
	}
	is.TotalRevenue = sum("Revenue", KindTotal, "Total revenue", is.Revenue...)
	is.TotalExpenses = sum("Expenses", KindTotal, "Total expenses", is.Expenses...)
	is.NetIncome = sum("", KindTotal, "Net income", is.TotalRevenue, is.TotalExpenses.neg())
	return is
}

// BalanceSheet shows equity credit-positive, including opening retained earnings, the period's
// earnings and the translation adjustment.
type BalanceSheet struct {
	Assets                Row   `json:"total_assets"`
	AssetRows             []Row `json:"assets"`
	Liabilities           Row   `json:"total_liabilities"`
	LiabilityRows         []Row `json:"liabilities"`
	EquityRows            []Row `json:"equity"`
	Equity                Row   `json:"total_equity"`
	LiabilitiesAndEquity  Row   `json:"total_liabilities_and_equity"`
	CurrentPeriodEarnings Row   `json:"current_period_earnings"`
	Balanced              bool  `json:"balanced"`
}

func (res Result) BalanceSheet() BalanceSheet {
	bs := BalanceSheet{AssetRows: []Row{}, LiabilityRows: []Row{}, EquityRows: []Row{}}
	var pl []Row
	for _, l := range res.Lines {
		switch l.Type {
		case Asset:
			bs.AssetRows = append(bs.AssetRows, rowOf("Assets", l, false))
		case Liability:
			bs.LiabilityRows = append(bs.LiabilityRows, rowOf("Liabilities", l, true))
		case Equity:
			bs.EquityRows = append(bs.EquityRows, rowOf("Equity", l, true))
		default:
			pl = append(pl, rowOf("Equity", l, true))
		}
	}
	bs.CurrentPeriodEarnings = sum("Equity", KindPeriodEarnings, "Current period earnings", pl...)
	bs.EquityRows = append(bs.EquityRows, bs.CurrentPeriodEarnings)
	bs.Assets = sum("Assets", KindTotal, "Total assets", bs.AssetRows...)
	bs.Liabilities = sum("Liabilities", KindTotal, "Total liabilities", bs.LiabilityRows...)
	bs.Equity = sum("Equity", KindTotal, "Total equity", bs.EquityRows...)
	bs.LiabilitiesAndEquity = sum("", KindTotal, "Total liabilities and equity", bs.Liabilities, bs.Equity)
	bs.Balanced = bs.Assets.Consolidated != nil && bs.LiabilitiesAndEquity.Consolidated != nil && bs.Assets.Consolidated.Equal(*bs.LiabilitiesAndEquity.Consolidated)
	return bs
}
