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
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/tasks"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestIssuedAgentRunLifecycle(t *testing.T) {
	ctx := t.Context()
	pool := testutil.SetupTestDB(t)
	firm := testutil.CreateTestTenant(t, pool)
	db, err := database.NewGormDBFromPool(ctx, pool)
	require.NoError(t, err)
	repo := tasks.New(db)
	members := tenant.NewGORMRepository(db)
	svc := auth.NewTokenService("synthetic-run-test", time.Hour, time.Hour)
	svc.SetAgentTokenValidator(repo)
	router := setupRouter(&Config{}, &Handlers{taskRepo: repo, agentMembers: members, tenantService: tenant.NewService(pool)}, svc)
	signIn := func(role string) (string, string) {
		email := uuid.NewString() + "@example.invalid"
		id := testutil.CreateTestUser(t, pool, email)
		testutil.AddUserToTenant(t, pool, firm.ID, id, role)
		token, err := svc.GenerateAccessToken(id, email, firm.ID, role)
		require.NoError(t, err)
		return id, token
	}
	ownerID, ownerToken := signIn("owner")
	_, admin := signIn("admin")
	_, viewer := signIn("viewer")
	scope := tasks.Scope{Schema: firm.SchemaName, Tenant: firm.ID, Actor: ownerID}
	agent, err := members.CreateAgentMember(ctx, firm.ID, ownerID, "Runner test")
	require.NoError(t, err)
	request := func(token, method, path string, body []byte) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/v1"+path, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Tenant-ID", uuid.NewString())
		req.Header.Set("X-User-ID", ownerID)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	call := func(token, method, path string, body any, status int) *httptest.ResponseRecorder {
		t.Helper()
		data, err := json.Marshal(body)
		require.NoError(t, err)
		w := request(token, method, path, data)
		require.Equal(t, status, w.Code, w.Body.String())
		return w
	}
	base := "/tenants/" + firm.ID
	adminPath := base + "/agent-members/" + agent.ID
	credentials := adminPath + "/runner-credentials"
	issue := func() tasks.RunnerCredential {
		w := call(admin, "POST", credentials, nil, 201)
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		var c tasks.RunnerCredential
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &c))
		require.NotEmpty(t, c.Token)
		require.WithinDuration(t, time.Now().Add(90*24*time.Hour), c.ExpiresAt, 2*time.Minute)
		return c
	}
	call(viewer, "POST", credentials, nil, 403)
	c := issue()
	other := issue()
	require.NotContains(t, call(admin, "GET", credentials, nil, 200).Body.String(), c.Token)
	const claimPath = "/agent-runs/claim"
	call(admin, "POST", claimPath, nil, 403)
	require.Equal(t, "30", call(c.Token, "POST", claimPath, nil, 204).Header().Get("Retry-After"))
	call(c.Token, "GET", base+"/tasks", nil, 403)
	mat := contacts.NewService(pool)
	client, err := mat.Create(ctx, firm.ID, firm.SchemaName, &contacts.CreateContactRequest{Name: "Test client", ContactType: contacts.ContactTypeCustomer})
	require.NoError(t, err)
	matter, err := mat.CreateMatter(ctx, firm.ID, firm.SchemaName, client.ID, "Synthetic matter")
	require.NoError(t, err)
	board, err := repo.SaveBoard(ctx, scope, "", "Runner tests")
	require.NoError(t, err)
	col := func(name string, pos int) string {
		v, err := repo.SaveColumn(ctx, scope, tasks.Column{BoardID: board.ID, Name: name, Position: pos})
		require.NoError(t, err)
		return v.ID
	}
	draft, review, approved := col("Draft", 0), col("Review", 1), col("Approved", 2)
	task, err := repo.Create(ctx, scope, tasks.Task{BoardID: board.ID, ColumnID: draft, MatterID: matter.ID, Title: "Assigned", AssigneeUserID: &agent.ID})
	require.NoError(t, err)
	route := auth.AgentReviewRoute{ReviewColumnID: review, ApprovedColumnID: approved, ChangesColumnID: draft}
	enqueue := func(want bool) {
		q, err := repo.EnqueueAgentRun(ctx, scope, task.ID, agent.ID, "Read and draft", route)
		require.NoError(t, err)
		require.Equal(t, want, q)
	}
	claim := func(w *httptest.ResponseRecorder) tasks.RunClaim {
		var got tasks.RunClaim
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
		require.Equal(t, task.ID, got.TaskID)
		require.Equal(t, "Read and draft", got.Instructions)
		require.WithinDuration(t, time.Now().Add(24*time.Hour), got.ExpiresAt, time.Minute)
		return got
	}
	enqueue(true)
	enqueue(false)
	// A move that holds the task lock must resolve before the runner gets the handoff instructions.
	pendingMove, err := pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = pendingMove.Rollback(ctx) }()
	table, err := database.QualifiedTable(firm.SchemaName, "matter_tasks")
	require.NoError(t, err)
	_, err = pendingMove.Exec(ctx, "SELECT id FROM "+table+" WHERE id=$1 FOR UPDATE", task.ID)
	require.NoError(t, err)
	call(c.Token, "POST", claimPath, nil, 204)
	require.NoError(t, pendingMove.Rollback(ctx))
	start := make(chan struct{})
	results := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() { <-start; results <- request(c.Token, "POST", claimPath, nil) }()
	}
	close(start)
	first, second := <-results, <-results
	if first.Code != 200 {
		first, second = second, first
	}
	require.Equal(t, 200, first.Code, first.Body.String())
	require.Equal(t, 204, second.Code, second.Body.String())
	run := claim(first)
	work := "/agent-work/" + task.ID
	call(run.Token, "GET", work, nil, 200)
	call(c.Token, "GET", work, nil, 403)
	call(run.Token, "GET", "/agent-work/"+uuid.NewString(), nil, 403)
	call(run.Token, "GET", base+"/tasks", nil, 403)
	call(run.Token, "POST", claimPath, nil, 403)
	report := "/agent-runs/" + run.ID
	call(other.Token, "PATCH", report, map[string]string{}, 403)
	call(c.Token, "PATCH", report, map[string]string{}, 204)
	call(c.Token, "PATCH", report, map[string]string{"progress": "drafting"}, 204)
	call(run.Token, "PATCH", report, map[string]string{}, 403)
	w := call(admin, "GET", adminPath+"/runs", nil, 200)
	require.Contains(t, w.Body.String(), "drafting")
	require.NotContains(t, w.Body.String(), run.Token)
	call(run.Token, "POST", work+"/drafts", map[string]any{"expected_version": 0, "body": "Synthetic draft"}, 201)
	call(run.Token, "GET", work, nil, 401)
	call(c.Token, "PATCH", report, map[string]string{"status": "finished"}, 204)
	_, err = repo.DecideReview(ctx, scope, task.ID, tasks.ReviewInput{Version: 1, Decision: "request_changes"})
	require.NoError(t, err)
	next := func() tasks.RunClaim { enqueue(true); return claim(call(c.Token, "POST", claimPath, nil, 200)) }
	run = next()
	_, err = pool.Exec(ctx, "UPDATE public.agent_runs SET expires_at=now()-interval '1 minute' WHERE id=$1", run.ID)
	require.NoError(t, err)
	call(run.Token, "GET", work, nil, 401)
	require.Contains(t, call(admin, "GET", adminPath+"/runs", nil, 200).Body.String(), "Run token expired")
	run = next()
	call(ownerToken, "PUT", base+"/agent-members/pause", map[string]bool{"paused": true}, 200)
	call(c.Token, "POST", claimPath, nil, 401)
	call(run.Token, "GET", work, nil, 401)
	call(ownerToken, "PUT", base+"/agent-members/pause", map[string]bool{"paused": false}, 200)
	call(run.Token, "GET", work, nil, 401)
	call(ownerToken, "PUT", base+"/agent-members/pause", map[string]bool{"paused": true}, 200)
	enqueue(true)
	call(c.Token, "POST", claimPath, nil, 401)
	call(ownerToken, "PUT", base+"/agent-members/pause", map[string]bool{"paused": false}, 200)
	run = claim(call(c.Token, "POST", claimPath, nil, 200))
	call(admin, "DELETE", credentials+"/"+c.ID, nil, 204)
	call(run.Token, "GET", work, nil, 401)
	call(c.Token, "POST", claimPath, nil, 401)
	c = other
	run = next()
	call(c.Token, "PATCH", "/agent-runs/"+run.ID, map[string]string{"status": "failed", "progress": "model unavailable"}, 204)
	call(run.Token, "GET", work, nil, 401)
	require.Contains(t, call(admin, "GET", adminPath+"/runs", nil, 200).Body.String(), "model unavailable")
	expired := issue()
	_, err = pool.Exec(ctx, "UPDATE public.agent_runner_credentials SET expires_at=now()-interval '1 minute' WHERE id=$1", expired.ID)
	require.NoError(t, err)
	call(expired.Token, "POST", claimPath, nil, 401)
	require.NoError(t, mat.SetMatterAccess(ctx, firm.ID, firm.SchemaName, matter.ID, ownerID, true, nil))
	require.JSONEq(t, "[]", call(admin, "GET", adminPath+"/runs", nil, 200).Body.String())
	require.Contains(t, call(ownerToken, "GET", adminPath+"/runs", nil, 200).Body.String(), task.ID)
	run = next()
	call(admin, "DELETE", adminPath, nil, 204)
	call(run.Token, "GET", work, nil, 401)
	call(c.Token, "POST", claimPath, nil, 401)
	var audit int
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM public.tenant_audit_events WHERE tenant_id=$1 AND action='agent_token_used' AND target_id=$2", firm.ID, run.ID).Scan(&audit))
	// This last run was revoked before its first use. Prior authenticated calls still have audit entries.
	require.Zero(t, audit)
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM public.tenant_audit_events WHERE tenant_id=$1 AND action='agent_token_used' AND target_type='agent_run'", firm.ID).Scan(&audit))
	require.Positive(t, audit)
}
