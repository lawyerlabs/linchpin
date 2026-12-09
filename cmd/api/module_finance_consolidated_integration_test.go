//go:build ee && integration

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/ee/finance"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

// consolidatedFixture is the #77 acceptance fixture: firm A sold to firm B on account in the
// period, and the receivable/payable is still open. Each firm has its own capital.
type consolidatedFixture struct {
	*groupEnv
	id                            string
	aCash, aRecv, aCap, aRev, aFX string
	bCash, bPay, bCap, bExp       string
	aContact, bContact            string
}

// newConsolidatedFixture books the fixture. With usd, firm B keeps USD books and firm A books
// its USD receivable at the closing rate (sale 405 at the average rate, FX gain 15).
func newConsolidatedFixture(t *testing.T, usd bool) *consolidatedFixture {
	g := newGroupEnv(t)
	f := &consolidatedFixture{groupEnv: g}
	if usd {
		_, err := g.pool.Exec(t.Context(), fmt.Sprintf(`INSERT INTO %q.finance_settings (tenant_id, default_currency) VALUES ($1,'USD')
			ON CONFLICT (tenant_id) DO UPDATE SET default_currency='USD'`, g.other.SchemaName), g.other.ID)
		require.NoError(t, err)
	}
	A, B := func(code, typ string) string { return g.createAccount(g.tokenA, g.baseA, code, typ) }, func(code, typ string) string { return g.createAccount(g.tokenB, g.baseB, code, typ) }
	f.aCash, f.aRecv, f.aCap, f.aRev, f.aFX = A("1050", "ASSET"), A("1250", "ASSET"), A("3050", "EQUITY"), A("4150", "REVENUE"), A("4950", "REVENUE")
	f.bCash, f.bPay, f.bCap, f.bExp = B("1050", "ASSET"), B("2150", "LIABILITY"), B("3050", "EQUITY"), B("5150", "EXPENSE")
	g.post(g.tokenA, g.baseA, f.aCash, f.aCap, "1000.00")
	g.post(g.tokenB, g.baseB, f.bCash, f.bCap, "500.00")
	g.post(g.tokenB, g.baseB, f.bExp, f.bPay, "300.00")
	if usd {
		g.post(g.tokenA, g.baseA, f.aRecv, f.aRev, "405.00")
		g.post(g.tokenA, g.baseA, f.aRecv, f.aFX, "15.00")
	} else {
		g.post(g.tokenA, g.baseA, f.aRecv, f.aRev, "300.00")
	}
	f.aContact, f.bContact = uuid.NewString(), uuid.NewString()
	for _, c := range []struct{ schema, id, tenant, name string }{{g.tenant.SchemaName, f.aContact, g.tenant.ID, "Firm B Ltd"}, {g.other.SchemaName, f.bContact, g.other.ID, "Firm A Ltd"}} {
		_, err := g.pool.Exec(t.Context(), fmt.Sprintf(`INSERT INTO %q.contacts (id, tenant_id, name, contact_type) VALUES ($1,$2,$3,'BOTH')`, c.schema), c.id, c.tenant, c.name)
		require.NoError(t, err)
	}
	f.id = g.mustGroup()
	f.configure(true, true)
	return f
}

// configure maps the contacts and intercompany accounts; reciprocal false omits B's contact map.
func (f *consolidatedFixture) configure(reciprocal, rates bool) {
	f.t.Helper()
	contacts := fmt.Sprintf(`{"TenantID":%q,"ContactID":%q,"CounterpartyTenantID":%q}`, f.tenant.ID, f.aContact, f.other.ID)
	if reciprocal {
		contacts += fmt.Sprintf(`,{"TenantID":%q,"ContactID":%q,"CounterpartyTenantID":%q}`, f.other.ID, f.bContact, f.tenant.ID)
	}
	rateJSON := ""
	if rates {
		rateJSON = `{"FromCurrency":"USD","ToCurrency":"CAD","RateType":"closing","RateDate":"2026-12-31","Rate":"1.40","Source":"Bank of Canada"},
			{"FromCurrency":"USD","ToCurrency":"CAD","RateType":"average","RateDate":"2026-12-31","Rate":"1.35","Source":"Bank of Canada"},
			{"FromCurrency":"USD","ToCurrency":"CAD","RateType":"historical","RateDate":"2025-12-31","Rate":"1.30","Source":"Bank of Canada"}`
	}
	body := fmt.Sprintf(`{"contact_maps":[%s],"intercompany_accounts":[
		{"TenantID":%q,"AccountID":%q,"Kind":"receivable"},{"TenantID":%q,"AccountID":%q,"Kind":"revenue"},
		{"TenantID":%q,"AccountID":%q,"Kind":"payable"},{"TenantID":%q,"AccountID":%q,"Kind":"expense"}],"rates":[%s]}`,
		contacts, f.tenant.ID, f.aRecv, f.tenant.ID, f.aRev, f.other.ID, f.bPay, f.other.ID, f.bExp, rateJSON)
	status, resp := f.call(f.tokenA, http.MethodPut, f.baseA+"/groups/"+f.id+"/consolidation", body)
	require.Equal(f.t, http.StatusNoContent, status, string(resp))
}

type tbReport struct {
	finance.ConsolidatedReport
	Statement struct {
		Rows         []rowJSON        `json:"rows"`
		TotalDebits  *decimal.Decimal `json:"total_debits"`
		TotalCredits *decimal.Decimal `json:"total_credits"`
		Balanced     bool             `json:"balanced"`
	} `json:"statement"`
}
type rowJSON struct {
	Kind         string                      `json:"kind"`
	Code         string                      `json:"code"`
	Type         string                      `json:"type"`
	Source       map[string]decimal.Decimal  `json:"source"`
	Translated   map[string]*decimal.Decimal `json:"translated"`
	Elimination  decimal.Decimal             `json:"elimination"`
	Consolidated *decimal.Decimal            `json:"consolidated"`
}
type bsReport struct {
	finance.ConsolidatedReport
	Statement struct {
		Assets               rowJSON   `json:"total_assets"`
		Equity               rowJSON   `json:"total_equity"`
		EquityRows           []rowJSON `json:"equity"`
		LiabilitiesAndEquity rowJSON   `json:"total_liabilities_and_equity"`
		Balanced             bool      `json:"balanced"`
	} `json:"statement"`
}
type isReport struct {
	finance.ConsolidatedReport
	Statement struct {
		NetIncome rowJSON `json:"net_income"`
	} `json:"statement"`
}

func (f *consolidatedFixture) get(report string, v any) {
	f.t.Helper()
	q := "?as_of_date=2026-12-31"
	if report == "consolidated-income-statement" {
		q = "?start_date=2026-01-01&end_date=2026-12-31"
	}
	status, body := f.call(f.tokenA, http.MethodGet, f.baseA+"/groups/"+f.id+"/reports/"+report+q, "")
	require.Equal(f.t, http.StatusOK, status, string(body))
	require.NoError(f.t, json.Unmarshal(body, v), string(body))
}

func row(t *testing.T, rows []rowJSON, kind, code, typ string) rowJSON {
	t.Helper()
	for _, r := range rows {
		if r.Kind == kind && r.Code == code && r.Type == typ {
			return r
		}
	}
	t.Fatalf("no row %s %s %s", kind, code, typ)
	return rowJSON{}
}

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func requireAmount(t *testing.T, what string, got *decimal.Decimal, want string) {
	t.Helper()
	require.NotNil(t, got, what)
	require.True(t, got.Equal(dec(want)), "%s = %s, want %s", what, got, want)
}

// requireTieOuts checks the consolidated statements tie: TB debits = credits, assets =
// liabilities + equity, and net income = period movement in retained earnings.
func (f *consolidatedFixture) requireTieOuts() (tbReport, bsReport, isReport) {
	t := f.t
	t.Helper()
	var tb tbReport
	var bs bsReport
	var is isReport
	f.get("consolidated-trial-balance", &tb)
	f.get("consolidated-balance-sheet", &bs)
	f.get("consolidated-income-statement", &is)
	require.True(t, tb.Statement.Balanced, "TB %v/%v", tb.Statement.TotalDebits, tb.Statement.TotalCredits)
	require.True(t, bs.Statement.Balanced)
	require.True(t, bs.Statement.Assets.Consolidated.Equal(*bs.Statement.LiabilitiesAndEquity.Consolidated))
	movement := *bs.Statement.Equity.Consolidated
	for _, r := range bs.Statement.EquityRows {
		if r.Kind != "current_period_earnings" {
			movement = movement.Sub(*r.Consolidated)
		}
	}
	require.True(t, movement.Equal(*is.Statement.NetIncome.Consolidated), "RE movement %s, net income %s", movement, is.Statement.NetIncome.Consolidated)
	return tb, bs, is
}

func TestConsolidatedAcceptanceEliminatesReciprocalSale(t *testing.T) {
	f := newConsolidatedFixture(t, false)
	tb, bs, is := f.requireTieOuts()
	require.Equal(t, "consolidated", tb.Status, "%+v", tb.Issues)
	require.Empty(t, tb.Issues)
	require.Len(t, tb.Eliminations, 4)
	want := map[string][3]string{ // account -> firm, counterparty, amount
		f.aRecv: {f.tenant.ID, f.other.ID, "-300"}, f.bPay: {f.other.ID, f.tenant.ID, "300"},
		f.aRev: {f.tenant.ID, f.other.ID, "300"}, f.bExp: {f.other.ID, f.tenant.ID, "-300"},
	}
	for _, e := range tb.Eliminations {
		w := want[e.AccountID]
		require.Equal(t, w[0], e.FirmID)
		require.Equal(t, w[1], e.CounterpartyFirmID)
		require.True(t, e.Amount.Equal(dec(w[2])), "%+v", e)
	}
	for _, p := range tb.Pairs {
		require.Equal(t, "matched", p.Status)
	}
	requireAmount(t, "receivable", row(t, tb.Statement.Rows, "account", "1250", "ASSET").Consolidated, "0")
	requireAmount(t, "payable", row(t, tb.Statement.Rows, "account", "2150", "LIABILITY").Consolidated, "0")
	requireAmount(t, "cash", row(t, tb.Statement.Rows, "account", "1050", "ASSET").Consolidated, "1500")
	requireAmount(t, "assets", bs.Statement.Assets.Consolidated, "1500")
	requireAmount(t, "net income", is.Statement.NetIncome.Consolidated, "0")

	// Source columns tie to each firm's standalone statements.
	for _, firm := range []struct{ token, base, id string }{{f.tokenA, f.baseA, f.tenant.ID}, {f.tokenB, f.baseB, f.other.ID}} {
		var own struct {
			TotalAssets decimal.Decimal `json:"total_assets"`
			NetIncome   decimal.Decimal `json:"net_income"`
		}
		status, body := f.call(firm.token, http.MethodGet, firm.base+"/reports/balance-sheet?as_of_date=2026-12-31", "")
		require.Equal(t, http.StatusOK, status, string(body))
		require.NoError(t, json.Unmarshal(body, &own))
		require.True(t, bs.Statement.Assets.Source[firm.id].Equal(own.TotalAssets), "assets %s vs %s", bs.Statement.Assets.Source[firm.id], own.TotalAssets)
		status, body = f.call(firm.token, http.MethodGet, firm.base+"/reports/income-statement?start_date=2026-01-01&end_date=2026-12-31", "")
		require.Equal(t, http.StatusOK, status, string(body))
		require.NoError(t, json.Unmarshal(body, &own))
		require.True(t, is.Statement.NetIncome.Source[firm.id].Equal(own.NetIncome), "net income %s vs %s", is.Statement.NetIncome.Source[firm.id], own.NetIncome)
	}

	// One audit entry per firm and report, with no amounts.
	for _, tenantID := range []string{f.tenant.ID, f.other.ID} {
		var n int
		require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT COUNT(*) FROM public.tenant_audit_events WHERE tenant_id=$1 AND action='finance.group-report'
			AND metadata->>'report' LIKE 'consolidated-%' AND metadata->>'cutoff'='2026-01-01 to 2026-12-31' AND actor_user_id=$2`, tenantID, f.owner).Scan(&n))
		require.Equal(t, 3, n)
	}

	// Exports share headers and Cache-Control with the per-firm reports.
	for format, mime := range map[string]string{"csv": "text/csv; charset=utf-8", "xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", "pdf": "application/pdf"} {
		req := f.baseA + "/groups/" + f.id + "/reports/consolidated-balance-sheet?as_of_date=2026-12-31&format=" + format
		body, ct := f.download(f.tokenA, req)
		require.Equal(t, mime, ct)
		require.NotEmpty(t, body)
		if format == "csv" {
			require.Contains(t, string(body), "Eliminations,Adjustments,Consolidated")
			require.Contains(t, string(body), "Total assets")
		}
	}
	status, body := f.call(f.tokenA, http.MethodGet, f.baseA+"/groups/"+f.id+"/reports/consolidated-trial-balance?as_of_date=2026-12-31&format=table", "")
	require.Equal(t, http.StatusOK, status, string(body))
	require.Contains(t, string(body), `"Consolidated trial balance (consolidated)"`)
	status, _ = f.call(f.tokenA, http.MethodGet, f.baseA+"/groups/"+f.id+"/reports/consolidated-trial-balance?format=docx", "")
	require.Equal(t, http.StatusBadRequest, status)
}

func TestConsolidatedSecondCurrencyAndMissingRate(t *testing.T) {
	f := newConsolidatedFixture(t, true)
	tb, _, _ := f.requireTieOuts()
	require.Equal(t, "consolidated", tb.Status, "%+v", tb.Issues)
	cash := row(t, tb.Statement.Rows, "account", "1050", "ASSET")
	require.True(t, cash.Source[f.other.ID].Equal(dec("500")))
	requireAmount(t, "B cash at closing 1.40", cash.Translated[f.other.ID], "700")
	requireAmount(t, "B expense at average 1.35", row(t, tb.Statement.Rows, "account", "5150", "EXPENSE").Translated[f.other.ID], "405")
	requireAmount(t, "B capital at historical 1.30", row(t, tb.Statement.Rows, "account", "3050", "EQUITY").Translated[f.other.ID], "-650")
	requireAmount(t, "B CTA", row(t, tb.Statement.Rows, "cta", "", "EQUITY").Translated[f.other.ID], "-35")
	requireAmount(t, "A CTA", row(t, tb.Statement.Rows, "cta", "", "EQUITY").Translated[f.tenant.ID], "0")
	requireAmount(t, "receivable eliminated", row(t, tb.Statement.Rows, "account", "1250", "ASSET").Consolidated, "0")
	requireAmount(t, "revenue eliminated", row(t, tb.Statement.Rows, "account", "4150", "REVENUE").Consolidated, "0")
	require.Len(t, tb.Eliminations, 4)
	used := 0
	for _, r := range tb.Rates {
		if r.FirmID == f.other.ID {
			require.Equal(t, "ok", r.Status)
			require.Equal(t, "Bank of Canada", r.Source)
			require.NotEmpty(t, r.ID)
			used++
		}
	}
	require.Equal(t, 3, used)

	// Without the average rate the expense has no translated amount and the report is a draft.
	_, err := f.pool.Exec(t.Context(), "DELETE FROM public.finance_group_translation_rates WHERE group_id=$1 AND rate_type='average'", f.id)
	require.NoError(t, err)
	f.get("consolidated-trial-balance", &tb)
	require.Equal(t, "draft", tb.Status)
	exp := row(t, tb.Statement.Rows, "account", "5150", "EXPENSE")
	require.Nil(t, exp.Translated[f.other.ID])
	require.Nil(t, exp.Consolidated)
	require.Nil(t, tb.Statement.TotalDebits)
	missing := false
	for _, r := range tb.Rates {
		if r.Type == "average" && r.FirmID == f.other.ID {
			require.Equal(t, "missing_rate", r.Status)
			require.Nil(t, r.Value)
			missing = true
		}
	}
	require.True(t, missing)
}

func TestConsolidatedUnmatchedCounterpartyIsDraft(t *testing.T) {
	f := newConsolidatedFixture(t, false)
	f.configure(false, false)
	tb, _, _ := f.requireTieOuts()
	require.Equal(t, "draft", tb.Status)
	require.Empty(t, tb.Eliminations)
	unmatched := 0
	for _, p := range tb.Pairs {
		if p.Status == "unmatched" {
			unmatched++
			require.NotNil(t, p.AmountA)
		}
	}
	require.Equal(t, 4, unmatched, "%+v", tb.Pairs)
	requireAmount(t, "receivable kept", row(t, tb.Statement.Rows, "account", "1250", "ASSET").Consolidated, "300")
}

func TestConsolidatedRefusedAfterRevocation(t *testing.T) {
	f := newConsolidatedFixture(t, false)
	_, err := f.pool.Exec(t.Context(), "UPDATE public.tenant_users SET role='admin' WHERE tenant_id=$1 AND user_id=$2", f.other.ID, f.owner)
	require.NoError(t, err)
	for _, report := range []string{"consolidated-trial-balance?as_of_date=2026-12-31", "consolidated-balance-sheet", "consolidated-income-statement?start_date=2026-01-01&end_date=2026-12-31", "consolidated-balance-sheet?format=csv"} {
		status, body := f.call(f.tokenA, http.MethodGet, f.baseA+"/groups/"+f.id+"/reports/"+report, "")
		require.Equal(t, http.StatusForbidden, status, "%s: %s", report, body)
		f.requireNamesNoFirm(body)
		require.False(t, strings.Contains(string(body), "300"))
	}
}

func TestConsolidatedRefusesUnsupportedStructure(t *testing.T) {
	f := newConsolidatedFixture(t, false)
	status, body := f.call(f.tokenA, http.MethodPut, f.baseA+"/groups/"+f.id+"/consolidation", `{"unsupported_structure":true,"unsupported_structure_reason":"60% owned"}`)
	require.Equal(t, http.StatusNoContent, status, string(body))
	status, body = f.call(f.tokenA, http.MethodGet, f.baseA+"/groups/"+f.id+"/reports/consolidated-balance-sheet?as_of_date=2026-12-31", "")
	require.Equal(t, http.StatusBadRequest, status, string(body))
	f.requireNamesNoFirm(body)
}
