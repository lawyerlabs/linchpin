package banking

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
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
	ErrNotFound            = errors.New("bank record not found")
	ErrInvalid             = errors.New("invalid banking request")
	ErrStateConflict       = errors.New("bank record state conflict")
	ErrIdempotencyConflict = errors.New("idempotency key was already used with a different request payload")
)

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, args...)...)
}

func conflict(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrStateConflict}, args...)...)
}

// ---- types ----

type TransactionStatus string

const (
	StatusUnmatched  TransactionStatus = "UNMATCHED"
	StatusMatched    TransactionStatus = "MATCHED"
	StatusReconciled TransactionStatus = "RECONCILED"
)

type FollowUpStatus string

const (
	FollowUpNone             FollowUpStatus = "NONE"
	FollowUpEvidenceRequired FollowUpStatus = "EVIDENCE_REQUIRED"
	FollowUpReadyToMatch     FollowUpStatus = "READY_TO_MATCH"
)

// NormalizeFollowUpStatus validates a follow-up status value.
func NormalizeFollowUpStatus(value string) (FollowUpStatus, error) {
	normalized := FollowUpStatus(strings.ToUpper(strings.TrimSpace(value)))
	switch normalized {
	case FollowUpNone, FollowUpEvidenceRequired, FollowUpReadyToMatch:
		return normalized, nil
	default:
		return "", invalid("invalid follow_up_status")
	}
}

type BankAccount struct {
	ID            string          `json:"id"`
	TenantID      string          `json:"tenant_id"`
	Name          string          `json:"name"`
	AccountNumber string          `json:"account_number"`
	BankName      string          `json:"bank_name,omitempty"`
	SwiftCode     string          `json:"swift_code,omitempty"`
	Currency      string          `json:"currency"`
	GLAccountID   *string         `json:"gl_account_id,omitempty"`
	IsDefault     bool            `json:"is_default"`
	IsActive      bool            `json:"is_active"`
	CreatedAt     time.Time       `json:"created_at"`
	Balance       decimal.Decimal `json:"balance,omitempty" gorm:"-"`
}

func (a *BankAccount) TableName() string { return "bank_accounts" }

type BankTransaction struct {
	ID                  string            `json:"id"`
	TenantID            string            `json:"tenant_id"`
	BankAccountID       string            `json:"bank_account_id"`
	TransactionDate     time.Time         `json:"transaction_date"`
	ValueDate           *time.Time        `json:"value_date,omitempty"`
	Amount              decimal.Decimal   `json:"amount"`
	Currency            string            `json:"currency"`
	Description         string            `json:"description,omitempty"`
	Reference           string            `json:"reference,omitempty"`
	CounterpartyName    string            `json:"counterparty_name,omitempty"`
	CounterpartyAccount string            `json:"counterparty_account,omitempty"`
	Status              TransactionStatus `json:"status"`
	FollowUpStatus      FollowUpStatus    `json:"follow_up_status"`
	ReviewNote          string            `json:"review_note,omitempty"`
	ReviewedBy          *string           `json:"reviewed_by,omitempty"`
	ReviewedAt          *time.Time        `json:"reviewed_at,omitempty"`
	MatchedAt           *time.Time        `json:"matched_at,omitempty"`
	MatchedPaymentID    *string           `json:"matched_payment_id,omitempty"`
	JournalEntryID      *string           `json:"journal_entry_id,omitempty"`
	ReconciliationID    *string           `json:"reconciliation_id,omitempty"`
	ImportedAt          time.Time         `json:"imported_at"`
	ExternalID          string            `json:"external_id,omitempty"`
	ImportID            *string           `json:"import_id,omitempty"`
}

func (t *BankTransaction) TableName() string { return "bank_transactions" }

type BankStatementImport struct {
	ID                   string    `json:"id"`
	TenantID             string    `json:"tenant_id"`
	BankAccountID        string    `json:"bank_account_id"`
	FileName             string    `json:"file_name"`
	FileFormat           string    `json:"file_format,omitempty"`
	TransactionsImported int       `json:"transactions_imported"`
	DuplicatesSkipped    int       `json:"duplicates_skipped"`
	Status               string    `json:"status,omitempty"`
	CreatedBy            *string   `json:"created_by,omitempty"`
	CreatedAt            time.Time `json:"created_at"`
}

func (i *BankStatementImport) TableName() string { return "bank_statement_imports" }

// TransactionMatch is used for duplicate detection.
type TransactionMatch struct {
	ExternalID          string
	Date                time.Time
	Amount              decimal.Decimal
	Description         string
	Reference           string
	CounterpartyName    string
	CounterpartyAccount string
}

// CSVTransactionRow is an already-parsed JSON row (all strings) from an import request.
type CSVTransactionRow struct {
	Date                string `json:"date"`
	ValueDate           string `json:"value_date,omitempty"`
	Amount              string `json:"amount"`
	Currency            string `json:"currency,omitempty"`
	SourceAccount       string `json:"source_account,omitempty"`
	Description         string `json:"description,omitempty"`
	Reference           string `json:"reference,omitempty"`
	CounterpartyName    string `json:"counterparty_name,omitempty"`
	CounterpartyAccount string `json:"counterparty_account,omitempty"`
	ExternalID          string `json:"external_id,omitempty"`
}

type ImportCSVRequest struct {
	FileName       string              `json:"file_name"`
	Transactions   []CSVTransactionRow `json:"transactions"`
	DryRun         bool                `json:"dry_run"`
	AllOrNothing   bool                `json:"all_or_nothing"`
	SkipDuplicates bool                `json:"skip_duplicates"`
}

const PreviewLimit = 500

type ImportPreviewRow struct {
	Row         int    `json:"row"`
	Date        string `json:"date"`
	Amount      string `json:"amount"`
	Description string `json:"description,omitempty"`
	Outcome     string `json:"outcome"`
	Message     string `json:"message,omitempty"`
}

type ImportRowError struct {
	Row     int    `json:"row"`
	Message string `json:"message"`
}

const (
	ImportOutcomeNew       = "NEW"
	ImportOutcomeDuplicate = "DUPLICATE"
	ImportOutcomeError     = "ERROR"
)

type ImportResult struct {
	ImportID             string             `json:"import_id"`
	DryRun               bool               `json:"dry_run"`
	Committed            bool               `json:"committed"`
	TransactionsImported int                `json:"transactions_imported"`
	DuplicatesSkipped    int                `json:"duplicates_skipped"`
	DuplicateRows        []int              `json:"duplicate_rows,omitempty"`
	Errors               []string           `json:"errors,omitempty"`
	RowErrors            []ImportRowError   `json:"row_errors,omitempty"`
	Preview              []ImportPreviewRow `json:"preview,omitempty"`
	PreviewTruncated     bool               `json:"preview_truncated,omitempty"`
}

type BulkCategorizeRequest struct {
	BankAccountID  string   `json:"bank_account_id"`
	TransactionIDs []string `json:"transaction_ids"`
	GLAccountID    string   `json:"gl_account_id"`
}

type BulkUncategorizeRequest struct {
	TransactionIDs []string `json:"transaction_ids"`
	Reason         string   `json:"reason"`
}

type BulkCategorizeResult struct {
	TransactionID  string `json:"transaction_id"`
	JournalEntryID string `json:"journal_entry_id"`
}

type TransactionFilter struct {
	BankAccountID string
	Status        TransactionStatus
	FromDate      *time.Time
	ToDate        *time.Time
	MinAmount     *decimal.Decimal
	MaxAmount     *decimal.Decimal
}

type BankAccountFilter struct {
	IsActive *bool
	Currency string
}

type UpdateReviewRequest struct {
	FollowUpStatus *FollowUpStatus `json:"follow_up_status,omitempty"`
	ReviewNote     *string         `json:"review_note,omitempty"`
}

const (
	idempotencyOpCategorize   = "categorize"
	idempotencyOpUncategorize = "uncategorize"
	idempotencyKeyMaxLen      = 128
)

// ---- Service ----

// Service runs banking operations inside one host ledger transaction.
type Service struct {
	db     *gorm.DB
	ledger *accounting.Service
}

func NewService(tx *gorm.DB, ledger *accounting.Service) *Service {
	return &Service{db: tx, ledger: ledger}
}

// table returns a reusable query root: each chained call starts a fresh statement, so one handle
// can serve several queries (a read, then an update) without conditions leaking between them.
func (s *Service) table(ctx context.Context, schema, name string) (*gorm.DB, error) {
	t, err := database.TenantTable(s.db.WithContext(ctx), schema, name)
	if err != nil {
		return nil, err
	}
	return t.Session(&gorm.Session{}), nil
}

func (s *Service) qtable(schema, name string) (string, error) {
	return database.QualifiedTable(schema, name)
}

// visible restricts bank_transactions to those not linked to a hidden-matter payment or entry.
func (s *Service) visible(ctx context.Context, schema, tenantID, userID string) (*gorm.DB, error) {
	if userID == "" {
		return nil, errors.New("banking access requires an actor")
	}
	matters, err := contacts.NewGORMRepository(s.db).VisibleMatterIDs(ctx, schema, tenantID, userID)
	if err != nil {
		return nil, err
	}
	q, err := s.table(ctx, schema, "bank_transactions")
	if err != nil {
		return nil, err
	}
	payments, _ := database.QualifiedTable(schema, "payments")
	payAllocs, _ := database.QualifiedTable(schema, "payment_allocations")
	invoices, _ := database.QualifiedTable(schema, "invoices")
	// Hidden via matched_payment_id -> payment -> allocated invoices with hidden matters.
	paymentHidden := "EXISTS (SELECT 1 FROM " + payments + " p" +
		" JOIN " + payAllocs + " pa ON pa.payment_id = p.id AND pa.tenant_id = p.tenant_id" +
		" JOIN " + invoices + " i ON i.id = pa.invoice_id AND i.tenant_id = p.tenant_id" +
		" WHERE p.id = bank_transactions.matched_payment_id AND p.tenant_id = bank_transactions.tenant_id" +
		" AND i.matter_id IS NOT NULL AND i.matter_id NOT IN (?))"
	entryMatters, err := accounting.EntryMattersSQL(schema, "bank_transactions.tenant_id", "bank_transactions.journal_entry_id")
	if err != nil {
		return nil, err
	}
	entryHidden := "EXISTS (SELECT 1 FROM (" + entryMatters + ") m WHERE m.matter_id IS NOT NULL AND m.matter_id NOT IN (?))"
	return q.Where("NOT ("+paymentHidden+") AND NOT ("+entryHidden+")", matters, matters), nil
}

// ---- Bank Account CRUD ----

type CreateBankAccountRequest struct {
	Name          string  `json:"name"`
	AccountNumber string  `json:"account_number"`
	BankName      string  `json:"bank_name,omitempty"`
	SwiftCode     string  `json:"swift_code,omitempty"`
	Currency      string  `json:"currency,omitempty"`
	GLAccountID   *string `json:"gl_account_id,omitempty"`
	IsDefault     bool    `json:"is_default"`
}

type UpdateBankAccountRequest struct {
	Name        string  `json:"name,omitempty"`
	BankName    string  `json:"bank_name,omitempty"`
	SwiftCode   string  `json:"swift_code,omitempty"`
	GLAccountID *string `json:"gl_account_id,omitempty"`
	IsDefault   *bool   `json:"is_default,omitempty"`
	IsActive    *bool   `json:"is_active,omitempty"`
}

func (s *Service) CreateBankAccount(ctx context.Context, schema, tenantID, userID string, req *CreateBankAccountRequest) (*BankAccount, error) {
	req.Name = strings.TrimSpace(req.Name)
	req.AccountNumber = strings.TrimSpace(req.AccountNumber)
	req.Currency = strings.ToUpper(strings.TrimSpace(req.Currency))
	if req.Name == "" {
		return nil, invalid("name is required")
	}
	if req.AccountNumber == "" {
		return nil, invalid("account_number is required")
	}
	if req.Currency == "" {
		settings, err := s.ledger.GetSettings(ctx, schema, tenantID)
		if err != nil {
			return nil, fmt.Errorf("get default currency: %w", err)
		}
		req.Currency = settings.DefaultCurrency
	}
	if req.GLAccountID != nil {
		id, err := uuid.Parse(strings.TrimSpace(*req.GLAccountID))
		if err != nil {
			return nil, invalid("gl_account_id must be a valid UUID")
		}
		s := id.String()
		req.GLAccountID = &s
	}

	t, err := s.table(ctx, schema, "bank_accounts")
	if err != nil {
		return nil, err
	}
	if req.IsDefault {
		if err := s.lockDefault(ctx, tenantID); err != nil {
			return nil, err
		}
		if err := t.Where("tenant_id = ?", tenantID).Updates(map[string]any{"is_default": false}).Error; err != nil {
			return nil, fmt.Errorf("unset default: %w", err)
		}
	}
	a := &BankAccount{
		ID:            uuid.New().String(),
		TenantID:      tenantID,
		Name:          req.Name,
		AccountNumber: req.AccountNumber,
		BankName:      req.BankName,
		SwiftCode:     req.SwiftCode,
		Currency:      req.Currency,
		GLAccountID:   req.GLAccountID,
		IsDefault:     req.IsDefault,
		IsActive:      true,
		CreatedAt:     time.Now().UTC(),
	}
	if err := t.Create(a).Error; err != nil {
		return nil, fmt.Errorf("create bank account: %w", err)
	}
	return a, nil
}

func (s *Service) GetBankAccount(ctx context.Context, schema, tenantID, id string) (*BankAccount, error) {
	t, err := s.table(ctx, schema, "bank_accounts")
	if err != nil {
		return nil, err
	}
	var a BankAccount
	if err := t.Where("id = ? AND tenant_id = ?", id, tenantID).Take(&a).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get bank account: %w", err)
	}
	bal, err := s.accountBalance(ctx, schema, id)
	if err != nil {
		return nil, err
	}
	a.Balance = bal
	return &a, nil
}

func (s *Service) ListBankAccounts(ctx context.Context, schema, tenantID string, f *BankAccountFilter) ([]BankAccount, error) {
	t, err := s.table(ctx, schema, "bank_accounts")
	if err != nil {
		return nil, err
	}
	q := t.Where("tenant_id = ?", tenantID)
	if f != nil {
		if f.IsActive != nil {
			q = q.Where("is_active = ?", *f.IsActive)
		}
		if f.Currency != "" {
			q = q.Where("currency = ?", f.Currency)
		}
	}
	var list []BankAccount
	if err := q.Order("is_default DESC, name").Find(&list).Error; err != nil {
		return nil, fmt.Errorf("list bank accounts: %w", err)
	}
	return list, nil
}

func (s *Service) UpdateBankAccount(ctx context.Context, schema, tenantID, id string, req *UpdateBankAccountRequest) (*BankAccount, error) {
	t, err := s.table(ctx, schema, "bank_accounts")
	if err != nil {
		return nil, err
	}
	var existing BankAccount
	// The tenant lock comes before the row lock, in the same order as create, so default
	// changes cannot deadlock.
	if req.IsDefault != nil && *req.IsDefault {
		if err := s.lockDefault(ctx, tenantID); err != nil {
			return nil, err
		}
	}
	if err := t.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND tenant_id = ?", id, tenantID).Take(&existing).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("lock bank account: %w", err)
	}
	updates := map[string]any{}
	if req.Name != "" {
		updates["name"] = strings.TrimSpace(req.Name)
	}
	if req.BankName != "" {
		updates["bank_name"] = req.BankName
	}
	if req.SwiftCode != "" {
		updates["swift_code"] = req.SwiftCode
	}
	if req.GLAccountID != nil {
		if *req.GLAccountID == "" {
			updates["gl_account_id"] = nil
		} else {
			parsed, err := uuid.Parse(strings.TrimSpace(*req.GLAccountID))
			if err != nil {
				return nil, invalid("gl_account_id must be a valid UUID")
			}
			s := parsed.String()
			updates["gl_account_id"] = s
		}
	}
	if req.IsDefault != nil && *req.IsDefault && !existing.IsDefault {
		if err := t.Where("tenant_id = ? AND id != ?", tenantID, id).Updates(map[string]any{"is_default": false}).Error; err != nil {
			return nil, fmt.Errorf("unset default: %w", err)
		}
		updates["is_default"] = true
	}
	if req.IsActive != nil {
		updates["is_active"] = *req.IsActive
	}
	if len(updates) > 0 {
		if err := t.Where("id = ? AND tenant_id = ?", id, tenantID).Updates(updates).Error; err != nil {
			return nil, fmt.Errorf("update bank account: %w", err)
		}
	}
	return s.GetBankAccount(ctx, schema, tenantID, id)
}

func (s *Service) DeleteBankAccount(ctx context.Context, schema, tenantID, id string) error {
	txTable, err := s.table(ctx, schema, "bank_transactions")
	if err != nil {
		return err
	}
	var cnt int64
	if err := txTable.Where("bank_account_id = ? AND tenant_id = ?", id, tenantID).Count(&cnt).Error; err != nil {
		return fmt.Errorf("count transactions: %w", err)
	}
	if cnt > 0 {
		return conflict("bank account has %d transactions and cannot be deleted", cnt)
	}
	t, err := s.table(ctx, schema, "bank_accounts")
	if err != nil {
		return err
	}
	res := t.Where("id = ? AND tenant_id = ?", id, tenantID).Delete(&BankAccount{})
	if res.Error != nil {
		return fmt.Errorf("delete bank account: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Service) accountBalance(ctx context.Context, schema, accountID string) (decimal.Decimal, error) {
	t, err := s.table(ctx, schema, "bank_transactions")
	if err != nil {
		return decimal.Zero, err
	}
	var result struct{ Balance decimal.Decimal }
	if err := t.Select("COALESCE(SUM(amount), 0) AS balance").Where("bank_account_id = ?", accountID).Scan(&result).Error; err != nil {
		return decimal.Zero, fmt.Errorf("calculate balance: %w", err)
	}
	return result.Balance, nil
}

// ---- Transactions ----

func (s *Service) ListTransactions(ctx context.Context, schema, tenantID, userID string, f *TransactionFilter) ([]BankTransaction, error) {
	q, err := s.visible(ctx, schema, tenantID, userID)
	if err != nil {
		return nil, err
	}
	q = q.Where("bank_transactions.tenant_id = ?", tenantID)
	if f != nil {
		if f.BankAccountID != "" {
			q = q.Where("bank_transactions.bank_account_id = ?", f.BankAccountID)
		}
		if f.Status != "" {
			q = q.Where("bank_transactions.status = ?", f.Status)
		}
		if f.FromDate != nil {
			q = q.Where("bank_transactions.transaction_date >= ?", *f.FromDate)
		}
		if f.ToDate != nil {
			q = q.Where("bank_transactions.transaction_date <= ?", *f.ToDate)
		}
		if f.MinAmount != nil {
			q = q.Where("bank_transactions.amount >= ?", *f.MinAmount)
		}
		if f.MaxAmount != nil {
			q = q.Where("bank_transactions.amount <= ?", *f.MaxAmount)
		}
	}
	var list []BankTransaction
	if err := q.Order("bank_transactions.transaction_date DESC, bank_transactions.imported_at DESC").Find(&list).Error; err != nil {
		return nil, fmt.Errorf("list bank transactions: %w", err)
	}
	return list, nil
}

func (s *Service) GetTransaction(ctx context.Context, schema, tenantID, userID, id string) (*BankTransaction, error) {
	q, err := s.visible(ctx, schema, tenantID, userID)
	if err != nil {
		return nil, err
	}
	var t BankTransaction
	if err := q.Where("bank_transactions.id = ? AND bank_transactions.tenant_id = ?", id, tenantID).Take(&t).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get bank transaction: %w", err)
	}
	return &t, nil
}

// ---- Import ----

func (s *Service) ImportTransactions(ctx context.Context, schema, tenantID, bankAccountID, userID string, req *ImportCSVRequest) (*ImportResult, error) {
	account, err := s.GetBankAccount(ctx, schema, tenantID, bankAccountID)
	if err != nil {
		return nil, fmt.Errorf("get bank account: %w", err)
	}

	// Advisory lock per bank account so concurrent imports don't double-import.
	lockKey := "bank-import:" + schema + ":" + bankAccountID
	if err := s.db.WithContext(ctx).Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", lockKey).Error; err != nil {
		return nil, fmt.Errorf("acquire import lock: %w", err)
	}

	result := &ImportResult{ImportID: uuid.New().String(), DryRun: req.DryRun}
	duplicates := newDuplicateTracker()

	type pending struct {
		row int
		t   *BankTransaction
	}
	var rows []pending

	for i, row := range req.Transactions {
		rn := i + 1
		t, outcome, msg := s.prepareImportRow(ctx, schema, tenantID, bankAccountID, account, duplicates, req.SkipDuplicates, row)
		switch outcome {
		case ImportOutcomeError:
			result.Errors = append(result.Errors, fmt.Sprintf("Row %d: %s", rn, msg))
			result.RowErrors = append(result.RowErrors, ImportRowError{Row: rn, Message: msg})
		case ImportOutcomeDuplicate:
			result.DuplicatesSkipped++
			result.DuplicateRows = append(result.DuplicateRows, rn)
		default:
			rows = append(rows, pending{rn, t})
		}
		if req.DryRun {
			if len(result.Preview) < PreviewLimit {
				result.Preview = append(result.Preview, ImportPreviewRow{Row: rn, Date: row.Date, Amount: row.Amount, Description: row.Description, Outcome: outcome, Message: msg})
			} else {
				result.PreviewTruncated = true
			}
		}
	}

	if req.DryRun {
		result.TransactionsImported = len(rows)
		return result, nil
	}
	if req.AllOrNothing && len(result.RowErrors) > 0 {
		return result, nil
	}

	impID := result.ImportID
	rec := &BankStatementImport{
		ID:            impID,
		TenantID:      tenantID,
		BankAccountID: bankAccountID,
		FileName:      req.FileName,
		Status:        "COMPLETED",
		CreatedBy:     &userID,
		CreatedAt:     time.Now().UTC(),
	}

	txTable, err := s.table(ctx, schema, "bank_transactions")
	if err != nil {
		return nil, err
	}
	impTable, err := s.table(ctx, schema, "bank_statement_imports")
	if err != nil {
		return nil, err
	}

	// The import row goes first: transactions reference it.
	if err := impTable.Create(rec).Error; err != nil {
		return nil, fmt.Errorf("record import: %w", err)
	}
	for _, p := range rows {
		p.t.ImportID = &impID
		// Rows are validated above; a failed insert aborts the request transaction, so fail whole.
		if err := txTable.Create(p.t).Error; err != nil {
			return nil, fmt.Errorf("import row %d: %w", p.row, err)
		}
		result.TransactionsImported++
	}
	if err := impTable.Where("id = ?", impID).Updates(map[string]any{
		"transactions_imported": result.TransactionsImported, "duplicates_skipped": result.DuplicatesSkipped,
	}).Error; err != nil {
		return nil, fmt.Errorf("record import totals: %w", err)
	}
	result.Committed = true
	return result, nil
}

// lockDefault serializes default-account changes per tenant so two concurrent writers cannot
// both leave a default set.
func (s *Service) lockDefault(ctx context.Context, tenantID string) error {
	if err := s.db.WithContext(ctx).Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", tenantID+":bank-default").Error; err != nil {
		return fmt.Errorf("lock default bank account: %w", err)
	}
	return nil
}

func (s *Service) ListImportHistory(ctx context.Context, schema, tenantID, bankAccountID string) ([]BankStatementImport, error) {
	if _, err := s.GetBankAccount(ctx, schema, tenantID, bankAccountID); err != nil {
		return nil, err
	}
	t, err := s.table(ctx, schema, "bank_statement_imports")
	if err != nil {
		return nil, err
	}
	var list []BankStatementImport
	if err := t.Where("tenant_id = ? AND bank_account_id = ?", tenantID, bankAccountID).Order("created_at DESC").Find(&list).Error; err != nil {
		return nil, fmt.Errorf("list import history: %w", err)
	}
	return list, nil
}

func (s *Service) prepareImportRow(ctx context.Context, schema, tenantID, bankAccountID string, account *BankAccount, dup *duplicateTracker, skipDups bool, row CSVTransactionRow) (*BankTransaction, string, string) {
	txDate, err := time.Parse("2006-01-02", row.Date)
	if err != nil {
		return nil, ImportOutcomeError, fmt.Sprintf("invalid date '%s'", row.Date)
	}
	var valueDate *time.Time
	if row.ValueDate != "" {
		vd, err := time.Parse("2006-01-02", row.ValueDate)
		if err == nil {
			valueDate = &vd
		}
	}
	amount, err := decimal.NewFromString(row.Amount)
	if err != nil {
		return nil, ImportOutcomeError, fmt.Sprintf("invalid amount '%s'", row.Amount)
	}
	if row.SourceAccount != "" {
		src := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(row.SourceAccount), " ", ""))
		acct := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(account.AccountNumber), " ", ""))
		if src != "" && src != acct {
			return nil, ImportOutcomeError, fmt.Sprintf("source account '%s' does not match bank account '%s'", row.SourceAccount, account.AccountNumber)
		}
	}
	rowCurrency := strings.ToUpper(strings.TrimSpace(row.Currency))
	if rowCurrency != "" && rowCurrency != strings.ToUpper(strings.TrimSpace(account.Currency)) {
		return nil, ImportOutcomeError, fmt.Sprintf("currency '%s' does not match bank account currency '%s'", row.Currency, account.Currency)
	}

	if skipDups {
		isDup, err := dup.isDuplicate(ctx, s, schema, tenantID, bankAccountID, TransactionMatch{
			ExternalID:          strings.TrimSpace(row.ExternalID),
			Date:                txDate,
			Amount:              amount,
			Description:         row.Description,
			Reference:           row.Reference,
			CounterpartyName:    row.CounterpartyName,
			CounterpartyAccount: row.CounterpartyAccount,
		})
		if err != nil {
			return nil, ImportOutcomeError, fmt.Sprintf("duplicate check failed: %v", err)
		}
		if isDup {
			return nil, ImportOutcomeDuplicate, ""
		}
	}

	return &BankTransaction{
		ID:                  uuid.New().String(),
		TenantID:            tenantID,
		BankAccountID:       bankAccountID,
		TransactionDate:     txDate,
		ValueDate:           valueDate,
		Amount:              amount,
		Currency:            account.Currency,
		Description:         row.Description,
		Reference:           row.Reference,
		CounterpartyName:    row.CounterpartyName,
		CounterpartyAccount: row.CounterpartyAccount,
		Status:              StatusUnmatched,
		FollowUpStatus:      FollowUpNone,
		ImportedAt:          time.Now().UTC(),
		ExternalID:          row.ExternalID,
	}, ImportOutcomeNew, ""
}

// countMatchingTransactions counts stored transactions that match the incoming row.
func (s *Service) countMatchingTransactions(ctx context.Context, schema, tenantID, bankAccountID string, match TransactionMatch) (int, error) {
	tableName, err := s.qtable(schema, "bank_transactions")
	if err != nil {
		return 0, err
	}
	q := s.db.WithContext(ctx).Session(&gorm.Session{NewDB: true}).Table(tableName).
		Where("tenant_id = ? AND bank_account_id = ?", tenantID, bankAccountID)
	if match.ExternalID != "" {
		q = q.Where("external_id = ?", match.ExternalID)
	} else {
		q = q.Where("transaction_date = ?", match.Date).
			Where("amount = ?", match.Amount).
			Where(matchTextSQL("description")+" = ?", normalizeMatchText(match.Description)).
			Where(matchTextSQL("reference")+" = ?", normalizeMatchText(match.Reference)).
			Where(matchTextSQL("counterparty_name")+" = ?", normalizeMatchText(match.CounterpartyName)).
			Where(matchTextSQL("counterparty_account")+" = ?", normalizeMatchText(match.CounterpartyAccount))
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return 0, fmt.Errorf("count matching transactions: %w", err)
	}
	return int(count), nil
}

func matchTextSQL(col string) string {
	return "LOWER(BTRIM(REGEXP_REPLACE(COALESCE(" + col + ", ''), '\\s+', ' ', 'g')))"
}

func normalizeMatchText(v string) string {
	return strings.ToLower(strings.Join(strings.Fields(v), " "))
}

type duplicateTracker struct {
	stored    map[string]int
	seen      map[string]int
	externals map[string]bool
}

func newDuplicateTracker() *duplicateTracker {
	return &duplicateTracker{stored: map[string]int{}, seen: map[string]int{}, externals: map[string]bool{}}
}

func (d *duplicateTracker) isDuplicate(ctx context.Context, svc *Service, schema, tenantID, bankAccountID string, match TransactionMatch) (bool, error) {
	if match.ExternalID != "" {
		if d.externals[match.ExternalID] {
			return true, nil
		}
		count, err := svc.countMatchingTransactions(ctx, schema, tenantID, bankAccountID, match)
		if err == nil && count == 0 {
			d.externals[match.ExternalID] = true
		}
		return count > 0, err
	}
	key := strings.Join([]string{
		match.Date.Format("2006-01-02"),
		match.Amount.String(),
		normalizeMatchText(match.Description),
		normalizeMatchText(match.Reference),
		normalizeMatchText(match.CounterpartyName),
		normalizeMatchText(match.CounterpartyAccount),
	}, "\x1f")
	stored, ok := d.stored[key]
	if !ok {
		count, err := svc.countMatchingTransactions(ctx, schema, tenantID, bankAccountID, match)
		if err != nil {
			return false, err
		}
		stored = count
		d.stored[key] = stored
	}
	d.seen[key]++
	return d.seen[key] <= stored, nil
}

// normalizeTransactionIDs parses, deduplicates, and sorts UUID transaction IDs.
func normalizeTransactionIDs(ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, invalid("transaction_ids must not be empty")
	}
	seen := make(map[string]struct{}, len(ids))
	out := make([]string, 0, len(ids))
	for _, raw := range ids {
		id, err := uuid.Parse(strings.TrimSpace(raw))
		if err != nil {
			return nil, invalid("invalid transaction ID: %s", raw)
		}
		canonical := id.String()
		if _, dup := seen[canonical]; dup {
			return nil, invalid("duplicate transaction ID %s", canonical)
		}
		seen[canonical] = struct{}{}
		out = append(out, canonical)
	}
	sort.Strings(out)
	return out, nil
}

// ---- Review ----

func (s *Service) UpdateReview(ctx context.Context, schema, tenantID, userID, id string, req *UpdateReviewRequest) (*BankTransaction, error) {
	if req.FollowUpStatus == nil && req.ReviewNote == nil {
		return nil, invalid("follow_up_status or review_note is required")
	}
	updates := map[string]any{"reviewed_by": userID, "reviewed_at": time.Now().UTC()}
	if req.FollowUpStatus != nil {
		fs, err := NormalizeFollowUpStatus(string(*req.FollowUpStatus))
		if err != nil {
			return nil, err
		}
		updates["follow_up_status"] = fs
	}
	if req.ReviewNote != nil {
		updates["review_note"] = strings.TrimSpace(*req.ReviewNote)
	}
	if _, err := s.GetTransaction(ctx, schema, tenantID, userID, id); err != nil {
		return nil, err
	}
	t, err := s.table(ctx, schema, "bank_transactions")
	if err != nil {
		return nil, err
	}
	if err := t.Where("id = ? AND tenant_id = ?", id, tenantID).Updates(updates).Error; err != nil {
		return nil, fmt.Errorf("update transaction review: %w", err)
	}
	return s.GetTransaction(ctx, schema, tenantID, userID, id)
}

// ---- Categorize / uncategorize ----

// Categorize posts one balanced entry per transaction (outflow: Dr target expense, Cr bank;
// inflow: Dr bank, Cr target revenue) and links it. A non-empty idempotencyKey makes a repeat of
// the same request return the first result (replayed=true); the same key with another body conflicts.
func (s *Service) Categorize(ctx context.Context, schema, tenantID, userID, idempotencyKey string, req BulkCategorizeRequest) ([]BulkCategorizeResult, bool, error) {
	req.BankAccountID = strings.TrimSpace(req.BankAccountID)
	req.GLAccountID = strings.TrimSpace(req.GLAccountID)
	for _, f := range []struct{ name, v string }{{"bank_account_id", req.BankAccountID}, {"gl_account_id", req.GLAccountID}} {
		id, err := uuid.Parse(f.v)
		if err != nil {
			return nil, false, invalid("%s must be a valid UUID", f.name)
		}
		if f.name == "bank_account_id" {
			req.BankAccountID = id.String()
		} else {
			req.GLAccountID = id.String()
		}
	}
	ids, err := normalizeTransactionIDs(req.TransactionIDs)
	if err != nil {
		return nil, false, err
	}
	req.TransactionIDs = ids
	var results []BulkCategorizeResult
	replayed, err := s.idempotent(ctx, schema, tenantID, userID, idempotencyKey, idempotencyOpCategorize, ids, req, &results, func() (any, error) {
		var err error
		results, err = s.categorize(ctx, schema, tenantID, userID, req)
		return results, err
	})
	return results, replayed, err
}

// Uncategorize voids each categorization entry and releases the transaction.
func (s *Service) Uncategorize(ctx context.Context, schema, tenantID, userID, idempotencyKey string, req BulkUncategorizeRequest) (bool, error) {
	req.Reason = strings.TrimSpace(req.Reason)
	if req.Reason == "" {
		return false, invalid("reason is required")
	}
	ids, err := normalizeTransactionIDs(req.TransactionIDs)
	if err != nil {
		return false, err
	}
	req.TransactionIDs = ids
	var out map[string]string
	return s.idempotent(ctx, schema, tenantID, userID, idempotencyKey, idempotencyOpUncategorize, ids, req, &out, func() (any, error) {
		if err := s.uncategorize(ctx, schema, tenantID, userID, req.Reason, ids); err != nil {
			return nil, err
		}
		out = map[string]string{"status": "uncategorized"}
		return out, nil
	})
}

// idempotent runs do once per (tenant, operation, key). Without a key it just runs do. The advisory
// lock and the record live on the request transaction, so a failed request stores nothing.
func (s *Service) idempotent(ctx context.Context, schema, tenantID, userID, key, op string, ids []string, req any, into any, do func() (any, error)) (bool, error) {
	if key == "" {
		_, err := do()
		return false, err
	}
	key = strings.TrimSpace(key)
	if len(key) > idempotencyKeyMaxLen {
		return false, invalid("Idempotency-Key must be at most %d characters", idempotencyKeyMaxLen)
	}
	for i := 0; i < len(key); i++ {
		if key[i] < 0x21 || key[i] > 0x7e {
			return false, invalid("Idempotency-Key must be printable ASCII without whitespace")
		}
	}
	encoded, err := json.Marshal(req)
	if err != nil {
		return false, err
	}
	sum := sha256.Sum256(encoded)
	fingerprint := hex.EncodeToString(sum[:])

	if err := s.db.WithContext(ctx).Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))",
		schema+":bank_cat_idem:"+tenantID+":"+op+":"+key).Error; err != nil {
		return false, fmt.Errorf("acquire idempotency lock: %w", err)
	}
	table, err := s.table(ctx, schema, "bank_categorization_idempotency")
	if err != nil {
		return false, err
	}
	var rows []struct {
		RequestFingerprint string          `gorm:"column:request_fingerprint"`
		ResponseBody       json.RawMessage `gorm:"column:response_body"`
		Active             bool            `gorm:"column:active"`
	}
	if err := table.Select("request_fingerprint, response_body, (expires_at > NOW()) AS active").
		Where("tenant_id = ? AND operation = ? AND idempotency_key = ?", tenantID, op, key).Limit(1).Find(&rows).Error; err != nil {
		return false, fmt.Errorf("look up idempotency record: %w", err)
	}
	if len(rows) == 1 {
		// A replay must not reveal results for transactions the caller can no longer see.
		q, err := s.visible(ctx, schema, tenantID, userID)
		if err != nil {
			return false, err
		}
		var n int64
		if err := q.Where("bank_transactions.tenant_id = ? AND bank_transactions.id IN ?", tenantID, ids).Count(&n).Error; err != nil {
			return false, err
		}
		if n != int64(len(ids)) {
			return false, ErrNotFound
		}
		if rows[0].Active {
			if rows[0].RequestFingerprint != fingerprint {
				return false, ErrIdempotencyConflict
			}
			if err := json.Unmarshal(rows[0].ResponseBody, into); err != nil {
				return false, fmt.Errorf("decode stored response: %w", err)
			}
			return true, nil
		}
	}
	body, err := do()
	if err != nil {
		return false, err
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return false, err
	}
	idemTable, err := s.qtable(schema, "bank_categorization_idempotency")
	if err != nil {
		return false, err
	}
	upsertSQL := "INSERT INTO " + idemTable + " (tenant_id, operation, idempotency_key, request_fingerprint, response_status, response_body, created_at, expires_at)" +
		" VALUES (?, ?, ?, ?, ?, ?::jsonb, NOW(), NOW() + INTERVAL '7 days')" +
		" ON CONFLICT (tenant_id, operation, idempotency_key) DO UPDATE SET" +
		" request_fingerprint = EXCLUDED.request_fingerprint, response_status = EXCLUDED.response_status," +
		" response_body = EXCLUDED.response_body, created_at = NOW(), expires_at = NOW() + INTERVAL '7 days'"
	if err := s.db.WithContext(ctx).Exec(upsertSQL, tenantID, op, key, fingerprint, http.StatusOK, string(raw)).Error; err != nil {
		return false, fmt.Errorf("persist idempotency record: %w", err)
	}
	return false, nil
}

func (s *Service) transferLinked(ctx context.Context, schema, id string) (bool, error) {
	t, err := s.table(ctx, schema, "bank_transfer_matches")
	if err != nil {
		return false, err
	}
	var n int64
	if err := t.Where("transaction_id = ? OR counterparty_transaction_id = ?", id, id).Count(&n).Error; err != nil {
		return false, err
	}
	return n > 0, nil
}

func (s *Service) categorize(ctx context.Context, schema, tenantID, userID string, req BulkCategorizeRequest) ([]BulkCategorizeResult, error) {
	accounts, err := s.table(ctx, schema, "bank_accounts")
	if err != nil {
		return nil, err
	}
	var bank BankAccount
	if err := accounts.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ? AND tenant_id = ? AND is_active = true", req.BankAccountID, tenantID).Take(&bank).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("lock bank account: %w", err)
	}
	if bank.GLAccountID == nil || *bank.GLAccountID == "" {
		return nil, conflict("bank account has no ledger account")
	}
	target, err := s.ledger.GetAccount(ctx, schema, tenantID, req.GLAccountID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, invalid("target account not found")
		}
		return nil, fmt.Errorf("get target account: %w", err)
	}
	if target.ID == *bank.GLAccountID {
		return nil, invalid("target account must differ from the bank account's ledger account")
	}
	if !target.IsActive {
		return nil, invalid("target account %s is not active", target.Code)
	}

	q, err := s.visible(ctx, schema, tenantID, userID)
	if err != nil {
		return nil, err
	}
	var rows []BankTransaction
	if err := q.Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: "bank_transactions"}}).
		Where("bank_transactions.tenant_id = ? AND bank_transactions.id IN ?", tenantID, req.TransactionIDs).
		Order("bank_transactions.id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("lock transactions: %w", err)
	}
	if len(rows) != len(req.TransactionIDs) {
		return nil, ErrNotFound
	}

	currency := strings.ToUpper(strings.TrimSpace(bank.Currency))
	one := decimal.NewFromInt(1)
	bankTable, err := s.table(ctx, schema, "bank_transactions")
	if err != nil {
		return nil, err
	}
	results := make([]BulkCategorizeResult, 0, len(rows))
	for _, t := range rows {
		if t.BankAccountID != bank.ID {
			return nil, invalid("transaction %s does not belong to bank account %s", t.ID, bank.ID)
		}
		if t.Status != StatusUnmatched || t.MatchedPaymentID != nil || t.JournalEntryID != nil || t.ReconciliationID != nil {
			return nil, conflict("transaction %s is already matched", t.ID)
		}
		if linked, err := s.transferLinked(ctx, schema, t.ID); err != nil {
			return nil, err
		} else if linked {
			return nil, conflict("transaction %s is already matched", t.ID)
		}
		if !strings.EqualFold(t.Currency, currency) {
			return nil, invalid("transaction %s currency %s differs from bank account currency %s", t.ID, t.Currency, currency)
		}
		sign := t.Amount.Sign()
		if sign == 0 {
			return nil, invalid("transaction %s has a zero amount", t.ID)
		}
		want, direction := accounting.AccountTypeRevenue, "inflow"
		if sign < 0 {
			want, direction = accounting.AccountTypeExpense, "outflow"
		}
		if target.AccountType != want {
			return nil, invalid("transaction %s: an %s needs an active %s account, not %s",
				t.ID, direction, strings.ToLower(string(want)), target.AccountType)
		}
		amount := t.Amount.Abs()
		bankLine := accounting.CreateJournalEntryLineReq{AccountID: *bank.GLAccountID, Description: t.Description, Currency: currency, ExchangeRate: one}
		targetLine := accounting.CreateJournalEntryLineReq{AccountID: req.GLAccountID, Description: t.Description, Currency: currency, ExchangeRate: one}
		if sign < 0 {
			targetLine.DebitAmount, bankLine.CreditAmount = amount, amount
		} else {
			bankLine.DebitAmount, targetLine.CreditAmount = amount, amount
		}
		sourceID := t.ID
		entry, err := s.ledger.CreateJournalEntry(ctx, schema, tenantID, &accounting.CreateJournalEntryRequest{
			EntryDate:   t.TransactionDate,
			Description: t.Description,
			Reference:   t.Reference,
			SourceType:  accounting.SourceTypeBankTransaction,
			SourceID:    &sourceID,
			UserID:      userID,
			Lines:       []accounting.CreateJournalEntryLineReq{targetLine, bankLine},
		})
		if err != nil {
			return nil, fmt.Errorf("create journal entry for transaction %s: %w", t.ID, err)
		}
		if err := s.ledger.PostJournalEntry(ctx, schema, tenantID, entry.ID, userID, "Bank transaction categorization"); err != nil {
			return nil, fmt.Errorf("post journal entry for transaction %s: %w", t.ID, err)
		}
		res := bankTable.Where("id = ? AND tenant_id = ? AND status = ? AND matched_payment_id IS NULL AND journal_entry_id IS NULL", t.ID, tenantID, StatusUnmatched).
			Updates(map[string]any{
				"status": StatusMatched, "match_status": "MATCHED", "follow_up_status": FollowUpNone,
				"journal_entry_id": entry.ID, "matched_at": time.Now().UTC(),
			})
		if res.Error != nil {
			return nil, res.Error
		}
		if res.RowsAffected != 1 {
			return nil, conflict("transaction %s is already matched", t.ID)
		}
		results = append(results, BulkCategorizeResult{TransactionID: t.ID, JournalEntryID: entry.ID})
		// gorm reuses the statement after Updates; take a fresh handle for the next row.
		if bankTable, err = s.table(ctx, schema, "bank_transactions"); err != nil {
			return nil, err
		}
	}
	return results, nil
}

func (s *Service) uncategorize(ctx context.Context, schema, tenantID, userID, reason string, ids []string) error {
	q, err := s.visible(ctx, schema, tenantID, userID)
	if err != nil {
		return err
	}
	var rows []BankTransaction
	if err := q.Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: "bank_transactions"}}).
		Where("bank_transactions.tenant_id = ? AND bank_transactions.id IN ?", tenantID, ids).
		Order("bank_transactions.id").Find(&rows).Error; err != nil {
		return fmt.Errorf("lock transactions: %w", err)
	}
	if len(rows) != len(ids) {
		return ErrNotFound
	}
	now := time.Now().UTC()
	for _, t := range rows {
		if t.Status != StatusMatched || t.JournalEntryID == nil || t.MatchedPaymentID != nil || t.ReconciliationID != nil {
			return conflict("transaction %s is not categorized or is not in a reversible state", t.ID)
		}
		if linked, err := s.transferLinked(ctx, schema, t.ID); err != nil {
			return err
		} else if linked {
			return conflict("transaction %s is not categorized or is not in a reversible state", t.ID)
		}
		entry, err := s.ledger.GetJournalEntry(ctx, schema, tenantID, userID, *t.JournalEntryID)
		if err != nil {
			return fmt.Errorf("get journal entry for transaction %s: %w", t.ID, err)
		}
		if entry.SourceType != accounting.SourceTypeBankTransaction || entry.SourceID == nil || *entry.SourceID != t.ID {
			return conflict("transaction %s: its journal entry was not created by categorization", t.ID)
		}
		if _, err := s.ledger.VoidJournalEntryAt(ctx, schema, tenantID, entry.ID, userID, reason, now); err != nil {
			return fmt.Errorf("void journal entry for transaction %s: %w", t.ID, err)
		}
		bt, err := s.table(ctx, schema, "bank_transactions")
		if err != nil {
			return err
		}
		res := bt.Where("id = ? AND tenant_id = ? AND status = ? AND journal_entry_id = ? AND matched_payment_id IS NULL", t.ID, tenantID, StatusMatched, entry.ID).
			Updates(map[string]any{"status": StatusUnmatched, "match_status": "UNMATCHED", "journal_entry_id": nil, "matched_at": nil})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict("transaction %s is not categorized or is not in a reversible state", t.ID)
		}
	}
	return nil
}
