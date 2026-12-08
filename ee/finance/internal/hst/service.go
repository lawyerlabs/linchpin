package hst

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
	"gorm.io/gorm"
)

//go:embed workpaper_sources.sql
var workpaperSourcesSQL string

// Service prepares and approves HST workpapers on the host ledger transaction.
type Service struct{ db *gorm.DB }

// NewService binds the HST service to transaction tx.
func NewService(tx *gorm.DB) *Service { return &Service{db: tx} }

const summaryColumns = `id,tenant_id,period_start::text AS start,period_end::text AS end,version,method,
    CASE WHEN reviewed_at IS NULL THEN 'draft' ELSE 'approved' END AS status,prepared_by,prepared_at,
    reviewed_by,reviewed_at,review_note AS note`

// workpapers scopes a query to the tenant's hst_workpapers table (schema-qualified).
// schemaName must already be validated by the caller (Service methods validate via snapshotHiddenSQL).
func workpapers(db *gorm.DB, schemaName, tenant string) (*gorm.DB, error) {
	tbl, err := database.QualifiedTable(schemaName, "hst_workpapers")
	if err != nil {
		return nil, err
	}
	return db.Table(tbl).Where("tenant_id = ?", tenant), nil
}

// visibleMatterIDs returns a *gorm.DB subquery of visible matter IDs for the actor, used to build
// the hidden-entry expression below (mirrors accounting.actorScope).
func visibleMatterIDs(ctx context.Context, db *gorm.DB, schemaName, tenantID, userID string) (*gorm.DB, error) {
	if userID == "" {
		return nil, fmt.Errorf("%w: ledger access requires an actor", accounting.ErrPermissionDenied)
	}
	return contacts.NewGORMRepository(database.Session(ctx, db)).VisibleMatterIDs(ctx, schemaName, tenantID, userID)
}

// snapshotHiddenSQL returns a SQL boolean expression (true = this workpaper is hidden).
// It checks whether any journal entry referenced in the snapshot belongs to a matter the actor
// cannot see, using the same entryMattersSQL approach as accounting.actorScope.hiddenSQL.
// The caller must supply `visible` (*gorm.DB subquery) as the single GORM ? parameter.
func snapshotHiddenSQL(schema string) (string, error) {
	entryMatters, err := accounting.EntryMattersSQL(schema, "hst_workpapers.tenant_id", "je.id")
	if err != nil {
		return "", err
	}
	jeTbl, err := database.QualifiedTable(schema, "journal_entries")
	if err != nil {
		return "", err
	}
	// EXISTS: any entry whose UUID appears in the snapshot JSON text has a hidden matter.
	return fmt.Sprintf(
		`EXISTS (
			SELECT 1 FROM %s je
			WHERE je.tenant_id = hst_workpapers.tenant_id
			  AND strpos(hst_workpapers.snapshot::text, je.id::text) > 0
			  AND EXISTS (SELECT 1 FROM (%s) em WHERE em.matter_id NOT IN (?))
		)`,
		jeTbl, entryMatters,
	), nil
}

func readWorkpaper(ctx context.Context, db *gorm.DB, schemaName, tenantID, userID, id string) (Workpaper, error) {
	var row struct {
		Summary  `gorm:"embedded"`
		Snapshot database.JSONBRaw
		Hidden   bool
	}

	visible, err := visibleMatterIDs(ctx, db, schemaName, tenantID, userID)
	if err != nil {
		return Workpaper{}, err
	}
	hiddenExpr, err := snapshotHiddenSQL(schemaName)
	if err != nil {
		return Workpaper{}, err
	}

	wp, err := workpapers(db, schemaName, tenantID)
	if err != nil {
		return Workpaper{}, err
	}
	err = wp.Select(summaryColumns+", snapshot, ? AS hidden", gorm.Expr(hiddenExpr, visible)).
		Where("id = ?", id).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Workpaper{}, ErrNotFound
	}
	if err != nil {
		return Workpaper{}, err
	}
	if row.Hidden {
		return Workpaper{}, accounting.ErrReportAccess
	}
	w := Workpaper{Summary: row.Summary}
	err = json.Unmarshal(row.Snapshot, &w.Snapshot)
	return w, err
}

// List returns all workpaper summaries the actor can see (hidden-matter workpapers are excluded).
func (s *Service) List(ctx context.Context, schemaName, tenantID, userID string) ([]Summary, error) {
	visible, err := visibleMatterIDs(ctx, s.db, schemaName, tenantID, userID)
	if err != nil {
		return nil, err
	}
	hiddenExpr, err := snapshotHiddenSQL(schemaName)
	if err != nil {
		return nil, err
	}
	var rows []Summary
	wq, err2 := workpapers(s.db, schemaName, tenantID)
	if err2 != nil {
		return nil, err2
	}
	err = wq.Where("NOT ("+hiddenExpr+")", visible).
		Select(summaryColumns).
		Order("period_end DESC, period_start DESC, version DESC").
		Scan(&rows).Error
	if rows == nil {
		rows = []Summary{}
	}
	return rows, err
}

// Get returns the full workpaper. Returns ErrNotFound if the ID doesn't belong to the tenant, and
// ErrReportAccess if the actor can't see all entries in it.
func (s *Service) Get(ctx context.Context, schemaName, tenantID, userID, id string) (Workpaper, error) {
	return readWorkpaper(ctx, s.db, schemaName, tenantID, userID, id)
}

// Prepare builds and persists a new versioned workpaper snapshot. The advisory lock serializes
// concurrent prepare calls for the same tenant+period.
func (s *Service) Prepare(ctx context.Context, schemaName, tenantID, userID string, q Request) (Workpaper, error) {
	var w Workpaper
	if err := q.validate(); err != nil {
		return w, err
	}

	// Advisory lock serializes concurrent prepare/approve for this tenant+period combination.
	lockKey := tenantID + ":" + q.Start + ":" + q.End
	if err := s.db.WithContext(ctx).Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", lockKey).Error; err != nil {
		return w, fmt.Errorf("acquire hst advisory lock: %w", err)
	}

	currency, err := s.tenantCurrency(ctx, schemaName)
	if err != nil {
		return w, err
	}

	overlaps, err := s.overlap(schemaName, tenantID, q.Start, q.End)
	if err != nil {
		return w, err
	}
	if overlaps {
		return w, fmt.Errorf("%w: an approved reporting period overlaps these dates", ErrConflict)
	}

	snap, err := snapshot(ctx, s.db, schemaName, tenantID, currency, q)
	if err != nil {
		return w, err
	}
	data, err := json.Marshal(snap)
	if err != nil {
		return w, err
	}

	var version int
	wqv, err2 := workpapers(s.db, schemaName, tenantID)
	if err2 != nil {
		return w, err2
	}
	if err = wqv.Where("period_start = ? AND period_end = ?", q.Start, q.End).
		Select("COALESCE(MAX(version), 0) + 1").
		Scan(&version).Error; err != nil {
		return w, err
	}

	tbl, err2 := database.QualifiedTable(schemaName, "hst_workpapers")
	if err2 != nil {
		return w, err2
	}
	id := uuid.NewString()
	if err = s.db.Table(tbl).Create(map[string]any{
		"id":           id,
		"tenant_id":    tenantID,
		"period_start": q.Start,
		"period_end":   q.End,
		"version":      version,
		"method":       q.Method,
		"prepared_by":  userID,
		"snapshot":     database.JSONBRaw(data),
	}).Error; err != nil {
		return w, err
	}

	return readWorkpaper(ctx, s.db, schemaName, tenantID, userID, id)
}

// Approve reviews a draft workpaper. The actor must differ from the preparer (separation of duties).
// A non-empty note is required. Double-approve returns ErrConflict.
func (s *Service) Approve(ctx context.Context, schemaName, tenantID, userID, id, note string) (Workpaper, error) {
	var w Workpaper
	note = strings.TrimSpace(note)
	if note == "" {
		return w, fmt.Errorf("%w: a review note is required", ErrInvalid)
	}

	w, err := readWorkpaper(ctx, s.db, schemaName, tenantID, userID, id)
	if err != nil {
		return w, err
	}
	if w.PreparedBy == userID {
		// Separation of duties: preparer cannot approve.
		return w, fmt.Errorf("%w: the preparer cannot approve their own workpaper", ErrConflict)
	}
	if w.Status != "draft" || len(w.Flags) > 0 {
		return w, fmt.Errorf("%w: approval requires an unreviewed version without unresolved flags", ErrConflict)
	}

	lockKey := tenantID + ":" + w.Start + ":" + w.End
	if err = s.db.WithContext(ctx).Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", lockKey).Error; err != nil {
		return w, fmt.Errorf("acquire hst advisory lock: %w", err)
	}

	overlaps, err := s.overlap(schemaName, tenantID, w.Start, w.End)
	if err != nil {
		return w, err
	}
	wql, err2 := workpapers(s.db, schemaName, tenantID)
	if err2 != nil {
		return w, err2
	}
	var later int64
	if err = wql.Where("period_start = ? AND period_end = ? AND version > ?", w.Start, w.End, w.Version).
		Count(&later).Error; err != nil {
		return w, err
	}
	if later != 0 || overlaps {
		return w, fmt.Errorf("%w: newer version or overlapping approved period exists", ErrConflict)
	}
	if err = checkInstalments(s.db, schemaName, tenantID, w); err != nil {
		return w, err
	}

	currency, err := s.tenantCurrency(ctx, schemaName)
	if err != nil {
		return w, err
	}
	q := Request{
		Start: w.Start, End: w.End, Method: w.Method,
		Adjustments:       w.Adjustments,
		NonTaxReviews:     w.NonTaxReviews,
		SettlementReviews: w.SettlementReviews,
	}
	fresh, err := snapshot(ctx, s.db, schemaName, tenantID, currency, q)
	if err != nil {
		return w, err
	}
	before, err := json.Marshal(w.Snapshot)
	if err != nil {
		return w, err
	}
	after, err := json.Marshal(fresh)
	if err != nil {
		return w, err
	}
	if !bytes.Equal(before, after) {
		return w, fmt.Errorf("%w: source ledger changed; prepare a new version", ErrConflict)
	}

	wqu, err2 := workpapers(s.db, schemaName, tenantID)
	if err2 != nil {
		return w, err2
	}
	// A concurrent approver read "draft" before the lock too; only one update may win.
	res := wqu.Where("id = ? AND reviewed_at IS NULL", id).
		Updates(map[string]any{
			"reviewed_by": userID,
			"reviewed_at": time.Now().UTC(),
			"review_note": note,
		})
	if res.Error != nil {
		return w, res.Error
	}
	if res.RowsAffected != 1 {
		return w, fmt.Errorf("%w: workpaper is already approved", ErrConflict)
	}

	return readWorkpaper(ctx, s.db, schemaName, tenantID, userID, id)
}

// tenantCurrency returns the tenant's default currency from finance_settings or "CAD" if unset.
func (s *Service) tenantCurrency(ctx context.Context, schemaName string) (string, error) {
	tbl, err := database.QualifiedTable(schemaName, "finance_settings")
	if err != nil {
		return "", err
	}
	var currency string
	err = s.db.WithContext(ctx).Raw(
		"SELECT COALESCE((SELECT default_currency FROM " + tbl + " LIMIT 1), 'CAD')",
	).Scan(&currency).Error
	return currency, err
}

func (s *Service) overlap(schemaName, tenantID, start, end string) (bool, error) {
	wq, err := workpapers(s.db, schemaName, tenantID)
	if err != nil {
		return false, err
	}
	var n int64
	err = wq.Where("reviewed_at IS NOT NULL AND period_start <= ? AND period_end >= ? AND (period_start, period_end) <> (?, ?)", end, start, start, end).
		Count(&n).Error
	return n > 0, err
}

func checkInstalments(db *gorm.DB, schemaName, tenantID string, w Workpaper) error {
	refs := map[string]bool{}
	for _, a := range w.Adjustments {
		if a.Line == "110" {
			refs[strings.ToLower(strings.TrimSpace(a.Evidence))] = true
		}
	}
	if len(refs) == 0 {
		return nil
	}
	wq, err := workpapers(db, schemaName, tenantID)
	if err != nil {
		return err
	}
	var prior []struct{ Adjustments database.JSONBRaw }
	err = wq.Select("DISTINCT ON(period_start, period_end) snapshot->'adjustments' AS adjustments").
		Where("reviewed_at IS NOT NULL AND (period_start, period_end) <> (?, ?)", w.Start, w.End).
		Order("period_start, period_end, version DESC").
		Scan(&prior).Error
	if err != nil {
		return err
	}
	for _, v := range prior {
		var adjustments []Adjustment
		if err := json.Unmarshal(v.Adjustments, &adjustments); err != nil {
			return err
		}
		for _, a := range adjustments {
			if a.Line == "110" && refs[strings.ToLower(strings.TrimSpace(a.Evidence))] {
				return fmt.Errorf("%w: line 110 payment evidence was already used in another approved period", ErrConflict)
			}
		}
	}
	return nil
}

func snapshot(ctx context.Context, db *gorm.DB, schemaName, tenantID, currency string, q Request) (Snapshot, error) {
	out := Snapshot{
		Sources:           []Source{},
		Flags:             []string{},
		Adjustments:       q.Adjustments,
		NonTaxReviews:     q.NonTaxReviews,
		SettlementReviews: q.SettlementReviews,
	}
	if out.Adjustments == nil {
		out.Adjustments = []Adjustment{}
	}
	flags := map[string]bool{}
	if currency != "CAD" {
		flags["Confirm CAD as the tenant base currency."] = true
	}
	if q.Method != "regular" {
		flags["Only the Canadian regular method is supported; confirm the entity's election."] = true
	}

	qualified, err := database.QuoteIdentifier(schemaName)
	if err != nil {
		return out, err
	}
	prefix := qualified + "."
	// Replace the %.table pattern used in legacy with schema-qualified references.
	query := strings.ReplaceAll(workpaperSourcesSQL, "%.", prefix)

	rows, err := db.WithContext(ctx).Raw(query,
		sql.Named("tenant", tenantID),
		sql.Named("start", q.Start),
		sql.Named("end", q.End),
	).Rows()
	if err != nil {
		return out, err
	}
	defer func() { _ = rows.Close() }()

	uncoded := map[string]bool{}
	reviewed := map[string]string{}
	for _, d := range q.NonTaxReviews {
		reviewed[d.EntryID] = d.Digest
	}
	matched := map[string]bool{}
	settlements := map[string]string{}
	for _, d := range q.SettlementReviews {
		settlements[d.EntryID] = d.Digest
	}
	matchedSettlements := map[string]bool{}
	coveredBank := map[string]bool{}
	var unresolvedBank []Source

	for rows.Next() {
		var v Source
		var accountType, origin, invoiceType string
		var linked, canceled, legacyPolicy bool
		if err = rows.Scan(
			&v.EntryID, &v.Number, &v.Date, &v.SourceType, &v.SourceID, &v.LineID,
			&v.Account, &v.Code, &v.Kind, &v.Currency, &v.Debit, &v.Credit,
			&accountType, &origin, &invoiceType, &linked, &canceled, &legacyPolicy,
			&v.ReviewDigest, &v.SettlementDigest, &v.SettlementBankID,
		); err != nil {
			return out, err
		}
		if v.SourceType == "UNRESOLVED_BANK" {
			unresolvedBank = append(unresolvedBank, v)
			continue
		}
		if v.SourceType == "UNPOSTED_INVOICE" {
			flags["Unposted invoice "+v.Number+" ("+v.SourceID+")"] = true
			continue
		}
		control := v.Account == "2200" || v.Account == "1210"
		commercial := accountType == "REVENUE" || accountType == "EXPENSE" || v.Code != "" ||
			(origin == "INVOICE" && !control && v.Account != "1200" && v.Account != "2100")
		bank := origin == "BANK_TRANSACTION"
		invoice := origin == "INVOICE"
		if !control && !commercial && !bank && !invoice && v.ReviewDigest == "" && v.SettlementDigest == "" {
			continue
		}
		out.Sources = append(out.Sources, v)
		line := &out.Sources[len(out.Sources)-1]
		if canceled {
			continue
		}
		if bank || invoice {
			uncoded[v.Number] = uncoded[v.Number] || v.Code != ""
		}
		flag := func(msg string) { flags[v.Number+": "+msg] = true }
		if v.Currency != "CAD" {
			flag("non-CAD source requires exchange-rate and tax review")
		}
		if v.SettlementDigest != "" {
			sum := sha256.Sum256([]byte(v.SettlementDigest + ":" + v.SettlementBankID))
			line.SettlementDigest = fmt.Sprintf("%x", sum)
			if settlements[v.EntryID] == line.SettlementDigest {
				matchedSettlements[v.EntryID] = true
				coveredBank[v.SettlementBankID] = true
			} else {
				flag("review this settlement against its previously accrued HST balance, bank evidence and CRA reference")
			}
			continue
		}
		if v.ReviewDigest != "" {
			if reviewed[v.EntryID] == v.ReviewDigest {
				matched[v.EntryID] = true
			} else {
				flag("review this manual non-tax expense journal with supporting evidence")
			}
			continue
		}
		if !linked {
			flag("manual or unlinked journal requires documented tax treatment")
			continue
		}
		if legacyPolicy && (invoiceType == "PURCHASE" || invoiceType == "PURCHASE_CREDIT_NOTE") {
			flag("purchase has tax without a recorded ITC policy snapshot")
		}
		switch {
		case v.Account == "2200":
			line.Line = "103"
			line.Amount = v.Credit.Sub(v.Debit)
		case v.Account == "1210":
			line.Line = "106"
			line.Amount = v.Debit.Sub(v.Credit)
		case commercial && v.Kind == "":
			flag("tax code missing from income or expense")
		case v.Kind != "" && v.Kind != "OUT_OF_SCOPE" &&
			(invoiceType == "SALES" || invoiceType == "CREDIT_NOTE") && accountType != "REVENUE":
			flag("confirm line 101 classification of the non-revenue sales or credit leg")
		case v.Kind != "" && v.Kind != "OUT_OF_SCOPE" && accountType == "REVENUE" &&
			(invoiceType == "SALES" || invoiceType == "CREDIT_NOTE" || bank):
			line.Line = "101"
			line.Amount = v.Credit.Sub(v.Debit)
		}
	}
	if err = rows.Err(); err != nil {
		return out, err
	}

	for number, coded := range uncoded {
		if !coded {
			flags[number+": source has no tax-coded business line"] = true
		}
	}
	for _, v := range unresolvedBank {
		if !coveredBank[v.SourceID] {
			out.Sources = append(out.Sources, v)
			flags[fmt.Sprintf("Unresolved statement row %s dated %s on bank account %s; match, transfer or categorize in Banking",
				v.SourceID, v.Date, v.Account)] = true
		}
	}
	for id := range settlements {
		if !matchedSettlements[id] {
			flags["Settlement evidence does not match the current eligible journal "+id] = true
		}
	}
	for id := range reviewed {
		if !matched[id] {
			flags["Non-tax evidence does not match the current eligible journal "+id] = true
		}
	}
	for reason := range flags {
		out.Flags = append(out.Flags, reason)
	}
	sort.Strings(out.Flags)
	out.totals()
	return out, nil
}
