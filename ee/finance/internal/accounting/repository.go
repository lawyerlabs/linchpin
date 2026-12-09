package accounting

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/shopspring/decimal"
)

// RepositoryInterface defines the contract for accounting data access
type RepositoryInterface interface {
	GetAccountByID(ctx context.Context, schemaName, tenantID, accountID string) (*Account, error)
	ListAccounts(ctx context.Context, schemaName, tenantID string, activeOnly bool) ([]Account, error)
	CreateAccount(ctx context.Context, schemaName string, a *Account) error
	UpdateAccount(ctx context.Context, schemaName string, a *Account) error
	SetAccountActive(ctx context.Context, schemaName, tenantID, accountID string, active bool) error
	ListJournalEntries(ctx context.Context, schemaName, tenantID, userID string, limit int) ([]JournalEntry, error)
	GetGeneralLedger(ctx context.Context, schemaName, tenantID, userID string, startDate, endDate time.Time, accountID string) ([]JournalEntry, error)
	GetJournalEntryByID(ctx context.Context, schemaName, tenantID, userID, entryID string) (*JournalEntry, error)
	CreateJournalEntry(ctx context.Context, schemaName string, je *JournalEntry) error
	UpdateJournalEntryStatus(ctx context.Context, schemaName, tenantID, entryID string, status JournalEntryStatus, userID string, reason ...string) error
	GetAccountBalance(ctx context.Context, schemaName, tenantID, userID, accountID string, asOfDate time.Time) (decimal.Decimal, error)
	GetTrialBalance(ctx context.Context, schemaName, tenantID, userID string, asOfDate time.Time) ([]AccountBalance, error)
	GetPeriodBalances(ctx context.Context, schemaName, tenantID, userID string, startDate, endDate time.Time) ([]AccountBalance, error)
	VoidJournalEntry(ctx context.Context, schemaName, tenantID, entryID, userID, reason string, reversal *JournalEntry) error

	WithTransaction(ctx context.Context, fn func(context.Context) error) error
	LockBaseCurrency(ctx context.Context, schemaName, tenantID string) (string, error)
	LockActiveAccounts(ctx context.Context, schemaName, tenantID string, accountIDs []string) error
	LockEntryMatters(ctx context.Context, schemaName, tenantID, userID, entryID string) error
	ActorRole(ctx context.Context, schemaName, tenantID, userID string) (string, error)
	GetSettings(ctx context.Context, schemaName, tenantID string) (*Settings, error)
	HasJournalEntries(ctx context.Context, schemaName, tenantID string) (bool, error)
	WriteDefaultCurrency(ctx context.Context, schemaName, tenantID, currency string) error
	WritePeriodLock(ctx context.Context, schemaName, tenantID, userID, action string, lockDate *time.Time, note string) error
	ListPeriodCloses(ctx context.Context, schemaName, tenantID string) ([]PeriodClose, error)

	LockJournalEntryStatus(ctx context.Context, schemaName, tenantID, entryID string) (JournalEntryStatus, error)
	LockEvidenceDocument(ctx context.Context, schemaName, tenantID, documentID string) (*documentRef, error)
	LockWritableMatter(ctx context.Context, schemaName, tenantID, matterID, userID string) error
	InsertEvidence(ctx context.Context, schemaName, tenantID, userID, entryID, matterID, documentID string) (*JournalEvidence, error)
	ListVisibleEvidence(ctx context.Context, schemaName, tenantID, userID, entryID string) ([]JournalEvidence, error)
	LockEvidenceLink(ctx context.Context, schemaName, tenantID, entryID, documentID string) (*JournalEvidenceRow, error)
	DeleteEvidence(ctx context.Context, schemaName, tenantID, entryID, documentID string) error
}

var newGormDBFromPool = database.NewGormDBFromPool

// NewRepository creates an ORM-backed accounting repository.
func NewRepository(db *pgxpool.Pool) *GORMRepository {
	if db == nil {
		return &GORMRepository{}
	}
	gormDB, err := newGormDBFromPool(context.Background(), db)
	if err != nil {
		panic(fmt.Errorf("create accounting GORM repository: %w", err))
	}
	return NewGORMRepository(gormDB)
}
