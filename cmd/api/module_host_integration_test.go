//go:build integration

package main

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/modules"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/stretchr/testify/require"
)

func TestModuleOperationRollback(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	workspace := testutil.CreateTestTenant(t, pool).ID
	actor := uuid.NewString()
	ctx := contextWithClaims(t.Context(), createTestClaims(actor, "", workspace, "owner"))
	_, err := pool.Exec(ctx, "INSERT INTO public.users(id,email,password_hash,name) VALUES($1,$2,'unused','owner')", actor, actor+"@example.invalid")
	require.NoError(t, err)
	defer pool.Exec(ctx, "DELETE FROM public.users WHERE id=$1", actor)
	_, err = pool.Exec(ctx, "INSERT INTO public.tenant_users(tenant_id,user_id,role) VALUES($1,$2,'owner')", workspace, actor)
	require.NoError(t, err)
	defer pool.Exec(ctx, "DELETE FROM public.tenant_users WHERE tenant_id=$1 AND user_id=$2", workspace, actor)
	db, err := database.NewGormDBFromPool(ctx, pool)
	require.NoError(t, err)
	registerSample(modules.Installed)
	defer delete(modules.Installed, "sample")
	h := moduleHost{&Handlers{moduleDB: db}, "sample"}
	stop := errors.New("operation failed")
	err = h.Transaction(ctx, func(tx moduleapi.Transaction) error {
		if err := tx.Audit("posted", "operation", "sample", nil); err != nil {
			return err
		}
		if err := tx.SaveOperationResult("sample", []byte(`{"ok":true}`)); err != nil {
			return err
		}
		return stop
	})
	require.ErrorIs(t, err, stop)
	var count int
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM public.module_operation_results WHERE tenant_id=$1", workspace).Scan(&count))
	require.Zero(t, count)
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM public.tenant_audit_events WHERE tenant_id=$1 AND action='sample.posted'", workspace).Scan(&count))
	require.Zero(t, count)
}
