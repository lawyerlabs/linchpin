package accounting

import (
	"time"

	"github.com/lawyerlabs/linchpin/internal/database"
)

// AccountRow represents a GL account in the chart of accounts (GORM model)
type AccountRow struct {
	ID          string      `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	TenantID    string      `gorm:"type:uuid;not null;index" json:"tenant_id"`
	Code        string      `gorm:"size:20;not null" json:"code"`
	Name        string      `gorm:"size:255;not null" json:"name"`
	AccountType AccountType `gorm:"column:account_type;size:20;not null" json:"account_type"`
	ParentID    *string     `gorm:"type:uuid" json:"parent_id,omitempty"`
	IsActive    bool        `gorm:"not null" json:"is_active"`
	IsSystem    bool        `gorm:"not null;default:false" json:"is_system"`
	Description string      `gorm:"type:text" json:"description,omitempty"`
	CreatedAt   time.Time   `gorm:"not null;default:now()" json:"created_at"`

	// Relations
	Parent   *AccountRow  `gorm:"foreignKey:ParentID" json:"parent,omitempty"`
	Children []AccountRow `gorm:"foreignKey:ParentID" json:"children,omitempty"`
}

// TableName returns the table name for GORM
func (AccountRow) TableName() string {
	return "accounts"
}

// JournalEntryRow represents an immutable accounting transaction (GORM model)
type JournalEntryRow struct {
	ID               string             `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	TenantID         string             `gorm:"type:uuid;not null;index" json:"tenant_id"`
	EntryNumber      string             `gorm:"size:50;not null" json:"entry_number"`
	EntryDate        time.Time          `gorm:"type:date;not null" json:"entry_date"`
	Description      string             `gorm:"type:text;not null" json:"description"`
	Reference        string             `gorm:"size:255" json:"reference,omitempty"`
	SourceType       string             `gorm:"size:50" json:"source_type,omitempty"`
	SourceID         *string            `gorm:"type:uuid" json:"source_id,omitempty"`
	RequiresEvidence bool               `gorm:"not null;default:false" json:"requires_evidence"`
	Status           JournalEntryStatus `gorm:"size:20;not null;default:'DRAFT'" json:"status"`
	PostedAt         *time.Time         `gorm:"" json:"posted_at,omitempty"`
	PostedBy         *string            `gorm:"type:uuid" json:"posted_by,omitempty"`
	PostReason       string             `gorm:"type:text" json:"post_reason,omitempty"`
	VoidedAt         *time.Time         `gorm:"" json:"voided_at,omitempty"`
	VoidedBy         *string            `gorm:"type:uuid" json:"voided_by,omitempty"`
	VoidReason       string             `gorm:"type:text" json:"void_reason,omitempty"`
	CreatedAt        time.Time          `gorm:"not null;default:now()" json:"created_at"`
	CreatedBy        string             `gorm:"type:uuid;not null" json:"created_by"`

	// Relations
	Lines []JournalEntryLineRow `gorm:"foreignKey:JournalEntryID" json:"lines,omitempty"`
}

// TableName returns the table name for GORM
func (JournalEntryRow) TableName() string {
	return "journal_entries"
}

// JournalEntryLineRow represents a single debit or credit in a journal entry (GORM model)
type JournalEntryLineRow struct {
	ID             string           `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	TenantID       string           `gorm:"type:uuid;not null;index" json:"tenant_id"`
	JournalEntryID string           `gorm:"column:journal_entry_id;type:uuid;not null;index" json:"journal_entry_id"`
	AccountID      string           `gorm:"type:uuid;not null;index" json:"account_id"`
	Description    string           `gorm:"type:text" json:"description,omitempty"`
	DebitAmount    database.Decimal `gorm:"type:numeric(28,8);not null;default:0" json:"debit_amount"`
	CreditAmount   database.Decimal `gorm:"type:numeric(28,8);not null;default:0" json:"credit_amount"`
	Currency       string           `gorm:"size:3;not null;default:'CAD'" json:"currency"`
	ExchangeRate   database.Decimal `gorm:"type:numeric(18,10);not null;default:1" json:"exchange_rate"`
	BaseDebit      database.Decimal `gorm:"type:numeric(28,8);not null;default:0" json:"base_debit"`
	BaseCredit     database.Decimal `gorm:"type:numeric(28,8);not null;default:0" json:"base_credit"`
	TaxRate        database.Decimal `gorm:"column:tax_rate;type:numeric(5,2);not null;default:0" json:"tax_rate"`
	IsTaxInclusive bool             `gorm:"column:is_tax_inclusive;not null;default:false" json:"is_tax_inclusive"`
	TaxCodeID      *string          `gorm:"column:tax_code_id;type:uuid" json:"tax_code_id,omitempty"`

	// Relations
	JournalEntryRow *JournalEntryRow `gorm:"foreignKey:JournalEntryID" json:"journal_entry,omitempty"`
	AccountRow      *AccountRow      `gorm:"foreignKey:AccountID" json:"account,omitempty"`
}

// TableName returns the table name for GORM
func (JournalEntryLineRow) TableName() string {
	return "journal_entry_lines"
}

// JournalEntryTemplateRow represents a reusable journal entry pattern (GORM model).
type JournalEntryTemplateRow struct {
	ID                 string     `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	TenantID           string     `gorm:"type:uuid;not null;index;uniqueIndex:idx_journal_entry_templates_tenant_name" json:"tenant_id"`
	Name               string     `gorm:"size:120;not null;uniqueIndex:idx_journal_entry_templates_tenant_name" json:"name"`
	Description        string     `gorm:"type:text;not null;default:''" json:"description"`
	Reference          string     `gorm:"size:100" json:"reference,omitempty"`
	RequiresEvidence   bool       `gorm:"not null;default:false" json:"requires_evidence"`
	IsActive           bool       `gorm:"not null;index" json:"is_active"`
	Frequency          string     `gorm:"size:20" json:"frequency,omitempty"`
	StartDate          *time.Time `gorm:"type:date" json:"start_date,omitempty"`
	EndDate            *time.Time `gorm:"type:date" json:"end_date,omitempty"`
	NextGenerationDate *time.Time `gorm:"type:date;index" json:"next_generation_date,omitempty"`
	LastGeneratedAt    *time.Time `json:"last_generated_at,omitempty"`
	GeneratedCount     int        `gorm:"not null;default:0" json:"generated_count"`
	CreatedAt          time.Time  `gorm:"not null;default:now()" json:"created_at"`
	CreatedBy          string     `gorm:"type:uuid;not null" json:"created_by"`
	UpdatedAt          time.Time  `gorm:"not null;default:now()" json:"updated_at"`

	Lines []JournalEntryTemplateLineRow `gorm:"foreignKey:TemplateID" json:"lines,omitempty"`
}

// TableName returns the table name for GORM.
func (JournalEntryTemplateRow) TableName() string {
	return "journal_entry_templates"
}

// JournalEntryTemplateLineRow is one debit or credit line on a reusable journal entry template.
type JournalEntryTemplateLineRow struct {
	ID           string           `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	TemplateID   string           `gorm:"column:template_id;type:uuid;not null;index" json:"template_id"`
	LineNumber   int              `gorm:"not null" json:"line_number"`
	AccountID    string           `gorm:"type:uuid;not null;index" json:"account_id"`
	Description  string           `gorm:"type:text" json:"description,omitempty"`
	DebitAmount  database.Decimal `gorm:"type:numeric(28,8);not null;default:0" json:"debit_amount"`
	CreditAmount database.Decimal `gorm:"type:numeric(28,8);not null;default:0" json:"credit_amount"`
	Currency     string           `gorm:"size:3;not null;default:'CAD'" json:"currency"`
	ExchangeRate database.Decimal `gorm:"type:numeric(18,10);not null;default:1" json:"exchange_rate"`

	Template   *JournalEntryTemplateRow `gorm:"foreignKey:TemplateID" json:"template,omitempty"`
	AccountRow *AccountRow              `gorm:"foreignKey:AccountID" json:"account,omitempty"`
}

// TableName returns the table name for GORM.
func (JournalEntryTemplateLineRow) TableName() string {
	return "journal_entry_template_lines"
}

// FinanceSettingsRow is the per-tenant Finance settings singleton.
type FinanceSettingsRow struct {
	TenantID        string     `gorm:"column:tenant_id;primaryKey"`
	DefaultCurrency string     `gorm:"column:default_currency"`
	PeriodLockDate  *time.Time `gorm:"column:period_lock_date"`
	UpdatedAt       time.Time  `gorm:"column:updated_at"`
}

func (FinanceSettingsRow) TableName() string { return "finance_settings" }

// PeriodCloseRow is one close or reopen history entry.
type PeriodCloseRow struct {
	ID             string     `gorm:"column:id;primaryKey;default:gen_random_uuid()"`
	TenantID       string     `gorm:"column:tenant_id"`
	Action         string     `gorm:"column:action"`
	LockDateBefore *time.Time `gorm:"column:lock_date_before"`
	LockDateAfter  *time.Time `gorm:"column:lock_date_after"`
	Note           string     `gorm:"column:note"`
	PerformedBy    string     `gorm:"column:performed_by"`
	PerformedAt    time.Time  `gorm:"column:performed_at;autoCreateTime"`
}

func (PeriodCloseRow) TableName() string { return "finance_period_closes" }
