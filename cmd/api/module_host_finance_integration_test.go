//go:build ee && integration

package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lawyerlabs/linchpin/ee/finance"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/modules"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// financeEnv is one tenant with one member, a real module row, and a signed receipt key.
type financeEnv struct {
	pool    *pgxpool.Pool
	db      *gorm.DB
	host    financeHost
	tenant  *testutil.TestTenant
	user    string
	claims  *auth.Claims
	priv    ed25519.PrivateKey
	pub     ed25519.PublicKey
	install string
}

// financeFixture binds a finance host to a fresh tenant and user with role. It replaces
// Installed[finance] for the test and restores the previous value on cleanup. It never
// deletes an existing registration, because the real module may already be registered.
func financeFixture(t *testing.T, role string) *financeEnv {
	t.Helper()
	pool := testutil.SetupTestDB(t)
	tenant := testutil.CreateTestTenant(t, pool)
	user := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.invalid")
	testutil.AddUserToTenant(t, pool, tenant.ID, user, role)
	db, err := database.NewGormDBFromPool(t.Context(), pool)
	require.NoError(t, err)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	prev, hadPrev := modules.Installed[finance.ID]
	modules.Installed[finance.ID] = moduleapi.Module{ID: finance.ID, Version: "test", Migrations: fstest.MapFS{"001.sql": {Data: []byte("SELECT 1")}}}
	t.Cleanup(func() {
		if hadPrev {
			modules.Installed[finance.ID] = prev
		} else {
			delete(modules.Installed, finance.ID)
		}
	})
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DELETE FROM public.tenant_modules WHERE tenant_id=$1", tenant.ID)
	})

	env := &financeEnv{pool: pool, db: db, tenant: tenant, user: user, priv: priv, pub: pub, install: uuid.NewString()}
	env.claims = createTestClaims(user, "", tenant.ID, role)
	env.host = financeHost{moduleHost{&Handlers{moduleDB: db, licensing: modules.NewLicensingForTest(pool, env.install, pub, nil)}, finance.ID}}
	return env
}

// receipt signs a grant for the env's tenant unless scope overrides it.
func (e *financeEnv) receipt(t *testing.T, g modules.Grant) string {
	t.Helper()
	r, err := modules.Sign(e.priv, g)
	require.NoError(t, err)
	return r
}

func (e *financeEnv) grant(exp int64, active bool) modules.Grant {
	now := time.Now().Unix()
	return modules.Grant{Scope: modules.Scope{Installation: e.install, Workspace: e.tenant.ID, Module: finance.ID}, Active: active, Revision: 1, Issued: now - 60, Expires: exp}
}

// setReceipt stores the receipt with the production writer (issued_at is Unix seconds, bigint), then sets enabled.
func (e *financeEnv) setReceipt(t *testing.T, enabled bool, receipt string) {
	t.Helper()
	e.storeRaw(t, enabled, receipt)
}

// storeRaw writes receipt bytes without verifying them, so negative cases can store bad receipts.
func (e *financeEnv) storeRaw(t *testing.T, enabled bool, receipt string) {
	t.Helper()
	_, err := e.pool.Exec(t.Context(), `INSERT INTO public.tenant_modules(tenant_id,module_id,revision,issued_at,receipt,enabled) VALUES($1,$2,1,0,$3,$4)
		ON CONFLICT(tenant_id,module_id) DO UPDATE SET receipt=excluded.receipt, enabled=excluded.enabled, revision=excluded.revision, issued_at=excluded.issued_at`, e.tenant.ID, finance.ID, receipt, enabled)
	require.NoError(t, err)
}

func (e *financeEnv) ctx(t *testing.T) context.Context {
	return contextWithClaims(t.Context(), e.claims)
}

func (e *financeEnv) noopWrite(ctx context.Context, host financeHost) error {
	return host.WriteLedger(ctx, func(*gorm.DB, string) error { return nil })
}

// --- rollback and basic access ---

func TestFinanceWriteRollsBackOnError(t *testing.T) {
	env := financeFixture(t, "owner")
	env.setReceipt(t, true, env.receipt(t, env.grant(time.Now().Unix()+300, true)))
	ctx := env.ctx(t)
	stop := errors.New("ledger failed")
	err := env.host.WriteLedger(ctx, func(tx *gorm.DB, schema string) error {
		require.NoError(t, tx.Exec("CREATE TABLE "+schema+".finance_rollback_probe(id int)").Error)
		return stop
	})
	require.ErrorIs(t, err, stop)
	err = env.host.ReadLedger(ctx, func(tx *gorm.DB, schema string) error {
		var exists bool
		require.NoError(t, tx.Raw("SELECT to_regclass(?) IS NOT NULL", schema+".finance_rollback_probe").Scan(&exists).Error)
		require.False(t, exists, "failed write must roll back its DDL")
		return nil
	})
	require.NoError(t, err)
}

func TestFinanceViewerCannotWrite(t *testing.T) {
	env := financeFixture(t, "viewer")
	env.setReceipt(t, true, env.receipt(t, env.grant(time.Now().Unix()+300, true)))
	require.Error(t, env.noopWrite(env.ctx(t), env.host))
}

func TestFinanceReadRefusesMutation(t *testing.T) {
	env := financeFixture(t, "viewer")
	env.setReceipt(t, true, env.receipt(t, env.grant(time.Now().Unix()+300, true)))
	err := env.host.ReadLedger(env.ctx(t), func(tx *gorm.DB, schema string) error {
		return tx.Exec("CREATE TABLE " + schema + ".finance_probe(id int)").Error
	})
	require.Error(t, err, "read-only transaction must refuse DDL")
}

func TestFinanceRequiresWorkspaceClaims(t *testing.T) {
	host := financeHost{moduleHost{&Handlers{}, finance.ID}}
	err := host.ReadLedger(t.Context(), func(*gorm.DB, string) error { return nil })
	require.ErrorIs(t, err, moduleapi.ErrWorkspaceRequired)
}

// --- signed receipt matrix ---

func TestFinanceValidReceiptAllowsWrite(t *testing.T) {
	env := financeFixture(t, "owner")
	env.setReceipt(t, true, env.receipt(t, env.grant(time.Now().Unix()+300, true)))
	require.NoError(t, env.noopWrite(env.ctx(t), env.host))
}

// An expired valid receipt stays readable but refuses writes, matching moduleTx.requireWrite.
func TestFinanceExpiredReceiptReadableNotWritable(t *testing.T) {
	env := financeFixture(t, "owner")
	g := env.grant(time.Now().Unix()-1, true)
	g.Issued = time.Now().Unix() - 120
	env.setReceipt(t, true, env.receipt(t, g))
	ctx := env.ctx(t)
	require.NoError(t, env.host.ReadLedger(ctx, func(*gorm.DB, string) error { return nil }))
	require.Error(t, env.noopWrite(ctx, env.host))
}

func TestFinanceDisabledModuleRefusesReadAndWrite(t *testing.T) {
	env := financeFixture(t, "owner")
	env.setReceipt(t, false, env.receipt(t, env.grant(time.Now().Unix()+300, true)))
	ctx := env.ctx(t)
	requireDeniedRead(t, env.host, ctx)
	requireDeniedWrite(t, env.host, ctx)
}

func TestFinanceInactiveGrantRefusesWrite(t *testing.T) {
	env := financeFixture(t, "owner")
	env.setReceipt(t, true, env.receipt(t, env.grant(time.Now().Unix()+300, false)))
	require.Error(t, env.noopWrite(env.ctx(t), env.host))
}

func TestFinanceInvalidSignatureRefused(t *testing.T) {
	env := financeFixture(t, "owner")
	_, otherPriv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	forged, err := modules.Sign(otherPriv, env.grant(time.Now().Unix()+300, true))
	require.NoError(t, err)
	env.storeRaw(t, true, forged)
	ctx := env.ctx(t)
	requireDeniedRead(t, env.host, ctx)
	requireDeniedWrite(t, env.host, ctx)
}

// A valid receipt bound to another tenant must not authorize this one.
func TestFinanceMismatchedTenantReceiptRefused(t *testing.T) {
	env := financeFixture(t, "owner")
	g := env.grant(time.Now().Unix()+300, true)
	g.Workspace = uuid.NewString()
	env.storeRaw(t, true, env.receipt(t, g))
	ctx := env.ctx(t)
	requireDeniedRead(t, env.host, ctx)
	requireDeniedWrite(t, env.host, ctx)
}

// --- live membership, user and tenant revocation ---

func TestFinanceRevokedMembershipRefused(t *testing.T) {
	env := financeFixture(t, "owner")
	env.setReceipt(t, true, env.receipt(t, env.grant(time.Now().Unix()+300, true)))
	_, err := env.pool.Exec(t.Context(), "UPDATE public.tenant_users SET is_active=false WHERE tenant_id=$1 AND user_id=$2", env.tenant.ID, env.user)
	require.NoError(t, err)
	ctx := env.ctx(t)
	requireDeniedRead(t, env.host, ctx)
	requireDeniedWrite(t, env.host, ctx)
}

func TestFinanceDeactivatedUserRefused(t *testing.T) {
	env := financeFixture(t, "owner")
	env.setReceipt(t, true, env.receipt(t, env.grant(time.Now().Unix()+300, true)))
	_, err := env.pool.Exec(t.Context(), "UPDATE public.users SET is_active=false WHERE id=$1", env.user)
	require.NoError(t, err)
	ctx := env.ctx(t)
	requireDeniedRead(t, env.host, ctx)
	requireDeniedWrite(t, env.host, ctx)
}

func TestFinanceInactiveTenantRefused(t *testing.T) {
	env := financeFixture(t, "owner")
	env.setReceipt(t, true, env.receipt(t, env.grant(time.Now().Unix()+300, true)))
	_, err := env.pool.Exec(t.Context(), "UPDATE public.tenants SET is_active=false WHERE id=$1", env.tenant.ID)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = env.pool.Exec(context.Background(), "UPDATE public.tenants SET is_active=true WHERE id=$1", env.tenant.ID)
	})
	require.Error(t, env.noopWrite(env.ctx(t), env.host))
}

// The database rejects unknown roles, so the host only ever sees known ones. A role that exists but
// grants no finance permission (agent) must refuse read and write even with a valid receipt.
func TestFinanceNoPermissionRoleRefused(t *testing.T) {
	env := financeFixture(t, "owner")
	env.setReceipt(t, true, env.receipt(t, env.grant(time.Now().Unix()+300, true)))
	_, err := env.pool.Exec(t.Context(), "UPDATE public.tenant_users SET role='agent' WHERE tenant_id=$1 AND user_id=$2", env.tenant.ID, env.user)
	require.NoError(t, err)
	ctx := env.ctx(t)
	requireDeniedRead(t, env.host, ctx)
	requireDeniedWrite(t, env.host, ctx)
}

// requireDeniedRead asserts ReadLedger refuses and never runs its callback.
func requireDeniedRead(t *testing.T, host financeHost, ctx context.Context) {
	t.Helper()
	var called atomic.Bool
	require.Error(t, host.ReadLedger(ctx, func(*gorm.DB, string) error { called.Store(true); return nil }))
	require.False(t, called.Load(), "denied read must not run its callback")
}

// requireDeniedWrite asserts WriteLedger refuses and never runs its callback.
func requireDeniedWrite(t *testing.T, host financeHost, ctx context.Context) {
	t.Helper()
	var called atomic.Bool
	require.Error(t, host.WriteLedger(ctx, func(*gorm.DB, string) error { called.Store(true); return nil }))
	require.False(t, called.Load(), "denied write must not run its callback")
}

// --- schema validation ---

func TestFinanceRejectsPublicSchema(t *testing.T) {
	env := financeFixture(t, "owner")
	env.setReceipt(t, true, env.receipt(t, env.grant(time.Now().Unix()+300, true)))
	_, err := env.pool.Exec(t.Context(), "UPDATE public.tenants SET schema_name='public' WHERE id=$1", env.tenant.ID)
	require.NoError(t, err)
	err = env.host.ReadLedger(env.ctx(t), func(*gorm.DB, string) error { return nil })
	require.ErrorContains(t, err, "invalid firm schema")
}

func TestFinanceRejectsMalformedSchema(t *testing.T) {
	env := financeFixture(t, "owner")
	env.setReceipt(t, true, env.receipt(t, env.grant(time.Now().Unix()+300, true)))
	_, err := env.pool.Exec(t.Context(), "UPDATE public.tenants SET schema_name='x; DROP TABLE public.users' WHERE id=$1", env.tenant.ID)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = env.pool.Exec(context.Background(), "UPDATE public.tenants SET schema_name=$1 WHERE id=$2", env.tenant.SchemaName, env.tenant.ID)
	})
	err = env.host.ReadLedger(env.ctx(t), func(*gorm.DB, string) error { return nil })
	require.ErrorContains(t, err, "invalid firm schema")
}

// The callback receives the schema from the authenticated tenant row. A caller cannot pass another
// tenant's schema in, so the schema it sees must be this tenant's own.
func TestFinanceCallbackSchemaIsOwnTenant(t *testing.T) {
	env := financeFixture(t, "owner")
	env.setReceipt(t, true, env.receipt(t, env.grant(time.Now().Unix()+300, true)))
	other := testutil.CreateTestTenant(t, env.pool)
	var got string
	require.NoError(t, env.host.ReadLedger(env.ctx(t), func(_ *gorm.DB, schema string) error {
		got = schema
		return nil
	}))
	require.Equal(t, env.tenant.SchemaName, got)
	require.NotEqual(t, other.SchemaName, got)
}

// --- lock behaviour ---

// A write holds a shared lock on the membership row. A revocation must wait until the callback
// commits, then succeed. The wait is bounded so the test cannot hang.
func TestFinanceWriteBlocksMembershipRevocationUntilCommit(t *testing.T) {
	env := financeFixture(t, "owner")
	env.setReceipt(t, true, env.receipt(t, env.grant(time.Now().Unix()+300, true)))
	entered := make(chan struct{})
	release := make(chan struct{})
	writeErr := make(chan error, 1)
	go func() {
		writeErr <- env.host.WriteLedger(env.ctx(t), func(*gorm.DB, string) error {
			close(entered)
			<-release
			return nil
		})
	}()
	bounded(t, entered, "write callback did not start")

	revoked := make(chan error, 1)
	go func() {
		_, err := env.pool.Exec(context.Background(), "UPDATE public.tenant_users SET is_active=false WHERE tenant_id=$1 AND user_id=$2", env.tenant.ID, env.user)
		revoked <- err
	}()
	select {
	case err := <-revoked:
		t.Fatalf("revocation finished while write held its lock: %v", err)
	case <-time.After(300 * time.Millisecond):
	}

	close(release)
	require.NoError(t, <-writeErr)
	select {
	case err := <-revoked:
		require.NoError(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("revocation did not proceed after the write committed")
	}
}

func bounded(t *testing.T, ch <-chan struct{}, msg string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(10 * time.Second):
		t.Fatal(msg)
	}
}

// --- missing rows and wrong-scope receipts ---

func TestFinanceMissingMembershipRefused(t *testing.T) {
	env := financeFixture(t, "owner")
	env.setReceipt(t, true, env.receipt(t, env.grant(time.Now().Unix()+300, true)))
	_, err := env.pool.Exec(t.Context(), "DELETE FROM public.tenant_users WHERE tenant_id=$1 AND user_id=$2", env.tenant.ID, env.user)
	require.NoError(t, err)
	ctx := env.ctx(t)
	requireDeniedRead(t, env.host, ctx)
	requireDeniedWrite(t, env.host, ctx)
}

func TestFinanceMissingModuleRowRefused(t *testing.T) {
	env := financeFixture(t, "owner")
	env.setReceipt(t, true, env.receipt(t, env.grant(time.Now().Unix()+300, true)))
	_, err := env.pool.Exec(t.Context(), "DELETE FROM public.tenant_modules WHERE tenant_id=$1 AND module_id=$2", env.tenant.ID, finance.ID)
	require.NoError(t, err)
	ctx := env.ctx(t)
	requireDeniedRead(t, env.host, ctx)
	requireDeniedWrite(t, env.host, ctx)
}

func TestFinanceMissingTenantRefused(t *testing.T) {
	env := financeFixture(t, "owner")
	env.setReceipt(t, true, env.receipt(t, env.grant(time.Now().Unix()+300, true)))
	ctx := env.ctx(t)
	// Claims point at a tenant id that has no row. The access check must fail closed.
	missing := *env.claims
	missing.TenantID = uuid.NewString()
	ctx = contextWithClaims(t.Context(), &missing)
	requireDeniedRead(t, env.host, ctx)
	requireDeniedWrite(t, env.host, ctx)
}

// A cancelled context makes the receipt query fail. The host must return that error, never grant access.
func TestFinanceQueryErrorFailsClosed(t *testing.T) {
	env := financeFixture(t, "owner")
	env.setReceipt(t, true, env.receipt(t, env.grant(time.Now().Unix()+300, true)))
	cctx, cancel := context.WithCancel(env.ctx(t))
	cancel()
	require.Error(t, env.host.ReadLedger(cctx, func(*gorm.DB, string) error { return nil }))
	require.Error(t, env.noopWrite(cctx, env.host))
}

// A receipt for another installation must not authorize this one.
func TestFinanceWrongInstallationReceiptRefused(t *testing.T) {
	env := financeFixture(t, "owner")
	g := env.grant(time.Now().Unix()+300, true)
	g.Installation = uuid.NewString()
	env.storeRaw(t, true, env.receipt(t, g))
	ctx := env.ctx(t)
	requireDeniedRead(t, env.host, ctx)
	requireDeniedWrite(t, env.host, ctx)
}

// A receipt issued for a different module must not authorize finance.
func TestFinanceWrongModuleReceiptRefused(t *testing.T) {
	env := financeFixture(t, "owner")
	g := env.grant(time.Now().Unix()+300, true)
	g.Module = "other-module"
	env.storeRaw(t, true, env.receipt(t, g))
	ctx := env.ctx(t)
	requireDeniedRead(t, env.host, ctx)
	requireDeniedWrite(t, env.host, ctx)
}

// --- revocation serialization table ---

type revocation struct {
	name string
	sql  string
	args func(env *financeEnv) []any
}

// Each revocation must block while a write callback holds its lock, and succeed after the callback commits.
func TestFinanceRevocationSerializesWithWrite(t *testing.T) {
	cases := []revocation{
		{"membership downgrade", "UPDATE public.tenant_users SET role='viewer' WHERE tenant_id=$1 AND user_id=$2",
			func(e *financeEnv) []any { return []any{e.tenant.ID, e.user} }},
		{"membership removal", "DELETE FROM public.tenant_users WHERE tenant_id=$1 AND user_id=$2",
			func(e *financeEnv) []any { return []any{e.tenant.ID, e.user} }},
		{"user deactivate", "UPDATE public.users SET is_active=false WHERE id=$1",
			func(e *financeEnv) []any { return []any{e.user} }},
		{"tenant deactivate", "UPDATE public.tenants SET is_active=false WHERE id=$1",
			func(e *financeEnv) []any { return []any{e.tenant.ID} }},
		{"module disable", "UPDATE public.tenant_modules SET enabled=false WHERE tenant_id=$1 AND module_id='" + finance.ID + "'",
			func(e *financeEnv) []any { return []any{e.tenant.ID} }},
		{"receipt replacement", "UPDATE public.tenant_modules SET receipt='' WHERE tenant_id=$1 AND module_id='" + finance.ID + "'",
			func(e *financeEnv) []any { return []any{e.tenant.ID} }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			env := financeFixture(t, "owner")
			env.setReceipt(t, true, env.receipt(t, env.grant(time.Now().Unix()+300, true)))
			t.Cleanup(func() {
				_, _ = env.pool.Exec(context.Background(), "UPDATE public.tenants SET is_active=true WHERE id=$1", env.tenant.ID)
			})
			entered, release, writeErr := make(chan struct{}), make(chan struct{}), make(chan error, 1)
			go func() {
				writeErr <- env.host.WriteLedger(env.ctx(t), func(*gorm.DB, string) error {
					close(entered)
					<-release
					return nil
				})
			}()
			bounded(t, entered, "write callback did not start")

			// lock_timeout makes the blocked revocation fail fast, so the probe proves waiting without sleeping.
			conn, err := env.pool.Acquire(t.Context())
			require.NoError(t, err)
			defer conn.Release()
			_, err = conn.Exec(t.Context(), "SET lock_timeout = '300ms'")
			require.NoError(t, err)
			_, err = conn.Exec(t.Context(), c.sql, c.args(env)...)
			require.Error(t, err, "revocation must wait for the write lock")
			require.ErrorContains(t, err, "lock timeout")

			close(release)
			require.NoError(t, <-writeErr)
			_, err = conn.Exec(t.Context(), "SET lock_timeout = '10s'")
			require.NoError(t, err)
			_, err = conn.Exec(t.Context(), c.sql, c.args(env)...)
			require.NoError(t, err, "revocation must succeed after the write commits")
		})
	}
}

// Reverse order: a revocation commits first, so a later writer must see it and refuse.
func TestFinanceWriterAfterRevocationRefused(t *testing.T) {
	env := financeFixture(t, "owner")
	env.setReceipt(t, true, env.receipt(t, env.grant(time.Now().Unix()+300, true)))
	_, err := env.pool.Exec(t.Context(), "UPDATE public.tenant_users SET is_active=false WHERE tenant_id=$1 AND user_id=$2", env.tenant.ID, env.user)
	require.NoError(t, err)
	require.Error(t, env.noopWrite(env.ctx(t), env.host))
}

// waitForLockWaiter blocks until the backend running query containing fragment is waiting on a lock
// held by blocker. blocker is the revocation's own backend PID, so the wait is proven to be this
// test's writer blocked on this test's revocation, not an unrelated query. It is bounded.
func waitForLockWaiter(t *testing.T, env *financeEnv, fragment string, blocker int32) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var n int
		require.NoError(t, env.pool.QueryRow(t.Context(), `
			SELECT count(*) FROM pg_stat_activity a
			WHERE a.wait_event_type = 'Lock' AND a.query LIKE '%' || $1 || '%' AND $2 = ANY(pg_blocking_pids(a.pid))`,
			fragment, blocker).Scan(&n))
		if n > 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("writer never blocked on the revocation lock")
		}
		select {
		case <-t.Context().Done():
			t.Fatal("test context ended while waiting for lock")
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// An uncommitted revocation holds the membership row. The writer must block on it, and once the
// revocation commits the writer must be denied without its callback running.
func TestFinanceWriterWaitsForUncommittedRevocationThenDenied(t *testing.T) {
	env := financeFixture(t, "owner")
	env.setReceipt(t, true, env.receipt(t, env.grant(time.Now().Unix()+300, true)))
	ctx := t.Context()

	rev, err := env.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = rev.Rollback(context.Background()) }()
	var revPID int32
	require.NoError(t, rev.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&revPID))
	_, err = rev.Exec(ctx, "UPDATE public.tenant_users SET is_active=false WHERE tenant_id=$1 AND user_id=$2", env.tenant.ID, env.user)
	require.NoError(t, err)

	var called atomic.Bool
	writerCtx := env.ctx(t)
	result := make(chan error, 1)
	go func() {
		result <- env.host.WriteLedger(writerCtx, func(*gorm.DB, string) error { called.Store(true); return nil })
	}()
	waitForLockWaiter(t, env, "FOR SHARE OF tu", revPID)
	select {
	case err := <-result:
		t.Fatalf("writer finished while revocation was uncommitted: %v", err)
	default:
	}

	require.NoError(t, rev.Commit(ctx))
	select {
	case err := <-result:
		require.Error(t, err, "writer must be denied after revocation commits")
	case <-time.After(10 * time.Second):
		t.Fatal("writer did not finish after revocation committed")
	}
	require.False(t, called.Load(), "denied write must not run its callback")
}

// Stale owner claim, live viewer: the token still says owner, the database says viewer.
// Reads are allowed, writes are denied, and the write callback never runs.
func TestFinanceStaleOwnerClaimLiveViewerReadAllowedWriteDenied(t *testing.T) {
	env := financeFixture(t, "owner")
	env.setReceipt(t, true, env.receipt(t, env.grant(time.Now().Unix()+300, true)))
	_, err := env.pool.Exec(t.Context(), "UPDATE public.tenant_users SET role='viewer' WHERE tenant_id=$1 AND user_id=$2", env.tenant.ID, env.user)
	require.NoError(t, err)

	ctx := env.ctx(t)
	require.NoError(t, env.host.ReadLedger(ctx, func(*gorm.DB, string) error { return nil }))
	requireDeniedWrite(t, env.host, ctx)
}
