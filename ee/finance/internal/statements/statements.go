// Package statements parses bank statement files (CSV/generic, OFX/QFX, camt.053)
// into a normalised Row slice. No imports from internal/banking.
package statements

import (
	"encoding/csv"
	"errors"
	"fmt"
	"github.com/shopspring/decimal"
	"io"
	"strings"
	"time"
)

// Row is the normalised output of every parser.
type Row struct {
	Date                string `json:"date"`
	ValueDate           string `json:"value_date,omitempty"`
	Amount              string `json:"amount"`
	Currency            string `json:"currency,omitempty"`
	SourceAccount       string `json:"source_account,omitempty"`
	Description         string `json:"description"`
	Reference           string `json:"reference,omitempty"`
	CounterpartyName    string `json:"counterparty_name,omitempty"`
	CounterpartyAccount string `json:"counterparty_account,omitempty"`
	ExternalID          string `json:"external_id,omitempty"`
}

// Parse parses bank statement content in the given format.
// format may be "", "auto", "generic", "camt053", "ofx", or "qfx".
func Parse(content, format string) ([]Row, error) {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", "auto":
		if detectCAMT053(content) {
			return parseCAMT053(content)
		}
		if detectOFX(content) {
			return parseOFX(content)
		}
		return parseGeneric(content)
	case "generic":
		return parseGeneric(content)
	case "camt053":
		return parseCAMT053(content)
	case "ofx", "qfx":
		return parseOFX(content)
	default:
		return nil, fmt.Errorf("unsupported bank statement import format %q", format)
	}
}

// ---------------------------------------------------------------------------
// CSV helpers (shared by generic parser)
// ---------------------------------------------------------------------------

type parsedCSV struct {
	headers []string
	rows    [][]string
	index   map[string]int
}

func parseCSV(content, label string) (*parsedCSV, error) {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return nil, fmt.Errorf("%s CSV is empty", label)
	}
	r := csv.NewReader(strings.NewReader(trimmed))
	r.Comma = detectDelimiter(trimmed)
	r.TrimLeadingSpace = true
	r.FieldsPerRecord = -1

	headers, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("read %s CSV header: %w", label, err)
	}
	index := buildIndex(headers)

	var rows [][]string
	for rowNum := 2; ; rowNum++ {
		record, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read %s CSV row %d: %w", label, rowNum, err)
		}
		if isEmptyRecord(record) {
			continue
		}
		rows = append(rows, record)
	}
	return &parsedCSV{headers: headers, rows: rows, index: index}, nil
}

func detectDelimiter(content string) rune {
	header := content
	if idx := strings.IndexAny(content, "\r\n"); idx >= 0 {
		header = content[:idx]
	}
	best, bestCount := ',', strings.Count(header, ",")
	for _, d := range []rune{';', '\t'} {
		if n := strings.Count(header, string(d)); n > bestCount {
			best, bestCount = d, n
		}
	}
	return best
}

func buildIndex(headers []string) map[string]int {
	idx := make(map[string]int, len(headers))
	for i, h := range headers {
		idx[normalizeHeader(h)] = i
	}
	return idx
}

// normalizeHeader is richer than the legacy importcsv version: it also strips
// apostrophe-family characters, brackets, and collapses repeated separators.
func normalizeHeader(h string) string {
	key := strings.ToLower(strings.TrimSpace(h))
	for _, pair := range [][2]string{
		{"'", ""}, {"\u2019", ""}, {"`", ""}, {"\u00b4", ""},
		{"(", ""}, {")", ""},
		{"/", "_"}, {"-", "_"}, {" ", "_"}, {".", ""},
	} {
		key = strings.ReplaceAll(key, pair[0], pair[1])
	}
	for strings.Contains(key, "__") {
		key = strings.ReplaceAll(key, "__", "_")
	}
	return strings.Trim(key, "_")
}

func field(record []string, index map[string]int, names ...string) string {
	for _, name := range names {
		if i, ok := index[normalizeHeader(name)]; ok && i < len(record) {
			if v := strings.TrimSpace(record[i]); v != "" {
				return v
			}
		}
	}
	return ""
}

func hasAnyHeader(index map[string]int, names ...string) bool {
	for _, name := range names {
		if _, ok := index[normalizeHeader(name)]; ok {
			return true
		}
	}
	return false
}

func isEmptyRecord(record []string) bool {
	for _, f := range record {
		if strings.TrimSpace(f) != "" {
			return false
		}
	}
	return true
}

// ---------------------------------------------------------------------------
// Generic CSV parser (Linchpin layout + Canadian bank exports)
// ---------------------------------------------------------------------------

func parseGeneric(content string) ([]Row, error) {
	parsed, err := parseCSV(content, "bank transaction")
	if err != nil {
		return nil, err
	}
	var rows []Row
	for i, record := range parsed.rows {
		x := parsed.index
		date := field(record, x, "date", "transaction_date")
		amount, currency := genericAmount(record, x)
		// RBC splits the description over "Description 1" and "Description 2".
		description := strings.TrimSpace(field(record, x, "description", "description_1", "details", "payee") + " " + field(record, x, "description_2"))
		if date == "" || amount == "" || description == "" {
			return nil, fmt.Errorf("bank transaction CSV row %d requires date, amount, and description", i+2)
		}
		rows = append(rows, Row{
			Date:                date,
			ValueDate:           field(record, x, "value_date"),
			Amount:              amount,
			Currency:            firstNonEmpty(field(record, x, "currency"), currency),
			SourceAccount:       field(record, x, "source_account", "client_account", "account_number", "bank_account"),
			Description:         description,
			Reference:           field(record, x, "reference", "payment_reference"),
			CounterpartyName:    field(record, x, "counterparty_name", "counterparty", "name"),
			CounterpartyAccount: field(record, x, "counterparty_account", "counterparty_iban", "iban"),
			ExternalID:          field(record, x, "external_id", "id"),
		})
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("bank transaction CSV contains no transactions")
	}
	return rows, nil
}

// genericAmount returns a signed amount (out = negative). It reads a signed
// "amount" column (also RBC "CAD$"/"USD$", Scotiabank "Amount"), else separate
// withdrawal/debit and deposit/credit columns (TD, BMO, CIBC). The second
// result is the implied currency for RBC's USD$ column.
func genericAmount(record []string, x map[string]int) (string, string) {
	if v := field(record, x, "amount", "sum", "cad$"); v != "" {
		return v, ""
	}
	if v := field(record, x, "usd$"); v != "" {
		return v, "USD"
	}
	// Some banks fill the unused side with 0.00; only a non-zero withdrawal counts.
	if v := field(record, x, "withdrawals", "debit", "debits"); v != "" {
		if d, err := decimal.NewFromString(strings.ReplaceAll(v, ",", "")); err != nil || !d.IsZero() {
			return "-" + strings.TrimPrefix(v, "-"), ""
		}
	}
	return field(record, x, "deposits", "credit", "credits"), ""
}

// ---------------------------------------------------------------------------
// Date parsing (shared by OFX and camt.053)
// ---------------------------------------------------------------------------

func parseDate(dateStr string) (time.Time, error) {
	dateStr = strings.TrimSpace(dateStr)
	for _, layout := range []string{
		"2006-01-02", "02.01.2006", "01/02/2006", "02/01/2006",
		"2006/01/02", "02-01-2006", "01-02-2006", time.RFC3339,
	} {
		if t, err := time.Parse(layout, dateStr); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unable to parse date: %s", dateStr)
}
