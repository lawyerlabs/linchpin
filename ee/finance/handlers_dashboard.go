package finance

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
)

const (
	dashboardMonths     = 12
	dashboardCustomers  = 5
	dashboardActivities = 10
)

type dashboardCards struct {
	Cash               decimal.Decimal `json:"cash"`
	Receivables        decimal.Decimal `json:"receivables"`
	Payables           decimal.Decimal `json:"payables"`
	OverdueReceivables decimal.Decimal `json:"overdue_receivables"`
	NetIncomeMTD       decimal.Decimal `json:"net_income_mtd"`
}

type dashboardMonth struct {
	Month     string          `json:"month"` // YYYY-MM
	StartDate string          `json:"start_date"`
	EndDate   string          `json:"end_date"` // the cutoff for a partial month
	Partial   bool            `json:"partial"`
	Revenue   decimal.Decimal `json:"revenue"`
	Expenses  decimal.Decimal `json:"expenses"`
	NetIncome decimal.Decimal `json:"net_income"`
	NetCash   decimal.Decimal `json:"net_cash"`
}

type dashboard struct {
	AsOfDate       string                     `json:"as_of_date"`
	StartDate      string                     `json:"start_date"`
	Currency       string                     `json:"currency"`
	Cards          dashboardCards             `json:"cards"`
	Months         []dashboardMonth           `json:"months"`
	TopCustomers   []accounting.CustomerSales `json:"top_customers"`
	RecentActivity []accounting.Activity      `json:"recent_activity"`
}

// financeDashboard summarizes the firm's books through one cutoff date: as_of_date, or today in the
// firm's timezone. Cards and monthly series come from the aging, income statement and cash-flow
// reports for the same periods. Any restricted source refuses the whole response.
//
//	GET /dashboard[?as_of_date=YYYY-MM-DD]
func financeDashboard(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	ctx := r.Context()
	asOf, err := dashboardCutoff(c, r)
	if err != nil {
		return 0, nil, err
	}
	currency, err := reportCurrency(c, r)
	if err != nil {
		return 0, nil, err
	}
	repo := accounting.NewGORMRepository(c.tx)
	first := time.Date(asOf.Year(), asOf.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 1-dashboardMonths, 0)
	out := dashboard{AsOfDate: asOf.Format(time.DateOnly), StartDate: first.Format(time.DateOnly), Currency: currency}
	for i := range dashboardMonths {
		start := first.AddDate(0, i, 0)
		end := start.AddDate(0, 1, -1)
		partial := end.After(asOf)
		if partial {
			end = asOf
		}
		income, err := c.svc.GetIncomeStatement(ctx, c.schema, c.tenantID, c.userID, start, end)
		if err != nil {
			return 0, nil, err
		}
		cash, err := repo.CashFlow(ctx, c.schema, c.tenantID, c.userID, currency, start, end)
		if err != nil {
			return 0, nil, err
		}
		out.Months = append(out.Months, dashboardMonth{
			Month: start.Format("2006-01"), StartDate: start.Format(time.DateOnly), EndDate: end.Format(time.DateOnly), Partial: partial,
			Revenue: income.TotalRevenue, Expenses: income.TotalExpenses, NetIncome: income.NetIncome, NetCash: cash.NetChange,
		})
		out.Cards.Cash = cash.ClosingCash
	}
	out.Cards.NetIncomeMTD = out.Months[dashboardMonths-1].NetIncome
	receivables, err := repo.Aging(ctx, c.schema, c.tenantID, c.userID, currency, asOf, false)
	if err != nil {
		return 0, nil, err
	}
	out.Cards.Receivables = receivables.Totals.Total
	out.Cards.OverdueReceivables = receivables.Totals.Total.Sub(receivables.Totals.Current)
	payables, err := repo.Aging(ctx, c.schema, c.tenantID, c.userID, currency, asOf, true)
	if err != nil {
		return 0, nil, err
	}
	out.Cards.Payables = payables.Totals.Total
	if out.TopCustomers, err = repo.TopCustomers(ctx, c.schema, c.tenantID, c.userID, first, asOf, dashboardCustomers); err != nil {
		return 0, nil, err
	}
	if out.RecentActivity, err = repo.RecentActivity(ctx, c.schema, c.tenantID, c.userID, asOf, dashboardActivities); err != nil {
		return 0, nil, err
	}
	return http.StatusOK, out, nil
}

// dashboardCutoff is as_of_date when given, else today in the firm's timezone (UTC when unset).
func dashboardCutoff(c *call, r *http.Request) (time.Time, error) {
	if raw := strings.TrimSpace(r.URL.Query().Get("as_of_date")); raw != "" {
		day, err := time.Parse(time.DateOnly, raw)
		if err != nil {
			return time.Time{}, badRequest("as_of_date must be a date in YYYY-MM-DD format")
		}
		return day, nil
	}
	var zoneName string
	if err := c.tx.Raw("SELECT COALESCE(settings->>'timezone', '') FROM public.tenants WHERE id = ?", c.tenantID).Scan(&zoneName).Error; err != nil {
		return time.Time{}, fmt.Errorf("load firm timezone: %w", err)
	}
	return firmToday(zoneName, time.Now())
}

// firmToday is now's calendar day in the named zone, as a UTC midnight like parsed dates.
func firmToday(zoneName string, now time.Time) (time.Time, error) {
	zone := time.UTC
	if zoneName == "Local" {
		return time.Time{}, fmt.Errorf("firm timezone must be explicit")
	}
	if zoneName != "" {
		var err error
		if zone, err = time.LoadLocation(zoneName); err != nil {
			return time.Time{}, fmt.Errorf("load firm timezone: %w", err)
		}
	}
	year, month, day := now.In(zone).Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC), nil
}
