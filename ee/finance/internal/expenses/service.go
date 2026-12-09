package expenses

import (
	"context"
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

// Service runs expense operations inside one host ledger transaction.
type Service struct {
	db     *gorm.DB
	ledger *accounting.Service
}

// NewService binds the service to the caller's transaction and ledger service.
func NewService(tx *gorm.DB, ledger *accounting.Service) *Service {
	return &Service{db: tx, ledger: ledger}
}

// Create records a draft expense.
func (s *Service) Create(ctx context.Context, schema, tenantID, userID string, req *CreateRequest) (*Expense, error) {
	if strings.TrimSpace(req.Merchant) == "" {
		return nil, fmt.Errorf("%w: merchant is required", accounting.ErrInvalidInput)
	}
	if strings.TrimSpace(req.ExpenseAccountID) == "" {
		return nil, fmt.Errorf("%w: expense_account_id is required", accounting.ErrInvalidInput)
	}
	if strings.TrimSpace(req.PaymentAccountID) == "" {
		return nil, fmt.Errorf("%w: payment_account_id is required", accounting.ErrInvalidInput)
	}
	if !req.Amount.IsPositive() {
		return nil, fmt.Errorf("%w: amount must be positive", accounting.ErrInvalidInput)
	}
	currency, err := normalizeCurrency(req.Currency)
	if err != nil {
		return nil, err
	}
	if currency == "" {
		settings, err := s.ledger.GetSettings(ctx, schema, tenantID)
		if err != nil {
			return nil, err
		}
		currency = settings.DefaultCurrency
	}
	exchangeRate, err := normalizeExchangeRate(req.ExchangeRate)
	if err != nil {
		return nil, err
	}
	if err := s.validateAccounts(ctx, schema, tenantID, strings.TrimSpace(req.ExpenseAccountID), strings.TrimSpace(req.PaymentAccountID)); err != nil {
		return nil, err
	}
	if id := trimPtr(req.ContactID); id != nil {
		if _, err := contacts.NewGORMRepository(s.db).GetByID(ctx, schema, tenantID, *id); errors.Is(err, contacts.ErrContactNotFound) {
			return nil, fmt.Errorf("%w: contact not found", accounting.ErrInvalidInput)
		} else if err != nil {
			return nil, err
		}
	}
	expenseDate := calendarDay(req.ExpenseDate)
	if expenseDate.IsZero() {
		expenseDate = calendarDay(time.Now())
	}
	number, err := s.generateNumber(ctx, schema, tenantID)
	if err != nil {
		return nil, err
	}
	requiresReceipt := true
	if req.RequiresReceipt != nil {
		requiresReceipt = *req.RequiresReceipt
	}
	now := time.Now().UTC()
	e := &expenseRow{
		ID:               uuid.NewString(),
		TenantID:         tenantID,
		ExpenseNumber:    number,
		ExpenseDate:      expenseDate,
		Merchant:         strings.TrimSpace(req.Merchant),
		Description:      strings.TrimSpace(req.Description),
		EmployeeID:       trimPtr(req.EmployeeID),
		ContactID:        trimPtr(req.ContactID),
		ExpenseAccountID: strings.TrimSpace(req.ExpenseAccountID),
		PaymentAccountID: strings.TrimSpace(req.PaymentAccountID),
		Amount:           req.Amount,
		Currency:         currency,
		ExchangeRate:     exchangeRate,
		BaseAmount:       req.Amount.Mul(exchangeRate).Round(2),
		RequiresReceipt:  requiresReceipt,
		Status:           string(StatusDraft),
		CreatedAt:        now,
		CreatedBy:        userID,
		UpdatedAt:        now,
	}
	t, err := s.table(ctx, schema)
	if err != nil {
		return nil, err
	}
	if err := t.Create(e).Error; err != nil {
		return nil, fmt.Errorf("create expense: %w", err)
	}
	return rowToExpense(e), nil
}

// List returns the tenant expenses the actor can see, newest first.
func (s *Service) List(ctx context.Context, schema, tenantID, userID string, f Filter) ([]Expense, error) {
	if f.Status != "" {
		if !validStatus(f.Status) {
			return nil, fmt.Errorf("%w: unsupported status %q", accounting.ErrInvalidInput, f.Status)
		}
	}
	t, err := s.table(ctx, schema)
	if err != nil {
		return nil, err
	}
	q, err := s.visible(ctx, t.Where("tenant_id = ?", tenantID), schema, tenantID, userID)
	if err != nil {
		return nil, err
	}
	if f.Status != "" {
		q = q.Where("status = ?", string(f.Status))
	}
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var rows []expenseRow
	if err := q.Order("expense_date DESC, created_at DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("list expenses: %w", err)
	}
	out := make([]Expense, len(rows))
	for i := range rows {
		out[i] = *rowToExpense(&rows[i])
	}
	return out, nil
}

// Get returns one expense the actor can see. With lock it takes FOR UPDATE on the expense and then
// the core write lock on each receipt's matter, as a journal entry's mutations lock its matters.
func (s *Service) Get(ctx context.Context, schema, tenantID, userID, id string, lock bool) (*Expense, error) {
	t, err := s.table(ctx, schema)
	if err != nil {
		return nil, err
	}
	q, err := s.visible(ctx, t.Where("id = ? AND tenant_id = ?", id, tenantID), schema, tenantID, userID)
	if err != nil {
		return nil, err
	}
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var row expenseRow
	if err := q.Take(&row).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, fmt.Errorf("get expense: %w", err)
	}
	if lock {
		if err := s.lockReceiptMatters(ctx, schema, tenantID, userID, id); err != nil {
			return nil, err
		}
	}
	return rowToExpense(&row), nil
}

// Submit moves a DRAFT or REJECTED expense to SUBMITTED.
func (s *Service) Submit(ctx context.Context, schema, tenantID, id, userID string) (*Expense, error) {
	e, err := s.Get(ctx, schema, tenantID, userID, id, true)
	if err != nil {
		return nil, err
	}
	if e.Status != StatusDraft && e.Status != StatusRejected {
		return nil, fmt.Errorf("%w: only DRAFT or REJECTED expenses can be submitted", ErrInvalidStatusTransition)
	}
	now := time.Now().UTC()
	e.Status = StatusSubmitted
	e.SubmittedAt = &now
	e.SubmittedBy = &userID
	e.RejectedAt = nil
	e.RejectedBy = nil
	e.RejectionReason = ""
	return s.update(ctx, schema, e)
}

// Approve moves a SUBMITTED expense to APPROVED.
func (s *Service) Approve(ctx context.Context, schema, tenantID, id, userID string) (*Expense, error) {
	e, err := s.Get(ctx, schema, tenantID, userID, id, true)
	if err != nil {
		return nil, err
	}
	if e.Status != StatusSubmitted {
		return nil, fmt.Errorf("%w: only SUBMITTED expenses can be approved", ErrInvalidStatusTransition)
	}
	if e.RequiresReceipt {
		has, err := s.hasActiveReceipt(ctx, schema, tenantID, id)
		if err != nil {
			return nil, err
		}
		if !has {
			return nil, fmt.Errorf("%w: attach a receipt before approving this expense", ErrInvalidStatusTransition)
		}
	}
	now := time.Now().UTC()
	e.Status = StatusApproved
	e.ApprovedAt = &now
	e.ApprovedBy = &userID
	e.RejectedAt = nil
	e.RejectedBy = nil
	e.RejectionReason = ""
	return s.update(ctx, schema, e)
}

// Reject moves a SUBMITTED expense to REJECTED.
func (s *Service) Reject(ctx context.Context, schema, tenantID, id, userID, reason string) (*Expense, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, fmt.Errorf("%w: reason is required", accounting.ErrInvalidInput)
	}
	e, err := s.Get(ctx, schema, tenantID, userID, id, true)
	if err != nil {
		return nil, err
	}
	if e.Status != StatusSubmitted {
		return nil, fmt.Errorf("%w: only SUBMITTED expenses can be rejected", ErrInvalidStatusTransition)
	}
	now := time.Now().UTC()
	e.Status = StatusRejected
	e.RejectedAt = &now
	e.RejectedBy = &userID
	e.RejectionReason = reason
	return s.update(ctx, schema, e)
}

// Post moves an APPROVED expense to POSTED by creating and posting a journal entry.
func (s *Service) Post(ctx context.Context, schema, tenantID, id, userID string) (*Expense, error) {
	e, err := s.Get(ctx, schema, tenantID, userID, id, true)
	if err != nil {
		return nil, err
	}
	if e.Status != StatusApproved {
		return nil, fmt.Errorf("%w: only APPROVED expenses can be posted", ErrInvalidStatusTransition)
	}
	if err := s.validateAccounts(ctx, schema, tenantID, e.ExpenseAccountID, e.PaymentAccountID); err != nil {
		return nil, err
	}

	src := e.ID
	desc := journalDescription(e)
	entry, err := s.ledger.CreateJournalEntry(ctx, schema, tenantID, &accounting.CreateJournalEntryRequest{
		EntryDate:   e.ExpenseDate,
		Description: desc,
		Reference:   e.ExpenseNumber,
		SourceType:  accounting.SourceTypeExpense,
		SourceID:    &src,
		UserID:      userID,
		Lines: []accounting.CreateJournalEntryLineReq{
			{AccountID: e.ExpenseAccountID, Description: desc, DebitAmount: e.Amount, CreditAmount: decimal.Zero, Currency: e.Currency, ExchangeRate: e.ExchangeRate},
			{AccountID: e.PaymentAccountID, Description: desc, DebitAmount: decimal.Zero, CreditAmount: e.Amount, Currency: e.Currency, ExchangeRate: e.ExchangeRate},
		},
	})
	if err != nil {
		return nil, err
	}
	if err := s.ledger.PostJournalEntry(ctx, schema, tenantID, entry.ID, userID, "Expense claim ledger posting"); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	e.Status = StatusPosted
	e.JournalEntryID = &entry.ID
	e.PostedAt = &now
	e.PostedBy = &userID
	return s.update(ctx, schema, e)
}

func (s *Service) validateAccounts(ctx context.Context, schema, tenantID, expenseAccountID, paymentAccountID string) error {
	expAcct, err := s.ledger.GetAccount(ctx, schema, tenantID, expenseAccountID)
	if errors.Is(err, accounting.ErrNotFound) {
		return fmt.Errorf("%w: expense account not found", ErrAccountingInvalid)
	} else if err != nil {
		return fmt.Errorf("load expense account: %w", err)
	}
	if expAcct.AccountType != accounting.AccountTypeExpense {
		return fmt.Errorf("%w: expense_account_id must be an EXPENSE account", ErrAccountingInvalid)
	}
	payAcct, err := s.ledger.GetAccount(ctx, schema, tenantID, paymentAccountID)
	if errors.Is(err, accounting.ErrNotFound) {
		return fmt.Errorf("%w: payment account not found", ErrAccountingInvalid)
	} else if err != nil {
		return fmt.Errorf("load payment account: %w", err)
	}
	if payAcct.AccountType != accounting.AccountTypeAsset && payAcct.AccountType != accounting.AccountTypeLiability {
		return fmt.Errorf("%w: payment_account_id must be ASSET or LIABILITY", ErrAccountingInvalid)
	}
	return nil
}

func (s *Service) update(ctx context.Context, schema string, e *Expense) (*Expense, error) {
	t, err := s.table(ctx, schema)
	if err != nil {
		return nil, err
	}
	e.UpdatedAt = time.Now().UTC()
	res := t.Where("id = ? AND tenant_id = ?", e.ID, e.TenantID).
		Updates(map[string]any{
			"status":           string(e.Status),
			"journal_entry_id": e.JournalEntryID,
			"submitted_at":     e.SubmittedAt,
			"submitted_by":     e.SubmittedBy,
			"approved_at":      e.ApprovedAt,
			"approved_by":      e.ApprovedBy,
			"rejected_at":      e.RejectedAt,
			"rejected_by":      e.RejectedBy,
			"rejection_reason": e.RejectionReason,
			"posted_at":        e.PostedAt,
			"posted_by":        e.PostedBy,
			"updated_at":       e.UpdatedAt,
		})
	if res.Error != nil {
		return nil, fmt.Errorf("update expense: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return e, nil
}

func (s *Service) generateNumber(ctx context.Context, schema, tenantID string) (string, error) {
	t, err := s.table(ctx, schema)
	if err != nil {
		return "", err
	}
	if err := s.db.WithContext(ctx).Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", tenantID+":expense-number").Error; err != nil {
		return "", fmt.Errorf("lock expense number: %w", err)
	}
	var seq int
	if err := t.Select(`COALESCE(MAX(CASE WHEN expense_number ~ ? THEN CAST(SUBSTRING(expense_number FROM ?) AS INTEGER) ELSE 0 END),0)+1`,
		"[0-9]+$", "([0-9]+)$").
		Where("tenant_id = ?", tenantID).Scan(&seq).Error; err != nil {
		return "", fmt.Errorf("generate expense number: %w", err)
	}
	return fmt.Sprintf("EXP-%05d", seq), nil
}

func (s *Service) table(ctx context.Context, schema string) (*gorm.DB, error) {
	return database.TenantTable(s.db.WithContext(ctx), schema, "expenses")
}

// expenseRow is the GORM model; columns match the DDL exactly.
type expenseRow struct {
	ID               string          `gorm:"column:id;primaryKey"`
	TenantID         string          `gorm:"column:tenant_id"`
	ExpenseNumber    string          `gorm:"column:expense_number"`
	ExpenseDate      time.Time       `gorm:"column:expense_date"`
	Merchant         string          `gorm:"column:merchant"`
	Description      string          `gorm:"column:description"`
	EmployeeID       *string         `gorm:"column:employee_id"`
	ContactID        *string         `gorm:"column:contact_id"`
	ExpenseAccountID string          `gorm:"column:expense_account_id"`
	PaymentAccountID string          `gorm:"column:payment_account_id"`
	Amount           decimal.Decimal `gorm:"column:amount"`
	Currency         string          `gorm:"column:currency"`
	ExchangeRate     decimal.Decimal `gorm:"column:exchange_rate"`
	BaseAmount       decimal.Decimal `gorm:"column:base_amount"`
	RequiresReceipt  bool            `gorm:"column:requires_receipt"`
	Status           string          `gorm:"column:status"`
	JournalEntryID   *string         `gorm:"column:journal_entry_id"`
	SubmittedAt      *time.Time      `gorm:"column:submitted_at"`
	SubmittedBy      *string         `gorm:"column:submitted_by"`
	ApprovedAt       *time.Time      `gorm:"column:approved_at"`
	ApprovedBy       *string         `gorm:"column:approved_by"`
	RejectedAt       *time.Time      `gorm:"column:rejected_at"`
	RejectedBy       *string         `gorm:"column:rejected_by"`
	RejectionReason  string          `gorm:"column:rejection_reason"`
	PostedAt         *time.Time      `gorm:"column:posted_at"`
	PostedBy         *string         `gorm:"column:posted_by"`
	CreatedAt        time.Time       `gorm:"column:created_at"`
	CreatedBy        string          `gorm:"column:created_by"`
	UpdatedAt        time.Time       `gorm:"column:updated_at"`
}

func rowToExpense(r *expenseRow) *Expense {
	return &Expense{
		ID: r.ID, TenantID: r.TenantID, ExpenseNumber: r.ExpenseNumber,
		ExpenseDate: r.ExpenseDate, Merchant: r.Merchant, Description: r.Description,
		EmployeeID: r.EmployeeID, ContactID: r.ContactID,
		ExpenseAccountID: r.ExpenseAccountID, PaymentAccountID: r.PaymentAccountID,
		Amount: r.Amount, Currency: r.Currency, ExchangeRate: r.ExchangeRate,
		BaseAmount: r.BaseAmount, RequiresReceipt: r.RequiresReceipt,
		Status: ExpenseStatus(r.Status), JournalEntryID: r.JournalEntryID,
		SubmittedAt: r.SubmittedAt, SubmittedBy: r.SubmittedBy,
		ApprovedAt: r.ApprovedAt, ApprovedBy: r.ApprovedBy,
		RejectedAt: r.RejectedAt, RejectedBy: r.RejectedBy, RejectionReason: r.RejectionReason,
		PostedAt: r.PostedAt, PostedBy: r.PostedBy,
		CreatedAt: r.CreatedAt, CreatedBy: r.CreatedBy, UpdatedAt: r.UpdatedAt,
	}
}

func journalDescription(e *Expense) string {
	d := strings.TrimSpace(e.Description)
	if d == "" {
		return fmt.Sprintf("Expense %s - %s", e.ExpenseNumber, e.Merchant)
	}
	return fmt.Sprintf("Expense %s - %s: %s", e.ExpenseNumber, e.Merchant, d)
}

func normalizeCurrency(v string) (string, error) {
	v = strings.ToUpper(strings.TrimSpace(v))
	if v == "" {
		return "", nil
	}
	if len(v) != 3 {
		return "", fmt.Errorf("%w: currency must be a 3-letter ISO code", accounting.ErrInvalidInput)
	}
	return v, nil
}

func normalizeExchangeRate(v decimal.Decimal) (decimal.Decimal, error) {
	if v.IsZero() {
		return decimal.NewFromInt(1), nil
	}
	if !v.IsPositive() {
		return decimal.Zero, fmt.Errorf("%w: exchange_rate must be positive", accounting.ErrInvalidInput)
	}
	return v, nil
}

func calendarDay(t time.Time) time.Time {
	if t.IsZero() {
		return t
	}
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func trimPtr(v *string) *string {
	if v == nil {
		return nil
	}
	s := strings.TrimSpace(*v)
	if s == "" {
		return nil
	}
	return &s
}

func validStatus(s ExpenseStatus) bool {
	switch s {
	case StatusDraft, StatusSubmitted, StatusApproved, StatusRejected, StatusPosted:
		return true
	}
	return false
}
