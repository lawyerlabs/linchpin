//go:build integration

package tenant

import (
	"context"

	"testing"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestAgentMemberLifecycle(t *testing.T) {
	ctx := context.Background()
	pool := testutil.SetupTestDB(t)
	workspace := testutil.CreateTestTenant(t, pool)
	other := testutil.CreateTestTenant(t, pool)
	actor := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.com")
	testutil.AddUserToTenant(t, pool, workspace.ID, actor, RoleOwner)
	repo := NewRepository(pool)
	_, err := repo.CreateAgentMember(ctx, workspace.ID, actor, " ")
	require.ErrorIs(t, err, ErrAgentName)
	a, err := repo.CreateAgentMember(ctx, workspace.ID, actor, "  Draft assistant  ")
	require.NoError(t, err)
	require.Equal(t, "Draft assistant", a.Name)
	u, err := repo.GetUserByID(ctx, a.ID)
	require.NoError(t, err)
	require.False(t, u.IsActive)
	require.Equal(t, "!", u.PasswordHash)
	role, err := repo.GetUserRole(ctx, workspace.ID, a.ID)
	require.NoError(t, err)
	require.Equal(t, auth.RoleAgent, role)
	svc := NewServiceWithRepository(repo)
	require.ErrorIs(t, svc.UpdateTenantUserRole(ctx, workspace.ID, a.ID, RoleAdmin), ErrAgentMembership)
	require.ErrorIs(t, svc.RemoveTenantUser(ctx, workspace.ID, a.ID), ErrAgentMembership)
	require.ErrorIs(t, repo.AddUserToTenant(ctx, other.ID, a.ID, RoleOwner), ErrAgentMembership)
	require.ErrorIs(t, repo.AddUserToTenant(ctx, workspace.ID, a.ID, RoleAdmin), ErrAgentMembership)
	require.ErrorIs(t, repo.RenameAgentMember(ctx, other.ID, actor, a.ID, "Foreign"), ErrAgentNotFound)
	require.ErrorIs(t, repo.RevokeAgentMember(ctx, other.ID, actor, a.ID), ErrAgentNotFound)
	require.ErrorIs(t, repo.RenameAgentMember(ctx, workspace.ID, actor, actor, "Human"), ErrAgentNotFound)
	require.NoError(t, repo.RenameAgentMember(ctx, workspace.ID, actor, a.ID, "Review assistant"))
	require.NoError(t, repo.SetAgentsPaused(ctx, workspace.ID, actor, true))
	roster, err := repo.AgentMembers(ctx, workspace.ID)
	require.NoError(t, err)
	require.True(t, roster.Paused)
	require.Len(t, roster.Agents, 1)
	require.Equal(t, "Review assistant", roster.Agents[0].Name)
	otherRoster, err := repo.AgentMembers(ctx, other.ID)
	require.NoError(t, err)
	require.False(t, otherRoster.Paused)
	require.Empty(t, otherRoster.Agents)
	require.NoError(t, repo.RevokeAgentMember(ctx, workspace.ID, actor, a.ID))
	require.NoError(t, repo.SetAgentsPaused(ctx, workspace.ID, actor, false))
	roster, err = repo.AgentMembers(ctx, workspace.ID)
	require.NoError(t, err)
	require.True(t, roster.Agents[0].Revoked)
	_, err = repo.GetUserRole(ctx, workspace.ID, a.ID)
	require.ErrorIs(t, err, ErrUserNotInTenant)
	require.ErrorIs(t, repo.RenameAgentMember(ctx, workspace.ID, actor, a.ID, "Rename after revoke"), ErrAgentNotFound)
	// Invalid audit actor must roll back provisioning, including its user row.
	_, err = repo.CreateAgentMember(ctx, workspace.ID, uuid.NewString(), "Unrecorded")
	require.Error(t, err)
	roster, err = repo.AgentMembers(ctx, workspace.ID)
	require.NoError(t, err)
	require.Len(t, roster.Agents, 1)
	events, err := repo.ListTenantAuditEvents(ctx, workspace.ID, 20)
	require.NoError(t, err)
	require.Len(t, events, 5)
	for _, event := range events {
		require.Equal(t, actor, event.ActorUserID)
	}
	require.ErrorIs(t, svc.SetTenantUserActive(ctx, workspace.ID, a.ID, true), ErrAgentMembership)
}
