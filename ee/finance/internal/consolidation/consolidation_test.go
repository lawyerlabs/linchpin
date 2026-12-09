package consolidation

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func d(v string) decimal.Decimal { return decimal.RequireFromString(v) }
func day(s string) time.Time     { t, _ := time.Parse(time.DateOnly, s); return t }

func b(id, code, typ, amount string) Balance {
	return Balance{AccountID: id, Code: code, Name: code, Type: typ, Amount: d(amount)}
}

// fixture is the #77 acceptance case. A sold to B in the period on account; A holds the receivable,
// B the payable. A also had revenue before the period. In the foreign case B keeps USD books and
// A revalued its USD receivable (FX gain 15).
func fixture(foreign bool) Input {
	in := Input{ReportingCurrency: "CAD", Start: day("2026-01-01"), End: day("2026-12-31"),
		ContactMaps: []ContactMap{{"A", "B"}, {"B", "A"}},
		Intercompany: []IntercompanyAccount{{"A", "a-icr", "receivable"}, {"A", "a-icrev", "revenue"},
			{"B", "b-icp", "payable"}, {"B", "b-icexp", "expense"}},
	}
	a := FirmInput{FirmID: "A", Currency: "CAD",
		TrialBalance: []Balance{b("a-cash", "1000", Asset, "1200"), b("a-icr", "1200", Asset, "300"), b("a-cap", "3000", Equity, "-1000"),
			b("a-rev", "4000", Revenue, "-200"), b("a-icrev", "4100", Revenue, "-300")},
		Period: []Balance{b("a-icrev", "4100", Revenue, "-300")}}
	bf := FirmInput{FirmID: "B", Currency: "CAD",
		TrialBalance: []Balance{b("b-cash", "1000", Asset, "500"), b("b-icp", "2100", Liability, "-300"), b("b-cap", "3000", Equity, "-500"),
			b("b-icexp", "5100", Expense, "300")},
		Period: []Balance{b("b-icexp", "5100", Expense, "300")}}
	if foreign {
		bf.Currency = "USD"
		a.TrialBalance = []Balance{b("a-cash", "1000", Asset, "1200"), b("a-icr", "1200", Asset, "420"), b("a-cap", "3000", Equity, "-1000"),
			b("a-rev", "4000", Revenue, "-200"), b("a-icrev", "4100", Revenue, "-405"), b("a-fx", "4900", Revenue, "-15")}
		a.Period = []Balance{b("a-icrev", "4100", Revenue, "-405"), b("a-fx", "4900", Revenue, "-15")}
		in.Rates = []Rate{
			{ID: "r-close", From: "USD", To: "CAD", Type: Closing, Date: day("2026-12-31"), Value: d("1.40"), Source: "Bank of Canada"},
			{ID: "r-avg", From: "USD", To: "CAD", Type: Average, Date: day("2026-12-31"), Value: d("1.35"), Source: "Bank of Canada"},
			{ID: "r-hist", From: "USD", To: "CAD", Type: Historical, Date: day("2025-12-31"), Value: d("1.30"), Source: "Bank of Canada"},
			{ID: "r-other", From: "USD", To: "CAD", Type: Closing, Date: day("2026-12-30"), Value: d("9"), Source: "wrong date"},
		}
	}
	in.Firms = []FirmInput{a, bf}
	return in
}

func find(t *testing.T, r Result, kind, code, typ string) Line {
	t.Helper()
	for _, l := range r.Lines {
		if l.Kind == kind && l.Code == code && l.Type == typ {
			return l
		}
	}
	t.Fatalf("no line %s %s %s in %+v", kind, code, typ, r.Lines)
	return Line{}
}

func eq(t *testing.T, what string, got *decimal.Decimal, want string) {
	t.Helper()
	if got == nil || !got.Equal(d(want)) {
		t.Fatalf("%s = %v, want %s", what, got, want)
	}
}

// checkInvariants asserts the ADR-014 tie-outs on a complete result.
func checkInvariants(t *testing.T, r Result) {
	t.Helper()
	tb, bs, is := r.TrialBalance(), r.BalanceSheet(), r.IncomeStatement()
	if !tb.Balanced {
		t.Fatalf("trial balance debits %v != credits %v", tb.TotalDebits, tb.TotalCredits)
	}
	if !bs.Balanced {
		t.Fatalf("balance sheet assets %v != liabilities+equity %v", bs.Assets.Consolidated, bs.LiabilitiesAndEquity.Consolidated)
	}
	// Period movement in retained earnings: total equity less opening equity (accounts and opening
	// retained earnings) less CTA must equal net income.
	movement := *bs.Equity.Consolidated
	for _, row := range bs.EquityRows {
		if row.Kind == KindAccount || row.Kind == KindOpeningEarnings || row.Kind == KindCTA {
			movement = movement.Sub(*row.Consolidated)
		}
	}
	if !movement.Equal(*is.NetIncome.Consolidated) {
		t.Fatalf("retained earnings movement %s != net income %s", movement, is.NetIncome.Consolidated)
	}
	// Each firm's translated column balances.
	for firm := range r.Lines[0].Translated {
		var s decimal.Decimal
		for _, l := range r.Lines {
			if v, ok := l.Translated[firm]; ok {
				s = s.Add(*v)
			}
		}
		if !s.IsZero() {
			t.Fatalf("firm %s translated column sums to %s", firm, s)
		}
	}
}

func TestSameCurrencyEliminatesReciprocalSale(t *testing.T) {
	r := Build(fixture(false))
	if r.Status != ReportConsolidated || len(r.Issues) != 0 {
		t.Fatalf("status %s issues %+v", r.Status, r.Issues)
	}
	checkInvariants(t, r)
	if len(r.Eliminations) != 4 {
		t.Fatalf("eliminations %+v", r.Eliminations)
	}
	want := map[string]Elimination{
		"a-icr":   {FirmID: "A", Code: "1200", Type: Asset, CounterpartyFirmID: "B", Amount: d("-300"), Mapping: "receivable/payable"},
		"b-icp":   {FirmID: "B", Code: "2100", Type: Liability, CounterpartyFirmID: "A", Amount: d("300"), Mapping: "receivable/payable"},
		"a-icrev": {FirmID: "A", Code: "4100", Type: Revenue, CounterpartyFirmID: "B", Amount: d("300"), Mapping: "revenue/expense"},
		"b-icexp": {FirmID: "B", Code: "5100", Type: Expense, CounterpartyFirmID: "A", Amount: d("-300"), Mapping: "revenue/expense"},
	}
	for _, e := range r.Eliminations {
		w := want[e.AccountID]
		if e.FirmID != w.FirmID || e.Code != w.Code || e.Type != w.Type || e.CounterpartyFirmID != w.CounterpartyFirmID || !e.Amount.Equal(w.Amount) || e.Mapping != w.Mapping {
			t.Fatalf("elimination %+v, want %+v", e, w)
		}
	}
	eq(t, "receivable", find(t, r, KindAccount, "1200", Asset).Consolidated, "0")
	eq(t, "cash", find(t, r, KindAccount, "1000", Asset).Consolidated, "1700")
	eq(t, "opening RE", find(t, r, KindOpeningEarnings, "", Equity).Consolidated, "-200")
	cta := find(t, r, KindCTA, "", Equity)
	eq(t, "CTA A", cta.Translated["A"], "0.00")
	eq(t, "CTA B", cta.Translated["B"], "0.00")
	is := r.IncomeStatement()
	eq(t, "net income", is.NetIncome.Consolidated, "0")
	// Source columns tie to the standalone income statements.
	if !is.NetIncome.Source["A"].Equal(d("300")) || !is.NetIncome.Source["B"].Equal(d("-300")) {
		t.Fatalf("net income source %+v", is.NetIncome.Source)
	}
	bs := r.BalanceSheet()
	eq(t, "assets", bs.Assets.Consolidated, "1700")
	if !bs.Assets.Source["A"].Equal(d("1500")) || !bs.Assets.Source["B"].Equal(d("500")) {
		t.Fatalf("asset source %+v", bs.Assets.Source)
	}
	for _, u := range r.Rates {
		if u.Source != "identity" || !u.Value.Equal(d("1")) {
			t.Fatalf("rate %+v", u)
		}
	}
}

func TestForeignFirmTranslatesWithCTA(t *testing.T) {
	r := Build(fixture(true))
	if r.Status != ReportConsolidated {
		t.Fatalf("status %s issues %+v", r.Status, r.Issues)
	}
	checkInvariants(t, r)
	eq(t, "B cash at closing", find(t, r, KindAccount, "1000", Asset).Translated["B"], "700.00")
	eq(t, "B capital at historical", find(t, r, KindAccount, "3000", Equity).Translated["B"], "-650.00")
	eq(t, "B expense at average", find(t, r, KindAccount, "5100", Expense).Translated["B"], "405.00")
	// Hand-worked CTA: net assets USD 200 at closing 1.40 = 280 CAD; equity 500 at historical 1.30
	// = 650 less the period loss 300 at average 1.35 = 405 gives 245. CTA credit = 280 - 245 = 35.
	cta := find(t, r, KindCTA, "", Equity)
	eq(t, "CTA B", cta.Translated["B"], "-35")
	eq(t, "CTA A", cta.Translated["A"], "0")
	if len(r.Eliminations) != 4 {
		t.Fatalf("eliminations %+v", r.Eliminations)
	}
	eq(t, "receivable", find(t, r, KindAccount, "1200", Asset).Consolidated, "0")
	eq(t, "cash", find(t, r, KindAccount, "1000", Asset).Consolidated, "1900")
	used := map[string]string{}
	for _, u := range r.Rates {
		if u.FirmID == "B" {
			used[u.Type] = u.ID + " " + u.Date + " " + u.Source
		}
	}
	if used[Closing] != "r-close 2026-12-31 Bank of Canada" || used[Average] != "r-avg 2026-12-31 Bank of Canada" || used[Historical] != "r-hist 2025-12-31 Bank of Canada" {
		t.Fatalf("rates used %+v", used)
	}
}

func TestWrongRateUnbalancesPair(t *testing.T) {
	in := fixture(true)
	in.Rates[0].Value = d("1.41")
	r := Build(in)
	if r.Status != ReportDraft {
		t.Fatalf("status %s", r.Status)
	}
	for _, p := range r.Pairs {
		if p.Mapping == "receivable/payable" && (p.Status != StatusUnbalanced || !p.Difference.Equal(d("-3"))) {
			t.Fatalf("pair %+v", p)
		}
	}
	for _, e := range r.Eliminations {
		if e.Mapping == "receivable/payable" {
			t.Fatalf("unbalanced pair eliminated: %+v", e)
		}
	}
	// Unbalanced pairs stay in the totals, so the statements still balance.
	checkInvariants(t, r)
}

func TestMissingRateIsExplicitNeverFallback(t *testing.T) {
	in := fixture(true)
	in.Rates = in.Rates[:1] // closing only: average and historical missing; the wrong-date rate gone too
	in.Rates = append(in.Rates, Rate{ID: "near", From: "USD", To: "CAD", Type: Average, Date: day("2026-12-30"), Value: d("1.35"), Source: "near date"})
	r := Build(in)
	if r.Status != ReportDraft {
		t.Fatalf("status %s", r.Status)
	}
	missing := map[string]bool{}
	for _, u := range r.Rates {
		if u.Status == StatusMissingRate {
			if u.Value != nil || u.FirmID != "B" {
				t.Fatalf("missing rate has a value: %+v", u)
			}
			missing[u.Type] = true
		}
	}
	if !missing[Average] || !missing[Historical] || missing[Closing] {
		t.Fatalf("missing %+v", missing)
	}
	exp := find(t, r, KindAccount, "5100", Expense)
	if exp.Translated["B"] != nil || exp.Consolidated != nil {
		t.Fatalf("expense translated with no rate: %+v", exp)
	}
	if find(t, r, KindCTA, "", Equity).Translated["B"] != nil {
		t.Fatal("CTA computed with a missing rate")
	}
	eq(t, "B cash still at closing", find(t, r, KindAccount, "1000", Asset).Translated["B"], "700.00")
	for _, p := range r.Pairs {
		if p.Mapping == "revenue/expense" && p.Status != StatusMissingRate {
			t.Fatalf("pair %+v", p)
		}
	}
	if r.TrialBalance().TotalDebits != nil || r.TrialBalance().Balanced {
		t.Fatal("trial balance totals with a missing rate")
	}
}

func TestUnmatchedCounterpartyIsListedNotDropped(t *testing.T) {
	for name, mutate := range map[string]func(*Input){
		"no reciprocal contact map": func(in *Input) { in.ContactMaps = in.ContactMaps[:1] },
		"ambiguous counterparty":    func(in *Input) { in.ContactMaps = append(in.ContactMaps, ContactMap{"A", "C"}) },
		"no counterparty account":   func(in *Input) { in.Intercompany = in.Intercompany[:3] },
	} {
		t.Run(name, func(t *testing.T) {
			in := fixture(false)
			mutate(&in)
			r := Build(in)
			if r.Status != ReportDraft {
				t.Fatalf("status %s", r.Status)
			}
			unmatched := 0
			for _, p := range r.Pairs {
				if p.Status == StatusUnmatched {
					unmatched++
					if p.AmountA == nil {
						t.Fatalf("unmatched pair lost its amount: %+v", p)
					}
				}
			}
			if unmatched == 0 {
				t.Fatalf("pairs %+v", r.Pairs)
			}
			checkInvariants(t, r)
		})
	}
}

func TestUnbalancedReciprocalNotEliminated(t *testing.T) {
	in := fixture(false)
	in.Firms[0].TrialBalance[1].Amount = d("290")
	in.Firms[0].TrialBalance[0].Amount = d("1210")
	r := Build(in)
	if r.Status != ReportDraft {
		t.Fatalf("status %s", r.Status)
	}
	eq(t, "receivable kept", find(t, r, KindAccount, "1200", Asset).Consolidated, "290")
	checkInvariants(t, r)
}

func TestInvestmentEquityDifferenceIsUnbalancedNotPlugged(t *testing.T) {
	in := fixture(false)
	in.Firms[0].TrialBalance = append(in.Firms[0].TrialBalance, b("a-inv", "1500", Asset, "450"))
	in.Firms[0].TrialBalance[0].Amount = d("750")
	in.Intercompany = append(in.Intercompany, IntercompanyAccount{"A", "a-inv", "investment"}, IntercompanyAccount{"B", "b-cap", "equity"})
	r := Build(in)
	for _, p := range r.Pairs {
		if p.Mapping == "investment/equity" && (p.Status != StatusUnbalanced || !p.Difference.Equal(d("-50"))) {
			t.Fatalf("pair %+v", p)
		}
	}
	checkInvariants(t, r)
	// Equal investment and equity eliminate both.
	in.Firms[0].TrialBalance[len(in.Firms[0].TrialBalance)-1].Amount = d("500")
	in.Firms[0].TrialBalance[0].Amount = d("700")
	r = Build(in)
	if r.Status != ReportConsolidated {
		t.Fatalf("issues %+v", r.Issues)
	}
	eq(t, "investment", find(t, r, KindAccount, "1500", Asset).Consolidated, "0")
	eq(t, "capital", find(t, r, KindAccount, "3000", Equity).Consolidated, "-1000")
	checkInvariants(t, r)
}

func TestAdjustmentsColumn(t *testing.T) {
	in := fixture(false)
	in.Adjustments = []Adjustment{
		{ID: "adj1", Date: day("2026-06-30"), Lines: []AdjustmentLine{{Code: "5200", Type: Expense, Debit: d("10")}, {Code: "1000", Type: Asset, Credit: d("10")}}},
		{ID: "adj-prior", Date: day("2025-06-30"), Lines: []AdjustmentLine{{Code: "4000", Type: Revenue, Credit: d("5")}, {Code: "1000", Type: Asset, Debit: d("5")}}},
		{ID: "adj-late", Date: day("2027-01-01"), Lines: []AdjustmentLine{{Code: "1000", Type: Asset, Debit: d("1")}, {Code: "3000", Type: Equity, Credit: d("1")}}},
	}
	r := Build(in)
	if r.Status != ReportConsolidated {
		t.Fatalf("issues %+v", r.Issues)
	}
	checkInvariants(t, r)
	cash := find(t, r, KindAccount, "1000", Asset)
	if !cash.Adjustment.Equal(d("-5")) || len(cash.AdjustmentIDs) != 2 {
		t.Fatalf("cash %+v", cash)
	}
	eq(t, "prior adjustment in opening RE", find(t, r, KindOpeningEarnings, "", Equity).Consolidated, "-205")
	eq(t, "net income", r.IncomeStatement().NetIncome.Consolidated, "-10")

	in.Adjustments = []Adjustment{{ID: "bad", Date: day("2026-06-30"), Lines: []AdjustmentLine{{Code: "1000", Type: Asset, Debit: d("10")}}}}
	r = Build(in)
	if r.Status != ReportDraft || r.Adjustments[0].Status != StatusUnbalanced || !find(t, r, KindAccount, "1000", Asset).Adjustment.IsZero() {
		t.Fatalf("unbalanced adjustment %+v", r)
	}
}

func TestRoundingAbsorbedByCTA(t *testing.T) {
	in := Input{ReportingCurrency: "CAD", Start: day("2026-01-01"), End: day("2026-12-31"),
		Firms: []FirmInput{{FirmID: "X", Currency: "EUR", TrialBalance: []Balance{b("c", "1000", Asset, "0.335"), b("l", "2000", Liability, "-0.11"), b("e", "3000", Equity, "-0.225")}}},
		Rates: []Rate{{From: "EUR", To: "CAD", Type: Closing, Date: day("2026-12-31"), Value: d("1"), Source: "s"},
			{From: "EUR", To: "CAD", Type: Historical, Date: day("2025-12-31"), Value: d("1.1"), Source: "s"}}}
	r := Build(in)
	eq(t, "half away from zero", find(t, r, KindAccount, "1000", Asset).Translated["X"], "0.34")
	eq(t, "negative half away from zero", find(t, r, KindAccount, "3000", Equity).Translated["X"], "-0.25")
	eq(t, "CTA absorbs", find(t, r, KindCTA, "", Equity).Translated["X"], "0.02")
	checkInvariants(t, r)
}

func TestAccountMapAndTypeConflict(t *testing.T) {
	in := fixture(false)
	in.AccountMaps = []AccountMap{{"B", "b-cash", "1001"}}
	r := Build(in)
	eq(t, "mapped", find(t, r, KindAccount, "1001", Asset).Translated["B"], "500")
	in.AccountMaps = []AccountMap{{"B", "b-icp", "1000"}}
	r = Build(in)
	if r.Status != ReportDraft || r.Issues[0].Kind != StatusTypeConflict {
		t.Fatalf("issues %+v", r.Issues)
	}
	in.AccountMaps = nil
	in.Adjustments = []Adjustment{{ID: "x", Date: day("2026-06-30"), Lines: []AdjustmentLine{{Code: "1000", Type: Expense, Debit: d("1")}, {Code: "1000", Type: Asset, Credit: d("1")}}}}
	r = Build(in)
	if r.Status != ReportDraft || r.Issues[0].Kind != StatusTypeConflict {
		t.Fatalf("adjustment type conflict not flagged: %+v", r.Issues)
	}
}
