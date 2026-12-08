package hst

import (
	"encoding/csv"
	"io"
	"strconv"
	"strings"
)

// CSV writes the workpaper in audit-ready CSV format.
func (w Workpaper) CSV(dst io.Writer) error {
	c := csv.NewWriter(dst)
	records := [][]string{{"workpaper_id", "tenant_id", "period_start", "period_end", "version", "status", "method", "prepared_by", "prepared_at", "reviewed_by", "reviewed_at", "review_note"}}
	meta := []string{w.ID, w.TenantID, w.Start, w.End, strconv.Itoa(w.Version), w.Status, safeCell(w.Method), w.PreparedBy, w.PreparedAt.Format("2006-01-02T15:04:05Z07:00"), "", "", ""}
	if w.ReviewedBy != nil {
		meta[9] = *w.ReviewedBy
		meta[10] = w.ReviewedAt.Format("2006-01-02T15:04:05Z07:00")
		meta[11] = safeCell(*w.Note)
	}
	records = append(records, meta, []string{"return_line", "amount"})
	for _, k := range returnLines {
		records = append(records, []string{k, w.Lines[k].StringFixed(2)})
	}
	records = append(records, []string{"entry_date", "journal_entry_id", "entry_number", "journal_line_id", "source_type", "source_id", "account_code", "tax_code", "tax_kind", "currency", "debit_CAD", "credit_CAD", "return_line", "contribution_CAD", "non_tax_review_digest", "settlement_review_digest", "settlement_bank_transaction_id"})
	for _, v := range w.Sources {
		records = append(records, []string{v.Date, v.EntryID, safeCell(v.Number), v.LineID, safeCell(v.SourceType), v.SourceID, safeCell(v.Account), safeCell(v.Code), v.Kind, v.Currency, v.Debit.String(), v.Credit.String(), v.Line, v.Amount.String(), v.ReviewDigest, v.SettlementDigest, v.SettlementBankID})
	}
	records = append(records, []string{"manual_return_line", "amount", "reason", "evidence_reference"})
	for _, a := range w.Adjustments {
		records = append(records, []string{a.Line, a.Amount.StringFixed(2), safeCell(a.Reason), safeCell(a.Evidence)})
	}
	records = append(records, []string{"non_tax_journal", "source_digest", "reason", "evidence_reference"})
	for _, d := range w.NonTaxReviews {
		records = append(records, []string{d.EntryID, d.Digest, safeCell(d.Reason), safeCell(d.Evidence)})
	}
	records = append(records, []string{"settlement_journal", "source_digest", "reason", "evidence_reference"})
	for _, d := range w.SettlementReviews {
		records = append(records, []string{d.EntryID, d.Digest, safeCell(d.Reason), safeCell(d.Evidence)})
	}
	records = append(records, []string{"unresolved_flags"})
	for _, f := range w.Flags {
		records = append(records, []string{safeCell(f)})
	}
	return c.WriteAll(records)
}

func safeCell(s string) string {
	t := strings.TrimSpace(s)
	if len(t) > 0 && strings.ContainsRune("=+-@", rune(t[0])) {
		return "'" + s
	}
	return s
}
