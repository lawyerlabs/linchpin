package finance

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/consolidation"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/reportfile"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// ConsolidatedReport is one group statement with the inputs behind it (ADR-014 "Output").
type ConsolidatedReport struct {
	GroupID           string                        `json:"group_id"`
	Report            string                        `json:"report"`
	StartDate         string                        `json:"start_date"`
	EndDate           string                        `json:"end_date"`
	ReportingCurrency string                        `json:"reporting_currency"`
	Status            string                        `json:"status"`
	Firms             []ConsolidatedFirm            `json:"firms"`
	Issues            []consolidation.Issue         `json:"issues"`
	Rates             []consolidation.RateUse       `json:"rates"`
	Pairs             []consolidation.Pair          `json:"intercompany_pairs"`
	Eliminations      []consolidation.Elimination   `json:"eliminations"`
	Adjustments       []consolidation.AdjustmentUse `json:"adjustments"`
	Statement         any                           `json:"statement"`
}

// ConsolidatedFirm names a member firm and the per-firm report its source column ties to.
type ConsolidatedFirm struct {
	TenantID     string   `json:"tenant_id"`
	Name         string   `json:"name"`
	BaseCurrency string   `json:"base_currency"`
	SourceReport []string `json:"source_reports"`
}

const (
	reportConsolidatedTB = "consolidated-trial-balance"
	reportConsolidatedBS = "consolidated-balance-sheet"
	reportConsolidatedIS = "consolidated-income-statement"
)

// groupConsolidatedTrialBalance, groupConsolidatedBalanceSheet and groupConsolidatedIncomeStatement
// share one consolidation (ADR-014 "Implementation").
//
//	GET /groups/{groupID}/reports/consolidated-trial-balance?as_of_date=&start_date=&format=
//	GET /groups/{groupID}/reports/consolidated-balance-sheet?as_of_date=&start_date=&format=
//	GET /groups/{groupID}/reports/consolidated-income-statement?start_date=&end_date=&format=
func groupConsolidatedTrialBalance(s Services, userID string, _ http.ResponseWriter, r *http.Request) (int, any, error) {
	return consolidatedReport(s, userID, r, reportConsolidatedTB)
}
func groupConsolidatedBalanceSheet(s Services, userID string, _ http.ResponseWriter, r *http.Request) (int, any, error) {
	return consolidatedReport(s, userID, r, reportConsolidatedBS)
}
func groupConsolidatedIncomeStatement(s Services, userID string, _ http.ResponseWriter, r *http.Request) (int, any, error) {
	return consolidatedReport(s, userID, r, reportConsolidatedIS)
}

func consolidatedPeriod(r *http.Request, report string) (time.Time, time.Time, error) {
	if report == reportConsolidatedIS {
		return parseDateRange(r)
	}
	end, err := parseAsOfDate(r)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	end = time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, time.UTC)
	start := time.Date(end.Year(), 1, 1, 0, 0, 0, 0, time.UTC)
	if raw := strings.TrimSpace(r.URL.Query().Get("start_date")); raw != "" {
		if start, err = time.Parse(time.DateOnly, raw); err != nil {
			return time.Time{}, time.Time{}, badRequest("start_date must be a date in YYYY-MM-DD format")
		}
	}
	if end.Before(start) {
		return time.Time{}, time.Time{}, badRequest("as_of_date must be on or after start_date")
	}
	return start, end, nil
}

func consolidatedReport(s Services, userID string, r *http.Request, report string) (int, any, error) {
	id, err := groupID(r)
	if err != nil {
		return 0, nil, err
	}
	start, end, err := consolidatedPeriod(r, report)
	if err != nil {
		return 0, nil, err
	}
	format, err := reportFormat(r)
	if err != nil {
		return 0, nil, err
	}
	out := ConsolidatedReport{GroupID: id, Report: report, StartDate: start.Format(time.DateOnly), EndDate: end.Format(time.DateOnly)}
	var res consolidation.Result
	err = s.ReadGroup(r.Context(), id, func(tx *gorm.DB, firms []GroupFirm) error {
		in, e := consolidationInput(r, tx, id, userID, firms, start, end, &out)
		if e != nil {
			return e
		}
		res = consolidation.Build(in)
		return nil
	})
	if err != nil {
		return 0, nil, err
	}
	out.Status, out.Issues, out.Rates, out.Pairs, out.Eliminations, out.Adjustments = res.Status, res.Issues, res.Rates, res.Pairs, res.Eliminations, res.Adjustments
	switch report {
	case reportConsolidatedTB:
		out.Statement = res.TrialBalance()
	case reportConsolidatedBS:
		out.Statement = res.BalanceSheet()
	default:
		out.Statement = res.IncomeStatement()
	}
	if err := s.AuditGroupReport(r.Context(), id, report, out.StartDate+" to "+out.EndDate, format); err != nil {
		return 0, nil, err
	}
	if format == "json" {
		return http.StatusOK, out, nil
	}
	return encodeReport(format, report, consolidatedTable(out))
}

// consolidationInput runs each firm's own reports with the caller as actor, so per-firm
// restrictions refuse the group report exactly as they refuse the firm report.
func consolidationInput(r *http.Request, tx *gorm.DB, id, userID string, firms []GroupFirm, start, end time.Time, out *ConsolidatedReport) (consolidation.Input, error) {
	ctx := r.Context()
	cfg, err := getGroupConsolidationConfig(tx, id)
	if err != nil {
		return consolidation.Input{}, err
	}
	if cfg.UnsupportedStructure {
		return consolidation.Input{}, fmt.Errorf("%w: the group's structure is not supported for consolidation", ErrGroupInvalid)
	}
	in := consolidation.Input{Start: start, End: end}
	if err = tx.Raw("SELECT reporting_currency FROM public.finance_reporting_groups WHERE id=?", id).Scan(&in.ReportingCurrency).Error; err != nil {
		return in, err
	}
	in.ReportingCurrency = strings.TrimSpace(in.ReportingCurrency)
	out.ReportingCurrency = in.ReportingCurrency
	ids := make([]string, len(firms))
	for i, f := range firms {
		ids[i] = f.TenantID
	}
	var names []struct{ ID, Name string }
	if err = tx.Raw("SELECT id::text AS id, name FROM public.tenants WHERE id IN ?", ids).Scan(&names).Error; err != nil {
		return in, err
	}
	name := map[string]string{}
	for _, n := range names {
		name[n.ID] = n.Name
	}
	svc := accounting.NewServiceWithRepository(accounting.NewGORMRepository(tx))
	debitPositive := func(bs []accounting.AccountBalance) []consolidation.Balance {
		out := make([]consolidation.Balance, len(bs))
		for i, b := range bs {
			out[i] = consolidation.Balance{AccountID: b.AccountID, Code: b.AccountCode, Name: b.AccountName, Type: string(b.AccountType), Amount: b.DebitBalance.Sub(b.CreditBalance)}
		}
		return out
	}
	for _, f := range firms {
		tb, err := svc.GetTrialBalance(ctx, f.Schema, f.TenantID, userID, end)
		if err != nil {
			return in, err
		}
		is, err := svc.GetIncomeStatement(ctx, f.Schema, f.TenantID, userID, start, end)
		if err != nil {
			return in, err
		}
		in.Firms = append(in.Firms, consolidation.FirmInput{FirmID: f.TenantID, Currency: f.BaseCurrency,
			TrialBalance: debitPositive(tb.Accounts), Period: debitPositive(append(is.Revenue, is.Expenses...))})
		base := "/tenants/" + f.TenantID + "/modules/finance/reports/"
		out.Firms = append(out.Firms, ConsolidatedFirm{TenantID: f.TenantID, Name: name[f.TenantID], BaseCurrency: f.BaseCurrency, SourceReport: []string{
			base + "trial-balance?as_of_date=" + end.Format(time.DateOnly),
			base + "income-statement?start_date=" + start.Format(time.DateOnly) + "&end_date=" + end.Format(time.DateOnly),
		}})
	}
	for _, m := range cfg.AccountMaps {
		in.AccountMaps = append(in.AccountMaps, consolidation.AccountMap{FirmID: m.TenantID, AccountID: m.AccountID, GroupCode: m.GroupCode})
	}
	for _, m := range cfg.ContactMaps {
		in.ContactMaps = append(in.ContactMaps, consolidation.ContactMap{FirmID: m.TenantID, CounterpartyFirmID: m.CounterpartyTenantID})
	}
	for _, a := range cfg.IntercompanyAccounts {
		in.Intercompany = append(in.Intercompany, consolidation.IntercompanyAccount{FirmID: a.TenantID, AccountID: a.AccountID, Kind: a.Kind})
	}
	var rates []struct {
		ID, FromCurrency, ToCurrency, RateType, Source string
		RateDate                                       time.Time
		Rate                                           decimal.Decimal
	}
	if err = tx.Raw("SELECT id::text AS id, from_currency, to_currency, rate_type, source, rate_date, rate FROM public.finance_group_translation_rates WHERE group_id=?", id).Scan(&rates).Error; err != nil {
		return in, err
	}
	for _, x := range rates {
		in.Rates = append(in.Rates, consolidation.Rate{ID: x.ID, From: x.FromCurrency, To: x.ToCurrency, Type: x.RateType, Source: x.Source, Date: x.RateDate, Value: x.Rate})
	}
	var adj []struct {
		ID, AccountCode, AccountType string
		EffectiveDate                time.Time
		Debit, Credit                decimal.Decimal
	}
	if err = tx.Raw(`SELECT a.id::text AS id, a.effective_date, l.account_code, l.account_type, l.debit, l.credit
		FROM public.finance_group_adjustments a JOIN public.finance_group_adjustment_lines l ON l.adjustment_id = a.id
		WHERE a.group_id = ? AND a.effective_date <= ? ORDER BY a.effective_date, a.id, l.id`, id, end).Scan(&adj).Error; err != nil {
		return in, err
	}
	for _, x := range adj {
		if n := len(in.Adjustments); n == 0 || in.Adjustments[n-1].ID != x.ID {
			in.Adjustments = append(in.Adjustments, consolidation.Adjustment{ID: x.ID, Date: x.EffectiveDate})
		}
		a := &in.Adjustments[len(in.Adjustments)-1]
		a.Lines = append(a.Lines, consolidation.AdjustmentLine{Code: x.AccountCode, Type: x.AccountType, Debit: x.Debit, Credit: x.Credit})
	}
	return in, nil
}

// consolidatedTable lays a statement out with the same column set for every format.
func consolidatedTable(out ConsolidatedReport) reportfile.Table {
	titles := map[string]string{reportConsolidatedTB: "Consolidated trial balance", reportConsolidatedBS: "Consolidated balance sheet", reportConsolidatedIS: "Consolidated income statement"}
	var rows []consolidation.Row
	switch st := out.Statement.(type) {
	case consolidation.TrialBalance:
		rows = st.Rows
	case consolidation.BalanceSheet:
		rows = append(append(append(rows, st.AssetRows...), st.Assets), st.LiabilityRows...)
		rows = append(append(append(rows, st.Liabilities), st.EquityRows...), st.Equity, st.LiabilitiesAndEquity)
	case consolidation.IncomeStatement:
		rows = append(append(append(rows, st.Revenue...), st.TotalRevenue), st.Expenses...)
		rows = append(rows, st.TotalExpenses, st.NetIncome)
	}
	firms := make([]reportfile.GroupFirm, len(out.Firms))
	for i, f := range out.Firms {
		firms[i] = reportfile.GroupFirm{ID: f.TenantID, Name: f.Name}
	}
	issues := make([]string, len(out.Issues))
	for i, x := range out.Issues {
		issues[i] = x.Kind + ": " + x.Detail
	}
	return reportfile.GroupTable(titles[out.Report]+" ("+out.Status+")", out.StartDate+" to "+out.EndDate, out.ReportingCurrency, firms, rows, issues)
}
