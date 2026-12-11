package accounting

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// GORMRepository implements RepositoryInterface using GORM
type GORMRepository struct {
	db *gorm.DB
}

// NewGORMRepository creates a new GORM accounting repository
func NewGORMRepository(db *gorm.DB) *GORMRepository {
	return &GORMRepository{db: db}
}

// LockBaseCurrency reads finance_settings.default_currency under the settings share lock.
func (r *GORMRepository) LockBaseCurrency(ctx context.Context, schemaName, tenantID string) (string, error) {
	if r.db == nil {
		return "", fmt.Errorf("accounting repository database is not configured")
	}
	st, err := shareSettings(database.Session(ctx, r.db), schemaName, tenantID)
	if err != nil {
		return "", err
	}
	return st.DefaultCurrency, nil
}

// LockActiveAccounts rejects missing or inactive accounts and holds FOR SHARE on the rest.
func (r *GORMRepository) LockActiveAccounts(ctx context.Context, schemaName, tenantID string, accountIDs []string) error {
	if r.db == nil {
		return fmt.Errorf("accounting repository database is not configured")
	}
	return requireActiveAccounts(database.Session(ctx, r.db), schemaName, tenantID, accountIDs)
}

func (r *GORMRepository) tenantTable(ctx context.Context, schemaName, tableName string) (*gorm.DB, error) {
	if r.db == nil {
		return nil, fmt.Errorf("accounting repository database is not configured")
	}
	return database.TenantTable(database.Session(ctx, r.db), schemaName, tableName)
}

func (r *GORMRepository) tenantTableAlias(ctx context.Context, schemaName, tableName, alias string) (*gorm.DB, error) {
	if r.db == nil {
		return nil, fmt.Errorf("accounting repository database is not configured")
	}
	qualifiedTable, err := database.QualifiedTable(schemaName, tableName)
	if err != nil {
		return nil, err
	}
	quotedAlias, err := database.QuoteIdentifier(alias)
	if err != nil {
		return nil, err
	}
	return database.Session(ctx, r.db).Table(qualifiedTable + " AS " + quotedAlias), nil
}

func qualifiedTableAfterSchemaValidated(schemaName, tableName string) string {
	qualifiedTable, _ := database.QualifiedTable(schemaName, tableName)
	return qualifiedTable
}

func tenantTableAfterSchemaValidated(db *gorm.DB, schemaName, tableName string) *gorm.DB {
	return db.Session(&gorm.Session{NewDB: true}).Table(qualifiedTableAfterSchemaValidated(schemaName, tableName))
}

func tenantTableAliasAfterSchemaValidated(db *gorm.DB, schemaName, tableName, alias string) *gorm.DB {
	quotedAlias, _ := database.QuoteIdentifier(alias)
	return db.Session(&gorm.Session{NewDB: true}).Table(qualifiedTableAfterSchemaValidated(schemaName, tableName) + " AS " + quotedAlias)
}

// GetAccountByID retrieves an account by ID
func (r *GORMRepository) GetAccountByID(ctx context.Context, schemaName, tenantID, accountID string) (*Account, error) {
	db, err := r.tenantTable(ctx, schemaName, "accounts")
	if err != nil {
		return nil, err
	}

	var account AccountRow
	err = db.Where("id = ? AND tenant_id = ?", accountID, tenantID).First(&account).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("%w: account %s", ErrNotFound, accountID)
	}
	if err != nil {
		return nil, fmt.Errorf("get account: %w", err)
	}

	return rowToAccount(&account), nil
}

// ListAccounts retrieves all accounts for a tenant
func (r *GORMRepository) ListAccounts(ctx context.Context, schemaName, tenantID string, activeOnly bool) ([]Account, error) {
	db, err := r.tenantTable(ctx, schemaName, "accounts")
	if err != nil {
		return nil, err
	}

	query := db.Where("tenant_id = ?", tenantID)
	if activeOnly {
		query = query.Where("is_active = ?", true)
	}
	query = query.Order("code")

	var modelAccounts []AccountRow
	if err := query.Find(&modelAccounts).Error; err != nil {
		return nil, fmt.Errorf("list accounts: %w", err)
	}

	accounts := make([]Account, len(modelAccounts))
	for i := range modelAccounts {
		accounts[i] = *rowToAccount(&modelAccounts[i])
	}
	return accounts, nil
}

// CreateAccount creates a new account
func (r *GORMRepository) CreateAccount(ctx context.Context, schemaName string, a *Account) error {
	db, err := r.tenantTable(ctx, schemaName, "accounts")
	if err != nil {
		return err
	}

	if a.ID == "" {
		a.ID = uuid.New().String()
	}
	if a.CreatedAt.IsZero() {
		a.CreatedAt = time.Now()
	}

	account := accountToRow(a)
	if err := db.Select("*").Create(account).Error; err != nil {
		return fmt.Errorf("create account: %w", err)
	}
	return nil
}

// UpdateAccount updates an existing tenant account.
func (r *GORMRepository) UpdateAccount(ctx context.Context, schemaName string, a *Account) error {
	db, err := r.tenantTable(ctx, schemaName, "accounts")
	if err != nil {
		return err
	}

	updates := map[string]interface{}{
		"code":         a.Code,
		"name":         a.Name,
		"account_type": a.AccountType,
		"parent_id":    a.ParentID,
		"description":  a.Description,
	}
	result := db.Where("id = ? AND tenant_id = ?", a.ID, a.TenantID).Updates(updates)
	if result.Error != nil {
		return fmt.Errorf("update account: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("account not found: %s", a.ID)
	}
	return nil
}

// SetAccountActive writes only is_active, so a stale edit cannot undo a deactivation.
func (r *GORMRepository) SetAccountActive(ctx context.Context, schemaName, tenantID, accountID string, active bool) error {
	db, err := r.tenantTable(ctx, schemaName, "accounts")
	if err != nil {
		return err
	}
	result := db.Where("id = ? AND tenant_id = ?", accountID, tenantID).Update("is_active", active)
	if result.Error != nil {
		return fmt.Errorf("set account active: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("%w: account %s", ErrNotFound, accountID)
	}
	return nil
}

// GetJournalEntryByID retrieves a journal entry with its lines
func (r *GORMRepository) GetJournalEntryByID(ctx context.Context, schemaName, tenantID, userID, entryID string) (*JournalEntry, error) {
	db, err := r.tenantTable(ctx, schemaName, "journal_entries")
	if err != nil {
		return nil, err
	}
	scope, err := r.scopeFor(ctx, schemaName, tenantID, userID)
	if err != nil {
		return nil, err
	}

	var entry JournalEntryRow
	err = scope.entries(db).Where("id = ? AND tenant_id = ?", entryID, tenantID).First(&entry).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("%w: journal entry %s", ErrNotFound, entryID)
	}
	if err != nil {
		return nil, fmt.Errorf("get journal entry: %w", err)
	}

	// Load lines
	linesDB := tenantTableAfterSchemaValidated(db, schemaName, "journal_entry_lines")
	var lines []JournalEntryLineRow
	if err := linesDB.Where("journal_entry_id = ? AND tenant_id = ?", entryID, tenantID).
		Order("id").
		Find(&lines).Error; err != nil {
		return nil, fmt.Errorf("get journal entry lines: %w", err)
	}

	je := rowToJournalEntry(&entry)
	je.Lines = make([]JournalEntryLine, len(lines))
	for i := range lines {
		je.Lines[i] = *rowToJournalEntryLine(&lines[i])
	}

	return je, nil
}

// ListJournalEntries retrieves the most recent journal entries with their lines.
func (r *GORMRepository) ListJournalEntries(ctx context.Context, schemaName, tenantID, userID string, limit int) ([]JournalEntry, error) {
	if limit <= 0 {
		limit = 50
	}

	entriesDB, err := r.tenantTable(ctx, schemaName, "journal_entries")
	if err != nil {
		return nil, err
	}

	scope, err := r.scopeFor(ctx, schemaName, tenantID, userID)
	if err != nil {
		return nil, err
	}
	var entryModels []JournalEntryRow
	if err := scope.entries(entriesDB).
		Where("tenant_id = ?", tenantID).
		Order("entry_date DESC, created_at DESC").
		Limit(limit).
		Find(&entryModels).Error; err != nil {
		return nil, fmt.Errorf("list journal entries: %w", err)
	}

	entries := make([]JournalEntry, 0, len(entryModels))
	entryIDs := make([]string, 0, len(entryModels))
	entryIndex := make(map[string]int, len(entryModels))
	for i := range entryModels {
		entry := rowToJournalEntry(&entryModels[i])
		entryIndex[entry.ID] = len(entries)
		entryIDs = append(entryIDs, entry.ID)
		entries = append(entries, *entry)
	}
	if len(entryIDs) == 0 {
		return entries, nil
	}

	linesDB := tenantTableAfterSchemaValidated(entriesDB, schemaName, "journal_entry_lines")
	var lineModels []JournalEntryLineRow
	if err := linesDB.
		Where("tenant_id = ? AND journal_entry_id IN ?", tenantID, entryIDs).
		Order("journal_entry_id ASC, id ASC").
		Find(&lineModels).Error; err != nil {
		return nil, fmt.Errorf("list journal entry lines: %w", err)
	}

	for _, lineModel := range lineModels {
		idx, ok := entryIndex[lineModel.JournalEntryID]
		if !ok {
			continue
		}
		entries[idx].Lines = append(entries[idx].Lines, *rowToJournalEntryLine(&lineModel))
	}
	return entries, nil
}

// GetGeneralLedger retrieves posted journal entries in a date range, optionally filtered to one account.
func (r *GORMRepository) GetGeneralLedger(ctx context.Context, schemaName, tenantID, userID string, startDate, endDate time.Time, accountID string) ([]JournalEntry, error) {
	return r.generalLedger(ctx, schemaName, tenantID, userID, startDate, endDate, accountID, 0, 0)
}

var ErrReportSize = errors.New("report is too large; narrow the date range or filter to one account")

// GetGeneralLedgerForExport bounds the formatted General Ledger without changing the structured API.
func (r *GORMRepository) GetGeneralLedgerForExport(ctx context.Context, schemaName, tenantID, userID string, startDate, endDate time.Time, accountID string, maxLines, maxDescriptionBytes int) ([]JournalEntry, error) {
	return r.generalLedger(ctx, schemaName, tenantID, userID, startDate, endDate, accountID, maxLines, maxDescriptionBytes)
}

func (r *GORMRepository) generalLedger(ctx context.Context, schemaName, tenantID, userID string, startDate, endDate time.Time, accountID string, maxLines, maxDescriptionBytes int) ([]JournalEntry, error) {
	entriesDB, err := r.tenantTable(ctx, schemaName, "journal_entries")
	if err != nil {
		return nil, err
	}
	scope, err := r.scopeFor(ctx, schemaName, tenantID, userID)
	if err != nil {
		return nil, err
	}

	inRange := func() *gorm.DB {
		q := entriesDB.Session(&gorm.Session{}).
			Where("tenant_id = ? AND entry_date >= ? AND entry_date <= ? AND status IN ?",
				tenantID, startDate, endDate, LedgerJournalStatuses)
		if accountID != "" {
			// Filter: only entries that have a line touching this account.
			linesTable := qualifiedTableAfterSchemaValidated(schemaName, "journal_entry_lines")
			q = q.Where("EXISTS (SELECT 1 FROM "+linesTable+" jelf WHERE jelf.journal_entry_id = journal_entries.id AND jelf.tenant_id = journal_entries.tenant_id AND jelf.account_id = ?)", accountID)
		}
		return q
	}
	// Refuse, like the trial balance, rather than return a ledger missing restricted entries.
	var restricted int64
	if err := inRange().
		Where("COALESCE(journal_entries.source_type, '') NOT IN ? OR "+scope.hiddenSQL("journal_entries"), ledgerOwnedSources, scope.matters).
		Count(&restricted).Error; err != nil {
		return nil, fmt.Errorf("check general ledger access: %w", err)
	}
	if restricted > 0 {
		return nil, ErrReportAccess
	}

	query := scope.entries(inRange()).Order("entry_date ASC, created_at ASC")
	if maxLines > 0 {
		lines := qualifiedTableAfterSchemaValidated(schemaName, "journal_entry_lines")
		entries := qualifiedTableAfterSchemaValidated(schemaName, "journal_entries")
		var size struct{ LineCount, DescriptionBytes int }
		// Stop counting after one extra line. Check descriptions before loading the ledger models.
		err := r.db.WithContext(ctx).Raw(`
SELECT COUNT(*) AS line_count, COALESCE(SUM(description_bytes), 0) AS description_bytes
FROM (
  SELECT COALESCE(octet_length(l.description), 0) +
    CASE WHEN COALESCE(l.description, '') = '' THEN COALESCE(octet_length(e.description), 0) ELSE 0 END AS description_bytes
  FROM `+lines+` l
  JOIN `+entries+` e ON e.id = l.journal_entry_id AND e.tenant_id = l.tenant_id
  WHERE l.tenant_id = ? AND l.journal_entry_id IN (?)
  LIMIT ?
) bounded_lines`, tenantID, inRange().Select("journal_entries.id"), maxLines+1).Scan(&size).Error
		if err != nil {
			return nil, fmt.Errorf("check formatted general ledger size: %w", err)
		}
		if size.LineCount > maxLines || size.DescriptionBytes > maxDescriptionBytes {
			return nil, ErrReportSize
		}
		query = query.Limit(maxLines + 1)
	}
	var entryModels []JournalEntryRow
	if err := query.Find(&entryModels).Error; err != nil {
		return nil, fmt.Errorf("get general ledger: %w", err)
	}
	if len(entryModels) == 0 {
		return nil, nil
	}

	entries := make([]JournalEntry, len(entryModels))
	entryIDs := make([]string, len(entryModels))
	entryIndex := make(map[string]int, len(entryModels))
	for i := range entryModels {
		entries[i] = *rowToJournalEntry(&entryModels[i])
		entryIDs[i] = entries[i].ID
		entryIndex[entries[i].ID] = i
	}

	linesDB := tenantTableAfterSchemaValidated(entriesDB, schemaName, "journal_entry_lines")
	lineQuery := linesDB.Where("tenant_id = ? AND journal_entry_id IN ?", tenantID, entryIDs).
		Order("journal_entry_id ASC, id ASC")
	if maxLines > 0 {
		if len(entryModels) > maxLines {
			return nil, ErrReportSize
		}
		lineQuery = lineQuery.Limit(maxLines + 1)
	}
	var lineModels []JournalEntryLineRow
	if err := lineQuery.Find(&lineModels).Error; err != nil {
		return nil, fmt.Errorf("get general ledger lines: %w", err)
	}
	if maxLines > 0 && len(lineModels) > maxLines {
		return nil, ErrReportSize
	}
	for _, lm := range lineModels {
		if idx, ok := entryIndex[lm.JournalEntryID]; ok {
			entries[idx].Lines = append(entries[idx].Lines, *rowToJournalEntryLine(&lm))
		}
	}
	return entries, nil
}

// CreateJournalEntryTemplate creates a reusable balanced journal entry template.
func (r *GORMRepository) CreateJournalEntryTemplate(ctx context.Context, schemaName string, template *JournalEntryTemplate) error {
	if r.db == nil {
		return fmt.Errorf("accounting repository database is not configured")
	}

	return database.Session(ctx, r.db).Transaction(func(tx *gorm.DB) error {
		templatesDB, err := database.TenantTable(tx, schemaName, "journal_entry_templates")
		if err != nil {
			return err
		}
		linesDB := tenantTableAfterSchemaValidated(tx, schemaName, "journal_entry_template_lines")

		if template.ID == "" {
			template.ID = uuid.New().String()
		}
		if template.CreatedAt.IsZero() {
			template.CreatedAt = time.Now()
		}
		if template.UpdatedAt.IsZero() {
			template.UpdatedAt = template.CreatedAt
		}

		if err := templatesDB.Select("*").Create(journalEntryTemplateToRow(template)).Error; err != nil {
			return fmt.Errorf("insert journal entry template: %w", err)
		}

		for i := range template.Lines {
			line := &template.Lines[i]
			if line.ID == "" {
				line.ID = uuid.New().String()
			}
			line.TemplateID = template.ID
			if line.LineNumber == 0 {
				line.LineNumber = i + 1
			}

			if err := linesDB.Select("*").Create(journalEntryTemplateLineToRow(line)).Error; err != nil {
				return fmt.Errorf("insert journal entry template line: %w", err)
			}
		}
		template.LineCount = len(template.Lines)

		return nil
	})
}

// ListJournalEntryTemplates lists reusable journal entry templates for a tenant.
func (r *GORMRepository) ListJournalEntryTemplates(ctx context.Context, schemaName, tenantID string, activeOnly bool) ([]JournalEntryTemplate, error) {
	templatesDB, err := r.tenantTable(ctx, schemaName, "journal_entry_templates")
	if err != nil {
		return nil, err
	}

	query := templatesDB.Where("tenant_id = ?", tenantID)
	if activeOnly {
		query = query.Where("is_active = ?", true)
	}

	var templateModels []JournalEntryTemplateRow
	if err := query.Order("name").Find(&templateModels).Error; err != nil {
		return nil, fmt.Errorf("list journal entry templates: %w", err)
	}

	templateIDs := make([]string, 0, len(templateModels))
	for _, templateModel := range templateModels {
		templateIDs = append(templateIDs, templateModel.ID)
	}
	lineCounts, err := r.countJournalEntryTemplateLines(ctx, schemaName, templateIDs)
	if err != nil {
		return nil, err
	}

	templates := make([]JournalEntryTemplate, len(templateModels))
	for i := range templateModels {
		template := rowToJournalEntryTemplate(&templateModels[i])
		template.LineCount = lineCounts[template.ID]
		templates[i] = *template
	}
	return templates, nil
}

// GetJournalEntryTemplateByID retrieves a reusable journal entry template with lines.
func (r *GORMRepository) GetJournalEntryTemplateByID(ctx context.Context, schemaName, tenantID, templateID string) (*JournalEntryTemplate, error) {
	templatesDB, err := r.tenantTable(ctx, schemaName, "journal_entry_templates")
	if err != nil {
		return nil, err
	}

	var templateModel JournalEntryTemplateRow
	err = templatesDB.Where("id = ? AND tenant_id = ?", templateID, tenantID).First(&templateModel).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("journal entry template not found: %s", templateID)
	}
	if err != nil {
		return nil, fmt.Errorf("get journal entry template: %w", err)
	}

	linesDB := tenantTableAfterSchemaValidated(templatesDB, schemaName, "journal_entry_template_lines")
	var lineModels []JournalEntryTemplateLineRow
	if err := linesDB.Where("template_id = ?", templateID).Order("line_number").Find(&lineModels).Error; err != nil {
		return nil, fmt.Errorf("get journal entry template lines: %w", err)
	}

	template := rowToJournalEntryTemplate(&templateModel)
	template.Lines = make([]JournalEntryTemplateLine, len(lineModels))
	for i := range lineModels {
		template.Lines[i] = *rowToJournalEntryTemplateLine(&lineModels[i])
	}
	template.LineCount = len(template.Lines)

	return template, nil
}

// GetDueJournalEntryTemplateIDs returns active recurring templates due by a date.
func (r *GORMRepository) GetDueJournalEntryTemplateIDs(ctx context.Context, schemaName, tenantID string, asOfDate time.Time) ([]string, error) {
	templatesDB, err := r.tenantTable(ctx, schemaName, "journal_entry_templates")
	if err != nil {
		return nil, err
	}

	var ids []string
	if err := templatesDB.
		Where("tenant_id = ? AND is_active = ?", tenantID, true).
		Where("COALESCE(frequency, '') <> ''").
		Where("next_generation_date IS NOT NULL").
		Where("next_generation_date <= ?", asOfDate).
		Where("(end_date IS NULL OR next_generation_date <= end_date)").
		Order("next_generation_date").
		Order("name").
		Pluck("id", &ids).Error; err != nil {
		return nil, fmt.Errorf("list due journal entry templates: %w", err)
	}
	return ids, nil
}

// InTransaction runs fn in one transaction; repository calls made with fn's context join it.
func (r *GORMRepository) InTransaction(ctx context.Context, fn func(context.Context) error) error {
	if r.db == nil {
		return fmt.Errorf("accounting repository database is not configured")
	}
	return database.InTransaction(ctx, r.db, fn)
}

// LockJournalEntryTemplate takes the template's row lock for the caller's transaction.
func (r *GORMRepository) LockJournalEntryTemplate(ctx context.Context, schemaName, tenantID, templateID string) error {
	templatesDB, err := r.tenantTable(ctx, schemaName, "journal_entry_templates")
	if err != nil {
		return err
	}
	var ids []string
	if err := templatesDB.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ? AND tenant_id = ?", templateID, tenantID).Pluck("id", &ids).Error; err != nil {
		return fmt.Errorf("lock journal entry template: %w", err)
	}
	if len(ids) == 0 {
		return fmt.Errorf("journal entry template not found: %s", templateID)
	}
	return nil
}

// UpdateJournalEntryTemplateAfterGeneration advances recurring template schedule metadata.
func (r *GORMRepository) UpdateJournalEntryTemplateAfterGeneration(ctx context.Context, schemaName, tenantID, templateID string, nextDate time.Time, generatedAt time.Time) error {
	templatesDB, err := r.tenantTable(ctx, schemaName, "journal_entry_templates")
	if err != nil {
		return err
	}

	result := templatesDB.Where("id = ? AND tenant_id = ?", templateID, tenantID).Updates(map[string]interface{}{
		"next_generation_date": nextDate,
		"last_generated_at":    generatedAt,
		"generated_count":      gorm.Expr("COALESCE(generated_count, 0) + 1"),
		"updated_at":           generatedAt,
	})
	if result.Error != nil {
		return fmt.Errorf("update journal entry template after generation: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("journal entry template not found: %s", templateID)
	}
	return nil
}

func (r *GORMRepository) countJournalEntryTemplateLines(ctx context.Context, schemaName string, templateIDs []string) (map[string]int, error) {
	counts := make(map[string]int, len(templateIDs))
	if len(templateIDs) == 0 {
		return counts, nil
	}

	linesDB, err := r.tenantTable(ctx, schemaName, "journal_entry_template_lines")
	if err != nil {
		return nil, err
	}

	var rows []struct {
		TemplateID string
		LineCount  int
	}
	if err := linesDB.
		Select("template_id, COUNT(*) AS line_count").
		Where("template_id IN ?", templateIDs).
		Group("template_id").
		Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("count journal entry template lines: %w", err)
	}

	for _, row := range rows {
		counts[row.TemplateID] = row.LineCount
	}
	return counts, nil
}

// CreateJournalEntry creates a new journal entry with lines
func (r *GORMRepository) CreateJournalEntry(ctx context.Context, schemaName string, je *JournalEntry) error {
	db, err := r.tenantTable(ctx, schemaName, "journal_entries")
	if err != nil {
		return err
	}

	return db.Transaction(func(tx *gorm.DB) error {
		return r.CreateJournalEntryTx(ctx, tx, schemaName, je)
	})
}

// CreateJournalEntryTx creates a new journal entry within an existing GORM transaction.
func (r *GORMRepository) CreateJournalEntryTx(ctx context.Context, tx *gorm.DB, schemaName string, je *JournalEntry) error {
	txWithCtx := tx
	if txWithCtx != nil {
		txWithCtx = txWithCtx.WithContext(ctx)
	}
	entriesDB, err := database.TenantTable(txWithCtx, schemaName, "journal_entries")
	if err != nil {
		return err
	}
	linesDB := tenantTableAfterSchemaValidated(txWithCtx, schemaName, "journal_entry_lines")

	if je.ID == "" {
		je.ID = uuid.New().String()
	}
	if je.CreatedAt.IsZero() {
		je.CreatedAt = time.Now()
	}

	// Acquire a per-tenant transactional advisory lock so concurrent creators cannot
	// read the same MAX sequence number before INSERT completes.
	lockKey := schemaName + ":je_number:" + je.TenantID
	if err := txWithCtx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", lockKey).Error; err != nil {
		return fmt.Errorf("acquire journal entry number lock: %w", err)
	}
	je.EntryDate = CalendarDay(je.EntryDate) // persist exactly the day the period check saw
	if err := lockPeriod(txWithCtx, schemaName, je.TenantID, je.EntryDate); err != nil {
		return err
	}

	// Generate the next sequence from any trailing digits in existing entry numbers.
	var seq int
	err = entriesDB.
		Select(`
			COALESCE(MAX(
			CASE
				WHEN entry_number ~ '[0-9]+$' THEN CAST(SUBSTRING(entry_number FROM '([0-9]+)$') AS INTEGER)
				ELSE 0
			END
		), 0) + 1
		`).
		Where("tenant_id = ?", je.TenantID).
		Scan(&seq).Error
	if err != nil {
		return fmt.Errorf("generate entry number: %w", err)
	}
	je.EntryNumber = fmt.Sprintf("JE-%05d", seq)

	// Insert entry
	entry := journalEntryToRow(je)
	if err := entriesDB.Select("*").Create(entry).Error; err != nil {
		return fmt.Errorf("insert journal entry: %w", err)
	}

	// Insert lines
	for i := range je.Lines {
		line := &je.Lines[i]
		if line.ID == "" {
			line.ID = uuid.New().String()
		}
		line.TenantID = je.TenantID
		line.JournalEntryID = je.ID

		modelLine := journalEntryLineToRow(line)
		if err := linesDB.Select("*").Create(modelLine).Error; err != nil {
			return fmt.Errorf("insert journal entry line: %w", err)
		}
	}

	return nil
}

// UpdateJournalEntryStatus updates the status of a journal entry
func (r *GORMRepository) UpdateJournalEntryStatus(ctx context.Context, schemaName, tenantID, entryID string, status JournalEntryStatus, userID string, reason ...string) error {
	if r.db == nil {
		return fmt.Errorf("accounting repository database is not configured")
	}
	if err := database.ValidateIdentifier(schemaName); err != nil {
		return err
	}

	now := time.Now()
	postReason := ""
	if len(reason) > 0 {
		postReason = strings.TrimSpace(reason[0])
	}

	switch status {
	case StatusPosted:
		return database.Session(ctx, r.db).Transaction(func(tx *gorm.DB) error {
			var draft struct {
				EntryDate        time.Time
				RequiresEvidence bool
			}
			if err := ledgerOwned(tenantTableAfterSchemaValidated(tx, schemaName, "journal_entries")).Clauses(clause.Locking{Strength: "UPDATE"}).
				Select("entry_date", "requires_evidence").
				Where("id = ? AND tenant_id = ? AND status = ?", entryID, tenantID, StatusDraft).
				Take(&draft).Error; err != nil {
				return fmt.Errorf("lock journal entry for post: %w", err)
			}
			if err := lockEntryMatters(ctx, tx, schemaName, tenantID, userID, entryID); err != nil {
				return err
			}
			if err := lockPeriod(tx, schemaName, tenantID, draft.EntryDate); err != nil {
				return err
			}
			var accountIDs []string
			if err := tenantTableAfterSchemaValidated(tx, schemaName, "journal_entry_lines").
				Where("tenant_id = ? AND journal_entry_id = ?", tenantID, entryID).Pluck("account_id", &accountIDs).Error; err != nil {
				return fmt.Errorf("list entry accounts: %w", err)
			}
			if err := requireActiveAccounts(tx, schemaName, tenantID, accountIDs); err != nil {
				return err
			}
			if err := checkEvidence(tx, schemaName, tenantID, entryID, draft.RequiresEvidence); err != nil {
				return err
			}
			result := ledgerOwned(tenantTableAfterSchemaValidated(tx, schemaName, "journal_entries")).Where("id = ? AND tenant_id = ? AND status = ?", entryID, tenantID, StatusDraft).
				Updates(map[string]interface{}{
					"status":      status,
					"posted_at":   now,
					"posted_by":   userID,
					"post_reason": postReason,
				})
			if result.Error != nil {
				return fmt.Errorf("update journal entry status: %w", result.Error)
			}
			if result.RowsAffected == 0 {
				return fmt.Errorf("%w: entry not found or invalid status transition", ErrConcurrencyConflict)
			}
			return nil
		})
	case StatusVoided:
		return fmt.Errorf("use VoidJournalEntry method to void entries")
	default:
		return fmt.Errorf("invalid status transition to: %s", status)
	}
}

// GetAccountBalance retrieves the balance of an account as of a date
func (r *GORMRepository) GetAccountBalance(ctx context.Context, schemaName, tenantID, userID, accountID string, asOfDate time.Time) (decimal.Decimal, error) {
	account, err := r.GetAccountByID(ctx, schemaName, tenantID, accountID)
	if err != nil {
		return decimal.Zero, err
	}
	scope, err := r.scopeFor(ctx, schemaName, tenantID, userID)
	if err != nil {
		return decimal.Zero, err
	}

	linesDB := tenantTableAliasAfterSchemaValidated(database.Session(ctx, r.db), schemaName, "journal_entry_lines", "jel")
	entriesTable := qualifiedTableAfterSchemaValidated(schemaName, "journal_entries")

	var result struct {
		Hidden    bool
		DebitSum  database.Decimal
		CreditSum database.Decimal
	}

	err = linesDB.
		Select("COALESCE(SUM(jel.base_debit), 0) AS debit_sum, COALESCE(SUM(jel.base_credit), 0) AS credit_sum, "+scope.restrictedExpr()+" AS hidden", scope.matters).
		Joins(fmt.Sprintf("JOIN %s AS je ON je.id = jel.journal_entry_id AND je.tenant_id = jel.tenant_id", entriesTable)).
		Where("jel.account_id = ? AND jel.tenant_id = ?", accountID, tenantID).
		Where("je.entry_date <= ? AND je.status IN ?", asOfDate, LedgerJournalStatuses).
		Scan(&result).Error
	if err != nil {
		return decimal.Zero, fmt.Errorf("get account balance: %w", err)
	}

	if result.Hidden {
		return decimal.Zero, ErrReportAccess
	}
	if account.AccountType.IsDebitNormal() {
		return result.DebitSum.Sub(result.CreditSum.Decimal), nil
	}
	return result.CreditSum.Sub(result.DebitSum.Decimal), nil
}

// GetTrialBalance retrieves all account balances as of a date
func (r *GORMRepository) GetTrialBalance(ctx context.Context, schemaName, tenantID, userID string, asOfDate time.Time) ([]AccountBalance, error) {
	entriesDB, err := r.tenantTableAlias(ctx, schemaName, "journal_entries", "je")
	if err != nil {
		return nil, err
	}
	scope, err := r.scopeFor(ctx, schemaName, tenantID, userID)
	if err != nil {
		return nil, err
	}
	linesTable := qualifiedTableAfterSchemaValidated(schemaName, "journal_entry_lines")
	accountsTable := qualifiedTableAfterSchemaValidated(schemaName, "accounts")

	var results []struct {
		Hidden       bool
		AccountID    string
		AccountCode  string
		AccountName  string
		AccountType  string
		TotalDebits  database.Decimal
		TotalCredits database.Decimal
		NetBalance   database.Decimal
	}

	err = entriesDB.
		Select(`
			a.id AS account_id,
			a.code AS account_code,
			a.name AS account_name,
			a.account_type,
			COALESCE(SUM(jel.base_debit), 0) AS total_debits,
			COALESCE(SUM(jel.base_credit), 0) AS total_credits,
			CASE
				WHEN a.account_type IN ('ASSET', 'EXPENSE') THEN COALESCE(SUM(jel.base_debit), 0) - COALESCE(SUM(jel.base_credit), 0)
				ELSE COALESCE(SUM(jel.base_credit), 0) - COALESCE(SUM(jel.base_debit), 0)
			END AS net_balance, `+scope.restrictedExpr()+` AS hidden
		`, scope.matters).
		Joins(fmt.Sprintf("JOIN %s AS jel ON jel.journal_entry_id = je.id AND jel.tenant_id = je.tenant_id", linesTable)).
		Joins(fmt.Sprintf("JOIN %s AS a ON a.id = jel.account_id AND a.tenant_id = jel.tenant_id", accountsTable)).
		Where("je.tenant_id = ?", tenantID).
		Where("je.entry_date <= ? AND je.status IN ?", asOfDate, LedgerJournalStatuses).
		Group("a.id, a.code, a.name, a.account_type").
		// Netted accounts drop out, unless restricted: those must still refuse the report.
		Having("COALESCE(SUM(jel.base_debit), 0) != COALESCE(SUM(jel.base_credit), 0) OR "+scope.restrictedExpr(), scope.matters).
		Order("a.code").
		Scan(&results).Error
	if err != nil {
		return nil, fmt.Errorf("get trial balance: %w", err)
	}

	balances := make([]AccountBalance, len(results))
	for i, r := range results {
		if r.Hidden {
			return nil, ErrReportAccess
		}
		balances[i] = AccountBalance{
			AccountID:     r.AccountID,
			AccountCode:   r.AccountCode,
			AccountName:   r.AccountName,
			AccountType:   AccountType(r.AccountType),
			DebitBalance:  closingSide(r.TotalDebits.Sub(r.TotalCredits.Decimal)),
			CreditBalance: closingSide(r.TotalCredits.Sub(r.TotalDebits.Decimal)),
			NetBalance:    r.NetBalance.Decimal,
		}
	}
	return balances, nil
}

// GetPeriodBalances retrieves account activity for a specific period (not cumulative)
func (r *GORMRepository) GetPeriodBalances(ctx context.Context, schemaName, tenantID, userID string, startDate, endDate time.Time) ([]AccountBalance, error) {
	entriesDB, err := r.tenantTableAlias(ctx, schemaName, "journal_entries", "je")
	if err != nil {
		return nil, err
	}
	scope, err := r.scopeFor(ctx, schemaName, tenantID, userID)
	if err != nil {
		return nil, err
	}
	linesTable := qualifiedTableAfterSchemaValidated(schemaName, "journal_entry_lines")
	accountsTable := qualifiedTableAfterSchemaValidated(schemaName, "accounts")

	var results []struct {
		Hidden       bool
		AccountID    string
		AccountCode  string
		AccountName  string
		AccountType  string
		TotalDebits  database.Decimal
		TotalCredits database.Decimal
		NetBalance   database.Decimal
	}

	err = entriesDB.
		Select(`
			a.id AS account_id,
			a.code AS account_code,
			a.name AS account_name,
			a.account_type,
			COALESCE(SUM(jel.base_debit), 0) AS total_debits,
			COALESCE(SUM(jel.base_credit), 0) AS total_credits,
			CASE
				WHEN a.account_type = 'EXPENSE' THEN COALESCE(SUM(jel.base_debit), 0) - COALESCE(SUM(jel.base_credit), 0)
				ELSE COALESCE(SUM(jel.base_credit), 0) - COALESCE(SUM(jel.base_debit), 0)
			END AS net_balance, `+scope.restrictedExpr()+` AS hidden
		`, scope.matters).
		Joins(fmt.Sprintf("JOIN %s AS jel ON jel.journal_entry_id = je.id AND jel.tenant_id = je.tenant_id", linesTable)).
		Joins(fmt.Sprintf("JOIN %s AS a ON a.id = jel.account_id AND a.tenant_id = jel.tenant_id", accountsTable)).
		Where("je.tenant_id = ?", tenantID).
		Where("je.entry_date >= ? AND je.entry_date <= ? AND je.status IN ?",
			startDate, endDate, LedgerJournalStatuses).
		Where("a.account_type IN ?", []string{string(AccountTypeRevenue), string(AccountTypeExpense)}).
		Group("a.id, a.code, a.name, a.account_type").
		Having("COALESCE(SUM(jel.base_debit), 0) != 0 OR COALESCE(SUM(jel.base_credit), 0) != 0 OR "+scope.restrictedExpr(), scope.matters).
		Order("a.account_type DESC, a.code").
		Scan(&results).Error
	if err != nil {
		return nil, fmt.Errorf("get period balances: %w", err)
	}

	balances := make([]AccountBalance, len(results))
	for i, r := range results {
		if r.Hidden {
			return nil, ErrReportAccess
		}
		balances[i] = AccountBalance{
			AccountID:     r.AccountID,
			AccountCode:   r.AccountCode,
			AccountName:   r.AccountName,
			AccountType:   AccountType(r.AccountType),
			DebitBalance:  closingSide(r.TotalDebits.Sub(r.TotalCredits.Decimal)),
			CreditBalance: closingSide(r.TotalCredits.Sub(r.TotalDebits.Decimal)),
			NetBalance:    r.NetBalance.Decimal,
		}
	}
	return balances, nil
}

// VoidJournalEntry voids a journal entry and creates a reversal entry within a transaction
func (r *GORMRepository) VoidJournalEntry(ctx context.Context, schemaName, tenantID, entryID, userID, reason string, reversal *JournalEntry) error {
	db, err := r.tenantTable(ctx, schemaName, "journal_entries")
	if err != nil {
		return err
	}

	return db.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		// Voiding moves balances in the original's period and the reversal's period; check both.
		var originalDate time.Time
		if err := ledgerOwned(tenantTableAfterSchemaValidated(tx, schemaName, "journal_entries")).Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND tenant_id = ? AND status = ?", entryID, tenantID, StatusPosted).
			Pluck("entry_date", &originalDate).Error; err != nil {
			return fmt.Errorf("lock journal entry for void: %w", err)
		}
		if originalDate.IsZero() {
			return fmt.Errorf("%w: entry not found or not in posted status", ErrConcurrencyConflict)
		}
		if err := lockEntryMatters(ctx, tx, schemaName, tenantID, userID, entryID); err != nil {
			return err
		}
		if err := lockPeriod(tx, schemaName, tenantID, originalDate); err != nil {
			return err
		}
		if err := lockPeriod(tx, schemaName, tenantID, reversal.EntryDate); err != nil {
			return err
		}
		// The reversal posts new lines, so its accounts must still be active, as on create and post.
		accountIDs := make([]string, 0, len(reversal.Lines))
		for _, line := range reversal.Lines {
			accountIDs = append(accountIDs, line.AccountID)
		}
		if err := requireActiveAccounts(tx, schemaName, tenantID, accountIDs); err != nil {
			return err
		}

		// Mark original as voided
		result := ledgerOwned(tenantTableAfterSchemaValidated(tx, schemaName, "journal_entries")).
			Where("id = ? AND tenant_id = ? AND status = ?", entryID, tenantID, StatusPosted).
			Updates(map[string]interface{}{
				"status":      StatusVoided,
				"voided_at":   now,
				"voided_by":   userID,
				"void_reason": reason,
			})
		if result.Error != nil {
			return fmt.Errorf("mark entry as voided: %w", result.Error)
		}
		if result.RowsAffected == 0 {
			return fmt.Errorf("%w: entry not found or not in posted status", ErrConcurrencyConflict)
		}

		// Create the reversal entry using the transaction
		return r.CreateJournalEntryTx(ctx, tx, schemaName, reversal)
	})
}

// Conversion helpers between domain types and GORM row models.

func rowToAccount(m *AccountRow) *Account {
	return &Account{
		ID:          m.ID,
		TenantID:    m.TenantID,
		Code:        m.Code,
		Name:        m.Name,
		AccountType: m.AccountType,
		ParentID:    m.ParentID,
		IsActive:    m.IsActive,
		IsSystem:    m.IsSystem,
		Description: m.Description,
		CreatedAt:   m.CreatedAt,
	}
}

func accountToRow(a *Account) *AccountRow {
	return &AccountRow{
		ID:          a.ID,
		TenantID:    a.TenantID,
		Code:        a.Code,
		Name:        a.Name,
		AccountType: a.AccountType,
		ParentID:    a.ParentID,
		IsActive:    a.IsActive,
		IsSystem:    a.IsSystem,
		Description: a.Description,
		CreatedAt:   a.CreatedAt,
	}
}

func rowToJournalEntry(m *JournalEntryRow) *JournalEntry {
	return &JournalEntry{
		ID:               m.ID,
		TenantID:         m.TenantID,
		EntryNumber:      m.EntryNumber,
		EntryDate:        m.EntryDate,
		Description:      m.Description,
		Reference:        m.Reference,
		SourceType:       m.SourceType,
		SourceID:         m.SourceID,
		RequiresEvidence: m.RequiresEvidence,
		Status:           m.Status,
		PostedAt:         m.PostedAt,
		PostedBy:         m.PostedBy,
		PostReason:       m.PostReason,
		VoidedAt:         m.VoidedAt,
		VoidedBy:         m.VoidedBy,
		VoidReason:       m.VoidReason,
		CreatedAt:        m.CreatedAt,
		CreatedBy:        m.CreatedBy,
	}
}

func journalEntryToRow(je *JournalEntry) *JournalEntryRow {
	return &JournalEntryRow{
		ID:               je.ID,
		TenantID:         je.TenantID,
		EntryNumber:      je.EntryNumber,
		EntryDate:        je.EntryDate,
		Description:      je.Description,
		Reference:        je.Reference,
		SourceType:       je.SourceType,
		SourceID:         je.SourceID,
		RequiresEvidence: je.RequiresEvidence,
		Status:           je.Status,
		PostedAt:         je.PostedAt,
		PostedBy:         je.PostedBy,
		PostReason:       je.PostReason,
		VoidedAt:         je.VoidedAt,
		VoidedBy:         je.VoidedBy,
		VoidReason:       je.VoidReason,
		CreatedAt:        je.CreatedAt,
		CreatedBy:        je.CreatedBy,
	}
}

func rowToJournalEntryLine(m *JournalEntryLineRow) *JournalEntryLine {
	return &JournalEntryLine{
		ID:             m.ID,
		TenantID:       m.TenantID,
		JournalEntryID: m.JournalEntryID,
		AccountID:      m.AccountID,
		Description:    m.Description,
		DebitAmount:    m.DebitAmount.Decimal,
		CreditAmount:   m.CreditAmount.Decimal,
		Currency:       m.Currency,
		ExchangeRate:   m.ExchangeRate.Decimal,
		BaseDebit:      m.BaseDebit.Decimal,
		BaseCredit:     m.BaseCredit.Decimal,
		TaxRate:        m.TaxRate.Decimal,
		IsTaxInclusive: m.IsTaxInclusive,
		TaxCodeID:      m.TaxCodeID,
	}
}

func journalEntryLineToRow(l *JournalEntryLine) *JournalEntryLineRow {
	return &JournalEntryLineRow{
		ID:             l.ID,
		TenantID:       l.TenantID,
		JournalEntryID: l.JournalEntryID,
		AccountID:      l.AccountID,
		Description:    l.Description,
		DebitAmount:    database.Decimal{Decimal: l.DebitAmount},
		CreditAmount:   database.Decimal{Decimal: l.CreditAmount},
		Currency:       l.Currency,
		ExchangeRate:   database.Decimal{Decimal: l.ExchangeRate},
		BaseDebit:      database.Decimal{Decimal: l.BaseDebit},
		BaseCredit:     database.Decimal{Decimal: l.BaseCredit},
		TaxRate:        database.Decimal{Decimal: l.TaxRate},
		IsTaxInclusive: l.IsTaxInclusive,
		TaxCodeID:      l.TaxCodeID,
	}
}

func rowToJournalEntryTemplate(m *JournalEntryTemplateRow) *JournalEntryTemplate {
	return &JournalEntryTemplate{
		ID:                 m.ID,
		TenantID:           m.TenantID,
		Name:               m.Name,
		Description:        m.Description,
		Reference:          m.Reference,
		RequiresEvidence:   m.RequiresEvidence,
		IsActive:           m.IsActive,
		Frequency:          JournalEntryTemplateFrequency(m.Frequency),
		StartDate:          m.StartDate,
		EndDate:            m.EndDate,
		NextGenerationDate: m.NextGenerationDate,
		LastGeneratedAt:    m.LastGeneratedAt,
		GeneratedCount:     m.GeneratedCount,
		CreatedAt:          m.CreatedAt,
		CreatedBy:          m.CreatedBy,
		UpdatedAt:          m.UpdatedAt,
	}
}

func journalEntryTemplateToRow(t *JournalEntryTemplate) *JournalEntryTemplateRow {
	return &JournalEntryTemplateRow{
		ID:                 t.ID,
		TenantID:           t.TenantID,
		Name:               t.Name,
		Description:        t.Description,
		Reference:          t.Reference,
		RequiresEvidence:   t.RequiresEvidence,
		IsActive:           t.IsActive,
		Frequency:          string(t.Frequency),
		StartDate:          t.StartDate,
		EndDate:            t.EndDate,
		NextGenerationDate: t.NextGenerationDate,
		LastGeneratedAt:    t.LastGeneratedAt,
		GeneratedCount:     t.GeneratedCount,
		CreatedAt:          t.CreatedAt,
		CreatedBy:          t.CreatedBy,
		UpdatedAt:          t.UpdatedAt,
	}
}

func rowToJournalEntryTemplateLine(m *JournalEntryTemplateLineRow) *JournalEntryTemplateLine {
	return &JournalEntryTemplateLine{
		ID:           m.ID,
		TemplateID:   m.TemplateID,
		LineNumber:   m.LineNumber,
		AccountID:    m.AccountID,
		Description:  m.Description,
		DebitAmount:  m.DebitAmount.Decimal,
		CreditAmount: m.CreditAmount.Decimal,
		Currency:     m.Currency,
		ExchangeRate: m.ExchangeRate.Decimal,
	}
}

func journalEntryTemplateLineToRow(l *JournalEntryTemplateLine) *JournalEntryTemplateLineRow {
	return &JournalEntryTemplateLineRow{
		ID:           l.ID,
		TemplateID:   l.TemplateID,
		LineNumber:   l.LineNumber,
		AccountID:    l.AccountID,
		Description:  l.Description,
		DebitAmount:  database.Decimal{Decimal: l.DebitAmount},
		CreditAmount: database.Decimal{Decimal: l.CreditAmount},
		Currency:     l.Currency,
		ExchangeRate: database.Decimal{Decimal: l.ExchangeRate},
	}
}

// closingSide returns one side of a closing balance: a net debit or credit, never negative.
func closingSide(net decimal.Decimal) decimal.Decimal {
	if net.IsNegative() {
		return decimal.Zero
	}
	return net
}
