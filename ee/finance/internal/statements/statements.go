// Package statements parses bank statement files (CSV/generic, OFX/QFX, camt.053)
// into a normalised Row slice. No imports from internal/banking.
package statements

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// MaxSize bounds an uploaded statement; parsers hold the whole document in memory.
const MaxSize = 10 << 20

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
	if len(content) > MaxSize {
		return nil, fmt.Errorf("bank statement exceeds %d MB", MaxSize>>20)
	}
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
	x := parsed.index
	var dates []string
	for _, record := range parsed.rows {
		dates = append(dates, field(record, x, "date", "transaction_date"), field(record, x, "value_date"))
	}
	dayFirst, err := slashOrder(dates)
	if err != nil {
		return nil, err
	}
	var rows []Row
	for i, record := range parsed.rows {
		date, err := csvDate(field(record, x, "date", "transaction_date"), dayFirst)
		if err != nil {
			return nil, fmt.Errorf("bank transaction CSV row %d: %w", i+2, err)
		}
		valueDate, err := csvDate(field(record, x, "value_date"), dayFirst)
		if err != nil {
			return nil, fmt.Errorf("bank transaction CSV row %d: %w", i+2, err)
		}
		amount, currency, err := genericAmount(record, x)
		if err != nil {
			return nil, fmt.Errorf("bank transaction CSV row %d: %w", i+2, err)
		}
		// RBC splits the description over "Description 1" and "Description 2".
		description := strings.TrimSpace(field(record, x, "description", "description_1", "details", "payee") + " " + field(record, x, "description_2"))
		if date == "" || amount == "" || description == "" {
			return nil, fmt.Errorf("bank transaction CSV row %d requires date, amount, and description", i+2)
		}
		rows = append(rows, Row{
			Date:                date,
			ValueDate:           valueDate,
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
func genericAmount(record []string, x map[string]int) (string, string, error) {
	if v := field(record, x, "amount", "sum", "cad$"); v != "" {
		d, err := csvAmount(v)
		return d, "", err
	}
	if v := field(record, x, "usd$"); v != "" {
		d, err := csvAmount(v)
		return d, "USD", err
	}
	// Some banks fill the unused side with 0.00; only a non-zero withdrawal counts.
	if v := field(record, x, "withdrawals", "debit", "debits"); v != "" {
		d, err := csvAmount(v)
		if err != nil {
			return "", "", err
		}
		if out, _ := decimal.NewFromString(d); !out.IsZero() {
			return "-" + strings.TrimPrefix(d, "-"), "", nil
		}
	}
	if v := field(record, x, "deposits", "credit", "credits"); v != "" {
		d, err := csvAmount(v)
		return d, "", err
	}
	return "", "", nil
}

// csvAmount accepts "1,234.56", "$12.00" and "(12.00)" and returns a plain decimal string.
func csvAmount(v string) (string, error) {
	s := strings.NewReplacer(",", "", "$", "", " ", "").Replace(strings.TrimSpace(v))
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		s = "-" + s[1:len(s)-1]
	}
	if _, err := decimal.NewFromString(s); err != nil {
		return "", fmt.Errorf("invalid amount %q", v)
	}
	return s, nil
}

var slashDate = regexp.MustCompile(`^(\d{1,2})[/-](\d{1,2})[/-](\d{4})$`)

// slashOrder decides, once per file, whether nn/nn/yyyy dates are day-first. A part above 12
// settles it; a file whose every date is ambiguous is read month-first, the layout RBC, TD,
// BMO, CIBC and Scotiabank exports use.
func slashOrder(dates []string) (bool, error) {
	dayFirst, monthFirst := false, false
	for _, d := range dates {
		m := slashDate.FindStringSubmatch(strings.TrimSpace(d))
		if m == nil {
			continue
		}
		a, _ := strconv.Atoi(m[1])
		b, _ := strconv.Atoi(m[2])
		dayFirst = dayFirst || a > 12
		monthFirst = monthFirst || b > 12
	}
	if dayFirst && monthFirst {
		return false, errors.New("bank transaction CSV mixes day-first and month-first dates")
	}
	return dayFirst, nil
}

// csvDate normalises a CSV date to YYYY-MM-DD.
func csvDate(v string, dayFirst bool) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	if m := slashDate.FindStringSubmatch(v); m != nil {
		month, day := m[1], m[2]
		if dayFirst {
			month, day = day, month
		}
		t, err := time.Parse("1/2/2006", month+"/"+day+"/"+m[3])
		if err != nil {
			return "", fmt.Errorf("invalid date %q", v)
		}
		return t.Format("2006-01-02"), nil
	}
	t, err := parseDate(v)
	if err != nil {
		return "", err
	}
	return t.Format("2006-01-02"), nil
}

// ---------------------------------------------------------------------------
// Date parsing (shared by OFX and camt.053)
// ---------------------------------------------------------------------------

func parseDate(dateStr string) (time.Time, error) {
	dateStr = strings.TrimSpace(dateStr)
	for _, layout := range []string{
		"2006-01-02", "02.01.2006", "2006/01/02", time.RFC3339,
	} {
		if t, err := time.Parse(layout, dateStr); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unable to parse date: %s", dateStr)
}
