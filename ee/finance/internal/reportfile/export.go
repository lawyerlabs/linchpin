package reportfile

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"fmt"
	"mime"
	"regexp"
	"strings"
	"unicode"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/pdf"
)

// Limit the rendered rows and their text before building workbook, PDF or CSV buffers.
const (
	MaxRows      = 5000
	MaxTextBytes = 2 << 20
	maxCellBytes = 8 << 10
)

func (t Table) CheckSize() error {
	if len(t.Rows) > MaxRows {
		return accounting.ErrReportSize
	}
	total := 0
	for _, row := range t.Rows {
		for _, value := range row {
			total += len(value)
			if total > MaxTextBytes || len(value) > maxCellBytes {
				return accounting.ErrReportSize
			}
		}
	}
	return nil
}

func (t Table) Encode(format string) ([]byte, string, error) {
	if err := t.CheckSize(); err != nil {
		return nil, "", err
	}
	switch format {
	case "csv":
		body, err := t.csv()
		return body, mime.FormatMediaType("text/csv", map[string]string{"charset": "utf-8"}), err
	case "pdf":
		body, err := pdf.GenerateReportPDF(t.Title, t.periodLabel(), t.Columns, t.Rows, t.moneyFrom)
		return body, "application/pdf", err
	case "xlsx":
		body, err := t.xlsx()
		return body, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", err
	default:
		return nil, "", fmt.Errorf("unsupported report format %q", format)
	}
}

func (t Table) periodLabel() string {
	return t.Period + " | " + t.Currency
}

// tabularRows adds context to downloads while keeping their column order and values in sync.
func (t Table) tabularRows() [][]string {
	context := make([]string, len(t.Columns))
	context[0] = t.Title + " | " + t.periodLabel()
	return append([][]string{context, t.Columns}, t.Rows...)
}

func (t Table) csv() ([]byte, error) {
	var out bytes.Buffer
	writer := csv.NewWriter(&out)
	for rowIndex, row := range t.tabularRows() {
		safe := make([]string, len(row))
		for col, text := range row {
			safe[col] = text
			if rowIndex < 2 || col < t.moneyFrom {
				safe[col] = csvText(text)
			}
		}
		if err := writer.Write(safe); err != nil {
			return nil, err
		}
	}
	writer.Flush()
	return out.Bytes(), writer.Error()
}

func csvText(text string) string {
	trimmed := strings.TrimLeftFunc(text, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || r == '\uFEFF'
	})
	if trimmed != "" && strings.ContainsRune("=+-@", rune(trimmed[0])) {
		return "'" + text
	}
	return text
}

const sheetNS = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
const officeRelNS = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
const packageRelNS = "http://schemas.openxmlformats.org/package/2006/relationships"

var xlsxAmount = regexp.MustCompile(`^-?\d{1,13}\.\d{2}$`)

func (t Table) xlsx() ([]byte, error) {
	var worksheet bytes.Buffer
	fmt.Fprintf(&worksheet, `<worksheet xmlns="%s"><sheetData>`, sheetNS)
	for rowIndex, row := range t.tabularRows() {
		worksheet.WriteString("<row>")
		for col, value := range row {
			// Excel rounds after 15 significant digits. Keep larger values as exact strings.
			if rowIndex >= 2 && col >= t.moneyFrom && xlsxAmount.MatchString(value) {
				fmt.Fprintf(&worksheet, "<c><v>%s</v></c>", value)
			} else {
				worksheet.WriteString(`<c t="inlineStr"><is><t xml:space="preserve">`)
				if err := xml.EscapeText(&worksheet, []byte(value)); err != nil {
					return nil, err
				}
				worksheet.WriteString("</t></is></c>")
			}
		}
		worksheet.WriteString("</row>")
	}
	worksheet.WriteString("</sheetData></worksheet>")

	parts := []struct{ name, content string }{
		{"[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`},
		{"_rels/.rels", `<Relationships xmlns="` + packageRelNS + `"><Relationship Id="rId1" Type="` + officeRelNS + `/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"xl/workbook.xml", `<workbook xmlns="` + sheetNS + `" xmlns:r="` + officeRelNS + `"><sheets><sheet name="Report" sheetId="1" r:id="rId1"/></sheets></workbook>`},
		{"xl/_rels/workbook.xml.rels", `<Relationships xmlns="` + packageRelNS + `"><Relationship Id="rId1" Type="` + officeRelNS + `/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`},
		{"xl/worksheets/sheet1.xml", worksheet.String()},
	}
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for _, part := range parts {
		entry, err := w.Create(part.name)
		if err != nil {
			return nil, err
		}
		if _, err := entry.Write([]byte(part.content)); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
