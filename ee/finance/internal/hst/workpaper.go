// Package hst prepares immutable Canadian regular-method GST/HST workpapers.
package hst

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

var (
	ErrInvalid  = errors.New("invalid workpaper")
	ErrConflict = errors.New("workpaper requires review")
	ErrNotFound = errors.New("workpaper not found")
)

// Adjustment is a manually entered return-line correction with supporting evidence.
type Adjustment struct {
	Line     string          `json:"line"`
	Amount   decimal.Decimal `json:"amount"`
	Reason   string          `json:"reason"`
	Evidence string          `json:"evidence_reference"`
}

// ApproveRequest carries the mandatory review note.
type ApproveRequest struct {
	Note string `json:"note"`
}

// NonTaxReview documents the reviewer's disposition of a manual non-tax or settlement journal.
type NonTaxReview struct {
	EntryID  string `json:"journal_entry_id"`
	Digest   string `json:"source_digest"`
	Reason   string `json:"reason"`
	Evidence string `json:"evidence_reference"`
}

// Request is the prepare payload.
type Request struct {
	Start             string         `json:"period_start"`
	End               string         `json:"period_end"`
	Method            string         `json:"method"`
	Adjustments       []Adjustment   `json:"adjustments"`
	NonTaxReviews     []NonTaxReview `json:"non_tax_reviews,omitempty"`
	SettlementReviews []NonTaxReview `json:"settlement_reviews,omitempty"`
}

// Source is one journal line's contribution to the return.
type Source struct {
	SettlementDigest string          `json:"settlement_review_digest,omitempty"`
	SettlementBankID string          `json:"settlement_bank_transaction_id,omitempty"`
	ReviewDigest     string          `json:"non_tax_review_digest,omitempty"`
	EntryID          string          `json:"journal_entry_id"`
	Number           string          `json:"entry_number"`
	Date             string          `json:"entry_date"`
	SourceType       string          `json:"source_type"`
	SourceID         string          `json:"source_id"`
	LineID           string          `json:"journal_line_id"`
	Account          string          `json:"account_code"`
	Code             string          `json:"tax_code"`
	Kind             string          `json:"tax_kind"`
	Currency         string          `json:"currency"`
	Debit            decimal.Decimal `json:"debit"`
	Credit           decimal.Decimal `json:"credit"`
	Line             string          `json:"return_line,omitempty"`
	Amount           decimal.Decimal `json:"contribution"`
}

// Snapshot is the immutable snapshot stored with every workpaper version.
type Snapshot struct {
	Lines             map[string]decimal.Decimal `json:"lines"`
	Sources           []Source                   `json:"sources"`
	FlaggedInvoiceIDs []string                   `json:"flagged_invoice_ids,omitempty"`
	Flags             []string                   `json:"flags"`
	Adjustments       []Adjustment               `json:"adjustments"`
	NonTaxReviews     []NonTaxReview             `json:"non_tax_reviews,omitempty"`
	SettlementReviews []NonTaxReview             `json:"settlement_reviews,omitempty"`
}

// Summary is the header row returned by List and embedded in Workpaper.
type Summary struct {
	ID         string     `json:"id"`
	TenantID   string     `json:"tenant_id"`
	Start      string     `json:"period_start"`
	End        string     `json:"period_end"`
	Version    int        `json:"version"`
	Method     string     `json:"method"`
	Status     string     `json:"status"`
	PreparedBy string     `json:"prepared_by"`
	PreparedAt time.Time  `json:"prepared_at"`
	ReviewedBy *string    `json:"reviewed_by,omitempty"`
	ReviewedAt *time.Time `json:"reviewed_at,omitempty"`
	Note       *string    `json:"review_note,omitempty"`
}

// Workpaper combines the header and its full snapshot.
type Workpaper struct {
	Summary
	Snapshot
}

var returnLines = strings.Fields("101 103 104 105 106 107 108 109 110 111 112 113A 205 405 113B 113C 114 115")

func (q *Request) validate() error {
	start, e := time.Parse(time.DateOnly, q.Start)
	end, e2 := time.Parse(time.DateOnly, q.End)
	if e != nil || e2 != nil || end.Before(start) || end.After(start.AddDate(1, 0, 0).AddDate(0, 0, -1)) {
		return fmt.Errorf("%w: select a valid reporting period of up to one year", ErrInvalid)
	}
	q.Method = strings.ToLower(strings.TrimSpace(q.Method))
	if q.Method == "" || len(q.Method) > 80 {
		return fmt.Errorf("%w: specify the entity's reporting method", ErrInvalid)
	}
	seen := map[[2]string]bool{}
	for i := range q.Adjustments {
		a := &q.Adjustments[i]
		a.Reason = strings.TrimSpace(a.Reason)
		a.Evidence = strings.TrimSpace(a.Evidence)
		switch a.Line {
		case "104", "107", "110", "111", "205", "405":
		default:
			return fmt.Errorf("%w: unsupported manual line %q", ErrInvalid, a.Line)
		}
		if !a.Amount.IsPositive() || !a.Amount.Equal(a.Amount.Round(2)) || a.Reason == "" || a.Evidence == "" {
			return fmt.Errorf("%w: manual entries require a positive amount in cents, reason and evidence reference", ErrInvalid)
		}
		key := [2]string{a.Line, strings.ToLower(a.Evidence)}
		if seen[key] {
			return fmt.Errorf("%w: duplicate manual evidence on line %s", ErrInvalid, a.Line)
		}
		seen[key] = true
	}
	reviewed := map[string]bool{}
	for _, reviews := range [][]NonTaxReview{q.NonTaxReviews, q.SettlementReviews} {
		for i := range reviews {
			d := &reviews[i]
			d.Evidence = strings.TrimSpace(d.Evidence)
			d.Reason = strings.TrimSpace(d.Reason)
			_, idErr := uuid.Parse(d.EntryID)
			digest, digestErr := hex.DecodeString(d.Digest)
			if idErr != nil || digestErr != nil || len(digest) != 32 || d.Evidence == "" || d.Reason == "" || reviewed[d.EntryID] {
				return fmt.Errorf("%w: each journal disposition requires a distinct journal, source digest, reason and evidence", ErrInvalid)
			}
			reviewed[d.EntryID] = true
		}
	}
	return nil
}

func (s *Snapshot) totals() {
	l := make(map[string]decimal.Decimal, len(returnLines))
	for _, k := range returnLines {
		l[k] = decimal.Zero
	}
	for _, v := range s.Sources {
		if v.Line != "" {
			l[v.Line] = l[v.Line].Add(v.Amount)
		}
	}
	for _, v := range s.Adjustments {
		l[v.Line] = l[v.Line].Add(v.Amount)
	}
	l["105"] = l["103"].Add(l["104"])
	l["108"] = l["106"].Add(l["107"])
	l["109"] = l["105"].Sub(l["108"])
	l["112"] = l["110"].Add(l["111"])
	l["113A"] = l["109"].Sub(l["112"])
	l["113B"] = l["205"].Add(l["405"])
	l["113C"] = l["113A"].Add(l["113B"])
	if l["113C"].IsNegative() {
		l["114"] = l["113C"].Neg()
	} else {
		l["115"] = l["113C"]
	}
	s.Lines = l
}
