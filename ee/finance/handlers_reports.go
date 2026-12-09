package finance

import (
	"net/http"
	"strings"
	"time"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/ledgercheck"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/reportfile"
)

// --- reports ---

// balanceSheet returns the balance sheet as of a date (default: today).
//
//	GET /reports/balance-sheet?as_of_date=YYYY-MM-DD
func balanceSheet(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	asOf, err := parseAsOfDate(r)
	if err != nil {
		return 0, nil, err
	}
	bs, err := c.svc.GetBalanceSheet(r.Context(), c.schema, c.tenantID, c.userID, asOf)
	return reportResponse(c, r, "balance-sheet", asOf.Format(time.DateOnly), bs, err)
}

// incomeStatement returns the P&L for a date range.
//
//	GET /reports/income-statement?start_date=YYYY-MM-DD&end_date=YYYY-MM-DD
func incomeStatement(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	start, end, err := parseDateRange(r)
	if err != nil {
		return 0, nil, err
	}
	is, err := c.svc.GetIncomeStatement(r.Context(), c.schema, c.tenantID, c.userID, start, end)
	return reportResponse(c, r, "income-statement", reportPeriod(start, end), is, err)
}

// generalLedger returns posted journal entries for a date range, optionally filtered to one account.
//
//	GET /reports/general-ledger?start_date=YYYY-MM-DD&end_date=YYYY-MM-DD[&account_id=UUID]
func generalLedger(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	start, end, err := parseDateRange(r)
	if err != nil {
		return 0, nil, err
	}
	accountID := strings.TrimSpace(r.URL.Query().Get("account_id"))
	var entries []accounting.JournalEntry
	switch r.URL.Query().Get("format") {
	case "", "json":
		entries, err = c.svc.GetGeneralLedger(r.Context(), c.schema, c.tenantID, c.userID, start, end, accountID)
	case "table", "csv", "xlsx", "pdf":
		entries, err = accounting.NewGORMRepository(c.tx).GetGeneralLedgerForExport(r.Context(), c.schema, c.tenantID, c.userID, start, end, accountID, reportfile.MaxRows, reportfile.MaxTextBytes)
	default:
		return 0, nil, badRequest("format must be json, table, csv, pdf or xlsx")
	}
	if entries == nil {
		entries = []accounting.JournalEntry{} // non-null JSON array
	}
	return reportResponse(c, r, "general-ledger", reportPeriod(start, end), entries, err)
}

// ledgerCheck runs the sub-ledger reconciliation.
//
//	GET /ledger-checks
func ledgerChecks(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	svc := ledgercheck.NewService(c.tx)
	report, err := svc.Check(r.Context(), c.schema, c.tenantID, c.userID, c.svc)
	return http.StatusOK, report, err
}

// parseDateRange reads start_date and end_date query params. Both are required.
func parseDateRange(r *http.Request) (time.Time, time.Time, error) {
	startRaw := strings.TrimSpace(r.URL.Query().Get("start_date"))
	endRaw := strings.TrimSpace(r.URL.Query().Get("end_date"))
	if startRaw == "" {
		return time.Time{}, time.Time{}, badRequest("start_date is required")
	}
	if endRaw == "" {
		return time.Time{}, time.Time{}, badRequest("end_date is required")
	}
	start, err := time.Parse("2006-01-02", startRaw)
	if err != nil {
		return time.Time{}, time.Time{}, badRequest("start_date must be a date in YYYY-MM-DD format")
	}
	end, err := time.Parse("2006-01-02", endRaw)
	if err != nil {
		return time.Time{}, time.Time{}, badRequest("end_date must be a date in YYYY-MM-DD format")
	}
	if end.Before(start) {
		return time.Time{}, time.Time{}, badRequest("end_date must be on or after start_date")
	}
	return start, end, nil
}

type ledgerBackfillRequest struct {
	Apply bool `json:"apply"`
}

type ledgerBackfillResponse struct {
	Invoices accounting.BackfillResult `json:"invoices"`
	Payments accounting.BackfillResult `json:"payments"`
}

// @Summary Preview or apply missing historical postings (EE finance)
// @Tags Finance
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Workspace ID"
// @Param request body ledgerBackfillRequest true "Set apply to true to post"
// @Success 200 {object} map[string]interface{} "Invoice and payment counts"
// @Router /tenants/{tenantID}/modules/finance/ledger/backfill [post]
func backfillLedger(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	var req ledgerBackfillRequest
	if err := decodeBody(w, r, &req); err != nil {
		return 0, nil, err
	}
	ctx := r.Context()
	if err := c.svc.RequireSettingsPermission(ctx, c.schema, c.tenantID, c.userID); err != nil {
		return 0, nil, err
	}
	if req.Apply {
		if err := c.svc.RequireApprovePermission(ctx, c.schema, c.tenantID, c.userID); err != nil {
			return 0, nil, err
		}
	}
	settings, err := c.svc.GetSettings(ctx, c.schema, c.tenantID)
	if err != nil {
		return 0, nil, err
	}
	invoices, err := c.invoices().BackfillMissing(ctx, c.schema, c.tenantID, c.userID, settings.PeriodLockDate, req.Apply)
	if err != nil {
		return 0, nil, err
	}
	payments, err := c.payments().BackfillMissing(ctx, c.schema, c.tenantID, c.userID, settings.PeriodLockDate, req.Apply)
	return http.StatusOK, ledgerBackfillResponse{Invoices: invoices, Payments: payments}, err
}
