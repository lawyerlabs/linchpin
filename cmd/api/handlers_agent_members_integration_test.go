//go:build integration

package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestAuthenticatedAgentManagement(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	workspace := testutil.CreateTestTenant(t, pool).ID
	repo := tenant.NewRepository(pool)
	tokens := auth.NewTokenService("synthetic-agent-management", time.Hour, time.Hour)
	router := setupRouter(&Config{}, &Handlers{agentMembers: repo, tenantService: tenant.NewServiceWithRepository(repo)}, tokens)
	signIn := func(role string) string {
		email := uuid.NewString() + "@example.invalid"
		id := testutil.CreateTestUser(t, pool, email)
		testutil.AddUserToTenant(t, pool, workspace, id, role)
		token, err := tokens.GenerateAccessToken(id, email, workspace, role)
		require.NoError(t, err)
		return token
	}
	owner, admin := signIn(tenant.RoleOwner), signIn(tenant.RoleAdmin)
	call := func(token, method, path string, body any, expected int) []byte {
		t.Helper()
		data, err := json.Marshal(body)
		require.NoError(t, err)
		r := httptest.NewRequest(method, "/api/v1/tenants/"+workspace+path, bytes.NewReader(data))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		require.Equal(t, expected, w.Code, w.Body.String())
		return w.Body.Bytes()
	}
	const members = "/agent-members"
	var agent tenant.AgentMember
	require.NoError(t, json.Unmarshal(call(admin, "POST", members, map[string]string{"name": "Synthetic agent"}, 201), &agent))
	require.NotEmpty(t, agent.ID)
	path := members + "/" + agent.ID
	require.Contains(t, string(call(admin, "PATCH", path, map[string]string{"name": "  Updated agent  "}, 200)), "Updated agent")
	call(admin, "PUT", members+"/pause", map[string]bool{"paused": true}, 403)
	call(owner, "PUT", members+"/pause", map[string]bool{"paused": true}, 200)
	call(admin, "PUT", "/users/"+agent.ID+"/role", map[string]string{"role": "admin"}, 400)
	call(admin, "DELETE", path, nil, 204)
	call(admin, "PUT", "/users/"+agent.ID+"/status", map[string]bool{"is_active": true}, 404)
	var roster tenant.AgentRoster
	require.NoError(t, json.Unmarshal(call(admin, "GET", members, nil, 200), &roster))
	require.True(t, roster.Paused)
	require.Len(t, roster.Agents, 1)
	require.True(t, roster.Agents[0].Revoked)
}
