//go:build integration

package tenant

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestFinanceConsentRollsBackWhenAuditInsertFails(t *testing.T) {
	ctx := t.Context()
	pool := testutil.SetupTestDB(t)
	firm := testutil.CreateTestTenant(t, pool)
	owner := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.invalid")
	testutil.AddUserToTenant(t, pool, firm.ID, owner, RoleOwner)
	repo := NewRepository(pool)
	event := &TenantAuditEvent{
		ID: uuid.NewString(), TenantID: firm.ID, ActorUserID: owner,
		Action: AuditActionTenantUpdated, TargetType: AuditTargetTenant, TargetID: firm.ID,
		Metadata: map[string]string{"finance_assistant_provider": "false"}, CreatedAt: time.Now(),
	}
	require.NoError(t, repo.CreateTenantAuditEvent(ctx, event))
	event.Metadata["finance_assistant_provider"] = "true"

	_, err := repo.SetFinanceAssistantProvider(ctx, true, event)
	require.ErrorContains(t, err, "create tenant audit event")
	current, err := repo.GetTenant(ctx, firm.ID)
	require.NoError(t, err)
	require.False(t, current.Settings.FinanceAssistantProvider, "failed audit insert rolled back the opt-in")

	_, err = pool.Exec(ctx, "UPDATE public.tenant_users SET role='viewer' WHERE tenant_id=$1 AND user_id=$2", firm.ID, owner)
	require.NoError(t, err)
	_, err = NewServiceWithRepository(repo).SetFinanceAssistantProvider(ctx, firm.ID, owner, true)
	require.ErrorIs(t, err, ErrUserNotInTenant)
	events, err := repo.ListTenantAuditEvents(ctx, firm.ID, 10)
	require.NoError(t, err)
	require.Len(t, events, 1)
	require.Equal(t, "false", events[0].Metadata["finance_assistant_provider"])
}
