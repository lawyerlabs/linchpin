//go:build integration

package tenant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lawyerlabs/linchpin/internal/testutil"
)

// firstOwnerFixture builds a unique user, tenant, and settings for CreateFirstOwner.
func firstOwnerFixture(t *testing.T) (*User, *Tenant, []byte) {
	t.Helper()
	id := uuid.New().String()
	user := &User{
		ID:           uuid.New().String(),
		Email:        "first-" + id[:8] + "@example.com",
		PasswordHash: "hash",
		Name:         "Owner",
		IsActive:     true,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	tenant := &Tenant{
		ID:         uuid.New().String(),
		Name:       "Firm " + id[:8],
		Slug:       "firm-" + id[:8],
		SchemaName: "tenant_firm_" + strings.ReplaceAll(id[:8], "-", "_"),
		IsActive:   true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}
	settingsJSON, _ := json.Marshal(DefaultSettings())
	return user, tenant, settingsJSON
}

// cleanupFirstOwnerRows deletes exactly the rows and schema a test created, in FK-safe order.
// Every identifier is a value the test generated, and schema names are quoted as identifiers.
// It never runs unscoped DELETEs, so it cannot remove rows from other tests or the installation.
func cleanupFirstOwnerRows(t *testing.T, pool *pgxpool.Pool, userIDs, tenantIDs, schemas []string) {
	t.Helper()
	ctx := context.Background()
	for _, schema := range schemas {
		if _, err := pool.Exec(ctx, fmt.Sprintf(`DROP SCHEMA IF EXISTS "%s" CASCADE`, strings.ReplaceAll(schema, `"`, `""`))); err != nil {
			t.Errorf("cleanup schema %s: %v", schema, err)
		}
	}
	for _, id := range tenantIDs {
		if _, err := pool.Exec(ctx, "DELETE FROM public.tenant_users WHERE tenant_id = $1", id); err != nil {
			t.Errorf("cleanup tenant_users for %s: %v", id, err)
		}
		if _, err := pool.Exec(ctx, "DELETE FROM public.tenants WHERE id = $1", id); err != nil {
			t.Errorf("cleanup tenant %s: %v", id, err)
		}
	}
	for _, id := range userIDs {
		if _, err := pool.Exec(ctx, "DELETE FROM public.users WHERE id = $1", id); err != nil {
			t.Errorf("cleanup user %s: %v", id, err)
		}
	}
}

// Requires a disposable database from testutil; never run against a shared or live DB.
func TestGORMRepository_CreateFirstOwner_ConcurrentSingleWinner(t *testing.T) {
	pool := testutil.NewIsolatedDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	const attempts = 2
	errs := make([]error, attempts)
	var userIDs, tenantIDs, schemas []string
	var wg sync.WaitGroup
	for i := 0; i < attempts; i++ {
		user, tenant, settingsJSON := firstOwnerFixture(t)
		userIDs = append(userIDs, user.ID)
		tenantIDs = append(tenantIDs, tenant.ID)
		schemas = append(schemas, tenant.SchemaName)
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = repo.CreateFirstOwner(ctx, user, tenant, settingsJSON)
		}(i)
	}
	wg.Wait()
	t.Cleanup(func() { cleanupFirstOwnerRows(t, pool, userIDs, tenantIDs, schemas) })

	wins, closed := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			wins++
		case errors.Is(err, ErrRegistrationClosed):
			closed++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if wins != 1 || closed != attempts-1 {
		t.Fatalf("want 1 winner and %d closed, got %d winners and %d closed", attempts-1, wins, closed)
	}
}

// Requires a disposable, empty database from testutil; never run against a shared or live DB.
//
// The forced failure fires in the owner membership insert, after the user row, tenant row,
// and create_tenant_schema have run in the repository transaction. A BEFORE INSERT trigger on
// tenant_users, scoped to this test's tenant ID, raises the error. Cleanup drops only this
// test's trigger, function, and schema, plus its rows if the rollback somehow left any.
func TestGORMRepository_CreateFirstOwner_RollsBackAfterSchemaCreation(t *testing.T) {
	pool := testutil.NewIsolatedDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	user, tenant, settingsJSON := firstOwnerFixture(t)
	suffix := strings.ReplaceAll(tenant.ID[:8], "-", "_")
	trigger := "fo_fail_" + suffix
	fn := "fo_fail_fn_" + suffix
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = pool.Exec(ctx, fmt.Sprintf("DROP TRIGGER IF EXISTS %s ON public.tenant_users", trigger))
		_, _ = pool.Exec(ctx, fmt.Sprintf("DROP FUNCTION IF EXISTS public.%s()", fn))
		cleanupFirstOwnerRows(t, pool, []string{user.ID}, []string{tenant.ID}, []string{tenant.SchemaName})
	})

	if _, err := pool.Exec(ctx, fmt.Sprintf(`CREATE FUNCTION public.%s() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'forced membership failure'; END $$`, fn)); err != nil {
		t.Fatalf("create failure function: %v", err)
	}
	if _, err := pool.Exec(ctx, fmt.Sprintf(`CREATE TRIGGER %s BEFORE INSERT ON public.tenant_users
		FOR EACH ROW WHEN (NEW.tenant_id = '%s'::uuid) EXECUTE FUNCTION public.%s()`, trigger, tenant.ID, fn)); err != nil {
		t.Fatalf("create failure trigger: %v", err)
	}

	if err := repo.CreateFirstOwner(ctx, user, tenant, settingsJSON); err == nil {
		t.Fatal("expected forced membership failure")
	}

	assertCount := func(query string, args ...any) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, query, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := assertCount("SELECT count(*) FROM public.users WHERE id = $1", user.ID); n != 0 {
		t.Fatalf("user persisted after rollback: %d", n)
	}
	if n := assertCount("SELECT count(*) FROM public.tenants WHERE id = $1", tenant.ID); n != 0 {
		t.Fatalf("tenant persisted after rollback: %d", n)
	}
	if n := assertCount("SELECT count(*) FROM information_schema.schemata WHERE schema_name = $1", tenant.SchemaName); n != 0 {
		t.Fatalf("tenant schema persisted after rollback: %d", n)
	}
}

// Requires a disposable database from testutil; never run against a shared or live DB.
//
// Orphan-firm guard: a firm exists but no active user does, so the users check passes and the
// firm guard must refuse. The test seeds only its own tenant row, and asserts nothing new is created.
func TestGORMRepository_CreateFirstOwner_OrphanFirmBlocksWithZeroUsers(t *testing.T) {
	pool := testutil.NewIsolatedDB(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	orphanID := uuid.New().String()
	orphanSchema := "tenant_orphan_" + strings.ReplaceAll(orphanID[:8], "-", "_")
	if _, err := pool.Exec(ctx, `
		INSERT INTO public.tenants (id, name, slug, schema_name, settings, is_active, created_at, updated_at)
		VALUES ($1, 'Orphan', $2, $3, '{}', true, NOW(), NOW())
	`, orphanID, "orphan-"+orphanID[:8], orphanSchema); err != nil {
		t.Fatalf("seed orphan firm: %v", err)
	}

	user, tenant, settingsJSON := firstOwnerFixture(t)
	t.Cleanup(func() {
		cleanupFirstOwnerRows(t, pool, []string{user.ID}, []string{tenant.ID, orphanID}, []string{tenant.SchemaName, orphanSchema})
	})

	err := repo.CreateFirstOwner(ctx, user, tenant, settingsJSON)
	if !errors.Is(err, ErrFirmExists) {
		t.Fatalf("want ErrFirmExists, got %v", err)
	}

	var users, tenants, schemas int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM public.users WHERE id = $1", user.ID).Scan(&users); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM public.tenants WHERE id = $1", tenant.ID).Scan(&tenants); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM information_schema.schemata WHERE schema_name = $1", tenant.SchemaName).Scan(&schemas); err != nil {
		t.Fatal(err)
	}
	if users != 0 || tenants != 0 || schemas != 0 {
		t.Fatalf("guard leaked writes: users=%d tenants=%d schemas=%d", users, tenants, schemas)
	}
}
