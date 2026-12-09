package finance

import (
	"errors"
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

// Dashboard sections. A section whose source would include an entry the caller can't see is
// returned as null and named in restricted; the other sections are unaffected.
const (
	sectionIncome         = "income"          // revenue, expenses and net income by month; net income MTD
	sectionCash           = "cash"            // net cash by month; cash
	sectionReceivables    = "receivables"     // receivables and overdue receivables
	sectionPayables       = "payables"        // payables
	sectionTopCustomers   = "top_customers"   // top customers
	sectionRecentActivity = "recent_activity" // recent activity
)

type dashboardCards struct {
	Cash               *decimal.Decimal `json:"cash"`
	Receivables        *decimal.Decimal `json:"receivables"`
	Payables           *decimal.Decimal `json:"payables"`
	OverdueReceivables *decimal.Decimal `json:"overdue_receivables"`
	NetIncomeMTD       *decimal.Decimal `json:"net_income_mtd"`
}

type dashboardMonth struct {
	Month     string           `json:"month"` // YYYY-MM
	StartDate string           `json:"start_date"`
	EndDate   string           `json:"end_date"` // the cutoff for a partial month
	Partial   bool             `json:"partial"`
	Revenue   *decimal.Decimal `json:"revenue"`
	Expenses  *decimal.Decimal `json:"expenses"`
	NetIncome *decimal.Decimal `json:"net_income"`
	NetCash   *decimal.Decimal `json:"net_cash"`
}

type dashboard struct {
	AsOfDate       string                     `json:"as_of_date"`
	StartDate      string                     `json:"start_date"`
	Currency       string                     `json:"currency"`
	Cards          dashboardCards             `json:"cards"`
	Months         []dashboardMonth           `json:"months"`
	TopCustomers   []accounting.CustomerSales `json:"top_customers"`
	RecentActivity []accounting.Activity      `json:"recent_activity"`
	Restricted     []string                   `json:"restricted"` // sections withheld from this caller
}

// hide records section as restricted when err is a restricted-entry refusal. It returns any other error.
func (d *dashboard) hide(section string, err error) (bool, error) {
	if errors.Is(err, accounting.ErrReportAccess) {
		d.Restricted = append(d.Restricted, section)
		return true, nil
	}
	return false, err
}

// financeDashboard summarizes the firm's books through one cutoff date: as_of_date, or today in the
// firm's timezone. Cards and monthly series come from the aging, income statement and cash-flow
// reports for the same periods. A section whose source includes a restricted entry is withheld
// (null, and named in restricted); the rest of the dashboard is still returned.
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
	out := dashboard{AsOfDate: asOf.Format(time.DateOnly), StartDate: first.Format(time.DateOnly), Currency: currency, Restricted: []string{}}
	var incomeHidden, cashHidden bool
	for i := range dashboardMonths {
		start := first.AddDate(0, i, 0)
		end := start.AddDate(0, 1, -1)
		partial := end.After(asOf)
		if partial {
			end = asOf
		}
		month := dashboardMonth{Month: start.Format("2006-01"), StartDate: start.Format(time.DateOnly), EndDate: end.Format(time.DateOnly), Partial: partial}
		if !incomeHidden {
			income, err := c.svc.GetIncomeStatement(ctx, c.schema, c.tenantID, c.userID, start, end)
			if incomeHidden, err = out.hide(sectionIncome, err); err != nil {
				return 0, nil, err
			}
			if !incomeHidden {
				month.Revenue, month.Expenses, month.NetIncome = &income.TotalRevenue, &income.TotalExpenses, &income.NetIncome
			}
		}
		if !cashHidden {
			cash, err := repo.CashFlow(ctx, c.schema, c.tenantID, c.userID, currency, start, end)
			if cashHidden, err = out.hide(sectionCash, err); err != nil {
				return 0, nil, err
			}
			if !cashHidden {
				month.NetCash, out.Cards.Cash = &cash.NetChange, &cash.ClosingCash
			}
		}
		out.Months = append(out.Months, month)
	}
	// A section is all or nothing: clear months computed before a later month was refused.
	for i := range out.Months {
		if incomeHidden {
			out.Months[i].Revenue, out.Months[i].Expenses, out.Months[i].NetIncome = nil, nil, nil
		}
		if cashHidden {
			out.Months[i].NetCash = nil
		}
	}
	if cashHidden {
		out.Cards.Cash = nil
	}
	if !incomeHidden {
		out.Cards.NetIncomeMTD = out.Months[dashboardMonths-1].NetIncome
	}
	receivables, err := repo.Aging(ctx, c.schema, c.tenantID, c.userID, currency, asOf, false)
	if hidden, err := out.hide(sectionReceivables, err); err != nil {
		return 0, nil, err
	} else if !hidden {
		overdue := receivables.Totals.Total.Sub(receivables.Totals.Current)
		out.Cards.Receivables, out.Cards.OverdueReceivables = &receivables.Totals.Total, &overdue
	}
	payables, err := repo.Aging(ctx, c.schema, c.tenantID, c.userID, currency, asOf, true)
	if hidden, err := out.hide(sectionPayables, err); err != nil {
		return 0, nil, err
	} else if !hidden {
		out.Cards.Payables = &payables.Totals.Total
	}
	customers, err := repo.TopCustomers(ctx, c.schema, c.tenantID, c.userID, first, asOf, dashboardCustomers)
	if hidden, err := out.hide(sectionTopCustomers, err); err != nil {
		return 0, nil, err
	} else if !hidden {
		out.TopCustomers = customers
	}
	activity, err := repo.RecentActivity(ctx, c.schema, c.tenantID, c.userID, asOf, dashboardActivities)
	if hidden, err := out.hide(sectionRecentActivity, err); err != nil {
		return 0, nil, err
	} else if !hidden {
		out.RecentActivity = activity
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
