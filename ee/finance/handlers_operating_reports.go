package finance

import (
	"net/http"
	"time"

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
