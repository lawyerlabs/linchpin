package banking

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
	"github.com/lawyerlabs/linchpin/ee/finance/internal/payments"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
)

// ---- sentinel errors ----

var (
	ErrBankMatchRuleNotFound    = errors.New("bank match rule not found")
	ErrTransferSameTransaction  = errors.New("a transfer cannot link a transaction to itself")
	ErrTransferAmountsNotEqual  = errors.New("transfer transactions must have equal and opposite amounts")
	ErrTransferCurrencyMismatch = errors.New("transfer transactions must have the same currency")
	ErrTransferSameAccount      = errors.New("transfer transactions must belong to different bank accounts")
	ErrTransferDuplicateLink    = errors.New("transactions are already linked as a transfer")
	ErrApprovedEvidenceRequired = errors.New("approved reconciliation evidence required")
)

// ---- types ----

// BankMatchField is the transaction field a match rule inspects.
type BankMatchField string

const (
	BankMatchFieldDescription      BankMatchField = "DESCRIPTION"
	BankMatchFieldReference        BankMatchField = "REFERENCE"
	BankMatchFieldCounterpartyName BankMatchField = "COUNTERPARTY_NAME"
	BankMatchFieldCounterpartyAcct BankMatchField = "COUNTERPARTY_ACCOUNT"
)

func NormalizeBankMatchField(v string) (BankMatchField, error) {
	f := BankMatchField(strings.ToUpper(strings.TrimSpace(v)))
	switch f {
	case BankMatchFieldDescription, BankMatchFieldReference,
		BankMatchFieldCounterpartyName, BankMatchFieldCounterpartyAcct:
		return f, nil
	case "":
		return BankMatchFieldDescription, nil
	}
	return "", invalid("match_field must be DESCRIPTION, REFERENCE, COUNTERPARTY_NAME or COUNTERPARTY_ACCOUNT")
}

// BankMatchRule tunes automatic matching for transactions matching a text pattern.
type BankMatchRule struct {
	ID                 string         `json:"id"                  gorm:"primaryKey;column:id"`
	TenantID           string         `json:"tenant_id"           gorm:"column:tenant_id"`
	BankAccountID      *string        `json:"bank_account_id,omitempty" gorm:"column:bank_account_id"`
	Name               string         `json:"name"                gorm:"column:name"`
	Priority           int            `json:"priority"            gorm:"column:priority"`
	MatchField         BankMatchField `json:"match_field"         gorm:"column:match_field"`
	Pattern            string         `json:"pattern"             gorm:"column:pattern"`
	MinConfidence      float64        `json:"min_confidence"      gorm:"column:min_confidence"`
	MaxDateDiffDays    int            `json:"max_date_diff_days"  gorm:"column:max_date_diff_days"`
	RequireExactAmount bool           `json:"require_exact_amount" gorm:"column:require_exact_amount"`
	IsActive           bool           `json:"is_active"           gorm:"column:is_active"`
	CreatedAt          time.Time      `json:"created_at"          gorm:"column:created_at"`
	UpdatedAt          time.Time      `json:"updated_at"          gorm:"column:updated_at"`
}

func (BankMatchRule) TableName() string { return "bank_match_rules" }

// BankMatchRuleFilter filters the list of match rules.
type BankMatchRuleFilter struct {
	BankAccountID string
	ActiveOnly    bool
	IncludeGlobal bool // also return rules with no bank_account_id
}

// CreateBankMatchRuleRequest is the payload to create a match rule.
type CreateBankMatchRuleRequest struct {
	BankAccountID      *string        `json:"bank_account_id,omitempty"`
	Name               string         `json:"name"`
	Priority           int            `json:"priority,omitempty"`
	MatchField         BankMatchField `json:"match_field,omitempty"`
	Pattern            string         `json:"pattern"`
	MinConfidence      float64        `json:"min_confidence,omitempty"`
	MaxDateDiffDays    int            `json:"max_date_diff_days,omitempty"`
	RequireExactAmount bool           `json:"require_exact_amount,omitempty"`
	IsActive           *bool          `json:"is_active,omitempty"`
}

// UpdateBankMatchRuleRequest is the payload to update a match rule.
type UpdateBankMatchRuleRequest struct {
	BankAccountID      *string         `json:"bank_account_id,omitempty"`
	ClearBankAccount   bool            `json:"clear_bank_account,omitempty"`
	Name               *string         `json:"name,omitempty"`
	Priority           *int            `json:"priority,omitempty"`
	MatchField         *BankMatchField `json:"match_field,omitempty"`
	Pattern            *string         `json:"pattern,omitempty"`
	MinConfidence      *float64        `json:"min_confidence,omitempty"`
	MaxDateDiffDays    *int            `json:"max_date_diff_days,omitempty"`
	RequireExactAmount *bool           `json:"require_exact_amount,omitempty"`
	IsActive           *bool           `json:"is_active,omitempty"`
}

// MatchTransactionRequest is the payload to match a transaction to a payment or journal.
type MatchTransactionRequest struct {
	PaymentID     string `json:"payment_id,omitempty"`
	JournalNumber string `json:"journal_number,omitempty"`
}

// UnmatchJournalRequest carries the reason for a journal un-match.
type UnmatchJournalRequest struct {
	Reason string `json:"reason"`
}

// TransferMatchRequest links two opposite bank transactions.
type TransferMatchRequest struct {
	CounterpartyTransactionID string `json:"counterparty_transaction_id"`
}

// MatchSuggestion is one suggested match candidate.
type MatchSuggestion struct {
	PaymentID     string          `json:"payment_id"`
	PaymentNumber string          `json:"payment_number"`
	PaymentDate   time.Time       `json:"payment_date"`
	Amount        decimal.Decimal `json:"amount"`
	ContactName   string          `json:"contact_name,omitempty"`
	Reference     string          `json:"reference,omitempty"`
	Confidence    float64         `json:"confidence"` // 0..1
	MatchReason   string          `json:"match_reason"`
}

// PaymentForMatching is the view the matcher needs.
type PaymentForMatching struct {
	ID            string          `gorm:"column:id"`
	PaymentNumber string          `gorm:"column:payment_number"`
	PaymentDate   time.Time       `gorm:"column:payment_date"`
	Amount        decimal.Decimal `gorm:"column:amount"`
	ContactName   string          `gorm:"column:contact_name"`
	Reference     string          `gorm:"column:reference"`
}

// ---- Match Rule CRUD ----

func (s *Service) ListBankMatchRules(ctx context.Context, schema, tenantID string, f *BankMatchRuleFilter) ([]BankMatchRule, error) {
	t, err := s.table(ctx, schema, "bank_match_rules")
	if err != nil {
		return nil, err
	}
	q := t.Where("tenant_id = ?", tenantID)
	if f != nil {
		if f.ActiveOnly {
			q = q.Where("is_active = true")
		}
		if f.BankAccountID != "" {
			if f.IncludeGlobal {
				q = q.Where("bank_account_id = ? OR bank_account_id IS NULL", f.BankAccountID)
			} else {
				q = q.Where("bank_account_id = ?", f.BankAccountID)
			}
		}
	}
	var rules []BankMatchRule
	if err := q.Order("priority ASC, name ASC, created_at ASC").Find(&rules).Error; err != nil {
		return nil, fmt.Errorf("list bank match rules: %w", err)
	}
	if rules == nil {
		rules = []BankMatchRule{}
	}
	return rules, nil
}

func (s *Service) GetBankMatchRule(ctx context.Context, schema, tenantID, id string) (*BankMatchRule, error) {
	t, err := s.table(ctx, schema, "bank_match_rules")
	if err != nil {
		return nil, err
	}
	var rule BankMatchRule
	if err := t.Where("id = ? AND tenant_id = ?", id, tenantID).Take(&rule).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrBankMatchRuleNotFound
		}
		return nil, fmt.Errorf("get bank match rule: %w", err)
	}
	return &rule, nil
}

func (s *Service) CreateBankMatchRule(ctx context.Context, schema, tenantID string, req *CreateBankMatchRuleRequest) (*BankMatchRule, error) {
	if req == nil {
		return nil, invalid("request is required")
	}
	acctID, err := s.normalizeBankMatchRuleAccount(ctx, schema, tenantID, req.BankAccountID)
	if err != nil {
		return nil, err
	}
	field, err := NormalizeBankMatchField(string(req.MatchField))
	if err != nil {
		return nil, err
	}
	name, pattern, err := validateBankMatchRuleText(req.Name, req.Pattern)
	if err != nil {
		return nil, err
	}
	priority := req.Priority
	if priority == 0 {
		priority = 100
	}
	minConf := req.MinConfidence
	if minConf == 0 {
		minConf = 0.7
	}
	maxDiff := req.MaxDateDiffDays
	if maxDiff == 0 {
		maxDiff = defaultMaxDateDiff
	}
	if err := validateBankMatchRuleNumbers(minConf, maxDiff); err != nil {
		return nil, err
	}
	active := true
	if req.IsActive != nil {
		active = *req.IsActive
	}
	now := time.Now().UTC()
	rule := &BankMatchRule{
		ID: uuid.New().String(), TenantID: tenantID, BankAccountID: acctID,
		Name: name, Priority: priority, MatchField: field, Pattern: pattern,
		MinConfidence: minConf, MaxDateDiffDays: maxDiff, RequireExactAmount: req.RequireExactAmount,
		IsActive: active, CreatedAt: now, UpdatedAt: now,
	}
	t, err := s.table(ctx, schema, "bank_match_rules")
	if err != nil {
		return nil, err
	}
	if err := t.Create(rule).Error; err != nil {
		return nil, fmt.Errorf("create bank match rule: %w", err)
	}
	return rule, nil
}

func (s *Service) UpdateBankMatchRule(ctx context.Context, schema, tenantID, id string, req *UpdateBankMatchRuleRequest) (*BankMatchRule, error) {
	if req == nil {
		return nil, invalid("request is required")
	}
	rule, err := s.GetBankMatchRule(ctx, schema, tenantID, id)
	if err != nil {
		return nil, err
	}
	t, err := s.table(ctx, schema, "bank_match_rules")
	if err != nil {
		return nil, err
	}
	if err := t.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND tenant_id = ?", id, tenantID).Take(rule).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrBankMatchRuleNotFound
		}
		return nil, fmt.Errorf("lock bank match rule: %w", err)
	}
	if req.ClearBankAccount {
		rule.BankAccountID = nil
	} else if req.BankAccountID != nil {
		acctID, err := s.normalizeBankMatchRuleAccount(ctx, schema, tenantID, req.BankAccountID)
		if err != nil {
			return nil, err
		}
		rule.BankAccountID = acctID
	}
	if req.Name != nil {
		n, _, err := validateBankMatchRuleText(*req.Name, rule.Pattern)
		if err != nil {
			return nil, err
		}
		rule.Name = n
	}
	if req.Pattern != nil {
		_, p, err := validateBankMatchRuleText(rule.Name, *req.Pattern)
		if err != nil {
			return nil, err
		}
		rule.Pattern = p
	}
	if req.Priority != nil {
		rule.Priority = *req.Priority
	}
	if req.MatchField != nil {
		f, err := NormalizeBankMatchField(string(*req.MatchField))
		if err != nil {
			return nil, err
		}
		rule.MatchField = f
	}
	if req.MinConfidence != nil {
		rule.MinConfidence = *req.MinConfidence
	}
	if req.MaxDateDiffDays != nil {
		rule.MaxDateDiffDays = *req.MaxDateDiffDays
	}
	if err := validateBankMatchRuleNumbers(rule.MinConfidence, rule.MaxDateDiffDays); err != nil {
		return nil, err
	}
	if req.RequireExactAmount != nil {
		rule.RequireExactAmount = *req.RequireExactAmount
	}
	if req.IsActive != nil {
		rule.IsActive = *req.IsActive
	}
	rule.UpdatedAt = time.Now().UTC()
	res := t.Where("id = ? AND tenant_id = ?", id, tenantID).Updates(map[string]any{
		"bank_account_id":      rule.BankAccountID,
		"name":                 rule.Name,
		"priority":             rule.Priority,
		"match_field":          rule.MatchField,
		"pattern":              rule.Pattern,
		"min_confidence":       rule.MinConfidence,
		"max_date_diff_days":   rule.MaxDateDiffDays,
		"require_exact_amount": rule.RequireExactAmount,
		"is_active":            rule.IsActive,
		"updated_at":           rule.UpdatedAt,
	})
	if res.Error != nil {
		return nil, fmt.Errorf("update bank match rule: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, ErrBankMatchRuleNotFound
	}
	return rule, nil
}

func (s *Service) DeleteBankMatchRule(ctx context.Context, schema, tenantID, id string) error {
	t, err := s.table(ctx, schema, "bank_match_rules")
	if err != nil {
		return err
	}
	res := t.Where("id = ? AND tenant_id = ?", id, tenantID).Delete(&BankMatchRule{})
	if res.Error != nil {
		return fmt.Errorf("delete bank match rule: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrBankMatchRuleNotFound
	}
	return nil
}

// ---- Match / Unmatch (payment) ----

// MatchTransaction links a statement row to one eligible posted payment.
func (s *Service) MatchTransaction(ctx context.Context, schema, tenantID, userID, transactionID, paymentID string) error {
	payID, err := uuid.Parse(strings.TrimSpace(paymentID))
	if err != nil {
		return invalid("payment_id must be a valid UUID")
	}
	unavailable := conflict("transaction or payment is unavailable for matching")
	q, err := s.visible(ctx, schema, tenantID, userID)
	if err != nil {
		return err
	}
	var txn BankTransaction
	err = q.Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: "bank_transactions"}}).
		Where("bank_transactions.id = ? AND bank_transactions.status = ? AND bank_transactions.reconciliation_id IS NULL AND bank_transactions.journal_entry_id IS NULL AND bank_transactions.matched_payment_id IS NULL AND COALESCE(bank_transactions.match_status,'') <> 'EXCLUDED'",
			transactionID, StatusUnmatched).Take(&txn).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return unavailable
	}
	if err != nil {
		return fmt.Errorf("lock statement transaction: %w", err)
	}

	// Take the payment lock before checking whether another statement has used it.
	// The eligibility query must see matches committed while this request waited.
	table, err := s.table(ctx, schema, "payments")
	if err != nil {
		return err
	}
	var lockedID string
	err = table.Select("id").Where("tenant_id = ? AND id = ?", tenantID, payID.String()).
		Clauses(clause.Locking{Strength: "UPDATE"}).Take(&lockedID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return unavailable
	}
	if err != nil {
		return fmt.Errorf("lock payment for bank match: %w", err)
	}

	eligible, err := s.eligiblePayments(ctx, schema, tenantID, userID, &txn)
	if err != nil {
		return err
	}
	var journalID string
	err = eligible.Select("j.id").Where("p.id = ?", lockedID).
		Clauses(clause.Locking{Strength: "SHARE"}).
		Take(&journalID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return unavailable
	}
	if err != nil {
		return fmt.Errorf("check payment match eligibility: %w", err)
	}
	if err := accounting.NewGORMRepository(s.db).LockEntryMatters(ctx, schema, tenantID, userID, journalID); err != nil {
		if errors.Is(err, contacts.ErrMatterNotFound) {
			return unavailable
		}
		return err
	}

	bankTransactions, err := s.table(ctx, schema, "bank_transactions")
	if err != nil {
		return err
	}
	return bankTransactions.Where("tenant_id = ? AND id = ?", tenantID, txn.ID).Updates(map[string]any{
		"matched_payment_id": lockedID,
		"status":             StatusMatched,
		"follow_up_status":   FollowUpNone,
		"matched_at":         time.Now().UTC(),
	}).Error
}

// UnmatchTransaction removes a payment match (or transfer match) from a transaction.
// A reconciled transaction cannot be unmatched.
func (s *Service) UnmatchTransaction(ctx context.Context, schema, tenantID, userID, transactionID string) error {
	q, err := s.visible(ctx, schema, tenantID, userID)
	if err != nil {
		return err
	}

	// Collect locked rows so we can handle transfer pairs.
	var rows []BankTransaction
	if err := q.Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: "bank_transactions"}}).
		Where("(bank_transactions.id = ?) AND bank_transactions.tenant_id = ? AND bank_transactions.status = ? AND bank_transactions.journal_entry_id IS NULL",
			transactionID, tenantID, StatusMatched).
		Order("bank_transactions.id").Find(&rows).Error; err != nil {
		return fmt.Errorf("lock transaction: %w", err)
	}
	if len(rows) == 0 {
		return conflict("transaction is not matched or is reconciled")
	}
	tx := rows[0]
	if tx.ReconciliationID != nil {
		return conflict("reconciled transaction cannot be unmatched")
	}

	// Check for a transfer pair and lock the counterpart too (must also be visible).
	transferTbl, err := s.table(ctx, schema, "bank_transfer_matches")
	if err != nil {
		return err
	}
	var link struct {
		TransactionID             string `gorm:"column:transaction_id"`
		CounterpartyTransactionID string `gorm:"column:counterparty_transaction_id"`
	}
	_ = transferTbl.Where("transaction_id = ? OR counterparty_transaction_id = ?", transactionID, transactionID).First(&link).Error
	ids := []string{transactionID}
	if link.TransactionID != "" {
		counterID := link.CounterpartyTransactionID
		if link.TransactionID != transactionID {
			counterID = link.TransactionID
		}
		ids = append(ids, counterID)
		sort.Strings(ids)

		// Lock both rows through the visibility scope; if the counterparty is hidden, refuse.
		q2, err := s.visible(ctx, schema, tenantID, userID)
		if err != nil {
			return err
		}
		var locked []BankTransaction
		if err := q2.Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: "bank_transactions"}}).
			Where("bank_transactions.id IN ? AND bank_transactions.tenant_id = ? AND bank_transactions.status = ? AND bank_transactions.journal_entry_id IS NULL",
				ids, tenantID, StatusMatched).
			Order("bank_transactions.id").Find(&locked).Error; err != nil {
			return fmt.Errorf("lock transfer pair: %w", err)
		}
		if len(locked) != len(ids) {
			// Counterparty exists but is on a hidden matter.
			return accounting.ErrReportAccess
		}
	}

	bt, err := s.table(ctx, schema, "bank_transactions")
	if err != nil {
		return err
	}
	res := bt.Where("id IN ? AND tenant_id = ? AND status = ? AND journal_entry_id IS NULL AND reconciliation_id IS NULL",
		ids, tenantID, StatusMatched).
		Updates(map[string]any{
			"matched_payment_id": nil,
			"status":             StatusUnmatched,
			"matched_at":         nil,
		})
	if res.Error != nil {
		return fmt.Errorf("unmatch transaction: %w", res.Error)
	}
	if res.RowsAffected != int64(len(ids)) {
		return conflict("transaction cannot be unmatched; it may be reconciled")
	}
	if link.TransactionID != "" {
		if err := transferTbl.Where("transaction_id = ? OR counterparty_transaction_id = ?", transactionID, transactionID).Delete(nil).Error; err != nil {
			return fmt.Errorf("remove transfer link: %w", err)
		}
	}
	return nil
}

// MatchJournal links a bank transaction to a posted manual journal entry line.
func (s *Service) MatchJournal(ctx context.Context, schema, tenantID, transactionID, journalNumber, actor string) error {
	q, err := s.visible(ctx, schema, tenantID, actor)
	if err != nil {
		return err
	}

	var tx BankTransaction
	if err := q.Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: "bank_transactions"}}).
		Where("bank_transactions.id = ? AND bank_transactions.tenant_id = ? AND COALESCE(bank_transactions.match_status,'') <> 'EXCLUDED'",
			transactionID, tenantID).Take(&tx).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("lock transaction: %w", err)
	}
	if tx.Status != StatusUnmatched || tx.MatchedPaymentID != nil || tx.JournalEntryID != nil || tx.ReconciliationID != nil {
		return conflict("transaction is already matched")
	}

	entries, _ := database.QualifiedTable(schema, "journal_entries")
	accounts, _ := database.QualifiedTable(schema, "bank_accounts")
	jeLines, err := s.table(ctx, schema, "journal_entry_lines")
	if err != nil {
		return err
	}
	var lines []struct {
		ID             string `gorm:"column:id"`
		JournalEntryID string `gorm:"column:journal_entry_id"`
	}
	if err := jeLines.Select("journal_entry_lines.id, journal_entry_lines.journal_entry_id").
		Joins("JOIN "+entries+" j ON j.id = journal_entry_lines.journal_entry_id AND j.tenant_id = journal_entry_lines.tenant_id").
		Joins("JOIN "+accounts+" b ON b.gl_account_id = journal_entry_lines.account_id AND b.tenant_id = j.tenant_id AND b.currency = journal_entry_lines.currency").
		Where("j.tenant_id = ? AND j.entry_number = ? AND j.status = 'POSTED' AND j.source_id IS NULL AND COALESCE(j.source_type,'') IN ('','MANUAL')",
			tenantID, journalNumber).
		Where("b.id = ? AND b.currency = ? AND journal_entry_lines.debit_amount - journal_entry_lines.credit_amount = ? AND journal_entry_lines.debit_amount <> journal_entry_lines.credit_amount",
			tx.BankAccountID, tx.Currency, tx.Amount).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Limit(2).Find(&lines).Error; err != nil {
		return fmt.Errorf("find journal line: %w", err)
	}
	unavailable := invalid("enter a posted journal number with one matching bank line for this account, currency and signed amount")
	if len(lines) != 1 {
		return unavailable
	}
	if err := accounting.NewGORMRepository(s.db).LockEntryMatters(ctx, schema, tenantID, actor, lines[0].JournalEntryID); err != nil {
		if errors.Is(err, contacts.ErrMatterNotFound) {
			return unavailable
		}
		return err
	}

	bjm, err := s.table(ctx, schema, "bank_journal_matches")
	if err != nil {
		return err
	}
	if err := bjm.Create(map[string]any{
		"transaction_id":  tx.ID,
		"tenant_id":       tenantID,
		"journal_line_id": lines[0].ID,
		"matched_by":      actor,
	}).Error; err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return conflict("transaction or journal line is already matched")
		}
		return fmt.Errorf("create bank journal match: %w", err)
	}
	bt, err := s.table(ctx, schema, "bank_transactions")
	if err != nil {
		return err
	}
	return bt.Where("id = ? AND tenant_id = ?", tx.ID, tenantID).
		Updates(map[string]any{
			"journal_entry_id": lines[0].JournalEntryID,
			"status":           StatusMatched,
			"matched_at":       time.Now().UTC(),
		}).Error
}

// UnmatchJournal removes a manual journal link from a bank transaction.
func (s *Service) UnmatchJournal(ctx context.Context, schema, tenantID, transactionID, reason, actor string) error {
	if strings.TrimSpace(reason) == "" {
		return invalid("reason is required to remove a journal match")
	}
	q, err := s.visible(ctx, schema, tenantID, actor)
	if err != nil {
		return err
	}
	var tx BankTransaction
	if err := q.Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: "bank_transactions"}}).
		Where("bank_transactions.id = ? AND bank_transactions.tenant_id = ?", transactionID, tenantID).
		Take(&tx).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("lock transaction: %w", err)
	}
	if tx.Status != StatusMatched || tx.ReconciliationID != nil || tx.JournalEntryID == nil {
		return conflict("transaction is not matched to a journal or is reconciled")
	}

	bjm, err := s.table(ctx, schema, "bank_journal_matches")
	if err != nil {
		return err
	}
	res := bjm.Where("tenant_id = ? AND transaction_id = ? AND removed_at IS NULL", tenantID, transactionID).
		Updates(map[string]any{
			"removed_at":     time.Now().UTC(),
			"removed_by":     actor,
			"removal_reason": strings.TrimSpace(reason),
		})
	if res.Error != nil {
		return fmt.Errorf("remove journal match: %w", res.Error)
	}
	if res.RowsAffected != 1 {
		return conflict("no active journal match found for this transaction")
	}
	bt, err := s.table(ctx, schema, "bank_transactions")
	if err != nil {
		return err
	}
	return bt.Where("id = ? AND tenant_id = ?", transactionID, tenantID).
		Updates(map[string]any{
			"journal_entry_id": nil,
			"status":           StatusUnmatched,
			"matched_at":       nil,
		}).Error
}

// MatchTransfer links two opposite-sign bank transactions as an internal transfer.
func (s *Service) MatchTransfer(ctx context.Context, schema, tenantID, userID, transactionID, counterpartyID string) error {
	if transactionID == counterpartyID {
		return ErrTransferSameTransaction
	}
	q, err := s.visible(ctx, schema, tenantID, userID)
	if err != nil {
		return err
	}
	var rows []BankTransaction
	if err := q.Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: "bank_transactions"}}).
		Where("bank_transactions.tenant_id = ? AND bank_transactions.id IN ?", tenantID, []string{transactionID, counterpartyID}).
		Order("bank_transactions.id").Find(&rows).Error; err != nil {
		return fmt.Errorf("lock transfer transactions: %w", err)
	}
	if len(rows) != 2 {
		return ErrNotFound
	}
	var src, ctr *BankTransaction
	for i := range rows {
		if rows[i].ID == transactionID {
			src = &rows[i]
		} else {
			ctr = &rows[i]
		}
	}
	if src.BankAccountID == ctr.BankAccountID {
		return ErrTransferSameAccount
	}
	if !strings.EqualFold(src.Currency, ctr.Currency) {
		return ErrTransferCurrencyMismatch
	}
	if !src.Amount.Abs().Equal(ctr.Amount.Abs()) || src.Amount.Sign() == ctr.Amount.Sign() {
		return ErrTransferAmountsNotEqual
	}
	if src.Status != StatusUnmatched || ctr.Status != StatusUnmatched ||
		src.JournalEntryID != nil || ctr.JournalEntryID != nil {
		return conflict("one or both transactions are already matched")
	}

	// Check for existing link.
	linkTbl, err := s.table(ctx, schema, "bank_transfer_matches")
	if err != nil {
		return err
	}
	var cnt int64
	if err := linkTbl.Where(
		"(transaction_id = ? AND counterparty_transaction_id = ?) OR (transaction_id = ? AND counterparty_transaction_id = ?)",
		transactionID, counterpartyID, counterpartyID, transactionID,
	).Count(&cnt).Error; err != nil {
		return err
	}
	if cnt > 0 {
		return ErrTransferDuplicateLink
	}

	bt, err := s.table(ctx, schema, "bank_transactions")
	if err != nil {
		return err
	}
	res := bt.Where("id IN ? AND tenant_id = ? AND status = ? AND journal_entry_id IS NULL",
		[]string{transactionID, counterpartyID}, tenantID, StatusUnmatched).
		Updates(map[string]any{"status": StatusMatched, "follow_up_status": FollowUpNone, "matched_at": time.Now().UTC()})
	if res.Error != nil {
		return fmt.Errorf("match transfer: %w", res.Error)
	}
	if res.RowsAffected != 2 {
		return conflict("one or both transactions are already matched")
	}
	if err := linkTbl.Create(map[string]any{
		"tenant_id":                   tenantID,
		"transaction_id":              transactionID,
		"counterparty_transaction_id": counterpartyID,
	}).Error; err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ErrTransferDuplicateLink
		}
		return fmt.Errorf("create transfer link: %w", err)
	}
	return nil
}

// ---- Suggestions / Auto-match ----

const defaultMaxDateDiff = 7

// matcherConfig contains the tunable parameters for the matching algorithm.
type matcherConfig struct {
	ExactAmountBonus    float64
	DateProximityWeight float64
	ReferenceWeight     float64
	NameWeight          float64
	MinConfidence       float64
	MaxDateDiff         int
}

func defaultMatcherConfig() matcherConfig {
	return matcherConfig{
		ExactAmountBonus:    0.5,
		DateProximityWeight: 0.2,
		ReferenceWeight:     0.2,
		NameWeight:          0.1,
		MinConfidence:       0.3,
		MaxDateDiff:         defaultMaxDateDiff,
	}
}

// GetMatchSuggestions returns top-5 payment match candidates for a bank transaction.
func (s *Service) GetMatchSuggestions(ctx context.Context, schema, tenantID, userID, transactionID string) ([]MatchSuggestion, error) {
	tx, err := s.GetTransaction(ctx, schema, tenantID, userID, transactionID)
	if err != nil {
		return nil, err
	}
	candidates, err := s.listPaymentCandidates(ctx, schema, tenantID, userID, tx)
	if err != nil {
		return nil, err
	}
	cfg := defaultMatcherConfig()
	suggestions := matchPayments(tx, candidates, cfg)
	sort.Slice(suggestions, func(i, j int) bool { return suggestions[i].Confidence > suggestions[j].Confidence })
	if len(suggestions) > 5 {
		suggestions = suggestions[:5]
	}
	return suggestions, nil
}

// AutoMatchTransactions auto-matches unmatched transactions for a bank account.
// Returns the count of newly matched transactions.
func (s *Service) AutoMatchTransactions(ctx context.Context, schema, tenantID, userID, bankAccountID string, minConfidence float64) (int, error) {
	txns, err := s.ListTransactions(ctx, schema, tenantID, userID, &TransactionFilter{
		BankAccountID: bankAccountID,
		Status:        StatusUnmatched,
	})
	if err != nil {
		return 0, err
	}

	rules, err := s.ListBankMatchRules(ctx, schema, tenantID, &BankMatchRuleFilter{
		BankAccountID: bankAccountID,
		ActiveOnly:    true,
		IncludeGlobal: true,
	})
	if err != nil {
		return 0, err
	}

	matched := 0
	for i := range txns {
		tx := &txns[i]
		rule := firstMatchingRule(tx, bankAccountID, rules)
		cfg := configForRule(rule, minConfidence)

		candidates, err := s.listPaymentCandidates(ctx, schema, tenantID, userID, tx)
		if err != nil {
			continue
		}
		if rule != nil && rule.RequireExactAmount {
			abs := tx.Amount.Abs()
			filtered := candidates[:0]
			for _, c := range candidates {
				if c.Amount.Abs().Equal(abs) {
					filtered = append(filtered, c)
				}
			}
			candidates = filtered
		}

		suggestions := matchPayments(tx, candidates, cfg)
		if len(suggestions) == 0 {
			continue
		}
		sort.Slice(suggestions, func(i, j int) bool { return suggestions[i].Confidence > suggestions[j].Confidence })
		best := suggestions[0]
		if best.Confidence < cfg.MinConfidence {
			continue
		}
		if len(suggestions) > 1 && suggestions[1].Confidence > best.Confidence*0.9 {
			continue // too close — skip
		}
		if err := s.MatchTransaction(ctx, schema, tenantID, userID, tx.ID, best.PaymentID); err == nil {
			matched++
		}
	}
	return matched, nil
}

// ---- CreatePaymentFromTransaction ----

// CreatePaymentFromTransaction creates a bare (unallocated) payment from a bank
// transaction and immediately links the transaction to it.
func (s *Service) CreatePaymentFromTransaction(ctx context.Context, schema, tenantID, userID, transactionID string) (string, error) {
	tx, err := s.GetTransaction(ctx, schema, tenantID, userID, transactionID)
	if err != nil {
		return "", err
	}
	if tx.Status != StatusUnmatched {
		return "", conflict("transaction is already matched")
	}

	// Determine payment type from sign: positive = received, negative = made.
	var ptype payments.PaymentType
	if tx.Amount.IsNegative() {
		ptype = payments.PaymentTypeMade
	} else {
		ptype = payments.PaymentTypeReceived
	}

	// Get the bank account to know its GL account for posting.
	acct, err := s.GetBankAccount(ctx, schema, tenantID, tx.BankAccountID)
	if err != nil {
		return "", fmt.Errorf("get bank account: %w", err)
	}
	bankGL := ""
	if acct.GLAccountID != nil {
		bankGL = *acct.GLAccountID
	}

	currency := tx.Currency
	if currency == "" {
		currency = acct.Currency
	}

	// Build a minimal CreateRequest and delegate to payments.Service.
	pmtSvc := payments.NewService(s.db, s.ledger, nil)
	req := &payments.CreateRequest{
		PaymentType:  ptype,
		PaymentDate:  tx.TransactionDate,
		Amount:       tx.Amount.Abs(),
		Currency:     currency,
		ExchangeRate: decimal.NewFromInt(1),
		Reference:    tx.Reference,
		Notes:        "Created from bank transaction: " + tx.Description,
		BankAccount:  bankGL,
	}
	p, err := pmtSvc.Create(ctx, schema, tenantID, userID, req)
	if err != nil {
		return "", fmt.Errorf("create payment: %w", err)
	}

	// Link the transaction to the new payment.
	bt, err := s.table(ctx, schema, "bank_transactions")
	if err != nil {
		return "", err
	}
	res := bt.Where("id = ? AND tenant_id = ? AND status = ? AND matched_payment_id IS NULL AND journal_entry_id IS NULL",
		transactionID, tenantID, StatusUnmatched).
		Updates(map[string]any{
			"matched_payment_id": p.ID,
			"status":             StatusMatched,
			"follow_up_status":   FollowUpNone,
			"matched_at":         time.Now().UTC(),
		})
	if res.Error != nil {
		return "", fmt.Errorf("link transaction to payment: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return "", conflict("transaction is already matched")
	}
	return p.ID, nil
}

// ---- internal helpers ----

// eligiblePayments uses the posted journal rather than a payment's optional legacy
// bank reference. Both suggestions and the write path use the same criteria.
func (s *Service) eligiblePayments(ctx context.Context, schema, tenantID, userID string, txn *BankTransaction) (*gorm.DB, error) {
	paymentType := payments.PaymentTypeReceived
	if txn.Amount.IsNegative() {
		paymentType = payments.PaymentTypeMade
	}
	paymentsTable, err := database.QualifiedTable(schema, "payments")
	if err != nil {
		return nil, err
	}
	entries, _ := database.QualifiedTable(schema, "journal_entries")
	lines, _ := database.QualifiedTable(schema, "journal_entry_lines")
	banks, _ := database.QualifiedTable(schema, "bank_accounts")
	accounts, _ := database.QualifiedTable(schema, "accounts")
	transactions, _ := database.QualifiedTable(schema, "bank_transactions")

	visible, err := contacts.NewGORMRepository(s.db).VisibleMatterIDs(ctx, schema, tenantID, userID)
	if err != nil {
		return nil, err
	}
	entryMatters, err := accounting.EntryMattersSQL(schema, "j.tenant_id", "j.id")
	if err != nil {
		return nil, err
	}
	return s.db.WithContext(ctx).Table(paymentsTable+" AS p").
		Joins("JOIN "+entries+" j ON j.tenant_id = p.tenant_id AND j.id = p.journal_entry_id").
		Joins("JOIN "+banks+" b ON b.tenant_id = p.tenant_id AND b.id = ? AND b.currency = p.currency", txn.BankAccountID).
		Joins("JOIN "+accounts+" a ON a.tenant_id = b.tenant_id AND a.id = b.gl_account_id AND a.account_type = 'ASSET' AND a.code NOT IN ('1200','1210')").
		Where("p.tenant_id = ? AND p.payment_type = ? AND p.amount = ? AND p.currency = ?", tenantID, paymentType, txn.Amount.Abs(), txn.Currency).
		Where("p.reversed_by_payment_id IS NULL AND p.reversed_at IS NULL AND p.reversal_of_payment_id IS NULL AND j.status = 'POSTED'").
		Where("NOT EXISTS (SELECT 1 FROM "+transactions+" matched WHERE matched.tenant_id = p.tenant_id AND matched.matched_payment_id = p.id)").
		Where("EXISTS (SELECT 1 FROM "+lines+" l WHERE l.tenant_id = j.tenant_id AND l.journal_entry_id = j.id "+
			"AND l.account_id = a.id AND l.currency = p.currency AND l.debit_amount - l.credit_amount = ?)", txn.Amount).
		Where("NOT EXISTS (SELECT 1 FROM ("+entryMatters+") m WHERE m.matter_id NOT IN (?))", visible), nil
}

func (s *Service) listPaymentCandidates(ctx context.Context, schema, tenantID, userID string, txn *BankTransaction) ([]PaymentForMatching, error) {
	q, err := s.eligiblePayments(ctx, schema, tenantID, userID, txn)
	if err != nil {
		return nil, err
	}
	contactsTable, _ := database.QualifiedTable(schema, "contacts")
	var out []PaymentForMatching
	if err := q.Select("p.id, p.payment_number, p.payment_date, p.amount, COALESCE(c.name,'') AS contact_name, COALESCE(p.reference,'') AS reference").
		Joins("LEFT JOIN " + contactsTable + " c ON c.id = p.contact_id AND c.tenant_id = p.tenant_id").
		Order(clause.OrderBy{Expression: clause.Expr{SQL: "ABS(p.payment_date - CAST(? AS date)), p.id", Vars: []any{txn.TransactionDate}}}).
		Limit(20).Scan(&out).Error; err != nil {
		return nil, fmt.Errorf("list payment candidates: %w", err)
	}
	return out, nil
}

func matchPayments(tx *BankTransaction, candidates []PaymentForMatching, cfg matcherConfig) []MatchSuggestion {
	abs := tx.Amount.Abs()
	var out []MatchSuggestion
	for _, c := range candidates {
		conf := 0.0
		var reasons []string

		ca := c.Amount.Abs()
		if abs.Equal(ca) {
			conf += cfg.ExactAmountBonus
			reasons = append(reasons, "exact amount")
		} else {
			diff := abs.Sub(ca).Abs()
			pct := diff.Div(ca).InexactFloat64()
			if pct < 0.01 {
				conf += cfg.ExactAmountBonus * 0.8
				reasons = append(reasons, "amount within 1%")
			} else if pct < 0.05 {
				conf += cfg.ExactAmountBonus * 0.5
				reasons = append(reasons, "amount within 5%")
			}
		}

		days := math.Abs(tx.TransactionDate.Sub(c.PaymentDate).Hours() / 24)
		if days <= float64(cfg.MaxDateDiff) {
			score := cfg.DateProximityWeight * (1 - days/float64(cfg.MaxDateDiff))
			conf += score
			if days == 0 {
				reasons = append(reasons, "same date")
			} else if days <= 2 {
				reasons = append(reasons, "date within 2 days")
			}
		}

		if tx.Reference != "" && c.Reference != "" {
			sim := strSimilarity(normalizeRef(tx.Reference), normalizeRef(c.Reference))
			if sim > 0.8 {
				conf += cfg.ReferenceWeight
				reasons = append(reasons, "reference match")
			} else if sim > 0.5 {
				conf += cfg.ReferenceWeight * 0.5
				reasons = append(reasons, "partial reference match")
			}
		}

		if tx.CounterpartyName != "" && c.ContactName != "" {
			sim := strSimilarity(normalizeName(tx.CounterpartyName), normalizeName(c.ContactName))
			if sim > 0.7 {
				conf += cfg.NameWeight
				reasons = append(reasons, "name match")
			} else if sim > 0.4 {
				conf += cfg.NameWeight * 0.5
				reasons = append(reasons, "partial name match")
			}
		}

		if strings.Contains(strings.ToLower(tx.Description), strings.ToLower(c.PaymentNumber)) {
			conf += 0.1
			reasons = append(reasons, "payment number in description")
		}

		if conf >= cfg.MinConfidence {
			if conf > 1.0 {
				conf = 1.0
			}
			out = append(out, MatchSuggestion{
				PaymentID: c.ID, PaymentNumber: c.PaymentNumber, PaymentDate: c.PaymentDate,
				Amount: c.Amount, ContactName: c.ContactName, Reference: c.Reference,
				Confidence: conf, MatchReason: strings.Join(reasons, ", "),
			})
		}
	}
	return out
}

var reNonAlnum = regexp.MustCompile(`[^a-z0-9]`)

func normalizeRef(s string) string {
	return reNonAlnum.ReplaceAllString(strings.ToLower(strings.TrimSpace(s)), "")
}

func normalizeName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	for _, sfx := range []string{" oü", " as", " ou", " llc", " ltd", " inc", " gmbh", " ag"} {
		s = strings.TrimSuffix(s, sfx)
	}
	return regexp.MustCompile(`\s+`).ReplaceAllString(s, " ")
}

func strSimilarity(a, b string) float64 {
	if a == b {
		return 1.0
	}
	if len(a) == 0 || len(b) == 0 {
		return 0.0
	}
	maxLen := float64(max(len(a), len(b)))
	return 1.0 - float64(levenshtein(a, b))/maxLen
}

func levenshtein(a, b string) int {
	m, n := len(a), len(b)
	prev := make([]int, n+1)
	curr := make([]int, n+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= m; i++ {
		curr[0] = i
		for j := 1; j <= n; j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			curr[j] = minInt3(prev[j]+1, curr[j-1]+1, prev[j-1]+cost)
		}
		prev, curr = curr, prev
	}
	return prev[n]
}

func minInt3(a, b, c int) int {
	if a <= b && a <= c {
		return a
	}
	if b <= c {
		return b
	}
	return c
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func firstMatchingRule(tx *BankTransaction, bankAccountID string, rules []BankMatchRule) *BankMatchRule {
	for i := range rules {
		r := &rules[i]
		if !r.IsActive {
			continue
		}
		if r.BankAccountID != nil && *r.BankAccountID != bankAccountID {
			continue
		}
		if matchesRule(r, tx) {
			return r
		}
	}
	return nil
}

func matchesRule(r *BankMatchRule, tx *BankTransaction) bool {
	pattern := strings.ToLower(strings.TrimSpace(r.Pattern))
	if pattern == "" {
		return false
	}
	var value string
	switch r.MatchField {
	case BankMatchFieldReference:
		value = tx.Reference
	case BankMatchFieldCounterpartyName:
		value = tx.CounterpartyName
	case BankMatchFieldCounterpartyAcct:
		value = tx.CounterpartyAccount
	default:
		value = tx.Description
	}
	return strings.Contains(strings.ToLower(value), pattern)
}

func configForRule(r *BankMatchRule, minConf float64) matcherConfig {
	cfg := defaultMatcherConfig()
	cfg.MinConfidence = minConf
	if r == nil {
		return cfg
	}
	if r.MinConfidence > cfg.MinConfidence {
		cfg.MinConfidence = r.MinConfidence
	}
	if r.MaxDateDiffDays >= 0 {
		cfg.MaxDateDiff = r.MaxDateDiffDays
	}
	return cfg
}

// normalizeBankMatchRuleAccount validates and normalises the optional bank account ID on a rule.
func (s *Service) normalizeBankMatchRuleAccount(ctx context.Context, schema, tenantID string, raw *string) (*string, error) {
	if raw == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return nil, nil
	}
	id, err := uuid.Parse(trimmed)
	if err != nil {
		return nil, invalid("bank_account_id must be a valid UUID")
	}
	str := id.String()
	if _, err := s.GetBankAccount(ctx, schema, tenantID, str); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, invalid("bank account not found")
		}
		return nil, err
	}
	return &str, nil
}

func validateBankMatchRuleText(name, pattern string) (string, string, error) {
	name = strings.TrimSpace(name)
	pattern = strings.TrimSpace(pattern)
	if name == "" {
		return "", "", invalid("name is required")
	}
	if pattern == "" {
		return "", "", invalid("pattern is required")
	}
	return name, pattern, nil
}

func validateBankMatchRuleNumbers(minConf float64, maxDiff int) error {
	if minConf < 0 || minConf > 1 {
		return invalid("min_confidence must be between 0 and 1")
	}
	if maxDiff < 0 {
		return invalid("max_date_diff_days must be non-negative")
	}
	return nil
}
