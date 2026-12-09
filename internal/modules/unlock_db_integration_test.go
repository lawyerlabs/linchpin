//go:build integration

package modules

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/stretchr/testify/require"
)

// The receipt is stored only inside the admin-checked transaction, so a viewer cannot persist one.
func TestSetModuleEnabledWithReceiptRequiresAdmin(t *testing.T) {
	db := testutil.SetupTestDB(t)
	ctx := t.Context()
	workspace := testutil.CreateTestTenant(t, db).ID
	owner := testutil.CreateTestUser(t, db, uuid.NewString()+"@example.invalid")
	viewer := testutil.CreateTestUser(t, db, uuid.NewString()+"@example.invalid")
	testutil.AddUserToTenant(t, db, workspace, owner, "owner")
	testutil.AddUserToTenant(t, db, workspace, viewer, "viewer")
	seedUnlockRow(t, db, workspace)

	_, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	now := time.Now().Unix()
	receipt, err := Sign(priv, Grant{Scope: Scope{Installation: uuid.NewString(), Workspace: workspace, Module: PerpetualModule}, Active: true, Revision: 1, Issued: now, Expires: 0, Perpetual: true})
	require.NoError(t, err)
	ok := func(string) error { return nil }

	require.ErrorIs(t, database.SetModuleEnabledWithReceipt(ctx, db, workspace, PerpetualModule, viewer, receipt, 1, now, ok), database.ErrModuleAdminRequired)
	enabled, stored, err := database.ModuleReceipt(ctx, db, workspace, PerpetualModule)
	require.NoError(t, err)
	require.False(t, enabled)
	require.Empty(t, stored, "a viewer must not persist a receipt")

	require.NoError(t, database.SetModuleEnabledWithReceipt(ctx, db, workspace, PerpetualModule, owner, receipt, 1, now, ok))
	enabled, stored, err = database.ModuleReceipt(ctx, db, workspace, PerpetualModule)
	require.NoError(t, err)
	require.True(t, enabled)
	require.Equal(t, receipt, stored)
}

// A failed verify rolls back the receipt write, so a rejected receipt is never persisted.
func TestSetModuleEnabledWithReceiptRollsBackOnVerifyFailure(t *testing.T) {
	db := testutil.SetupTestDB(t)
	ctx := t.Context()
	workspace := testutil.CreateTestTenant(t, db).ID
	owner := testutil.CreateTestUser(t, db, uuid.NewString()+"@example.invalid")
	testutil.AddUserToTenant(t, db, workspace, owner, "owner")
	seedUnlockRow(t, db, workspace)

	err := database.SetModuleEnabledWithReceipt(ctx, db, workspace, PerpetualModule, owner, "bogus", 1, 1, func(string) error { return ErrNoEntitlement })
	require.ErrorIs(t, err, ErrNoEntitlement)
	enabled, stored, err := database.ModuleReceipt(ctx, db, workspace, PerpetualModule)
	require.NoError(t, err)
	require.False(t, enabled)
	require.Empty(t, stored, "the receipt write must roll back with the failed enable")
}

// seedUnlockRow creates the module requirement and the workspace row the enable path updates, with no receipt.
func seedUnlockRow(t *testing.T, db *pgxpool.Pool, workspace string) {
	t.Helper()
	ctx := t.Context()
	_, err := db.Exec(ctx, "INSERT INTO public.module_requirements(module_id) VALUES($1) ON CONFLICT DO NOTHING", PerpetualModule)
	require.NoError(t, err)
	_, err = db.Exec(ctx, "INSERT INTO public.tenant_modules(tenant_id,module_id,revision,issued_at,receipt) VALUES($1,$2,0,0,'') ON CONFLICT DO NOTHING", workspace, PerpetualModule)
	require.NoError(t, err)
	// Enabled rows left behind would be refreshed by other tests' heartbeats on a shared database.
	t.Cleanup(func() {
		_, _ = db.Exec(context.Background(), "DELETE FROM public.tenant_modules WHERE tenant_id=$1", workspace)
	})
}
