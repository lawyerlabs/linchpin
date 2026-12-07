//go:build integration

package taxcodes_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/taxcodes"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
)

// financeTenant creates a firm with the shipped Finance tenant migrations applied.
func financeTenant(t *testing.T, pool *pgxpool.Pool) *testutil.TestTenant {
	t.Helper()
	installed := map[string]moduleapi.Module{"finance": {ID: "finance", TenantMigrations: os.DirFS("../../migrations")}}
	return testutil.CreateTestTenant(t, pool, func(ctx context.Context, tx pgx.Tx, schema string) error {
		return database.MigrateTenantSchema(ctx, tx, schema, installed)
	})
}

func newService(t *testing.T, pool *pgxpool.Pool) (*taxcodes.Service, *taxcodes.GORMRepository) {
	t.Helper()
	db, err := database.NewGormDBFromPool(t.Context(), pool)
	require.NoError(t, err)
	repo := taxcodes.NewGORMRepository(db)
	return taxcodes.NewServiceWithRepository(repo), repo
}

func TestTaxCodes_SeededPerFirm(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	tenant := financeTenant(t, pool)
	ctx := context.Background()
	tc, _ := newService(t, pool)

	codes, err := tc.List(ctx, tenant.SchemaName, tenant.ID, false)
	require.NoError(t, err)
	byCode := map[string]taxcodes.TaxCode{}
	for _, c := range codes {
		byCode[c.Code] = c
	}
	require.Len(t, byCode, 4)
	assert.Equal(t, "13", byCode["HST13"].Rate.String())
	assert.Equal(t, taxcodes.KindZeroRated, byCode["ZERO"].Kind)
	assert.True(t, byCode["EXEMPT"].IsSystem)

	var controls int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM `+tenant.SchemaName+`.accounts WHERE tenant_id=$1 AND code IN ('1200','2200') AND is_system`, tenant.ID).Scan(&controls))
	assert.Equal(t, 2, controls, "control accounts for invoice posting are seeded")

	_, err = tc.Create(ctx, tenant.SchemaName, tenant.ID, &taxcodes.CreateRequest{Code: "BAD", Name: "Bad", Kind: taxcodes.KindExempt, Rate: decimal.NewFromInt(5)})
	require.Error(t, err)
	_, err = tc.Create(ctx, tenant.SchemaName, tenant.ID, &taxcodes.CreateRequest{Code: "hst13", Name: "dup", Kind: taxcodes.KindTaxable, Rate: decimal.NewFromInt(13)})
	require.Error(t, err, "codes are unique per firm, case-insensitively")
	gst, err := tc.Create(ctx, tenant.SchemaName, tenant.ID, &taxcodes.CreateRequest{Code: "gst5", Name: "GST", Kind: taxcodes.KindTaxable, Rate: decimal.NewFromInt(5)})
	require.NoError(t, err)
	assert.Equal(t, "GST5", gst.Code)
}

func TestTaxCodes_DefaultsAreListedPerOwner(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	tenant := financeTenant(t, pool)
	other := financeTenant(t, pool)
	ctx := context.Background()
	tc, _ := newService(t, pool)

	codes, err := tc.List(ctx, tenant.SchemaName, tenant.ID, false)
	require.NoError(t, err)
	byCode := map[string]string{}
	for _, c := range codes {
		byCode[c.Code] = c.ID
	}
	contactID := uuid.New().String()
	_, err = pool.Exec(ctx, `INSERT INTO `+tenant.SchemaName+`.contacts (id, tenant_id, contact_type, name, created_at) VALUES ($1,$2,'SUPPLIER','Vendor',now())`, contactID, tenant.ID)
	require.NoError(t, err)
	var receivable string
	require.NoError(t, pool.QueryRow(ctx, `SELECT id::text FROM `+tenant.SchemaName+`.accounts WHERE tenant_id=$1 AND code='1200'`, tenant.ID).Scan(&receivable))

	empty, err := tc.Defaults(ctx, tenant.SchemaName, tenant.ID)
	require.NoError(t, err)
	assert.Empty(t, empty.Accounts)
	assert.Empty(t, empty.Contacts)

	exempt, zero := byCode["EXEMPT"], byCode["ZERO"]
	require.NoError(t, tc.SetContactDefault(ctx, tenant.SchemaName, tenant.ID, contactID, &exempt))
	require.NoError(t, tc.SetAccountDefault(ctx, tenant.SchemaName, tenant.ID, receivable, &zero))

	got, err := tc.Defaults(ctx, tenant.SchemaName, tenant.ID)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{contactID: exempt}, got.Contacts)
	assert.Equal(t, map[string]string{receivable: zero}, got.Accounts, "only owners with a default are listed")
	def, err := tc.ContactDefault(ctx, tenant.SchemaName, tenant.ID, contactID)
	require.NoError(t, err)
	assert.Equal(t, "EXEMPT", def.Code)

	require.NoError(t, tc.SetContactDefault(ctx, tenant.SchemaName, tenant.ID, contactID, nil))
	got, err = tc.Defaults(ctx, tenant.SchemaName, tenant.ID)
	require.NoError(t, err)
	assert.Empty(t, got.Contacts, "clearing a default removes it from the list")

	// A contact that does not exist in this firm cannot get a default.
	require.Error(t, tc.SetContactDefault(ctx, tenant.SchemaName, tenant.ID, uuid.NewString(), &exempt))
	// Another firm's tax code is not found here.
	otherCodes, err := tc.List(ctx, other.SchemaName, other.ID, false)
	require.NoError(t, err)
	require.ErrorIs(t, tc.SetContactDefault(ctx, tenant.SchemaName, tenant.ID, contactID, &otherCodes[0].ID), taxcodes.ErrNotFound)

	otherDefaults, err := tc.Defaults(ctx, other.SchemaName, other.ID)
	require.NoError(t, err)
	assert.Empty(t, otherDefaults.Accounts, "another firm's defaults are not visible")
}

// Re-running the module migration on a firm is a no-op: the migrator tracks it, and the seed is
// idempotent even when run again by hand.
func TestTaxCodes_SeedIsIdempotent(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	tenant := financeTenant(t, pool)
	ctx := context.Background()
	body, err := os.ReadFile("../../migrations/002_tax_codes.sql")
	require.NoError(t, err)
	tx, err := pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, "SELECT set_config('search_path', $1, true)", tenant.SchemaName)
	require.NoError(t, err)
	// The constraint DDL is not idempotent by design; replay only the seed statements.
	seed := string(body)[strings.Index(string(body), "-- Seed this firm"):]
	_, err = tx.Exec(ctx, seed)
	require.NoError(t, err)
	var codes, controls int
	require.NoError(t, tx.QueryRow(ctx, `SELECT count(*) FROM tax_codes`).Scan(&codes))
	require.NoError(t, tx.QueryRow(ctx, `SELECT count(*) FROM accounts WHERE code IN ('1200','2200')`).Scan(&controls))
	assert.Equal(t, 4, codes)
	assert.Equal(t, 2, controls)
}

// Two rate changes worked out from the same read of a code must not both close its current
// rate: the second is refused, so the history never overlaps.
func TestTaxCodes_ConcurrentRateChangesDoNotOverlap(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	tenant := financeTenant(t, pool)
	ctx := context.Background()
	tc, repo := newService(t, pool)

	stale, err := tc.GetByCode(ctx, tenant.SchemaName, tenant.ID, "HST13")
	require.NoError(t, err)

	from := "2027-01-01"
	fifteen := decimal.NewFromInt(15)
	_, err = tc.Update(ctx, tenant.SchemaName, tenant.ID, stale.ID, &taxcodes.UpdateRequest{Rate: &fifteen, RateEffectiveFrom: &from})
	require.NoError(t, err)

	closed := &taxcodes.RatePeriod{Rate: stale.Rate, ValidTo: time.Date(2027, 5, 31, 0, 0, 0, 0, time.UTC)}
	stale.Rate = decimal.NewFromInt(14)
	err = repo.Update(ctx, tenant.SchemaName, stale, closed)
	assert.ErrorIs(t, err, taxcodes.ErrRateChanged)

	got, err := tc.GetByCode(ctx, tenant.SchemaName, tenant.ID, "HST13")
	require.NoError(t, err)
	assert.Equal(t, "15", got.Rate.String())
	require.Len(t, got.RateHistory, 1)
	assert.Equal(t, "13", got.RateOn(time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)).String())
	assert.Equal(t, "15", got.RateOn(time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)).String())
}

// A name-only save built from a read taken before a rate change must not restore the old rate.
func TestTaxCodes_StaleNameUpdateKeepsNewRate(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	tenant := financeTenant(t, pool)
	ctx := context.Background()
	tc, repo := newService(t, pool)

	stale, err := tc.GetByCode(ctx, tenant.SchemaName, tenant.ID, "HST13")
	require.NoError(t, err)
	from := "2027-01-01"
	fifteen := decimal.NewFromInt(15)
	_, err = tc.Update(ctx, tenant.SchemaName, tenant.ID, stale.ID, &taxcodes.UpdateRequest{Rate: &fifteen, RateEffectiveFrom: &from})
	require.NoError(t, err)

	stale.Name = "HST renamed"
	require.NoError(t, repo.Update(ctx, tenant.SchemaName, stale, nil))

	got, err := tc.GetByCode(ctx, tenant.SchemaName, tenant.ID, "HST13")
	require.NoError(t, err)
	assert.Equal(t, "15", got.Rate.String())
	assert.Equal(t, "HST renamed", got.Name)
}
