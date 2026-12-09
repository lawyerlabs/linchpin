package finance

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
)

func agedReceivables(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	return agedReport(c, r, false)
}

func agedPayables(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	return agedReport(c, r, true)
}

func agedReport(c *call, r *http.Request, payables bool) (int, any, error) {
	asOf, err := parseAsOfDate(r)
	if err != nil {
		return 0, nil, err
	}
	currency, err := reportCurrency(c, r)
	if err != nil {
		return 0, nil, err
	}
	repo := accounting.NewGORMRepository(c.tx)
	report, err := repo.Aging(r.Context(), c.schema, c.tenantID, c.userID, currency, asOf, payables)
	name := "aged-receivables"
	if payables {
		name = "aged-payables"
	}
	return reportResponse(c, r, name, asOf.Format(time.DateOnly), report, err)
}

func cashFlow(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	start, end, err := parseDateRange(r)
	if err != nil {
		return 0, nil, err
	}
	currency, err := reportCurrency(c, r)
	if err != nil {
		return 0, nil, err
	}
	repo := accounting.NewGORMRepository(c.tx)
	report, err := repo.CashFlow(r.Context(), c.schema, c.tenantID, c.userID, currency, start, end)
	return reportResponse(c, r, "cash-flow", reportPeriod(start, end), report, err)
}

func contactStatement(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	contactID, err := parseUUID("contactID", chi.URLParam(r, "contactID"))
	if err != nil {
		return 0, nil, err
	}
	start, end, err := parseDateRange(r)
	if err != nil {
		return 0, nil, err
	}
	currency, err := reportCurrency(c, r)
	if err != nil {
		return 0, nil, err
	}
	repo := accounting.NewGORMRepository(c.tx)
	statement, err := repo.ContactStatement(r.Context(), c.schema, c.tenantID, c.userID, currency, contactID, start, end)
	return reportResponse(c, r, "contact-statement", reportPeriod(start, end), statement, err)
}

func balanceConfirmation(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	contactID, err := parseUUID("contactID", chi.URLParam(r, "contactID"))
	if err != nil {
		return 0, nil, err
	}
	asOf, err := parseAsOfDate(r)
	if err != nil {
		return 0, nil, err
	}
	currency, err := reportCurrency(c, r)
	if err != nil {
		return 0, nil, err
	}
	repo := accounting.NewGORMRepository(c.tx)
	confirmation, err := repo.BalanceConfirmation(r.Context(), c.schema, c.tenantID, c.userID, currency, contactID, asOf)
	return reportResponse(c, r, "balance-confirmation", asOf.Format(time.DateOnly), confirmation, err)
}

func contactBalances(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	asOf, err := parseAsOfDate(r)
	if err != nil {
		return 0, nil, err
	}
	currency, err := reportCurrency(c, r)
	if err != nil {
		return 0, nil, err
	}
	repo := accounting.NewGORMRepository(c.tx)
	report, err := repo.ContactBalances(r.Context(), c.schema, c.tenantID, c.userID, currency, asOf)
	return reportResponse(c, r, "contact-balances", asOf.Format(time.DateOnly), report, err)
}

func reportCurrency(c *call, r *http.Request) (string, error) {
	settings, err := c.svc.GetSettings(r.Context(), c.schema, c.tenantID)
	if err != nil {
		return "", err
	}
	return settings.DefaultCurrency, nil
}

func reportPeriod(start, end time.Time) string {
	return start.Format(time.DateOnly) + " to " + end.Format(time.DateOnly)
}

// cashForecast projects 13 weeks of cash from as_of_date, or today in the firm's timezone.
//
//	GET /reports/cash-forecast[?as_of_date=YYYY-MM-DD]
func cashForecast(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	asOf, err := dashboardCutoff(c, r)
	if err != nil {
		return 0, nil, err
	}
	currency, err := reportCurrency(c, r)
	if err != nil {
		return 0, nil, err
	}
	repo := accounting.NewGORMRepository(c.tx)
	report, err := repo.CashForecast(r.Context(), c.schema, c.tenantID, c.userID, currency, asOf)
	return reportResponse(c, r, "cash-forecast", asOf.Format(time.DateOnly), report, err)
}
