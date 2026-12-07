// Package pdf generates invoice PDFs for the ee finance module.
package pdf

import (
	"fmt"
	"strings"

	"github.com/johnfercher/maroto/v2"
	"github.com/johnfercher/maroto/v2/pkg/components/col"
	"github.com/johnfercher/maroto/v2/pkg/components/line"
	"github.com/johnfercher/maroto/v2/pkg/components/text"
	"github.com/johnfercher/maroto/v2/pkg/config"
	"github.com/johnfercher/maroto/v2/pkg/consts/align"
	"github.com/johnfercher/maroto/v2/pkg/consts/border"
	"github.com/johnfercher/maroto/v2/pkg/consts/fontstyle"
	"github.com/johnfercher/maroto/v2/pkg/core"
	"github.com/johnfercher/maroto/v2/pkg/props"
	"github.com/shopspring/decimal"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/invoicing"
	"github.com/lawyerlabs/linchpin/internal/contacts"
)

// PDFSettings holds PDF-specific configuration for a tenant.
type PDFSettings struct {
	PrimaryColor string `json:"primary_color"`
	FooterText   string `json:"footer_text"`
	BankDetails  string `json:"bank_details"`
	InvoiceTerms string `json:"invoice_terms"`
}

// DefaultPDFSettings returns default PDF settings.
func DefaultPDFSettings() PDFSettings {
	return PDFSettings{
		PrimaryColor: "#1a3a5c",
		FooterText:   "Thank you for your business",
		BankDetails:  "",
		InvoiceTerms: "Payment due within 14 days of invoice date.",
	}
}

// FirmInfo carries the tenant's firm details needed for the PDF header.
type FirmInfo struct {
	Name      string
	Address   string
	Email     string
	Phone     string
	VATNumber string
	RegCode   string
}

// var hook lets tests stub out maroto generation.
var generateMarotoPDF = func(m core.Maroto) (core.Document, error) {
	return m.Generate()
}

func newMarotoDocument() (core.Maroto, error) {
	customFonts, err := loadNewsreaderFonts()
	if err != nil {
		return nil, fmt.Errorf("failed to load Newsreader fonts: %w", err)
	}
	cfg := config.NewBuilder().
		WithPageNumber(props.PageNumber{
			Pattern: "Page {current} of {total}",
			Place:   props.RightBottom,
			Size:    8,
		}).
		WithLeftMargin(15).
		WithTopMargin(15).
		WithRightMargin(15).
		WithCustomFonts(customFonts).
		Build()
	return maroto.New(cfg), nil
}

// GenerateInvoicePDF produces a PDF byte slice for the given invoice.
// The caller is responsible for fetching firm, contact, and settings from the DB.
func GenerateInvoicePDF(inv *invoicing.Invoice, firm FirmInfo, contact *contacts.Contact, settings PDFSettings) ([]byte, error) {
	m, err := newMarotoDocument()
	if err != nil {
		return nil, err
	}
	addHeader(m, firm)
	addInvoiceTitle(m, inv)
	addBillTo(m, contact)
	addLineItems(m, inv)
	addTotals(m, inv)
	addFooter(m, inv, settings)

	doc, err := generateMarotoPDF(m)
	if err != nil {
		return nil, fmt.Errorf("failed to generate PDF: %w", err)
	}
	return doc.GetBytes(), nil
}

func addHeader(m core.Maroto, firm FirmInfo) {
	m.AddRow(20,
		col.New(8).Add(
			text.New(firm.Name, props.Text{
				Family: fontFamilyNewsreader,
				Style:  fontstyle.Normal,
				Size:   16,
				Align:  align.Left,
				Color:  &colorNearBlack,
			}),
		),
	)
	var details []string
	if firm.Address != "" {
		details = append(details, firm.Address)
	}
	if firm.Email != "" {
		details = append(details, firm.Email)
	}
	if firm.Phone != "" {
		details = append(details, firm.Phone)
	}
	if firm.VATNumber != "" {
		details = append(details, fmt.Sprintf("GST/HST No.: %s", firm.VATNumber))
	}
	if firm.RegCode != "" {
		details = append(details, fmt.Sprintf("Reg: %s", firm.RegCode))
	}
	for _, d := range details {
		m.AddRow(5,
			col.New(8).Add(text.New(d, props.Text{Size: 9, Align: align.Left})),
		)
	}
	m.AddRow(5)
	m.AddRow(1,
		col.New(12).Add(line.New(props.Line{Thickness: 0.5})),
	)
	m.AddRow(5)
}

func addInvoiceTitle(m core.Maroto, inv *invoicing.Invoice) {
	var title string
	switch inv.InvoiceType {
	case invoicing.InvoiceTypeCreditNote:
		title = "CREDIT NOTE"
	case invoicing.InvoiceTypePurchaseCreditNote:
		title = "SUPPLIER CREDIT NOTE"
	case invoicing.InvoiceTypePurchase:
		title = "PURCHASE INVOICE"
	default:
		title = "INVOICE"
	}
	m.AddRow(12,
		col.New(7).Add(text.New(title, props.Text{
			Family: fontFamilyNewsreader,
			Style:  fontstyle.Bold,
			Size:   20,
			Align:  align.Left,
			Color:  &colorNavy,
		})),
		col.New(5).Add(text.New(fmt.Sprintf("No. %s", inv.InvoiceNumber), props.Text{
			Size:  14,
			Style: fontstyle.Bold,
			Align: align.Right,
		})),
	)
	m.AddRow(6,
		col.New(6).Add(text.New(fmt.Sprintf("Issue Date: %s", inv.IssueDate.Format("2006-01-02")), props.Text{Size: 9, Align: align.Left})),
		col.New(6).Add(text.New(fmt.Sprintf("Status: %s", string(inv.Status)), props.Text{Size: 9, Align: align.Right})),
	)
	m.AddRow(6,
		col.New(6).Add(text.New(fmt.Sprintf("Due Date: %s", inv.DueDate.Format("2006-01-02")), props.Text{Size: 9, Align: align.Left})),
	)
	if inv.Reference != "" {
		m.AddRow(6,
			col.New(6).Add(text.New(fmt.Sprintf("Reference: %s", inv.Reference), props.Text{Size: 9, Align: align.Left})),
		)
	}
	m.AddRow(8)
}

func addBillTo(m core.Maroto, c *contacts.Contact) {
	m.AddRow(6,
		col.New(12).Add(text.New("Bill To:", props.Text{Size: 10, Style: fontstyle.Bold, Align: align.Left})),
	)
	if c != nil {
		m.AddRow(5,
			col.New(12).Add(text.New(c.Name, props.Text{Size: 10, Style: fontstyle.Bold, Align: align.Left})),
		)
		if c.AddressLine1 != "" {
			m.AddRow(5, col.New(12).Add(text.New(c.AddressLine1, props.Text{Size: 9, Align: align.Left})))
		}
		if c.AddressLine2 != "" {
			m.AddRow(5, col.New(12).Add(text.New(c.AddressLine2, props.Text{Size: 9, Align: align.Left})))
		}
		cityLine := strings.Join(filterEmpty(c.City, c.PostalCode, c.CountryCode), ", ")
		if cityLine != "" {
			m.AddRow(5, col.New(12).Add(text.New(cityLine, props.Text{Size: 9, Align: align.Left})))
		}
		if c.Email != "" {
			m.AddRow(5, col.New(12).Add(text.New(c.Email, props.Text{Size: 9, Align: align.Left})))
		}
	}
	m.AddRow(8)
}

func addLineItems(m core.Maroto, inv *invoicing.Invoice) {
	headerStyle := props.Text{Size: 9, Style: fontstyle.Bold, Align: align.Left}
	headerStyleRight := props.Text{Size: 9, Style: fontstyle.Bold, Align: align.Right}
	m.AddRow(7,
		col.New(1).Add(text.New("#", headerStyle)),
		col.New(4).Add(text.New("Description", headerStyle)),
		col.New(1).Add(text.New("Qty", headerStyleRight)),
		col.New(2).Add(text.New("Unit Price", headerStyleRight)),
		col.New(1).Add(text.New("Tax %", headerStyleRight)),
		col.New(1).Add(text.New("Discount", headerStyleRight)),
		col.New(2).Add(text.New("Total", headerStyleRight)),
	).WithStyle(&props.Cell{
		BackgroundColor: &props.Color{Red: 240, Green: 240, Blue: 240},
		BorderType:      border.Bottom,
		BorderThickness: 0.5,
	})
	for _, l := range inv.Lines {
		cellStyle := props.Text{Size: 9, Align: align.Left}
		cellStyleRight := props.Text{Size: 9, Align: align.Right}
		m.AddRow(6,
			col.New(1).Add(text.New(fmt.Sprintf("%d", l.LineNumber), cellStyle)),
			col.New(4).Add(text.New(truncateText(l.Description, 50), cellStyle)),
			col.New(1).Add(text.New(formatDecimal(l.Quantity, 2), cellStyleRight)),
			col.New(2).Add(text.New(formatMoney(l.UnitPrice, inv.Currency), cellStyleRight)),
			col.New(1).Add(text.New(l.TaxRate.String()+"%", cellStyleRight)),
			col.New(1).Add(text.New(formatDiscount(l.DiscountPercent), cellStyleRight)),
			col.New(2).Add(text.New(formatMoney(l.LineTotal, inv.Currency), cellStyleRight)),
		).WithStyle(&props.Cell{BorderType: border.Bottom, BorderThickness: 0.2})
	}
	m.AddRow(5)
}

func addTotals(m core.Maroto, inv *invoicing.Invoice) {
	totalStyle := props.Text{Size: 10, Align: align.Right}
	totalBoldStyle := props.Text{Size: 11, Style: fontstyle.Bold, Align: align.Right}
	labelStyle := props.Text{Size: 10, Align: align.Left}
	labelBoldStyle := props.Text{Size: 11, Style: fontstyle.Bold, Align: align.Left}

	m.AddRow(6, col.New(8), col.New(2).Add(text.New("Subtotal:", labelStyle)), col.New(2).Add(text.New(formatMoney(inv.Subtotal, inv.Currency), totalStyle)))
	m.AddRow(6, col.New(8), col.New(2).Add(text.New("Tax:", labelStyle)), col.New(2).Add(text.New(formatMoney(inv.TaxAmount, inv.Currency), totalStyle)))
	m.AddRow(1, col.New(8), col.New(4).Add(line.New(props.Line{Thickness: 0.5})))
	m.AddRow(8, col.New(8), col.New(2).Add(text.New("TOTAL:", labelBoldStyle)), col.New(2).Add(text.New(formatMoney(inv.Total, inv.Currency), totalBoldStyle)))

	if inv.AmountPaid.GreaterThan(decimal.Zero) {
		amountDue := inv.Total.Sub(inv.AmountPaid)
		m.AddRow(6, col.New(8), col.New(2).Add(text.New("Paid:", labelStyle)), col.New(2).Add(text.New(formatMoney(inv.AmountPaid, inv.Currency), totalStyle)))
		m.AddRow(6, col.New(8), col.New(2).Add(text.New("Amount Due:", labelBoldStyle)), col.New(2).Add(text.New(formatMoney(amountDue, inv.Currency), totalBoldStyle)))
	}
	m.AddRow(10)
}

func addFooter(m core.Maroto, inv *invoicing.Invoice, settings PDFSettings) {
	if settings.BankDetails != "" {
		m.AddRow(6, col.New(12).Add(text.New("Payment Details:", props.Text{Size: 10, Style: fontstyle.Bold, Align: align.Left})))
		for _, l := range strings.Split(settings.BankDetails, "\n") {
			m.AddRow(5, col.New(12).Add(text.New(l, props.Text{Size: 9, Align: align.Left})))
		}
		m.AddRow(5)
	}
	if settings.InvoiceTerms != "" {
		m.AddRow(6, col.New(12).Add(text.New("Terms & Conditions:", props.Text{Size: 10, Style: fontstyle.Bold, Align: align.Left})))
		m.AddRow(5, col.New(12).Add(text.New(settings.InvoiceTerms, props.Text{Size: 8, Align: align.Left})))
		m.AddRow(5)
	}
	if inv.Notes != "" {
		m.AddRow(6, col.New(12).Add(text.New("Notes:", props.Text{Size: 10, Style: fontstyle.Bold, Align: align.Left})))
		m.AddRow(5, col.New(12).Add(text.New(inv.Notes, props.Text{Size: 9, Align: align.Left})))
		m.AddRow(5)
	}
	if settings.FooterText != "" {
		m.AddRow(10)
		m.AddRow(6, col.New(12).Add(text.New(settings.FooterText, props.Text{Size: 10, Style: fontstyle.Italic, Align: align.Center})))
	}
}

func formatMoney(amount decimal.Decimal, currency string) string {
	return fmt.Sprintf("%s %s", currency, amount.StringFixed(2))
}

func formatDecimal(d decimal.Decimal, precision int32) string {
	return d.StringFixed(precision)
}

func formatDiscount(d decimal.Decimal) string {
	if d.IsZero() {
		return "-"
	}
	return d.String() + "%"
}

func truncateText(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen-3]) + "..."
}

// filterEmpty returns non-empty strings from parts.
func filterEmpty(parts ...string) []string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
