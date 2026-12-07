//go:build integration

package accounting

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// financeMigrations applies the real Finance tenant migration. The host embeds the same
// directory; tests read it from disk so the SQL under test is the shipped SQL.
func financeMigrations(t *testing.T) moduleapi.Module {
	t.Helper()
	return moduleapi.Module{ID: "finance", TenantMigrations: os.DirFS("../../migrations")}
}

// financeFixture creates a tenant with the Finance migration applied, a live owner and
// accountant, and a seeded chart of accounts (cash, revenue).
type financeFixture struct {
	pool      *pgxpool.Pool
	db        *gorm.DB
	schema    string
	tenantID  string
	ownerID   string
	svc       *Service
	repo      *GORMRepository
	cashID    string
	revenueID string
}

func newFinanceFixture(t *testing.T) *financeFixture {
	t.Helper()
	pool := testutil.SetupTestDB(t)
	mod := financeMigrations(t)
	installed := map[string]moduleapi.Module{"finance": mod}
	tenant := testutil.CreateTestTenant(t, pool, func(ctx context.Context, tx pgx.Tx, schema string) error {
		return database.MigrateTenantSchema(ctx, tx, schema, installed)
	})
	owner := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.invalid")
	testutil.AddUserToTenant(t, pool, tenant.ID, owner, "owner")
	db, err := database.NewGormDBFromPool(t.Context(), pool)
	require.NoError(t, err)
	repo := NewGORMRepository(db)
	f := &financeFixture{pool: pool, db: db, schema: tenant.SchemaName, tenantID: tenant.ID, ownerID: owner,
		svc: NewServiceWithRepository(repo), repo: repo}
	f.cashID = f.createAccount(t, "1000", AccountTypeAsset)
	f.revenueID = f.createAccount(t, "4000", AccountTypeRevenue)
	return f
}

func (f *financeFixture) createAccount(t *testing.T, code string, typ AccountType) string {
	t.Helper()
	a, err := f.svc.CreateAccount(t.Context(), f.schema, f.tenantID, &CreateAccountRequest{Code: code, Name: "Account " + code, AccountType: typ})
	require.NoError(t, err)
	return a.ID
}

// draft builds a balanced draft entry dated on date, with the given amount.
func (f *financeFixture) draft(t *testing.T, date time.Time, amount string, requiresEvidence bool) *JournalEntry {
	t.Helper()
	amt := decimal.RequireFromString(amount)
	e, err := f.svc.CreateJournalEntry(t.Context(), f.schema, f.tenantID, &CreateJournalEntryRequest{
		EntryDate:        date,
		Description:      "test entry",
		RequiresEvidence: requiresEvidence,
		UserID:           f.ownerID,
		Lines: []CreateJournalEntryLineReq{
			{AccountID: f.cashID, DebitAmount: amt},
			{AccountID: f.revenueID, CreditAmount: amt},
		},
	})
	require.NoError(t, err)
	return e
}

func (f *financeFixture) post(t *testing.T, entryID string) error {
	t.Helper()
	return f.svc.PostJournalEntry(t.Context(), f.schema, f.tenantID, entryID, f.ownerID, "approved")
}

func (f *financeFixture) entryStatus(t *testing.T, entryID string) JournalEntryStatus {
	t.Helper()
	e, err := f.svc.GetJournalEntry(t.Context(), f.schema, f.tenantID, f.ownerID, entryID)
	require.NoError(t, err)
	return e.Status
}

func date(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func TestFinanceMigrationAppliesAndPostsBalancedEntry(t *testing.T) {
	f := newFinanceFixture(t)
	e := f.draft(t, date(2026, 1, 10), "100.00", false)
	require.NoError(t, f.post(t, e.ID))
	require.Equal(t, StatusPosted, f.entryStatus(t, e.ID))
}

func TestFinanceRejectsUnbalancedEntryBeforeWrite(t *testing.T) {
	f := newFinanceFixture(t)
	_, err := f.svc.CreateJournalEntry(t.Context(), f.schema, f.tenantID, &CreateJournalEntryRequest{
		EntryDate:   date(2026, 1, 10),
		Description: "unbalanced",
		UserID:      f.ownerID,
		Lines: []CreateJournalEntryLineReq{
			{AccountID: f.cashID, DebitAmount: decimal.RequireFromString("100.00")},
			{AccountID: f.revenueID, CreditAmount: decimal.RequireFromString("99.00")},
		},
	})
	require.ErrorIs(t, err, ErrInvalidInput)
}
