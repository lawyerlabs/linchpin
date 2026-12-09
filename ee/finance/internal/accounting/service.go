package accounting

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
)

// JournalEntryTemplateRepository is the optional repository surface for reusable entry templates.
type JournalEntryTemplateRepository interface {
	CreateJournalEntryTemplate(ctx context.Context, schemaName string, template *JournalEntryTemplate) error
	ListJournalEntryTemplates(ctx context.Context, schemaName, tenantID string, activeOnly bool) ([]JournalEntryTemplate, error)
	GetJournalEntryTemplateByID(ctx context.Context, schemaName, tenantID, templateID string) (*JournalEntryTemplate, error)
	GetDueJournalEntryTemplateIDs(ctx context.Context, schemaName, tenantID string, asOfDate time.Time) ([]string, error)
	UpdateJournalEntryTemplateAfterGeneration(ctx context.Context, schemaName, tenantID, templateID string, nextDate time.Time, generatedAt time.Time) error
}

// Typed sentinels for handlers; use errors.Is. Unwrapped errors are unexpected failures.
var (
	// ErrInvalidInput marks caller-fixable request validation failures.
	ErrInvalidInput = errors.New("invalid input")
	// ErrStateConflict marks requests refused by the current entry or template state.
	ErrStateConflict = errors.New("state conflict")
)

var (
	errJournalEntryTemplatesUnsupported = errors.New("journal entry templates are not supported by repository")
	ErrTemplateEvidenceAutoPost         = errors.New("cannot auto-post a template entry that requires evidence")
	ErrSystemAccountImmutable           = errors.New("system accounts cannot be modified")
)

// Service provides accounting operations
type Service struct {
	repo RepositoryInterface
}

// NewService creates a new accounting service
func NewService(db *pgxpool.Pool) *Service {
	return &Service{
		repo: NewRepository(db),
	}
}

// NewServiceWithRepository creates a new accounting service with a custom repository.
func NewServiceWithRepository(repo RepositoryInterface) *Service {
	return &Service{
		repo: repo,
	}
}

// Decimal scales accepted on journal lines; anything finer is rejected before FX conversion.
const (
	maxAmountScale int32 = 8
	maxRateScale   int32 = 10
)

// GetAccount retrieves an account by ID
func (s *Service) GetAccount(ctx context.Context, schemaName, tenantID, accountID string) (*Account, error) {
	return s.repo.GetAccountByID(ctx, schemaName, tenantID, accountID)
}

// ListAccounts retrieves all accounts for a tenant
func (s *Service) ListAccounts(ctx context.Context, schemaName, tenantID string, activeOnly bool) ([]Account, error) {
	return s.repo.ListAccounts(ctx, schemaName, tenantID, activeOnly)
}

// GetAccountHierarchy returns accounts in parent-child chart order.
func (s *Service) GetAccountHierarchy(ctx context.Context, schemaName, tenantID string, activeOnly bool) ([]AccountHierarchyRow, error) {
	accounts, err := s.repo.ListAccounts(ctx, schemaName, tenantID, activeOnly)
	if err != nil {
		return nil, err
	}
	return BuildAccountHierarchy(accounts), nil
}

// BuildAccountHierarchy flattens accounts into deterministic parent-child order.
func BuildAccountHierarchy(accounts []Account) []AccountHierarchyRow {
	accountsByID := make(map[string]Account, len(accounts))
	for _, account := range accounts {
		accountsByID[account.ID] = account
	}

	childrenByParent := make(map[string][]Account)
	var roots []Account
	for _, account := range accounts {
		if account.ParentID != nil {
			if _, ok := accountsByID[*account.ParentID]; ok {
				childrenByParent[*account.ParentID] = append(childrenByParent[*account.ParentID], account)
				continue
			}
		}
		roots = append(roots, account)
	}

	sortAccounts := func(items []Account) {
		sort.SliceStable(items, func(i, j int) bool {
			if items[i].Code != items[j].Code {
				return items[i].Code < items[j].Code
			}
			if items[i].Name != items[j].Name {
				return items[i].Name < items[j].Name
			}
			return items[i].ID < items[j].ID
		})
	}
	sortAccounts(roots)
	for parentID := range childrenByParent {
		sortAccounts(childrenByParent[parentID])
	}

	rows := make([]AccountHierarchyRow, 0, len(accounts))
	visited := make(map[string]bool, len(accounts))
	var walk func(account Account, depth int, parentCode, parentName, parentPath string)
	walk = func(account Account, depth int, parentCode, parentName, parentPath string) {
		if visited[account.ID] {
			return
		}
		visited[account.ID] = true

		path := account.Code
		if strings.TrimSpace(parentPath) != "" {
			path = parentPath + "/" + account.Code
		}
		children := childrenByParent[account.ID]
		rows = append(rows, AccountHierarchyRow{
			Account:     account,
			ParentCode:  parentCode,
			ParentName:  parentName,
			Depth:       depth,
			Path:        path,
			HasChildren: len(children) > 0,
		})
		for _, child := range children {
			walk(child, depth+1, account.Code, account.Name, path)
		}
	}

	for _, root := range roots {
		walk(root, 0, "", "", "")
	}

	sortedAccounts := make([]Account, 0, len(accounts))
	sortedAccounts = append(sortedAccounts, accounts...)
	sortAccounts(sortedAccounts)
	for _, account := range sortedAccounts {
		if !visited[account.ID] {
			walk(account, 0, "", "", "")
		}
	}

	return rows
}

// CreateAccount creates a new account
func (s *Service) CreateAccount(ctx context.Context, schemaName, tenantID string, req *CreateAccountRequest) (*Account, error) {
	id := strings.TrimSpace(req.ID)
	code := strings.TrimSpace(req.Code)
	name := strings.TrimSpace(req.Name)
	description := strings.TrimSpace(req.Description)
	if code == "" || name == "" || req.AccountType == "" {
		return nil, fmt.Errorf("%w: code, name, and account_type are required", ErrInvalidInput)
	}
	if !isValidAccountType(req.AccountType) {
		return nil, fmt.Errorf("%w: invalid account_type: %s", ErrInvalidInput, req.AccountType)
	}
	if id != "" {
		parsedID, err := uuid.Parse(id)
		if err != nil {
			return nil, fmt.Errorf("%w: id must be a valid UUID", ErrInvalidInput)
		}
		id = parsedID.String()
	} else {
		id = uuid.New().String()
	}
	parentID, err := normalizeOptionalAccountUUIDPtr(req.ParentID, "parent_id")
	if err != nil {
		return nil, err
	}

	account := &Account{
		ID:          id,
		TenantID:    tenantID,
		Code:        code,
		Name:        name,
		AccountType: req.AccountType,
		ParentID:    parentID,
		IsActive:    true,
		IsSystem:    false,
		Description: description,
		CreatedAt:   time.Now(),
	}

	if err := s.repo.CreateAccount(ctx, schemaName, account); err != nil {
		return nil, err
	}
	return account, nil
}

// CreateAccountRequest is the request to create an account
type CreateAccountRequest struct {
	ID          string      `json:"id,omitempty"`
	Code        string      `json:"code"`
	Name        string      `json:"name"`
	AccountType AccountType `json:"account_type"`
	ParentID    *string     `json:"parent_id,omitempty"`
	Description string      `json:"description,omitempty"`
}

// UpdateAccount updates an editable chart-of-accounts row.
func (s *Service) UpdateAccount(ctx context.Context, schemaName, tenantID, accountID string, req *UpdateAccountRequest) (*Account, error) {
	account, err := s.repo.GetAccountByID(ctx, schemaName, tenantID, accountID)
	if err != nil {
		return nil, err
	}
	if account.IsSystem {
		return nil, ErrSystemAccountImmutable
	}

	code := strings.TrimSpace(req.Code)
	name := strings.TrimSpace(req.Name)
	description := strings.TrimSpace(req.Description)
	if code == "" || name == "" || req.AccountType == "" {
		return nil, fmt.Errorf("%w: code, name, and account_type are required", ErrInvalidInput)
	}
	if !isValidAccountType(req.AccountType) {
		return nil, fmt.Errorf("%w: invalid account_type: %s", ErrInvalidInput, req.AccountType)
	}
	parentID, err := normalizeOptionalAccountUUIDPtr(req.ParentID, "parent_id")
	if err != nil {
		return nil, err
	}

	if parentID != nil {
		if *parentID == accountID {
			return nil, fmt.Errorf("%w: parent_id cannot be the account itself", ErrInvalidInput)
		}
		if err := s.rejectParentCycle(ctx, schemaName, tenantID, accountID, *parentID); err != nil {
			return nil, err
		}
	}

	account.Code = code
	account.Name = name
	account.AccountType = req.AccountType
	account.ParentID = parentID
	account.Description = description

	if err := s.repo.UpdateAccount(ctx, schemaName, account); err != nil {
		return nil, err
	}
	return account, nil
}

// rejectParentCycle walks up from a proposed parent and refuses if it reaches the account being moved.
func (s *Service) rejectParentCycle(ctx context.Context, schemaName, tenantID, accountID, parentID string) error {
	seen := map[string]struct{}{}
	for current := parentID; current != ""; {
		if current == accountID {
			return fmt.Errorf("%w: parent_id would create a cycle", ErrInvalidInput)
		}
		if _, ok := seen[current]; ok {
			return fmt.Errorf("%w: existing account hierarchy has a cycle", ErrInvalidInput)
		}
		seen[current] = struct{}{}
		parent, err := s.repo.GetAccountByID(ctx, schemaName, tenantID, current)
		if err != nil {
			return err
		}
		if parent.ParentID == nil {
			return nil
		}
		current = *parent.ParentID
	}
	return nil
}

// DeactivateAccount soft-deletes a chart-of-accounts row while preserving accounting history.
func (s *Service) DeactivateAccount(ctx context.Context, schemaName, tenantID, accountID string) (*Account, error) {
	account, err := s.repo.GetAccountByID(ctx, schemaName, tenantID, accountID)
	if err != nil {
		return nil, err
	}
	if account.IsSystem {
		return nil, ErrSystemAccountImmutable
	}

	if err := s.repo.SetAccountActive(ctx, schemaName, tenantID, accountID, false); err != nil {
		return nil, err
	}
	account.IsActive = false
	return account, nil
}

// UpdateAccountRequest is the request to update an editable account.
type UpdateAccountRequest struct {
	Code        string      `json:"code"`
	Name        string      `json:"name"`
	AccountType AccountType `json:"account_type"`
	ParentID    *string     `json:"parent_id,omitempty"`
	Description string      `json:"description,omitempty"`
}

func isValidAccountType(accountType AccountType) bool {
	switch accountType {
	case AccountTypeAsset, AccountTypeLiability, AccountTypeEquity, AccountTypeRevenue, AccountTypeExpense:
		return true
	default:
		return false
	}
}

func normalizeOptionalAccountUUIDPtr(value *string, field string) (*string, error) {
	if value == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil, nil
	}
	parsedID, err := uuid.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("%w: %s must be a valid UUID", ErrInvalidInput, field)
	}
	id := parsedID.String()
	return &id, nil
}

// GetJournalEntry retrieves a journal entry by ID
func (s *Service) GetJournalEntry(ctx context.Context, schemaName, tenantID, userID, entryID string) (*JournalEntry, error) {
	return s.repo.GetJournalEntryByID(ctx, schemaName, tenantID, userID, entryID)
}

// ListJournalEntries retrieves recent journal entries for a tenant.
func (s *Service) ListJournalEntries(ctx context.Context, schemaName, tenantID, userID string, limit int) ([]JournalEntry, error) {
	return s.repo.ListJournalEntries(ctx, schemaName, tenantID, userID, limit)
}

// GetGeneralLedger retrieves posted entries within a date range, optionally for one account.
func (s *Service) GetGeneralLedger(ctx context.Context, schemaName, tenantID, userID string, startDate, endDate time.Time, accountID string) ([]JournalEntry, error) {
	return s.repo.GetGeneralLedger(ctx, schemaName, tenantID, userID, startDate, endDate, accountID)
}

// CreateJournalEntry creates a new journal entry
// The base currency is read under the settings share lock in the same transaction as the insert,
// so a concurrent currency change cannot slip between conversion and write.
func (s *Service) CreateJournalEntry(ctx context.Context, schemaName, tenantID string, req *CreateJournalEntryRequest) (*JournalEntry, error) {
	var entry *JournalEntry
	err := s.repo.WithTransaction(ctx, func(ctx context.Context) error {
		baseCurrency, err := s.repo.LockBaseCurrency(ctx, schemaName, tenantID)
		if err != nil {
			return err
		}
		entry, err = buildJournalEntry(tenantID, baseCurrency, req)
		if err != nil {
			return err
		}
		accountIDs := make([]string, len(entry.Lines))
		for i, l := range entry.Lines {
			accountIDs[i] = l.AccountID
		}
		if err := s.repo.LockActiveAccounts(ctx, schemaName, tenantID, accountIDs); err != nil {
			return err
		}
		if req.DryRun {
			return nil
		}
		return s.repo.CreateJournalEntry(ctx, schemaName, entry)
	})
	if err != nil {
		return nil, err
	}
	return entry, nil
}

func buildJournalEntry(tenantID, baseCurrency string, req *CreateJournalEntryRequest) (*JournalEntry, error) {
	if req.SourceType == sourceTypeVoid {
		return nil, fmt.Errorf("%w: source_type %s is reserved for reversals", ErrInvalidInput, sourceTypeVoid)
	}
	sourceID, err := normalizeOptionalJournalUUIDPtr(req.SourceID, "source_id")
	if err != nil {
		return nil, err
	}

	entry := &JournalEntry{
		ID:               uuid.New().String(),
		TenantID:         tenantID,
		EntryDate:        req.EntryDate,
		Description:      req.Description,
		Reference:        req.Reference,
		SourceType:       req.SourceType,
		SourceID:         sourceID,
		RequiresEvidence: req.RequiresEvidence,
		Status:           StatusDraft,
		CreatedAt:        time.Now(),
		CreatedBy:        req.UserID,
	}

	// Convert request lines to entry lines
	lineIDs := make(map[string]struct{}, len(req.Lines))
	for i, reqLine := range req.Lines {
		if !reqLine.DebitAmount.Equal(reqLine.DebitAmount.Truncate(maxAmountScale)) || !reqLine.CreditAmount.Equal(reqLine.CreditAmount.Truncate(maxAmountScale)) {
			return nil, fmt.Errorf("%w: validation failed: line %d: amounts allow at most %d decimal places", ErrInvalidInput, i+1, maxAmountScale)
		}
		if !reqLine.ExchangeRate.Equal(reqLine.ExchangeRate.Truncate(maxRateScale)) {
			return nil, fmt.Errorf("%w: validation failed: line %d: exchange_rate allows at most %d decimal places", ErrInvalidInput, i+1, maxRateScale)
		}
		currency, exchangeRate, err := resolveJournalLineFX(baseCurrency, reqLine.Currency, reqLine.ExchangeRate)
		if err != nil {
			return nil, fmt.Errorf("%w: validation failed: line %d: %w", ErrInvalidInput, i+1, err)
		}
		if reqLine.TaxRate.LessThan(decimal.Zero) {
			return nil, fmt.Errorf("%w: validation failed: line %d: tax_rate cannot be negative", ErrInvalidInput, i+1)
		}
		lineID, err := normalizeJournalLineID(reqLine.LineID)
		if err != nil {
			return nil, fmt.Errorf("%w: validation failed: line %d: %w", ErrInvalidInput, i+1, err)
		}
		if _, exists := lineIDs[lineID]; exists {
			return nil, fmt.Errorf("%w: validation failed: line %d: duplicate line_id %q", ErrInvalidInput, i+1, lineID)
		}
		lineIDs[lineID] = struct{}{}

		if reqLine.DebitAmount.IsPositive() == reqLine.CreditAmount.IsPositive() {
			return nil, fmt.Errorf("%w: validation failed: line %d: exactly one of debit or credit must be positive", ErrInvalidInput, i+1)
		}

		line := JournalEntryLine{
			ID:             lineID,
			AccountID:      reqLine.AccountID,
			Description:    reqLine.Description,
			DebitAmount:    reqLine.DebitAmount,
			CreditAmount:   reqLine.CreditAmount,
			Currency:       currency,
			ExchangeRate:   exchangeRate,
			BaseDebit:      reqLine.DebitAmount.Mul(exchangeRate).Round(2),
			BaseCredit:     reqLine.CreditAmount.Mul(exchangeRate).Round(2),
			TaxRate:        reqLine.TaxRate,
			IsTaxInclusive: reqLine.IsTaxInclusive,
			TaxCodeID:      reqLine.TaxCodeID,
		}
		entry.Lines = append(entry.Lines, line)
	}

	// Validate the entry balances
	if err := entry.Validate(); err != nil {
		return nil, fmt.Errorf("%w: validation failed: %w", ErrInvalidInput, err)
	}

	return entry, nil
}

func normalizeJournalLineID(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return uuid.New().String(), nil
	}
	parsedID, err := uuid.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("%w: line_id must be a valid UUID", ErrInvalidInput)
	}
	return parsedID.String(), nil
}

func normalizeOptionalJournalUUIDPtr(value *string, field string) (*string, error) {
	if value == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil, nil
	}
	parsedID, err := uuid.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("%w: %s must be a valid UUID", ErrInvalidInput, field)
	}
	id := parsedID.String()
	return &id, nil
}

// CreateJournalEntryTemplate stores a balanced reusable journal entry template.
func (s *Service) CreateJournalEntryTemplate(ctx context.Context, schemaName, tenantID string, req *CreateJournalEntryTemplateRequest) (*JournalEntryTemplate, error) {
	repo, err := s.templateRepository()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Name) == "" {
		return nil, fmt.Errorf("%w: name is required", ErrInvalidInput)
	}
	if len(req.Lines) < 2 {
		return nil, fmt.Errorf("%w: at least two lines are required", ErrInvalidInput)
	}

	now := time.Now()
	template := &JournalEntryTemplate{
		ID:                 uuid.New().String(),
		TenantID:           tenantID,
		Name:               strings.TrimSpace(req.Name),
		Description:        strings.TrimSpace(req.Description),
		Reference:          strings.TrimSpace(req.Reference),
		RequiresEvidence:   req.RequiresEvidence,
		IsActive:           true,
		Frequency:          req.Frequency,
		StartDate:          cloneTemplateDate(req.StartDate),
		EndDate:            cloneTemplateDate(req.EndDate),
		NextGenerationDate: cloneTemplateDate(req.NextGenerationDate),
		CreatedAt:          now,
		CreatedBy:          req.UserID,
		UpdatedAt:          now,
	}
	normalizeJournalEntryTemplateSchedule(template)
	settings, err := s.repo.GetSettings(ctx, schemaName, tenantID)
	if err != nil {
		return nil, err
	}
	baseCurrency := settings.DefaultCurrency
	for i, reqLine := range req.Lines {
		line, err := newJournalEntryTemplateLine(template.ID, i+1, baseCurrency, reqLine)
		if err != nil {
			return nil, fmt.Errorf("%w: validation failed: %w", ErrInvalidInput, err)
		}
		template.Lines = append(template.Lines, line)
	}
	template.LineCount = len(template.Lines)

	if err := validateJournalEntryTemplate(template); err != nil {
		return nil, fmt.Errorf("%w: validation failed: %w", ErrInvalidInput, err)
	}
	if err := repo.CreateJournalEntryTemplate(ctx, schemaName, template); err != nil {
		return nil, fmt.Errorf("create journal entry template: %w", err)
	}
	return template, nil
}

// ListJournalEntryTemplates retrieves reusable journal entry templates.
func (s *Service) ListJournalEntryTemplates(ctx context.Context, schemaName, tenantID string, activeOnly bool) ([]JournalEntryTemplate, error) {
	repo, err := s.templateRepository()
	if err != nil {
		return nil, err
	}
	return repo.ListJournalEntryTemplates(ctx, schemaName, tenantID, activeOnly)
}

// GetJournalEntryTemplate retrieves a reusable journal entry template.
func (s *Service) GetJournalEntryTemplate(ctx context.Context, schemaName, tenantID, templateID string) (*JournalEntryTemplate, error) {
	repo, err := s.templateRepository()
	if err != nil {
		return nil, err
	}
	return repo.GetJournalEntryTemplateByID(ctx, schemaName, tenantID, templateID)
}

// ApplyJournalEntryTemplate creates a journal entry from a reusable template.
func (s *Service) ApplyJournalEntryTemplate(ctx context.Context, schemaName, tenantID, templateID string, req *ApplyJournalEntryTemplateRequest) (*JournalEntry, error) {
	template, err := s.GetJournalEntryTemplate(ctx, schemaName, tenantID, templateID)
	if err != nil {
		return nil, err
	}
	if !template.IsActive {
		return nil, fmt.Errorf("%w: journal entry template is inactive", ErrStateConflict)
	}
	if req.Post && template.RequiresEvidence {
		return nil, ErrTemplateEvidenceAutoPost
	}

	entryDate := req.EntryDate
	if entryDate.IsZero() {
		entryDate = time.Now()
	}
	description := strings.TrimSpace(req.Description)
	if description == "" {
		description = template.Description
	}
	reference := strings.TrimSpace(req.Reference)
	if reference == "" {
		reference = template.Reference
	}

	sourceID := template.ID
	lines := make([]CreateJournalEntryLineReq, 0, len(template.Lines))
	for _, line := range template.Lines {
		lines = append(lines, CreateJournalEntryLineReq{
			AccountID:    line.AccountID,
			Description:  line.Description,
			DebitAmount:  line.DebitAmount,
			CreditAmount: line.CreditAmount,
			Currency:     line.Currency,
			ExchangeRate: line.ExchangeRate,
		})
	}

	entry, err := s.CreateJournalEntry(ctx, schemaName, tenantID, &CreateJournalEntryRequest{
		EntryDate:        entryDate,
		Description:      description,
		Reference:        reference,
		SourceType:       SourceTypeJournalTemplate,
		SourceID:         &sourceID,
		RequiresEvidence: template.RequiresEvidence,
		Lines:            lines,
		UserID:           req.UserID,
	})
	if err != nil {
		return nil, err
	}
	if !req.Post {
		return entry, nil
	}
	if err := s.PostJournalEntry(ctx, schemaName, tenantID, entry.ID, req.UserID, "Journal template applied with post flag"); err != nil {
		return nil, err
	}
	return s.GetJournalEntry(ctx, schemaName, tenantID, req.UserID, entry.ID)
}

// GenerateJournalEntryTemplate generates one recurring journal template now and advances its schedule.
func (s *Service) GenerateJournalEntryTemplate(ctx context.Context, schemaName, tenantID, templateID string, req *GenerateJournalEntryTemplateRequest) (*JournalEntryTemplateGenerationResult, error) {
	return s.generateJournalEntryTemplate(ctx, schemaName, tenantID, templateID, req, nil)
}

// journalTemplateLocker is implemented by repositories that can hold a template's row lock for
// one transaction. Generation uses it so that two overlapping runs cannot both use one due date.
type journalTemplateLocker interface {
	InTransaction(ctx context.Context, fn func(context.Context) error) error
	LockJournalEntryTemplate(ctx context.Context, schemaName, tenantID, templateID string) error
}

// errJournalTemplateNotDue means another run generated the occurrence after this run listed it.
var errJournalTemplateNotDue = errors.New("recurring journal template is no longer due")

// generateJournalEntryTemplate creates the entry and advances the schedule in one transaction
// under the template's row lock. With dueBy set, the due date is checked again under the lock.
func (s *Service) generateJournalEntryTemplate(ctx context.Context, schemaName, tenantID, templateID string, req *GenerateJournalEntryTemplateRequest, dueBy *time.Time) (*JournalEntryTemplateGenerationResult, error) {
	locker, ok := s.repo.(journalTemplateLocker)
	if !ok {
		return s.generateJournalEntryTemplateLocked(ctx, schemaName, tenantID, templateID, req, dueBy)
	}
	var result *JournalEntryTemplateGenerationResult
	err := locker.InTransaction(ctx, func(ctx context.Context) error {
		if err := locker.LockJournalEntryTemplate(ctx, schemaName, tenantID, templateID); err != nil {
			return err
		}
		var err error
		result, err = s.generateJournalEntryTemplateLocked(ctx, schemaName, tenantID, templateID, req, dueBy)
		return err
	})
	return result, err
}

func (s *Service) generateJournalEntryTemplateLocked(ctx context.Context, schemaName, tenantID, templateID string, req *GenerateJournalEntryTemplateRequest, dueBy *time.Time) (*JournalEntryTemplateGenerationResult, error) {
	repo, err := s.templateRepository()
	if err != nil {
		return nil, err
	}

	template, err := s.GetJournalEntryTemplate(ctx, schemaName, tenantID, templateID)
	if err != nil {
		return nil, err
	}
	if dueBy != nil && (template.NextGenerationDate == nil || normalizeJournalTemplateDate(*template.NextGenerationDate).After(*dueBy)) {
		return nil, errJournalTemplateNotDue
	}
	entryDate, err := recurringTemplateEntryDate(template, req.EntryDate)
	if err != nil {
		return nil, err
	}
	if req.PeriodLockDate != nil && !entryDate.After(*req.PeriodLockDate) {
		return nil, fmt.Errorf("period locked through %s; recurring template date %s must be later", req.PeriodLockDate.Format("2006-01-02"), entryDate.Format("2006-01-02"))
	}

	entry, err := s.ApplyJournalEntryTemplate(ctx, schemaName, tenantID, templateID, &ApplyJournalEntryTemplateRequest{
		EntryDate: entryDate,
		Post:      req.Post,
		UserID:    req.UserID,
	})
	if err != nil {
		return nil, err
	}

	nextDate := normalizeJournalTemplateDate(template.CalculateNextDate(entryDate))
	generatedAt := time.Now()
	if err := repo.UpdateJournalEntryTemplateAfterGeneration(ctx, schemaName, tenantID, templateID, nextDate, generatedAt); err != nil {
		return nil, fmt.Errorf("update recurring journal template: %w", err)
	}

	return &JournalEntryTemplateGenerationResult{
		TemplateID:           template.ID,
		TemplateName:         template.Name,
		GeneratedEntryID:     entry.ID,
		GeneratedEntryNumber: entry.EntryNumber,
		EntryDate:            &entryDate,
		NextGenerationDate:   &nextDate,
		Status:               "generated",
	}, nil
}

// GenerateDueJournalEntryTemplates generates all recurring journal templates due by a date.
func (s *Service) GenerateDueJournalEntryTemplates(ctx context.Context, schemaName, tenantID string, req *GenerateDueJournalEntryTemplatesRequest) ([]JournalEntryTemplateGenerationResult, error) {
	repo, err := s.templateRepository()
	if err != nil {
		return nil, err
	}
	asOfDate := time.Now()
	if req.AsOfDate != nil {
		asOfDate = *req.AsOfDate
	}
	asOfDate = normalizeJournalTemplateDate(asOfDate)

	ids, err := repo.GetDueJournalEntryTemplateIDs(ctx, schemaName, tenantID, asOfDate)
	if err != nil {
		return nil, fmt.Errorf("list due recurring journal templates: %w", err)
	}

	results := make([]JournalEntryTemplateGenerationResult, 0, len(ids))
	for _, id := range ids {
		result, err := s.generateJournalEntryTemplate(ctx, schemaName, tenantID, id, &GenerateJournalEntryTemplateRequest{
			Post:           req.Post,
			UserID:         req.UserID,
			PeriodLockDate: req.PeriodLockDate,
		}, &asOfDate)
		if errors.Is(err, errJournalTemplateNotDue) {
			continue
		}
		if err != nil {
			results = append(results, JournalEntryTemplateGenerationResult{
				TemplateID: id,
				Status:     "error",
				Error:      err.Error(),
			})
			continue
		}
		results = append(results, *result)
	}
	return results, nil
}

func (s *Service) templateRepository() (JournalEntryTemplateRepository, error) {
	repo, ok := s.repo.(JournalEntryTemplateRepository)
	if !ok {
		return nil, errJournalEntryTemplatesUnsupported
	}
	return repo, nil
}

func newJournalEntryTemplateLine(templateID string, lineNumber int, baseCurrency string, reqLine CreateJournalEntryLineReq) (JournalEntryTemplateLine, error) {
	currency, exchangeRate, err := resolveJournalLineFX(baseCurrency, reqLine.Currency, reqLine.ExchangeRate)
	if err != nil {
		return JournalEntryTemplateLine{}, fmt.Errorf("line %d: %w", lineNumber, err)
	}
	return JournalEntryTemplateLine{
		ID:           uuid.New().String(),
		TemplateID:   templateID,
		LineNumber:   lineNumber,
		AccountID:    strings.TrimSpace(reqLine.AccountID),
		Description:  strings.TrimSpace(reqLine.Description),
		DebitAmount:  reqLine.DebitAmount,
		CreditAmount: reqLine.CreditAmount,
		Currency:     currency,
		ExchangeRate: exchangeRate,
	}, nil
}

func normalizeJournalLineCurrency(value string) string {
	// A blank currency stays blank here; it is filled with the tenant default when the
	// entry is created.
	return strings.ToUpper(strings.TrimSpace(value))
}

func isValidJournalCurrencyCode(code string) bool {
	if len(code) != 3 {
		return false
	}
	for i := 0; i < 3; i++ {
		if code[i] < 'A' || code[i] > 'Z' {
			return false
		}
	}
	return true
}

func resolveJournalLineFX(baseCurrency, rawCurrency string, rawExchangeRate decimal.Decimal) (string, decimal.Decimal, error) {
	baseCurrency = normalizeJournalLineCurrency(baseCurrency)
	if baseCurrency == "" {
		return "", decimal.Zero, fmt.Errorf("base currency is not configured")
	}
	currency := normalizeJournalLineCurrency(rawCurrency)
	if currency == "" {
		currency = baseCurrency
	}
	if !isValidJournalCurrencyCode(currency) {
		return "", decimal.Zero, fmt.Errorf("%w: currency %q must be a 3-letter ISO code", ErrInvalidInput, currency)
	}
	if rawExchangeRate.LessThan(decimal.Zero) {
		return "", decimal.Zero, fmt.Errorf("%w: exchange_rate must be positive", ErrInvalidInput)
	}
	if currency == baseCurrency {
		if rawExchangeRate.IsZero() {
			return currency, decimal.NewFromInt(1), nil
		}
		if !rawExchangeRate.Equal(decimal.NewFromInt(1)) {
			return "", decimal.Zero, fmt.Errorf("%w: exchange_rate must be 1 for base currency %s", ErrInvalidInput, baseCurrency)
		}
		return currency, decimal.NewFromInt(1), nil
	}
	if rawExchangeRate.IsZero() {
		return "", decimal.Zero, fmt.Errorf("%w: exchange_rate is required and must be positive for foreign currency %s", ErrInvalidInput, currency)
	}
	return currency, rawExchangeRate, nil
}

func validateJournalEntryTemplate(template *JournalEntryTemplate) error {
	if err := validateJournalEntryTemplateSchedule(template); err != nil {
		return err
	}
	entry := &JournalEntry{Lines: make([]JournalEntryLine, 0, len(template.Lines))}
	for _, templateLine := range template.Lines {
		if strings.TrimSpace(templateLine.AccountID) == "" {
			return fmt.Errorf("%w: line account_id is required", ErrInvalidInput)
		}
		entry.Lines = append(entry.Lines, JournalEntryLine{
			AccountID:    templateLine.AccountID,
			Description:  templateLine.Description,
			DebitAmount:  templateLine.DebitAmount,
			CreditAmount: templateLine.CreditAmount,
			Currency:     templateLine.Currency,
			ExchangeRate: templateLine.ExchangeRate,
			BaseDebit:    templateLine.DebitAmount.Mul(templateLine.ExchangeRate).Round(2),
			BaseCredit:   templateLine.CreditAmount.Mul(templateLine.ExchangeRate).Round(2),
		})
	}
	return entry.Validate()
}

func validateJournalEntryTemplateSchedule(template *JournalEntryTemplate) error {
	if template.Frequency == "" {
		return nil
	}
	if !isValidJournalEntryTemplateFrequency(template.Frequency) {
		return fmt.Errorf("%w: invalid journal entry template frequency", ErrInvalidInput)
	}
	if template.StartDate == nil {
		return fmt.Errorf("%w: start_date is required for recurring journal entry templates", ErrInvalidInput)
	}
	if template.EndDate != nil && template.EndDate.Before(*template.StartDate) {
		return fmt.Errorf("%w: end_date cannot be before start_date", ErrInvalidInput)
	}
	if template.NextGenerationDate == nil {
		return fmt.Errorf("%w: next_generation_date is required for recurring journal entry templates", ErrInvalidInput)
	}
	if template.NextGenerationDate.Before(*template.StartDate) {
		return fmt.Errorf("%w: next_generation_date cannot be before start_date", ErrInvalidInput)
	}
	return nil
}

func normalizeJournalEntryTemplateSchedule(template *JournalEntryTemplate) {
	template.StartDate = cloneTemplateDate(template.StartDate)
	template.EndDate = cloneTemplateDate(template.EndDate)
	template.NextGenerationDate = cloneTemplateDate(template.NextGenerationDate)
	if template.Frequency != "" && template.NextGenerationDate == nil && template.StartDate != nil {
		next := *template.StartDate
		template.NextGenerationDate = &next
	}
}

func recurringTemplateEntryDate(template *JournalEntryTemplate, requested *time.Time) (time.Time, error) {
	if !template.IsRecurring() {
		return time.Time{}, errors.New("journal entry template is not recurring")
	}
	var entryDate time.Time
	if requested != nil {
		// Explicit dates may skip forward but never rewind or repeat an occurrence already generated.
		if template.NextGenerationDate != nil && normalizeJournalTemplateDate(*requested).Before(normalizeJournalTemplateDate(*template.NextGenerationDate)) {
			return time.Time{}, fmt.Errorf("%w: recurring template date %s is before next occurrence %s", ErrStateConflict, requested.Format("2006-01-02"), template.NextGenerationDate.Format("2006-01-02"))
		}
		entryDate = *requested
	} else if template.NextGenerationDate != nil {
		entryDate = *template.NextGenerationDate
	} else if template.StartDate != nil {
		entryDate = *template.StartDate
	} else {
		return time.Time{}, errors.New("recurring journal entry template has no next generation date")
	}
	entryDate = normalizeJournalTemplateDate(entryDate)
	if template.EndDate != nil && entryDate.After(*template.EndDate) {
		return time.Time{}, fmt.Errorf("recurring journal entry template ended on %s", template.EndDate.Format("2006-01-02"))
	}
	return entryDate, nil
}

func cloneTemplateDate(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	normalized := normalizeJournalTemplateDate(*value)
	return &normalized
}

func normalizeJournalTemplateDate(value time.Time) time.Time {
	utc := value.UTC()
	return time.Date(utc.Year(), utc.Month(), utc.Day(), 0, 0, 0, 0, time.UTC)
}

// PostJournalEntry posts a draft journal entry
func (s *Service) PostJournalEntry(ctx context.Context, schemaName, tenantID, entryID, userID, reason string) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return fmt.Errorf("%w: post reason is required", ErrInvalidInput)
	}

	// Get the entry to verify it exists and is in draft status
	entry, err := s.repo.GetJournalEntryByID(ctx, schemaName, tenantID, userID, entryID)
	if err != nil {
		return err
	}

	if entry.Status != StatusDraft {
		return fmt.Errorf("%w: only draft entries can be posted, current status: %s", ErrStateConflict, entry.Status)
	}

	// Validate the entry still balances
	if err := entry.Validate(); err != nil {
		return fmt.Errorf("%w: entry validation failed: %w", ErrInvalidInput, err)
	}

	return s.repo.UpdateJournalEntryStatus(ctx, schemaName, tenantID, entryID, StatusPosted, userID, reason)
}

// VoidJournalEntry voids a posted journal entry by creating a reversing entry.
func (s *Service) VoidJournalEntry(ctx context.Context, schemaName, tenantID, entryID, userID, reason string) (*JournalEntry, error) {
	return s.VoidJournalEntryAt(ctx, schemaName, tenantID, entryID, userID, reason, time.Now())
}

// VoidJournalEntryAt voids a posted entry using the supplied reversal date.
func (s *Service) VoidJournalEntryAt(ctx context.Context, schemaName, tenantID, entryID, userID, reason string, entryDate time.Time) (*JournalEntry, error) {
	original, err := s.repo.GetJournalEntryByID(ctx, schemaName, tenantID, userID, entryID)
	if err != nil {
		return nil, err
	}

	return s.voidPostedJournalEntry(ctx, schemaName, tenantID, original, userID, reason, sourceTypeVoid, entryDate, fmt.Sprintf("Reversal of %s: %s", original.EntryNumber, reason))
}

func (s *Service) voidPostedJournalEntry(ctx context.Context, schemaName, tenantID string, original *JournalEntry, userID, reason, sourceType string, entryDate time.Time, description string) (*JournalEntry, error) {
	if original.Status != StatusPosted {
		return nil, fmt.Errorf("%w: only posted entries can be voided, current status: %s", ErrStateConflict, original.Status)
	}
	// Visibility of a reversal is inherited from its source one level deep, so reversal chains are refused.
	if original.SourceType == sourceTypeVoid {
		return nil, fmt.Errorf("%w: a reversal cannot be voided; record a new entry instead", ErrStateConflict)
	}

	// Create reversing entry
	now := time.Now()
	sourceID := original.ID
	reversal := &JournalEntry{
		ID:          uuid.New().String(),
		TenantID:    tenantID,
		EntryDate:   entryDate,
		Description: description,
		Reference:   original.EntryNumber,
		SourceType:  sourceType,
		SourceID:    &sourceID,
		Status:      StatusPosted,
		PostedAt:    &now,
		PostedBy:    &userID,
		CreatedAt:   now,
		CreatedBy:   userID,
	}

	// Reverse debits and credits
	for _, line := range original.Lines {
		reversal.Lines = append(reversal.Lines, JournalEntryLine{
			ID:             uuid.New().String(),
			AccountID:      line.AccountID,
			Description:    "Reversal",
			DebitAmount:    line.CreditAmount, // Swap
			CreditAmount:   line.DebitAmount,  // Swap
			Currency:       line.Currency,
			ExchangeRate:   line.ExchangeRate,
			BaseDebit:      line.BaseCredit,
			BaseCredit:     line.BaseDebit,
			TaxRate:        line.TaxRate,
			IsTaxInclusive: line.IsTaxInclusive,
			TaxCodeID:      line.TaxCodeID,
		})
	}

	// Void the entry and create reversal via repository
	if err := s.repo.VoidJournalEntry(ctx, schemaName, tenantID, original.ID, userID, reason, reversal); err != nil {
		return nil, err
	}

	return reversal, nil
}

// GetAccountBalance retrieves the balance of an account as of a date
func (s *Service) GetAccountBalance(ctx context.Context, schemaName, tenantID, userID, accountID string, asOfDate time.Time) (decimal.Decimal, error) {
	return s.repo.GetAccountBalance(ctx, schemaName, tenantID, userID, accountID, asOfDate)
}

// GetTrialBalance retrieves all account balances as of a date
func (s *Service) GetTrialBalance(ctx context.Context, schemaName, tenantID, userID string, asOfDate time.Time) (*TrialBalance, error) {
	balances, err := s.repo.GetTrialBalance(ctx, schemaName, tenantID, userID, asOfDate)
	if err != nil {
		return nil, err
	}

	tb := &TrialBalance{
		TenantID:    tenantID,
		AsOfDate:    asOfDate,
		GeneratedAt: time.Now(),
		Accounts:    balances,
	}

	for _, b := range balances {
		tb.TotalDebits = tb.TotalDebits.Add(b.DebitBalance)
		tb.TotalCredits = tb.TotalCredits.Add(b.CreditBalance)
	}
	tb.IsBalanced = tb.TotalDebits.Equal(tb.TotalCredits)

	return tb, nil
}

// TrialBalance represents a trial balance report
type TrialBalance struct {
	TenantID     string           `json:"tenant_id"`
	AsOfDate     time.Time        `json:"as_of_date"`
	GeneratedAt  time.Time        `json:"generated_at"`
	Accounts     []AccountBalance `json:"accounts"`
	TotalDebits  decimal.Decimal  `json:"total_debits"`
	TotalCredits decimal.Decimal  `json:"total_credits"`
	IsBalanced   bool             `json:"is_balanced"`
}

// GetBalanceSheet generates a balance sheet as of a specific date
func (s *Service) GetBalanceSheet(ctx context.Context, schemaName, tenantID, userID string, asOfDate time.Time) (*BalanceSheet, error) {
	// Get all account balances as of the date
	balances, err := s.repo.GetTrialBalance(ctx, schemaName, tenantID, userID, asOfDate)
	if err != nil {
		return nil, err
	}

	bs := &BalanceSheet{
		TenantID:    tenantID,
		AsOfDate:    asOfDate,
		GeneratedAt: time.Now(),
	}

	// Categorize accounts by type
	for _, b := range balances {
		switch b.AccountType {
		case AccountTypeAsset:
			bs.Assets = append(bs.Assets, b)
			bs.TotalAssets = bs.TotalAssets.Add(b.NetBalance)
		case AccountTypeLiability:
			bs.Liabilities = append(bs.Liabilities, b)
			bs.TotalLiabilities = bs.TotalLiabilities.Add(b.NetBalance)
		case AccountTypeEquity:
			bs.Equity = append(bs.Equity, b)
			bs.TotalEquity = bs.TotalEquity.Add(b.NetBalance)
		case AccountTypeRevenue:
			// Revenue contributes to retained earnings (credit balance = positive)
			bs.RetainedEarnings = bs.RetainedEarnings.Add(b.NetBalance)
		case AccountTypeExpense:
			// Expenses reduce retained earnings (debit balance = positive, so subtract)
			bs.RetainedEarnings = bs.RetainedEarnings.Sub(b.NetBalance)
		}
	}

	// Add retained earnings to total equity
	bs.TotalEquity = bs.TotalEquity.Add(bs.RetainedEarnings)

	// Check if the balance sheet balances: Assets = Liabilities + Equity
	bs.IsBalanced = bs.TotalAssets.Equal(bs.TotalLiabilities.Add(bs.TotalEquity))

	return bs, nil
}

// GetIncomeStatement generates an income statement for a period
func (s *Service) GetIncomeStatement(ctx context.Context, schemaName, tenantID, userID string, startDate, endDate time.Time) (*IncomeStatement, error) {
	// Get balances for the period (revenue and expenses)
	balances, err := s.repo.GetPeriodBalances(ctx, schemaName, tenantID, userID, startDate, endDate)
	if err != nil {
		return nil, err
	}

	is := &IncomeStatement{
		TenantID:    tenantID,
		StartDate:   startDate,
		EndDate:     endDate,
		GeneratedAt: time.Now(),
	}

	// Categorize accounts by type
	for _, b := range balances {
		switch b.AccountType {
		case AccountTypeRevenue:
			is.Revenue = append(is.Revenue, b)
			// Revenue NetBalance is already credit-normal (positive when credited); keep the sign.
			is.TotalRevenue = is.TotalRevenue.Add(b.NetBalance)
		case AccountTypeExpense:
			is.Expenses = append(is.Expenses, b)
			// Expenses have debit balance, so NetBalance is positive
			is.TotalExpenses = is.TotalExpenses.Add(b.NetBalance)
		}
	}

	// Net Income = Revenue - Expenses
	is.NetIncome = is.TotalRevenue.Sub(is.TotalExpenses)

	return is, nil
}
