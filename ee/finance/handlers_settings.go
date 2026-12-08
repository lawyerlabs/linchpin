package finance

import (
	"net/http"
	"strings"
)

// The domain enforces manage_settings on every write; handlers only parse and delegate.

func getSettings(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	settings, err := c.svc.GetSettings(r.Context(), c.schema, c.tenantID)
	return http.StatusOK, settings, err
}

func getDefaultCurrency(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	currency, err := c.svc.GetDefaultCurrency(r.Context(), c.schema, c.tenantID)
	return http.StatusOK, map[string]string{"default_currency": currency}, err
}

func updateDefaultCurrency(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	var body struct {
		DefaultCurrency string `json:"default_currency"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		return 0, nil, err
	}
	settings, err := c.svc.UpdateDefaultCurrency(r.Context(), c.schema, c.tenantID, c.userID, body.DefaultCurrency)
	return http.StatusOK, settings, err
}

func listPeriodCloses(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	closes, err := c.svc.ListPeriodCloses(r.Context(), c.schema, c.tenantID)
	return http.StatusOK, closes, err
}

// periodBody carries the UI's YYYY-MM-DD lock date. Empty means no lock date.
type periodBody struct {
	LockDate string `json:"lock_date"`
	Note     string `json:"note"`
}

func closePeriod(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	var body periodBody
	if err := decodeBody(w, r, &body); err != nil {
		return 0, nil, err
	}
	lockDate, err := parseDate("lock_date", body.LockDate)
	if err != nil {
		return 0, nil, err
	}
	if lockDate == nil {
		return 0, nil, badRequest("lock_date is required")
	}
	settings, err := c.svc.ClosePeriod(r.Context(), c.schema, c.tenantID, c.userID, *lockDate, body.Note)
	return http.StatusOK, settings, err
}

func reopenPeriod(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	var body periodBody
	if err := decodeBody(w, r, &body); err != nil {
		return 0, nil, err
	}
	lockDate, err := parseDate("lock_date", strings.TrimSpace(body.LockDate))
	if err != nil {
		return 0, nil, err
	}
	settings, err := c.svc.ReopenPeriod(r.Context(), c.schema, c.tenantID, c.userID, lockDate, body.Note)
	return http.StatusOK, settings, err
}
