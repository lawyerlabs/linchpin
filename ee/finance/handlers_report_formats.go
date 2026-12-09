package finance

import (
	"net/http"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/reportfile"
)

type reportFile struct {
	name, mime string
	content    []byte
}

func (f reportFile) write(w http.ResponseWriter) {
	w.Header().Set("Content-Type", f.mime)
	w.Header().Set("Content-Disposition", `attachment; filename="`+f.name+`"`)
	w.Header().Set("Cache-Control", "private, no-store")
	_, _ = w.Write(f.content)
}

func reportResponse(c *call, r *http.Request, name, period string, result any, err error) (int, any, error) {
	if err != nil {
		return 0, nil, err
	}
	format, err := reportFormat(r)
	if err != nil || format == "json" {
		return http.StatusOK, result, err
	}
	var currency string
	switch report := result.(type) {
	case accounting.AgingReport:
		currency = report.Currency
	case accounting.CashFlowReport:
		currency = report.Currency
	case accounting.CashForecast:
		currency = report.Currency
	case accounting.ContactStatement:
		currency = report.Currency
	case accounting.BalanceConfirmation:
		currency = report.Currency
	case accounting.ContactBalancesReport:
		currency = report.Currency
	default:
		currency, err = reportCurrency(c, r)
		if err != nil {
			return 0, nil, err
		}
	}
	if entries, ok := result.([]accounting.JournalEntry); ok && len(entries) > 0 {
		accounts, err := c.svc.ListAccounts(r.Context(), c.schema, c.tenantID, false)
		if err != nil {
			return 0, nil, err
		}
		byID := make(map[string]*accounting.Account, len(accounts))
		for i := range accounts {
			byID[accounts[i].ID] = &accounts[i]
		}
		for i := range entries {
			for j := range entries[i].Lines {
				line := &entries[i].Lines[j]
				line.Account = byID[line.AccountID]
			}
		}
	}
	return encodeReport(format, name, reportfile.ReportTable(name, period, currency, result))
}

// reportFormat reads ?format=, defaulting to json.
func reportFormat(r *http.Request) (string, error) {
	switch format := r.URL.Query().Get("format"); format {
	case "", "json":
		return "json", nil
	case "table", "csv", "pdf", "xlsx":
		return format, nil
	}
	return "", badRequest("format must be json, table, csv, pdf or xlsx")
}

// encodeReport returns the table itself or a download of it.
func encodeReport(format, name string, table reportfile.Table) (int, any, error) {
	if format == "table" {
		if err := table.CheckSize(); err != nil {
			return 0, nil, err
		}
		return http.StatusOK, table, nil
	}
	content, mime, err := table.Encode(format)
	return http.StatusOK, reportFile{name: name + "." + format, mime: mime, content: content}, err
}
