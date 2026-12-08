package banking

import (
	"context"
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
}

func (BankReconciliation) TableName() string { return "bank_reconciliations" }

// StatementProof is computed at draft time and frozen at completion.
type StatementProof struct {
	Transactions     []BankTransaction     `json:"transactions"`
	LedgerBalance    decimal.Decimal       `json:"ledger_balance"`
	Activity         decimal.Decimal       `json:"activity"`
	OutstandingLines []StatementLedgerLine `json:"outstanding_lines"`
	CompletedBy      string                `json:"completed_by,omitempty"`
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
	q := t.Where("tenant_id = ?", tenantID)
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

func (s *Service) GetReconciliation(ctx context.Context, schema, tenantID, id string) (*BankReconciliation, error) {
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
	return &row, nil
}

func (s *Service) CreateReconciliation(ctx context.Context, schema, tenantID, userID string, req *CreateReconciliationRequest) (*BankReconciliation, error) {
	if req == nil {
		return nil, invalid("request is required")
	}
	acctID, err := uuid.Parse(strings.TrimSpace(req.BankAccountID))
	if err != nil {
		return nil, invalid("bank_account_id must be a valid UUID")
	}
	if _, err := s.GetBankAccount(ctx, schema, tenantID, acctID.String()); err != nil {
		if errors.Is(err, ErrNotFound) {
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

	// Check previous completed statement ordering and opening balance.
	var previous []struct {
		ClosingBalance decimal.Decimal `gorm:"column:closing_balance"`
		StatementDate  time.Time       `gorm:"column:statement_date"`
	}
	if err := db.Table(reconcTbl).
		Select("closing_balance, statement_date").
		Where("tenant_id = ? AND bank_account_id = ? AND status = ?", tenantID, row.BankAccountID, ReconciliationCompleted).
		Order("statement_date DESC").
		Limit(1).Find(&previous).Error; err != nil {
		return nil, fmt.Errorf("check previous reconciliation: %w", err)
	}
	if len(previous) > 0 {
		if !row.StatementDate.After(previous[0].StatementDate) || !row.OpeningBalance.Equal(previous[0].ClosingBalance) {
			return nil, invalid("statement must start after the last completed statement and use its closing balance as the opening balance")
		}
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

	// Count all in-scope rows without visibility filter.
	var totalCount int64
	if err := db.Table(btTbl).
		Where("bank_account_id = ? AND tenant_id = ? AND transaction_date <= ?", rec.BankAccountID, tenantID, rec.StatementDate).
		Where("reconciliation_id IS NULL OR reconciliation_id IN (SELECT id FROM "+reconTbl+" WHERE tenant_id = ? AND status = ?)", tenantID, ReconciliationInProgress).
		Count(&totalCount).Error; err != nil {
		return nil, fmt.Errorf("count statement transactions: %w", err)
	}

	// Count visible rows — uses s.visible() which applies matter restrictions.
	visibleQ, err := s.visible(ctx, schema, tenantID, userID)
	if err != nil {
		return nil, err
	}
	var visibleCount int64
	if err := visibleQ.
		Where("bank_account_id = ? AND transaction_date <= ?", rec.BankAccountID, rec.StatementDate).
		Where("reconciliation_id IS NULL OR reconciliation_id IN (SELECT id FROM "+reconTbl+" WHERE tenant_id = ? AND status = ?)", tenantID, ReconciliationInProgress).
		Count(&visibleCount).Error; err != nil {
		return nil, fmt.Errorf("count visible transactions: %w", err)
	}

	// If any transaction in scope is hidden for this actor, refuse — hidden rows would corrupt the balance.
	if totalCount != visibleCount {
		return nil, accounting.ErrReportAccess
	}

	// Load rows using visible scope.
	visibleQ2, err := s.visible(ctx, schema, tenantID, userID)
	if err != nil {
		return nil, err
	}
	var txnRows []BankTransaction
	if err := visibleQ2.
		Where("bank_account_id = ? AND transaction_date <= ?", rec.BankAccountID, rec.StatementDate).
		Where("reconciliation_id IS NULL OR reconciliation_id IN (SELECT id FROM "+reconTbl+" WHERE tenant_id = ? AND status = ?)", tenantID, ReconciliationInProgress).
		Order("transaction_date, id").
		Find(&txnRows).Error; err != nil {
		return nil, fmt.Errorf("load statement transactions: %w", err)
	}

	proof := &StatementProof{
		Transactions:     make([]BankTransaction, 0, len(txnRows)),
		OutstandingLines: []StatementLedgerLine{},
	}
	for _, txn := range txnRows {
		if txn.Currency != acct.Currency {
			return nil, invalid("transaction %s has a different currency (%s) than the account (%s)", txn.ID, txn.Currency, acct.Currency)
		}
		proof.Transactions = append(proof.Transactions, txn)
		proof.Activity = proof.Activity.Add(txn.Amount)
	}

	// Load journal lines for the GL account up to the statement date.
	// Determine base currency for amount selection.
	var settingsRow struct {
		DefaultCurrency string `gorm:"column:default_currency"`
	}
	_ = db.Table("public.tenants").
		Select("COALESCE(settings->>'default_currency','CAD') AS default_currency").
		Where("id = ?", tenantID).
		Scan(&settingsRow).Error // best effort; fall through to CAD default
	baseCcy := "CAD"
	if settingsRow.DefaultCurrency != "" {
		baseCcy = settingsRow.DefaultCurrency
	}

	jeTbl, _ := database.QualifiedTable(schema, "journal_entries")
	jelTbl, _ := database.QualifiedTable(schema, "journal_entry_lines")

	type ledgerLine struct {
		ID          string           `gorm:"column:id"`
		EntryNumber string           `gorm:"column:entry_number"`
		EntryDate   time.Time        `gorm:"column:entry_date"`
		Description string           `gorm:"column:description"`
		Amount      *decimal.Decimal `gorm:"column:amount"`
		Cleared     bool             `gorm:"column:cleared"`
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

	selectExpr := "l.id, j.entry_number, j.entry_date, j.description, " + amountExpr + " AS amount, " + clearedExpr + " AS cleared"
	selectArgs := append(amountArgs, clearedArgs...)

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
		if line.Amount == nil {
			return nil, invalid("journal %s has no amount in the bank account currency", line.EntryNumber)
		}
		proof.LedgerBalance = proof.LedgerBalance.Add(*line.Amount)
		if !line.Cleared {
			proof.OutstandingLines = append(proof.OutstandingLines, StatementLedgerLine{
				ID: line.ID, EntryNumber: line.EntryNumber,
				EntryDate: line.EntryDate, Description: line.Description,
				Amount: *line.Amount,
			})
		}
	}
	return proof, nil
}
