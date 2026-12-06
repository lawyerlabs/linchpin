//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/documents"
	"github.com/lawyerlabs/linchpin/internal/tasks"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestAssignedAgentWork(t *testing.T) {
	ctx := context.Background()
	pool := testutil.SetupTestDB(t)
	firm := testutil.CreateTestTenant(t, pool)
	db, err := database.NewGormDBFromPool(ctx, pool)
	require.NoError(t, err)
	repo := tasks.New(db)
	agent := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.invalid")
	_, err = pool.Exec(ctx, "UPDATE users SET name='Drafting agent', password_hash='!',is_active=false WHERE id=$1", agent)
	require.NoError(t, err)
	testutil.AddUserToTenant(t, pool, firm.ID, agent, auth.RoleAgent)
	ownerID := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.invalid")
	testutil.AddUserToTenant(t, pool, firm.ID, ownerID, "owner")
	owner := tasks.Scope{Schema: firm.SchemaName, Tenant: firm.ID, Actor: ownerID}
	matters := contacts.NewService(pool)
	client, err := matters.Create(ctx, firm.ID, firm.SchemaName, &contacts.CreateContactRequest{Name: "Synthetic client", ContactType: contacts.ContactTypeCustomer})
	require.NoError(t, err)
	m, err := matters.CreateMatter(ctx, firm.ID, firm.SchemaName, client.ID, "Assigned restricted matter")
	require.NoError(t, err)
	sibling, err := matters.CreateMatter(ctx, firm.ID, firm.SchemaName, client.ID, "Unassigned sibling")
	require.NoError(t, err)
	require.NoError(t, matters.SetMatterAccess(ctx, firm.ID, firm.SchemaName, m.ID, ownerID, true, nil))
	b, err := repo.SaveBoard(ctx, owner, "", "Work")
	require.NoError(t, err)
	col := func(name string, i int) string {
		c, err := repo.SaveColumn(ctx, owner, tasks.Column{BoardID: b.ID, Name: name, Position: i})
		require.NoError(t, err)
		return c.ID
	}
	draft, next, review, approved := col("Draft", 0), col("Editing", 1), col("Review", 2), col("Approved", 3)
	task, err := repo.Create(ctx, owner, tasks.Task{BoardID: b.ID, ColumnID: draft, MatterID: m.ID, Title: "Assigned", AssigneeUserID: &agent})
	require.NoError(t, err)
	hidden, err := repo.Create(ctx, owner, tasks.Task{BoardID: b.ID, ColumnID: draft, MatterID: sibling.ID, Title: "Hidden"})
	require.NoError(t, err)
	claims := &auth.Claims{TokenKind: auth.TokenKindAgentRun, TenantID: firm.ID, UserID: agent, Role: auth.RoleAgent, TaskID: task.ID, AgentReview: &auth.AgentReviewRoute{ReviewColumnID: review, ApprovedColumnID: approved, ChangesColumnID: draft}}
	svc := auth.NewTokenService("synthetic", time.Minute, time.Hour)
	svc.SetAPITokenValidator(fixtureRunValidator{claims})
	store, err := documents.NewLocalStore(t.TempDir())
	require.NoError(t, err)
	h := &Handlers{taskRepo: repo, tenantService: tenant.NewService(pool), agentDocumentStore: store, workspaceFiles: documents.NewWorkspaceFiles(db, store)}
	t.Setenv("DEMO_MODE", "true")
	t.Setenv("DEMO_PUBLIC", "false")
	r := setupRouter(&Config{}, h, svc)
	call := func(method, path string, body any, status int) *httptest.ResponseRecorder {
		t.Helper()
		data, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequest(method, "/api/v1"+path, bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer synthetic")
		req.Header.Set("X-Tenant-ID", uuid.NewString())
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, w.Body.String())
		return w
	}
	path := "/agent-work/" + task.ID
	read := func() tasks.AgentWork {
		w := call("GET", path, nil, 200)
		var item tasks.AgentWork
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &item))
		return item
	}
	// Exercise the human Files surface and run credential over the same real storage.
	session, err := svc.GenerateAccessToken(ownerID, "owner@example.invalid", firm.ID, "owner")
	require.NoError(t, err)
	humanFiles := func(method, suffix, contentType string, body io.Reader, status int) []byte {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1/tenants/"+firm.ID+"/files"+suffix, body)
		req.Header.Set("Authorization", "Bearer "+session)
		req.Header.Set("Content-Type", contentType)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, w.Body.String())
		return w.Body.Bytes()
	}
	upload := func(kind, id, name string) documents.WorkspaceFile {
		t.Helper()
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		require.NoError(t, writer.WriteField("scope", kind))
		require.NoError(t, writer.WriteField("scope_id", id))
		file, err := writer.CreateFormFile("file", name)
		require.NoError(t, err)
		_, err = io.WriteString(file, name+" bytes")
		require.NoError(t, err)
		require.NoError(t, writer.Close())
		var attached documents.WorkspaceFile
		require.NoError(t, json.Unmarshal(humanFiles("POST", "", writer.FormDataContentType(), &body, 201), &attached))
		require.NotEmpty(t, attached.ID)
		return attached
	}
	download := func(file documents.WorkspaceFile, status int) {
		t.Helper()
		w := call("GET", path+"/documents/"+file.ID, nil, status)
		if status == 200 {
			require.Equal(t, file.FileName+" bytes", w.Body.String())
		}
	}
	direct := upload("matter", m.ID, "lease.pdf")
	taskOnly := upload("task", task.ID, "instructions.txt")
	sameMatterSibling, err := repo.Create(ctx, owner, tasks.Task{BoardID: b.ID, ColumnID: draft, MatterID: m.ID, Title: "Sibling task"})
	require.NoError(t, err)
	siblingTaskFile := upload("task", sameMatterSibling.ID, "other-instructions.txt")
	siblingMatterFile := upload("matter", sibling.ID, "other-lease.pdf")
	var humanList []documents.WorkspaceFile
	require.NoError(t, json.Unmarshal(humanFiles("GET", "?scope=matter&scope_id="+m.ID, "", nil, 200), &humanList))
	require.Len(t, humanList, 1)
	require.Equal(t, direct.ID, humanList[0].ID)
	download(direct, 200)
	download(taskOnly, 200)
	download(siblingTaskFile, 403)
	download(siblingMatterFile, 403)
	share := func(file documents.WorkspaceFile, kind, id string) {
		t.Helper()
		data, err := json.Marshal(map[string]any{"scope": kind, "scope_id": id, "confirmed": true})
		require.NoError(t, err)
		humanFiles("POST", "/"+file.ID+"/shares", "application/json", bytes.NewReader(data), 200)
	}
	unshare := func(file documents.WorkspaceFile, kind, id string) {
		t.Helper()
		humanFiles("DELETE", "/"+file.ID+"/shares/"+kind+"/"+id, "", nil, 204)
	}
	ids := func() []string {
		t.Helper()
		var files []string
		for _, doc := range read().Documents {
			files = append(files, doc.ID)
		}
		return files
	}
	require.ElementsMatch(t, []string{direct.ID, taskOnly.ID}, ids())
	share(siblingMatterFile, "task", task.ID)
	require.ElementsMatch(t, []string{direct.ID, taskOnly.ID, siblingMatterFile.ID}, ids())
	download(siblingMatterFile, 200)
	unshare(siblingMatterFile, "task", task.ID)
	download(siblingMatterFile, 403)
	docTable, err := database.QualifiedTable(firm.SchemaName, "documents")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, "UPDATE "+docTable+" SET lifecycle_status='ARCHIVED', lifecycle_actioned_at=now() WHERE tenant_id=$1 AND id=$2", firm.ID, taskOnly.ID)
	require.NoError(t, err)
	download(taskOnly, 403)
	require.Equal(t, []string{direct.ID}, ids())
	item := read()
	require.Zero(t, item.DraftVersion)
	require.Equal(t, task.ID, item.Task.ID)
	require.Equal(t, m.ID, item.Matter.ID)
	require.Equal(t, client.ID, item.Client.ID)
	require.NotContains(t, call("GET", path, nil, 200).Body.String(), sibling.Name)
	claims.TaskID = hidden.ID
	call("GET", "/agent-work/"+hidden.ID, nil, 403)
	claims.TaskID = task.ID
	configured := claims.AgentReview
	for _, bad := range []*auth.AgentReviewRoute{nil, {ReviewColumnID: review}, {ReviewColumnID: review, ApprovedColumnID: approved, ChangesColumnID: uuid.NewString()}, {ReviewColumnID: review, ApprovedColumnID: review, ChangesColumnID: draft}} {
		claims.AgentReview = bad
		call("PATCH", path+"/column", map[string]string{"column_id": approved}, 403)
		call("POST", path+"/drafts", map[string]any{"body": "Unconfigured"}, 403)
	}
	claims.AgentReview = configured
	call("PATCH", path+"/column", map[string]string{"column_id": next}, 204)
	call("PATCH", path+"/column", map[string]string{"column_id": review}, 403)
	call("PATCH", path+"/column", map[string]string{"column_id": approved}, 403)
	call("PATCH", path+"/column", map[string]string{"column_id": next, "title": "Rewritten"}, 400)
	call("POST", path+"/drafts", map[string]any{"body": "Bad transition", "review_column_id": approved}, 400)
	result := call("POST", path+"/drafts", map[string]any{"body": "Synthetic draft", "expected_version": 0}, 201)
	var state tasks.Review
	require.NoError(t, json.Unmarshal(result.Body.Bytes(), &state))
	require.False(t, state.CanReview)
	require.Equal(t, agent, state.Drafts[0].CreatedBy)
	call("PATCH", path+"/column", map[string]string{"column_id": approved}, 403)
	_, err = repo.DecideReview(ctx, owner, task.ID, tasks.ReviewInput{Version: 1, Decision: "request_changes"})
	require.NoError(t, err)
	current := read()
	require.Equal(t, 1, current.DraftVersion)
	call("POST", path+"/drafts", map[string]any{"body": "Revised draft", "expected_version": current.DraftVersion}, 201)
	require.Equal(t, 2, read().DraftVersion)
	events, err := repo.History(ctx, owner, task.ID)
	require.NoError(t, err)
	require.Equal(t, "Drafting agent", events[len(events)-1].ActorName)
	update := func(query string, args ...any) { _, err := pool.Exec(ctx, query, args...); require.NoError(t, err) }
	update("UPDATE public.tenants SET agents_paused=true WHERE id=$1", firm.ID)
	download(direct, 403)
	call("GET", path, nil, 403)
	call("POST", path+"/drafts", map[string]any{"body": "paused"}, 403)
	update("UPDATE public.tenants SET agents_paused=false WHERE id=$1", firm.ID)
	read()
	download(direct, 200)
	update("UPDATE public.tenant_users SET is_active=false WHERE tenant_id=$1 AND user_id=$2", firm.ID, agent)
	download(direct, 403)
	call("GET", path, nil, 403)
	update("UPDATE public.tenant_users SET is_active=true WHERE tenant_id=$1 AND user_id=$2", firm.ID, agent)
	_, err = repo.Patch(ctx, owner, task.ID, m.ID, map[string]json.RawMessage{"assignee_user_id": json.RawMessage("null")})
	require.NoError(t, err)
	download(direct, 403)
	call("GET", path, nil, http.StatusForbidden)
	call("PATCH", path+"/column", map[string]string{"column_id": next}, 403)
	call("POST", path+"/drafts", map[string]any{"body": "reassigned"}, 403)
}
