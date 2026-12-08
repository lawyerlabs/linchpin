//go:build ee && integration

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/lawyerlabs/linchpin/ee/finance"
	"github.com/lawyerlabs/linchpin/internal/ai"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/modules"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/stretchr/testify/require"
)

func TestAssistantInvoiceToolRechecksLiveAccess(t *testing.T) {
	env := financeFixture(t, "owner")
	modules.Installed[finance.ID] = finance.Module()
	ctx := env.ctx(t)
	env.claims.TokenKind = auth.TokenKindAccessToken
	env.host.h.tenantService = tenant.NewServiceWithRepository(tenant.NewGORMRepository(env.db))
	host := moduleHostAI{env.host.h}
	require.NoError(t, pgx.BeginFunc(ctx, env.pool, func(tx pgx.Tx) error {
		return database.MigrateTenantSchema(ctx, tx, env.tenant.SchemaName, modules.Installed)
	}))
	grant := env.grant(time.Now().Unix()+300, true)
	env.setReceipt(t, true, env.receipt(t, grant))
	assistantGrant := grant
	assistantGrant.Scope.Module = aiModuleID
	assistantGrant.Perpetual, assistantGrant.Expires = true, 0
	_, err := env.pool.Exec(ctx, `INSERT INTO public.tenant_modules(tenant_id,module_id,revision,issued_at,receipt,enabled) VALUES($1,$2,1,0,$3,true)`,
		env.tenant.ID, aiModuleID, env.receipt(t, assistantGrant))
	require.NoError(t, err)

	_, err = host.ReadTools(ctx)
	require.ErrorIs(t, err, moduleapi.ErrFinanceSharingOff)
	_, err = env.host.h.tenantService.SetFinanceAssistantProvider(ctx, env.tenant.ID, env.user, true)
	require.NoError(t, err)
	tools, err := host.ReadTools(ctx)
	require.NoError(t, err)
	require.Len(t, tools, 1)
	require.Equal(t, "get_invoice", tools[0].Function.Name)

	schema := pgx.Identifier{env.tenant.SchemaName}.Sanitize()
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := env.pool.Exec(ctx, query, args...)
		require.NoError(t, err)
	}
	contactID, matterID, invoiceID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec(fmt.Sprintf(`INSERT INTO %s.contacts(id,tenant_id,name,contact_type) VALUES ($1,$2,'confidential name','CUSTOMER')`, schema), contactID, env.tenant.ID)
	exec(fmt.Sprintf(`INSERT INTO %s.matters(id,tenant_id,contact_id,name,restricted) VALUES ($1,$2,$3,'confidential matter',true)`, schema), matterID, env.tenant.ID, contactID)
	exec(fmt.Sprintf(`INSERT INTO %s.invoices(id,tenant_id,contact_id,matter_id,invoice_number,invoice_type,issue_date,due_date,currency,total,notes,created_by)
		VALUES ($1,$2,$3,$4,'INV-TEST','SALES','2026-11-01','2026-12-01','CAD','100.25','confidential invoice note',$5)`, schema),
		invoiceID, env.tenant.ID, contactID, matterID, env.user)
	invoke := func(ctx context.Context, id string) (json.RawMessage, error) {
		return host.InvokeReadTool(ctx, "get_invoice", json.RawMessage(fmt.Sprintf(`{"invoice_id":%q}`, id)))
	}
	allowed, err := invoke(ctx, invoiceID)
	require.NoError(t, err)
	require.JSONEq(t, `{"invoice_number":"INV-TEST","status":"DRAFT","due_date":"2026-12-01","currency":"CAD","total":"100.25"}`, string(allowed))

	otherUser := testutil.CreateTestUser(t, env.pool, uuid.NewString()+"@example.invalid")
	testutil.AddUserToTenant(t, env.pool, env.tenant.ID, otherUser, "accountant")
	other := *env.claims
	other.UserID = otherUser
	hiddenCtx := contextWithClaims(t.Context(), &other)
	_, err = invoke(hiddenCtx, invoiceID)
	require.ErrorIs(t, err, moduleapi.ErrNotFound)
	_, err = invoke(hiddenCtx, uuid.NewString())
	require.ErrorIs(t, err, moduleapi.ErrNotFound)

	otherTenant := *env.claims
	otherTenant.TenantID = uuid.NewString()
	_, err = invoke(contextWithClaims(t.Context(), &otherTenant), invoiceID)
	require.ErrorIs(t, err, moduleapi.ErrNotFound)
	nonSession := *env.claims
	nonSession.TokenKind = ""
	_, err = invoke(contextWithClaims(t.Context(), &nonSession), invoiceID)
	require.ErrorIs(t, err, moduleapi.ErrNotFound)

	exec("UPDATE public.tenant_users SET role='agent' WHERE tenant_id=$1 AND user_id=$2", env.tenant.ID, env.user)
	_, err = invoke(ctx, invoiceID)
	require.ErrorIs(t, err, moduleapi.ErrNotFound)
	exec("UPDATE public.tenant_users SET role='owner' WHERE tenant_id=$1 AND user_id=$2", env.tenant.ID, env.user)
	env.setReceipt(t, false, env.receipt(t, grant))
	_, err = invoke(ctx, invoiceID)
	require.ErrorIs(t, err, moduleapi.ErrNotFound)
	env.setReceipt(t, true, env.receipt(t, grant))
	// A revoked opt-in during provider resolution must stop before any provider transmission.
	model := &countingChatter{}
	env.host.h.chatLLM = func(context.Context, string, string, string) (ai.Chatter, string, error) {
		_, err := env.host.h.tenantService.SetFinanceAssistantProvider(ctx, env.tenant.ID, env.user, false)
		return model, "recording-test", err
	}
	_, err = host.FinanceChatModel(nil).ChatStream(ctx, ai.MatterAssistant, nil, nil, func(string) error { return nil })
	require.ErrorIs(t, err, moduleapi.ErrFinanceSharingOff)
	require.Zero(t, model.calls)
	_, err = invoke(ctx, invoiceID)
	require.ErrorIs(t, err, moduleapi.ErrNotFound)
}
