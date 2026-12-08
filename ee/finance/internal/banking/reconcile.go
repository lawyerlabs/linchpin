package banking

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
)

// ---- sentinel errors ----

var (
	ErrReconciliationNotFound    = errors.New("bank reconciliation not found")
	ErrReconciliationAlreadyDone = errors.New("reconciliation is already completed or cancelled") //nolint:misspell // matches the bank_reconciliations status CHECK value
)

// ---- types ----

type ReconciliationStatus string

const (
	ReconciliationInProgress ReconciliationStatus = "IN_PROGRESS"
	ReconciliationCompleted  ReconciliationStatus = "COMPLETED"
	ReconciliationCancelled  ReconciliationStatus = "CANCELLED" //nolint:misspell // matches the bank_reconciliations status CHECK value
)

// BankReconciliation is one statement reconciliation session.
type BankReconciliation struct {
	ID                string               `json:"id"              gorm:"primaryKey;column:id"`
	TenantID          string               `json:"tenant_id"       gorm:"column:tenant_id"`
	BankAccountID     string               `json:"bank_account_id" gorm:"column:bank_account_id"`
	StatementDate     time.Time            `json:"statement_date"  gorm:"column:statement_date"`
	OpeningBalance    decimal.Decimal      `json:"opening_balance" gorm:"column:opening_balance"`
	ClosingBalance    decimal.Decimal      `json:"closing_balance" gorm:"column:closing_balance"`
	ReconciledBalance *decimal.Decimal     `json:"reconciled_balance,omitempty" gorm:"column:reconciled_balance"`
	Status            ReconciliationStatus `json:"status"          gorm:"column:status"`
	Notes             string               `json:"notes,omitempty" gorm:"column:notes"`
	CompletedAt       *time.Time           `json:"completed_at,omitempty" gorm:"column:completed_at"`
	CompletedBy       *string              `json:"completed_by,omitempty" gorm:"column:completed_by"`
	CreatedBy         string               `json:"created_by"      gorm:"column:created_by"`
	CreatedAt         time.Time            `json:"created_at"      gorm:"column:created_at"`
	UpdatedAt         time.Time            `json:"updated_at"      gorm:"column:updated_at"`
	StatementProof    *StatementProof      `json:"statement_proof,omitempty" gorm:"column:statement_proof;serializer:json"`
	// ProofReview says whether the live ledger still matches a completed proof.
	ProofReview ProofReview `json:"proof_review,omitempty" gorm:"-"`
}

// ProofReview compares a completed statement's frozen proof with the live ledger.
type ProofReview string

const (
	ProofCurrent    ProofReview = "CURRENT"    // live ledger and statement rows still match
	ProofChanged    ProofReview = "CHANGED"    // later changes; review before relying on the live ledger
	ProofUnverified ProofReview = "UNVERIFIED" // completed before proofs were fingerprinted
)

func (BankReconciliation) TableName() string { return "bank_reconciliations" }

// StatementProof is computed at draft time and frozen at completion.
type StatementProof struct {
	Transactions      []BankTransaction     `json:"transactions"`
	LedgerBalance     decimal.Decimal       `json:"ledger_balance"`
	Activity          decimal.Decimal       `json:"activity"`
	OutstandingLines  []StatementLedgerLine `json:"outstanding_lines"`
	CompletedBy       string                `json:"completed_by,omitempty"`
	LedgerFingerprint string                `json:"ledger_fingerprint,omitempty"`
	// GLAccountID and SourceLineIDs record the bank GL account and every journal line summed
	// into LedgerBalance, so access is checked against what was frozen, not later edits.
	GLAccountID   string   `json:"gl_account_id,omitempty"`
	SourceLineIDs []string `json:"source_line_ids,omitempty"`
}

// StatementLedgerLine is one outstanding journal line in the proof.
type StatementLedgerLine struct {
	ID          string          `json:"id"`
	EntryNumber string          `json:"entry_number"`
	EntryDate   time.Time       `json:"entry_date"`
	Description string          `json:"description"`
	Amount      decimal.Decimal `json:"amount"`
}

// CreateReconciliationRequest is the payload to open a new reconciliation.
type CreateReconciliationRequest struct {
	BankAccountID  string `json:"bank_account_id"`
	StatementDate  string `json:"statement_date"` // YYYY-MM-DD
	OpeningBalance string `json:"opening_balance"`
	ClosingBalance string `json:"closing_balance"`
	Notes          string `json:"notes,omitempty"`
}

// CompleteStatementRequest carries the outstanding journal line IDs to mark uncleared.
type CompleteStatementRequest struct {
	OutstandingLineIDs []string `json:"outstanding_line_ids,omitempty"`
}

// ---- CRUD ----

func (s *Service) ListReconciliations(ctx context.Context, schema, tenantID, bankAccountID string) ([]BankReconciliation, error) {
	t, err := s.table(ctx, schema, "bank_reconciliations")
	if err != nil {
		return nil, err
	}
	q := t.Omit("statement_proof", "reconciled_balance").Where("tenant_id = ?", tenantID)
	if bankAccountID != "" {
		q = q.Where("bank_account_id = ?", bankAccountID)
	}
	var rows []BankReconciliation
	if err := q.Order("statement_date DESC, created_at DESC").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("list reconciliations: %w", err)
	}
	if rows == nil {
		rows = []BankReconciliation{}
	}
	return rows, nil
}

func (s *Service) GetReconciliation(ctx context.Context, schema, tenantID, userID, id string) (*BankReconciliation, error) {
	t, err := s.table(ctx, schema, "bank_reconciliations")
	if err != nil {
		return nil, err
	}
	var row BankReconciliation
	if err := t.Where("id = ? AND tenant_id = ?", id, tenantID).Take(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrReconciliationNotFound
		}
		return nil, fmt.Errorf("get reconciliation: %w", err)
	}
	if row.Status == ReconciliationCompleted {
		if err := s.checkArchivedProof(ctx, schema, tenantID, userID, &row); err != nil {
			return nil, err
		}
	}
	return &row, nil
}

// checkArchivedProof keeps the frozen proof as the record. It refuses only when the viewer
// cannot see a source that contributed to it, then flags whether the live ledger still agrees.
func (s *Service) checkArchivedProof(ctx context.Context, schema, tenantID, userID string, row *BankReconciliation) error {
	hidden, err := s.hiddenProofSource(ctx, schema, tenantID, userID, row)
	if err != nil {
		return err
	}
	if hidden {
		return accounting.ErrReportAccess
	}
	frozen := row.StatementProof
	if frozen == nil || frozen.LedgerFingerprint == "" {
		row.ProofReview = ProofUnverified
		return nil
	}
	live, err := s.buildStatementProof(ctx, schema, tenantID, userID, row)
	if errors.Is(err, accounting.ErrReportAccess) || errors.Is(err, ErrInvalid) {
		// A later entry the viewer cannot see, or a ledger that no longer proves, is a difference.
		row.ProofReview = ProofChanged
		return nil
	}
	if err != nil {
		return err
	}
	same, err := sameProof(frozen, live, row.ID)
	if err != nil {
		return err
	}
	row.ProofReview = ProofCurrent
	if !same {
		row.ProofReview = ProofChanged
	}
	return nil
}

func sameProof(frozen, live *StatementProof, id string) (bool, error) {
	// Proofs frozen before the GL account was recorded can only be compared by fingerprint.
	if frozen.GLAccountID != "" && live.GLAccountID != frozen.GLAccountID {
		return false, nil
	}
	if live.LedgerFingerprint != frozen.LedgerFingerprint || len(live.Transactions) != len(frozen.Transactions) {
		return false, nil
	}
	for i, after := range live.Transactions {
		before := frozen.Transactions[i]
		// Completion itself updates status and reconciliation ID after the proof is built.
		before.Status, before.ReconciliationID = StatusReconciled, &id
		beforeJSON, err := json.Marshal(before)
		if err != nil {
			return false, err
		}
		afterJSON, err := json.Marshal(after)
		if err != nil {
			return false, err
		}
		if string(beforeJSON) != string(afterJSON) {
			return false, nil
		}
	}
	return true, nil
}

// hiddenProofSource reports whether a source of a completed proof is now hidden from the viewer:
// a statement row it covers (including the row's journal and its payment's allocated invoices),
// or a bank GL journal line posted by completion. Later postings are differences, not sources.
func (s *Service) hiddenProofSource(ctx context.Context, schema, tenantID, userID string, row *BankReconciliation) (bool, error) {
	var ids []string
	if row.StatementProof != nil {
		for _, txn := range row.StatementProof.Transactions {
			ids = append(ids, txn.ID)
		}
	}
	db := s.db.WithContext(ctx)
	btTbl, err := database.QualifiedTable(schema, "bank_transactions")
	if err != nil {
		return false, err
	}
	sources := func(q *gorm.DB) *gorm.DB {
		q = q.Where("tenant_id = ?", tenantID)
		if len(ids) == 0 {
			return q.Where("reconciliation_id = ?", row.ID)
		}
		return q.Where("reconciliation_id = ? OR id IN ?", row.ID, ids)
	}
	var total, shown int64
	if err := sources(db.Table(btTbl)).Count(&total).Error; err != nil {
		return false, fmt.Errorf("count proof transactions: %w", err)
	}
	visibleQ, err := s.visible(ctx, schema, tenantID, userID)
	if err != nil {
		return false, err
	}
	if err := sources(visibleQ).Count(&shown).Error; err != nil {
		return false, fmt.Errorf("count visible proof transactions: %w", err)
	}
	if shown != total {
		return true, nil
	}
	if hidden, err := s.hiddenFrozenSource(ctx, schema, tenantID, userID, row.StatementProof); hidden || err != nil {
		return hidden, err
	}

	missing, err := s.missingFrozenSource(ctx, schema, tenantID, row.StatementProof)
	if err != nil {
		return false, err
	}
	if !missing && row.StatementProof != nil && row.StatementProof.GLAccountID != "" {
		return false, nil // every summed line was authorized by ID above
	}
	// Older proofs did not record which lines were summed, and dates or the GL account may have
	// changed since. A source that no longer exists cannot be authorized either. Fail closed:
	// serve these only to viewers who can see every matter.
	visibleMatters, err := contacts.NewGORMRepository(db).VisibleMatterIDs(ctx, schema, tenantID, userID)
	if err != nil {
		return false, err
	}
	matterTbl, err := database.QualifiedTable(schema, "matters")
	if err != nil {
		return false, err
	}
	var hiddenMatters int64
	if err := db.Table(matterTbl).Where("tenant_id = ? AND id NOT IN (?)", tenantID, visibleMatters).Count(&hiddenMatters).Error; err != nil {
		return false, fmt.Errorf("check legacy proof access: %w", err)
	}
	return hiddenMatters > 0, nil
}

// missingFrozenSource reports whether a statement row, journal entry, journal line or payment
// named in the frozen proof no longer exists. hiddenFrozenSource can only authorize rows it finds.
func (s *Service) missingFrozenSource(ctx context.Context, schema, tenantID string, proof *StatementProof) (bool, error) {
	if proof == nil {
		return false, nil
	}
	named := map[string]map[string]struct{}{}
	add := func(table, id string) {
		if id == "" {
			return
		}
		if named[table] == nil {
			named[table] = map[string]struct{}{}
		}
		named[table][id] = struct{}{}
	}
	for _, id := range proof.SourceLineIDs {
		add("journal_entry_lines", id)
	}
	for _, line := range proof.OutstandingLines {
		add("journal_entry_lines", line.ID)
	}
	for _, txn := range proof.Transactions {
		add("bank_transactions", txn.ID)
		if txn.MatchedPaymentID != nil {
			add("payments", *txn.MatchedPaymentID)
		}
		if txn.JournalEntryID != nil {
			add("journal_entries", *txn.JournalEntryID)
		}
	}
	db := s.db.WithContext(ctx)
	for table, set := range named {
		tbl, err := database.QualifiedTable(schema, table)
		if err != nil {
			return false, err
		}
		ids := make([]string, 0, len(set))
		for id := range set {
			ids = append(ids, id)
		}
		var found int64
		if err := db.Table(tbl).Where("tenant_id = ? AND id IN ?", tenantID, ids).Count(&found).Error; err != nil {
			return false, fmt.Errorf("check frozen proof %s: %w", table, err)
		}
		if found != int64(len(ids)) {
			return true, nil
		}
	}
	return false, nil
}

// hiddenFrozenSource authorizes the sources named in the frozen proof by ID, so re-dating an
// entry, unlinking a row or changing the bank account's GL account cannot drop them from the check.
func (s *Service) hiddenFrozenSource(ctx context.Context, schema, tenantID, userID string, proof *StatementProof) (bool, error) {
	if proof == nil {
		return false, nil
	}
	var lineIDs, paymentIDs, entryIDs []string
	lineIDs = append(lineIDs, proof.SourceLineIDs...)
	for _, line := range proof.OutstandingLines {
		lineIDs = append(lineIDs, line.ID)
	}
	for _, txn := range proof.Transactions {
		if txn.MatchedPaymentID != nil {
			paymentIDs = append(paymentIDs, *txn.MatchedPaymentID)
		}
		if txn.JournalEntryID != nil {
			entryIDs = append(entryIDs, *txn.JournalEntryID)
		}
	}
	if len(lineIDs)+len(paymentIDs)+len(entryIDs) == 0 {
		return false, nil
	}
	db := s.db.WithContext(ctx)
	visibleMatters, err := contacts.NewGORMRepository(db).VisibleMatterIDs(ctx, schema, tenantID, userID)
	if err != nil {
		return false, err
	}
	jeTbl, _ := database.QualifiedTable(schema, "journal_entries")
	jelTbl, _ := database.QualifiedTable(schema, "journal_entry_lines")
	payTbl, _ := database.QualifiedTable(schema, "payments")
	allocTbl, _ := database.QualifiedTable(schema, "payment_allocations")
	invTbl, _ := database.QualifiedTable(schema, "invoices")
	entryMatters, err := accounting.EntryMattersSQL(schema, "j.tenant_id", "CASE WHEN j.source_type = 'VOID' THEN j.source_id ELSE j.id END")
	if err != nil {
		return false, err
	}
	// IN over an empty list is false in GORM; a never-matching ID keeps each branch valid.
	none := []string{uuid.Nil.String()}
	orNone := func(ids []string) []string {
		if len(ids) == 0 {
			return none
		}
		return ids
	}
	var hidden int64
	err = db.Table(jeTbl+" AS j").
		Where("j.tenant_id = ?", tenantID).
		Where("j.id IN ? OR j.id IN (SELECT journal_entry_id FROM "+jelTbl+" WHERE tenant_id = ? AND id IN ?) OR j.id IN (SELECT journal_entry_id FROM "+payTbl+" WHERE tenant_id = ? AND id IN ?)",
			orNone(entryIDs), tenantID, orNone(lineIDs), tenantID, orNone(paymentIDs)).
		Where("EXISTS (SELECT 1 FROM ("+entryMatters+") m WHERE m.matter_id NOT IN (?))", visibleMatters).
		Count(&hidden).Error
	if err != nil {
		return false, fmt.Errorf("check frozen proof journals: %w", err)
	}
	if hidden > 0 || len(paymentIDs) == 0 {
		return hidden > 0, nil
	}
	err = db.Table(allocTbl+" AS a").
		Joins("JOIN "+invTbl+" i ON i.id = a.invoice_id AND i.tenant_id = a.tenant_id").
		Where("a.tenant_id = ? AND a.payment_id IN ? AND i.matter_id IS NOT NULL AND i.matter_id NOT IN (?)", tenantID, paymentIDs, visibleMatters).
		Count(&hidden).Error
	if err != nil {
		return false, fmt.Errorf("check frozen proof allocations: %w", err)
	}
	return hidden > 0, nil
}

// PreviewReconciliation attaches the currently visible proof to an open statement.
func (s *Service) PreviewReconciliation(ctx context.Context, schema, tenantID, userID string, row *BankReconciliation) error {
	if row.Status != ReconciliationInProgress {
		return ErrReconciliationAlreadyDone
	}
	proof, err := s.buildStatementProof(ctx, schema, tenantID, userID, row)
	if err != nil {
		return err
	}
	row.StatementProof = proof
	return nil
}

func (s *Service) SaveDraftReconciliation(ctx context.Context, schema, tenantID, userID, id string, req *CreateReconciliationRequest) (*BankReconciliation, error) {
	if req == nil {
		return nil, invalid("request is required")
	}
	acctID, err := uuid.Parse(strings.TrimSpace(req.BankAccountID))
	if err != nil {
		return nil, invalid("bank_account_id must be a valid UUID")
	}
	accounts, err := s.table(ctx, schema, "bank_accounts")
	if err != nil {
		return nil, err
	}
	var account BankAccount
	if err := accounts.Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("tenant_id = ? AND id = ?", tenantID, acctID.String()).Take(&account).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, invalid("bank account not found")
		}
		return nil, err
	}
	stmtDate, err := time.Parse("2006-01-02", strings.TrimSpace(req.StatementDate))
	if err != nil {
		return nil, invalid("statement_date must be YYYY-MM-DD")
	}
	opening, err := decimal.NewFromString(req.OpeningBalance)
	if err != nil {
		return nil, invalid("opening_balance must be a valid decimal")
	}
	closing, err := decimal.NewFromString(req.ClosingBalance)
	if err != nil {
		return nil, invalid("closing_balance must be a valid decimal")
	}

	// Only one IN_PROGRESS reconciliation per account.
	t, err := s.table(ctx, schema, "bank_reconciliations")
	if err != nil {
		return nil, err
	}
	if id != "" {
		var row BankReconciliation
		if err := t.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND id = ? AND bank_account_id = ? AND status = ?", tenantID, id, account.ID, ReconciliationInProgress).
			Take(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, ErrReconciliationAlreadyDone
			}
			return nil, err
		}
		if err := validateStatementOpening(t, tenantID, account.ID, stmtDate, opening); err != nil {
			return nil, err
		}
		row.StatementDate, row.OpeningBalance, row.ClosingBalance = stmtDate, opening, closing
		row.UpdatedAt = time.Now().UTC()
		err := t.Where("id = ? AND tenant_id = ?", id, tenantID).
			Select("statement_date", "opening_balance", "closing_balance", "updated_at").Updates(&row).Error
		return &row, err
	}
	if err := validateStatementOpening(t, tenantID, account.ID, stmtDate, opening); err != nil {
		return nil, err
	}
	var cnt int64
	if err := t.Where("tenant_id = ? AND bank_account_id = ? AND status = ?", tenantID, acctID.String(), ReconciliationInProgress).Count(&cnt).Error; err != nil {
		return nil, fmt.Errorf("check existing reconciliation: %w", err)
	}
	if cnt > 0 {
		return nil, conflict("an in-progress reconciliation already exists for this account")
	}

	now := time.Now().UTC()
	row := &BankReconciliation{
		ID:             uuid.New().String(),
		TenantID:       tenantID,
		BankAccountID:  acctID.String(),
		StatementDate:  stmtDate,
		OpeningBalance: opening,
		ClosingBalance: closing,
		Status:         ReconciliationInProgress,
		Notes:          strings.TrimSpace(req.Notes),
		CreatedBy:      userID,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := t.Create(row).Error; err != nil {
		return nil, fmt.Errorf("create reconciliation: %w", err)
	}
	return row, nil
}

func validateStatementOpening(table *gorm.DB, tenantID, accountID string, date time.Time, opening decimal.Decimal) error {
	// Check previous completed statement ordering and opening balance.
	var previous []struct {
		ClosingBalance decimal.Decimal `gorm:"column:closing_balance"`
		StatementDate  time.Time       `gorm:"column:statement_date"`
	}
	if err := table.
		Select("closing_balance, statement_date").
		Where("tenant_id = ? AND bank_account_id = ? AND status = ?", tenantID, accountID, ReconciliationCompleted).
		Order("statement_date DESC").
		Limit(1).Find(&previous).Error; err != nil {
		return fmt.Errorf("check previous reconciliation: %w", err)
	}
	if len(previous) > 0 {
		if !date.After(previous[0].StatementDate) || !opening.Equal(previous[0].ClosingBalance) {
			return invalid("statement must start after the last completed statement and use its closing balance as the opening balance")
		}
	}
	return nil
}

// CompleteReconciliation validates the proof, checks all transactions are matched,
// verifies evidence where required, confirms balance, and marks completed.
// The FOR UPDATE lock on the reconciliation row serializes concurrent attempts.
func (s *Service) CompleteReconciliation(ctx context.Context, schema, tenantID, id, userID string, req *CompleteStatementRequest) (*BankReconciliation, error) {
	if req == nil {
		req = &CompleteStatementRequest{}
	}

	db := s.db.WithContext(ctx)

	reconcTbl, err := database.QualifiedTable(schema, "bank_reconciliations")
	if err != nil {
		return nil, err
	}
	var row BankReconciliation
	if err := db.Table(reconcTbl).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("tenant_id = ? AND id = ? AND status = ?", tenantID, id, ReconciliationInProgress).
		Take(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrReconciliationAlreadyDone
		}
		return nil, fmt.Errorf("lock reconciliation: %w", err)
	}

	if err := validateStatementOpening(db.Table(reconcTbl), tenantID, row.BankAccountID, row.StatementDate, row.OpeningBalance); err != nil {
		return nil, err
	}

	// Build the proof.
	proof, err := s.buildStatementProof(ctx, schema, tenantID, userID, &row)
	if err != nil {
		return nil, err
	}

	// Verify activity matches closing - opening.
	if diff := row.ClosingBalance.Sub(row.OpeningBalance.Add(proof.Activity)); !diff.IsZero() {
		return nil, invalid("unexplained statement difference: %s (closing must equal opening + activity)", diff.String())
	}

	// All transactions must be matched; evidence required where flagged.
	docTbl, err := database.QualifiedTable(schema, "documents")
	if err != nil {
		return nil, err
	}
	for _, txn := range proof.Transactions {
		if txn.ReconciliationID != nil && *txn.ReconciliationID != id {
			return nil, conflict("transaction %s belongs to another open reconciliation", txn.ID)
		}
		if txn.Status != StatusMatched {
			return nil, invalid("match transaction %s before completing", txn.ID)
		}
		if txn.FollowUpStatus == FollowUpEvidenceRequired {
			var cnt int64
			if err := db.Table(docTbl).
				Where("tenant_id = ? AND entity_type = 'bank_transaction' AND entity_id = ? AND document_type = 'reconciliation_evidence' AND review_status = 'APPROVED' AND lifecycle_status IN ?",
					tenantID, txn.ID, []string{"ACTIVE", "ARCHIVED"}).
				Count(&cnt).Error; err != nil {
				return nil, fmt.Errorf("check evidence for %s: %w", txn.ID, err)
			}
			if cnt == 0 {
				return nil, fmt.Errorf("%w for transaction %s", ErrApprovedEvidenceRequired, txn.ID)
			}
		}
	}

	// Resolve outstanding lines from the caller's selection.
	outstanding := make(map[string]bool, len(req.OutstandingLineIDs))
	for _, k := range req.OutstandingLineIDs {
		if outstanding[k] {
			return nil, invalid("duplicate outstanding line id: %s", k)
		}
		outstanding[k] = true
	}
	adjusted := row.ClosingBalance
	selected := make([]StatementLedgerLine, 0)
	for _, line := range proof.OutstandingLines {
		if outstanding[line.ID] {
			selected = append(selected, line)
			adjusted = adjusted.Add(line.Amount)
			delete(outstanding, line.ID)
		}
	}
	if len(outstanding) > 0 {
		return nil, invalid("outstanding selection includes an unavailable journal line")
	}
	if diff := proof.LedgerBalance.Sub(adjusted); !diff.IsZero() {
		return nil, invalid("adjusted statement differs from the ledger by %s", diff.String())
	}

	// Mark all in-scope transactions as reconciled.
	btTbl, err := database.QualifiedTable(schema, "bank_transactions")
	if err != nil {
		return nil, err
	}
	txIDs := make([]string, len(proof.Transactions))
	for i := range proof.Transactions {
		txIDs[i] = proof.Transactions[i].ID
	}
	if len(txIDs) > 0 {
		res := db.Table(btTbl).
			Where("tenant_id = ? AND id IN ? AND status = ? AND (reconciliation_id IS NULL OR reconciliation_id = ?)",
				tenantID, txIDs, StatusMatched, id).
			Updates(map[string]any{"status": StatusReconciled, "reconciliation_id": id})
		if res.Error != nil {
			return nil, fmt.Errorf("mark transactions reconciled: %w", res.Error)
		}
		if res.RowsAffected != int64(len(txIDs)) {
			return nil, conflict("statement rows changed concurrently; refresh and retry")
		}
	}

	proof.OutstandingLines = selected
	proof.CompletedBy = userID
	snapshot, err := json.Marshal(proof)
	if err != nil {
		return nil, fmt.Errorf("marshal proof: %w", err)
	}
	now := time.Now().UTC()
	if err := db.Table(reconcTbl).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		Updates(map[string]any{
			"status":             ReconciliationCompleted,
			"statement_proof":    string(snapshot),
			"reconciled_balance": proof.LedgerBalance,
			"completed_at":       now,
			"completed_by":       userID,
			"updated_at":         now,
		}).Error; err != nil {
		return nil, fmt.Errorf("complete reconciliation: %w", err)
	}

	row.Status = ReconciliationCompleted
	row.StatementProof = proof
	rb := proof.LedgerBalance
	row.ReconciledBalance = &rb
	row.CompletedAt = &now
	row.CompletedBy = &userID
	return &row, nil
}

// buildStatementProof computes the live statement proof for a given reconciliation row.
// Uses visible() as the query root (covers payment-hidden + entry-hidden).
// Refuses with accounting.ErrReportAccess if any in-scope transaction is hidden for the actor.
func (s *Service) buildStatementProof(ctx context.Context, schema, tenantID, userID string, rec *BankReconciliation) (*StatementProof, error) {
	// Verify the account has a GL account linked.
	acct, err := s.GetBankAccount(ctx, schema, tenantID, rec.BankAccountID)
	if err != nil {
		return nil, fmt.Errorf("get bank account for proof: %w", err)
	}
	if acct.GLAccountID == nil || *acct.GLAccountID == "" {
		return nil, invalid("bank account must be linked to a GL account before reconciliation")
	}

	db := s.db.WithContext(ctx)

	// Base scope: transactions for this account up to statement date, not on a completed recon.
	reconTbl, err := database.QualifiedTable(schema, "bank_reconciliations")
	if err != nil {
		return nil, err
	}
	btTbl, err := database.QualifiedTable(schema, "bank_transactions")
	if err != nil {
		return nil, err
	}
	payTbl, err := database.QualifiedTable(schema, "payments")
	if err != nil {
		return nil, err
	}

	// A completed proof contains exactly its already assigned rows.
	scope := func(q *gorm.DB) *gorm.DB {
		q = q.Where("bank_account_id = ? AND tenant_id = ? AND transaction_date <= ?", rec.BankAccountID, tenantID, rec.StatementDate)
		if rec.Status == ReconciliationCompleted {
			return q.Where("reconciliation_id = ?", rec.ID)
		}
		return q.Where("reconciliation_id IS NULL OR reconciliation_id IN (SELECT id FROM "+reconTbl+" WHERE tenant_id = ? AND status = ?)", tenantID, ReconciliationInProgress)
	}
	var totalCount int64
	if err := scope(db.Table(btTbl)).Count(&totalCount).Error; err != nil {
		return nil, fmt.Errorf("count statement transactions: %w", err)
	}
	visibleQ, err := s.visible(ctx, schema, tenantID, userID)
	if err != nil {
		return nil, err
	}
	var txnRows []BankTransaction
	if err := scope(visibleQ).Order("transaction_date, id").Find(&txnRows).Error; err != nil {
		return nil, fmt.Errorf("load statement transactions: %w", err)
	}
	if int64(len(txnRows)) != totalCount {
		return nil, accounting.ErrReportAccess
	}

	proof := &StatementProof{
		Transactions:     make([]BankTransaction, 0, len(txnRows)),
		OutstandingLines: []StatementLedgerLine{},
		GLAccountID:      *acct.GLAccountID,
	}
	for _, txn := range txnRows {
		if txn.Currency != acct.Currency {
			return nil, invalid("transaction %s has a different currency (%s) than the account (%s)", txn.ID, txn.Currency, acct.Currency)
		}
		proof.Transactions = append(proof.Transactions, txn)
		proof.Activity = proof.Activity.Add(txn.Amount)
	}

	// Load journal lines for the GL account up to the statement date.
	settings, err := s.ledger.GetSettings(ctx, schema, tenantID)
	if err != nil {
		return nil, err
	}
	baseCcy := settings.DefaultCurrency

	jeTbl, _ := database.QualifiedTable(schema, "journal_entries")
	jelTbl, _ := database.QualifiedTable(schema, "journal_entry_lines")

	type ledgerLine struct {
		ID          string    `gorm:"column:id"`
		EntryNumber string    `gorm:"column:entry_number"`
		EntryDate   time.Time `gorm:"column:entry_date"`
		Description string    `gorm:"column:description"`
		SourceType  string
		SourceID    string
		MatterLinks string
		Amount      *decimal.Decimal `gorm:"column:amount"`
		Cleared     bool             `gorm:"column:cleared"`
		Hidden      bool             `gorm:"column:hidden"`
	}

	// Amount: if account currency == base, use base_debit-base_credit; else bind currency as arg.
	var amountExpr string
	var amountArgs []any
	if strings.EqualFold(acct.Currency, baseCcy) {
		amountExpr = "l.base_debit - l.base_credit"
	} else {
		amountExpr = "CASE WHEN l.currency = ? THEN l.debit_amount - l.credit_amount END"
		amountArgs = []any{acct.Currency}
	}

	clearedExpr := "EXISTS(SELECT 1 FROM " + btTbl + " b" +
		" LEFT JOIN " + payTbl + " p ON p.id = b.matched_payment_id AND p.tenant_id = b.tenant_id" +
		" WHERE b.tenant_id = ? AND b.bank_account_id = ?" +
		" AND b.transaction_date <= ?" +
		" AND b.status IN ('MATCHED','RECONCILED')" +
		" AND ((b.journal_entry_id = j.id AND b.currency = l.currency AND b.amount = l.debit_amount - l.credit_amount) OR p.journal_entry_id = j.id))"
	clearedArgs := []any{tenantID, rec.BankAccountID, rec.StatementDate}

	visibleMatters, err := contacts.NewGORMRepository(db).VisibleMatterIDs(ctx, schema, tenantID, userID)
	if err != nil {
		return nil, err
	}
	entryMatters, err := accounting.EntryMattersSQL(schema, "j.tenant_id", "CASE WHEN j.source_type = 'VOID' THEN j.source_id ELSE j.id END")
	if err != nil {
		return nil, err
	}
	hiddenExpr := "EXISTS (SELECT 1 FROM (" + entryMatters + ") m WHERE m.matter_id NOT IN (?))"
	matterLinks := "ARRAY(SELECT DISTINCT m.matter_id FROM (" + entryMatters + ") m ORDER BY m.matter_id)::text"
	selectExpr := "l.id, j.entry_number, j.entry_date, j.description, COALESCE(j.source_type,'') AS source_type, COALESCE(j.source_id::text,'') AS source_id, " + matterLinks + " AS matter_links, " + amountExpr + " AS amount, " + clearedExpr + " AS cleared, " + hiddenExpr + " AS hidden"
	selectArgs := append(append(amountArgs, clearedArgs...), visibleMatters)

	var lines []ledgerLine
	q := db.Table(jelTbl+" AS l").
		Select(selectExpr, selectArgs...).
		Joins("JOIN "+jeTbl+" j ON j.id = l.journal_entry_id AND j.tenant_id = l.tenant_id").
		Where("l.account_id = ? AND l.tenant_id = ? AND j.entry_date <= ? AND j.status IN ?",
			acct.GLAccountID, tenantID, rec.StatementDate, accounting.LedgerJournalStatuses).
		Order("j.entry_date, j.entry_number, l.id")
	if err := q.Scan(&lines).Error; err != nil {
		return nil, fmt.Errorf("load journal lines: %w", err)
	}
	for _, line := range lines {
		if line.Hidden {
			return nil, accounting.ErrReportAccess
		}
		if line.Amount == nil {
			return nil, invalid("journal %s has no amount in the bank account currency", line.EntryNumber)
		}
		proof.LedgerBalance = proof.LedgerBalance.Add(*line.Amount)
		proof.SourceLineIDs = append(proof.SourceLineIDs, line.ID)
		if !line.Cleared {
			proof.OutstandingLines = append(proof.OutstandingLines, StatementLedgerLine{
				ID: line.ID, EntryNumber: line.EntryNumber,
				EntryDate: line.EntryDate, Description: line.Description,
				Amount: *line.Amount,
			})
		}
	}
	sources, err := json.Marshal(lines)
	if err != nil {
		return nil, err
	}
	links, err := s.statementSourceLinks(db, schema, tenantID, txnRows)
	if err != nil {
		return nil, err
	}
	fingerprint := sha256.New()
	_, _ = fingerprint.Write(sources)
	_, _ = fingerprint.Write([]byte(links))
	proof.LedgerFingerprint = fmt.Sprintf("%x", fingerprint.Sum(nil))
	return proof, nil
}

// statementSourceLinks binds the frozen proof to the bank rows' current
// journal and payment matter links, including links that later disappear.
func (s *Service) statementSourceLinks(db *gorm.DB, schema, tenantID string, transactions []BankTransaction) (string, error) {
	if len(transactions) == 0 {
		return "", nil
	}
	ids := make([]string, 0, len(transactions))
	for _, row := range transactions {
		ids = append(ids, row.ID)
	}
	banks, err := database.QualifiedTable(schema, "bank_transactions")
	if err != nil {
		return "", err
	}
	payments, _ := database.QualifiedTable(schema, "payments")
	journals, _ := database.QualifiedTable(schema, "journal_entries")
	allocations, _ := database.QualifiedTable(schema, "payment_allocations")
	invoices, _ := database.QualifiedTable(schema, "invoices")
	entryMatters, err := accounting.EntryMattersSQL(schema, "b.tenant_id", "b.journal_entry_id")
	if err != nil {
		return "", err
	}
	// Include ownership, existence and allocations without exposing any of them in JSON.
	linksExpr := "jsonb_agg(jsonb_build_array(b.id, j.id, p.id, " +
		" ARRAY(SELECT m.matter_id FROM (" + entryMatters + ") m ORDER BY m.matter_id), " +
		" ARRAY(SELECT jsonb_build_array(a.invoice_id, i.matter_id) FROM " + allocations + " a " +
		" LEFT JOIN " + invoices + " i ON i.tenant_id = a.tenant_id AND i.id = a.invoice_id " +
		" WHERE a.tenant_id = b.tenant_id AND a.payment_id = p.id ORDER BY a.invoice_id, a.id)) ORDER BY b.id)::text"
	var links string
	err = db.Table(banks+" AS b").Select(linksExpr).
		Joins("LEFT JOIN "+payments+" p ON p.tenant_id = b.tenant_id AND p.id = b.matched_payment_id").
		Joins("LEFT JOIN "+journals+" j ON j.tenant_id = b.tenant_id AND j.id = b.journal_entry_id").
		Where("b.tenant_id = ? AND b.id IN ?", tenantID, ids).Scan(&links).Error
	return links, err
}
