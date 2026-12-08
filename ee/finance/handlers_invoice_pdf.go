package finance

import (
	"fmt"
	"net/http"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/pdf"
	"github.com/lawyerlabs/linchpin/internal/contacts"
)

func getInvoicePDF(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "invoiceID")
	if err != nil {
		return 0, nil, err
	}
	inv, err := c.invoices().Get(r.Context(), c.schema, c.tenantID, c.userID, id)
	if err != nil {
		return 0, nil, err
	}

	firm, settings, err := loadFirmForPDF(c)
	if err != nil {
		return 0, nil, err
	}

	contact, err := contacts.NewGORMRepository(c.tx).GetByID(r.Context(), c.schema, c.tenantID, inv.ContactID)
	if err != nil {
		return 0, nil, err
	}

	data, err := pdf.GenerateInvoicePDF(inv, firm, contact, settings)
	if err != nil {
		return 0, nil, fmt.Errorf("generate invoice pdf: %w", err)
	}

	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s.pdf"`, inv.InvoiceNumber))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
	// Return status=0 to signal the response is already written; writeJSON must skip.
	return 0, nil, nil
}

// loadFirmForPDF reads the tenant's name, address fields, and PDF-specific settings
// directly from public.tenants (JSONB) so the pdf package stays free of DB imports.
func loadFirmForPDF(c *call) (pdf.FirmInfo, pdf.PDFSettings, error) {
	var row struct {
		Name         string `gorm:"column:name"`
		Address      string `gorm:"column:address"`
		Email        string `gorm:"column:email"`
		Phone        string `gorm:"column:phone"`
		RegCode      string `gorm:"column:reg_code"`
		VATNumber    string `gorm:"column:vat_number"`
		PDFColor     string `gorm:"column:pdf_primary_color"`
		PDFFooter    string `gorm:"column:pdf_footer_text"`
		BankDetails  string `gorm:"column:bank_details"`
		InvoiceTerms string `gorm:"column:invoice_terms"`
	}
	err := c.tx.Table("public.tenants").Select(`
		name,
		COALESCE(settings->>'address', '')           AS address,
		COALESCE(settings->>'email', '')             AS email,
		COALESCE(settings->>'phone', '')             AS phone,
		COALESCE(settings->>'reg_code', '')          AS reg_code,
		COALESCE(settings->>'vat_number', '')        AS vat_number,
		COALESCE(settings->>'pdf_primary_color', '') AS pdf_primary_color,
		COALESCE(settings->>'pdf_footer_text', '')   AS pdf_footer_text,
		COALESCE(settings->>'bank_details', '')      AS bank_details,
		COALESCE(settings->>'invoice_terms', '')     AS invoice_terms`).
		Where("id = ?", c.tenantID).
		Scan(&row).Error
	if err != nil {
		return pdf.FirmInfo{}, pdf.PDFSettings{}, fmt.Errorf("load tenant for pdf: %w", err)
	}

	firm := pdf.FirmInfo{
		Name:      row.Name,
		Address:   row.Address,
		Email:     row.Email,
		Phone:     row.Phone,
		RegCode:   row.RegCode,
		VATNumber: row.VATNumber,
	}

	settings := pdf.DefaultPDFSettings()
	if row.PDFColor != "" {
		settings.PrimaryColor = row.PDFColor
	}
	if row.PDFFooter != "" {
		settings.FooterText = row.PDFFooter
	}
	if row.BankDetails != "" {
		settings.BankDetails = row.BankDetails
	}
	if row.InvoiceTerms != "" {
		settings.InvoiceTerms = row.InvoiceTerms
	}

	return firm, settings, nil
}
