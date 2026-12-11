//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/apitoken"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/tasks"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestRoutedTaskDeadlines(t *testing.T) {
	ctx := context.Background()
	pool := testutil.SetupTestDB(t)
	firm := testutil.CreateTestTenant(t, pool)
	member := func(role string) string {
		u := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.com")
		_, err := pool.Exec(ctx, "INSERT INTO public.tenant_users(tenant_id,user_id,role) VALUES ($1,$2,$3)", firm.ID, u, role)
		require.NoError(t, err)
		return u
	}
	owner, viewer := member("owner"), member("viewer")
	db, err := database.NewGormDBFromPool(ctx, pool)
	require.NoError(t, err)
	h := &Handlers{taskRepo: tasks.New(db), tenantService: tenant.NewService(pool)}
	router := chi.NewRouter()
	sessions := auth.NewTokenService(uuid.NewString(), time.Hour, time.Hour)
	tokens := apitoken.NewService(pool)
	sessions.SetAPITokenValidator(tokens)
	router.Use(sessions.Middleware)
	router.Route("/tenants/{tenantID}", func(r chi.Router) {
		r.Use(h.TenantContext)
		r.Use(h.RequireTenantWritePermission)
		registerTaskRoutes(r, h)
	})
	callToken := func(method, url string, body any, bearer string, status int) []byte {
		data, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequest(method, "/tenants/"+firm.ID+url, bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer "+bearer)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, w.Body.String())
		return w.Body.Bytes()
	}
	call := func(method, url string, body any, id, role string, status int) []byte {
		access, err := sessions.GenerateAccessToken(id, "user@example.com", firm.ID, role)
		require.NoError(t, err)
		return callToken(method, url, body, access, status)
	}
	svc := contacts.NewService(pool)
	c, err := svc.Create(ctx, firm.ID, firm.SchemaName, &contacts.CreateContactRequest{Name: "Example", ContactType: contacts.ContactTypeCustomer})
	require.NoError(t, err)
	m, err := svc.CreateMatter(ctx, firm.ID, firm.SchemaName, c.ID, "Example")
	require.NoError(t, err)
	var starters []tasks.Starter
	require.NoError(t, json.Unmarshal(call("GET", "/starter-templates", nil, viewer, "viewer", 200), &starters))
	require.NotEmpty(t, starters)
	call("POST", "/starter-templates/wills/install", nil, viewer, "viewer", 403)
	call("POST", "/starter-templates/missing/install", nil, owner, "owner", 404)
	var installed tasks.StarterInstall
	require.NoError(t, json.Unmarshal(call("POST", "/starter-templates/wills/install", nil, owner, "owner", 201), &installed))
	require.Equal(t, "Wills", installed.Board.Name)
	require.Len(t, installed.Columns, 5)
	require.True(t, installed.Columns[4].Completed)
	call("POST", "/starter-templates/wills/install", nil, owner, "owner", 409)
	var applied []tasks.Task
	require.NoError(t, json.Unmarshal(call("POST", "/matters/"+m.ID+"/task-templates/"+installed.Template.ID+"/apply", nil, owner, "owner", 201), &applied))
	require.Len(t, applied, len(installed.Template.Items))
	var b tasks.Board
	require.NoError(t, json.Unmarshal(call("POST", "/task-boards", map[string]any{"name": "Example"}, owner, "owner", 201), &b))
	var col tasks.Column
	require.NoError(t, json.Unmarshal(call("POST", "/task-boards/"+b.ID+"/columns", map[string]any{"name": "Review"}, owner, "owner", 201), &col))
	due := time.Now().AddDate(0, 0, -3).Format(time.DateOnly)
	body := map[string]any{"title": "Review", "due_date": due, "assignee_user_id": viewer, "board_id": b.ID, "column_id": col.ID}
	var task tasks.Task
	require.NoError(t, json.Unmarshal(call("POST", "/matters/"+m.ID+"/tasks", body, owner, "owner", 201), &task))
	var filed tasks.Task
	require.NoError(t, json.Unmarshal(call("POST", "/matters/"+m.ID+"/tasks", map[string]any{"title": "Filed", "board_id": installed.Board.ID, "column_id": installed.Columns[4].ID}, owner, "owner", 201), &filed))
	var open tasks.Page
	require.NoError(t, json.Unmarshal(call("GET", "/matters/"+m.ID+"/tasks?incomplete=true&limit=200", nil, owner, "owner", 200), &open))
	ids := map[string]bool{}
	for _, item := range open.Items {
		ids[item.ID] = true
	}
	require.True(t, ids[task.ID])
	require.False(t, ids[filed.ID])
	call("GET", "/matters/"+m.ID+"/tasks?incomplete=maybe", nil, owner, "owner", 400)
	call("PATCH", "/tasks/"+task.ID, map[string]any{"title": "Updated"}, viewer, "viewer", 403)
	path := "/tasks/" + task.ID
	call("PUT", path+"/pin", nil, viewer, "viewer", 200)
	call("PATCH", path, map[string]any{"high_priority": true}, viewer, "viewer", 403)
	var marked tasks.Task
	require.NoError(t, json.Unmarshal(call("PATCH", path, map[string]any{"high_priority": true}, owner, "owner", 200), &marked))
	require.True(t, marked.HighPriority)
	require.False(t, marked.Pinned)
	var page tasks.Page
	require.NoError(t, json.Unmarshal(call("GET", "/deadlines?period=overdue", nil, viewer, "viewer", 200), &page))
	require.EqualValues(t, 1, page.Total)
	require.True(t, page.Items[0].Pinned)
	require.True(t, page.Items[0].HighPriority)
	call("DELETE", path+"/pin", nil, viewer, "viewer", 204)
	t.Run("versioned review", func(t *testing.T) {
		admin := member("admin")
		var changes, approved tasks.Column
		for name, target := range map[string]*tasks.Column{"Revise": &changes, "Approved": &approved} {
			require.NoError(t, json.Unmarshal(call("POST", "/task-boards/"+b.ID+"/columns", map[string]any{"name": name}, owner, "owner", 201), target))
		}
		stageInput := map[string]any{"title": "Matter stage", "whole_matter": true, "board_id": b.ID, "column_id": col.ID}
		var stage tasks.Task
		require.NoError(t, json.Unmarshal(call("POST", "/matters/"+m.ID+"/tasks", stageInput, owner, "owner", 201), &stage))
		require.True(t, stage.WholeMatter)
		call("POST", "/matters/"+m.ID+"/tasks", stageInput, owner, "owner", 409)
		call("PATCH", "/tasks/"+stage.ID, map[string]any{"whole_matter": false}, owner, "owner", 200)
		call("POST", "/matters/"+m.ID+"/tasks", stageInput, owner, "owner", 201)
		require.NoError(t, json.Unmarshal(call("GET", "/matters/"+m.ID+"/tasks?whole_matter=true", nil, owner, "owner", 200), &page))
		require.Len(t, page.Items, 1)
		require.NotEqual(t, stage.ID, page.Items[0].ID)
		path := "/tasks/" + task.ID
		request := tasks.DraftSubmission{Body: "A synthetic draft.", SourceRefs: []string{"Synthetic brief"}, ReviewColumnID: col.ID, ApprovedColumnID: approved.ID, ChangesColumnID: changes.ID}
		call("POST", path+"/drafts", request, owner, "owner", 201)
		call("POST", path+"/drafts", request, owner, "owner", 409)
		review := tasks.ReviewInput{Version: 1, Decision: "approve"}
		call("POST", path+"/review", review, viewer, "viewer", 403)
		token, err := tokens.CreateToken(ctx, admin, firm.ID, &apitoken.CreateRequest{Name: "Synthetic integration"})
		require.NoError(t, err)
		var apiView tasks.Review
		require.NoError(t, json.Unmarshal(callToken("GET", path+"/review", nil, token.Token, 200), &apiView))
		require.False(t, apiView.CanReview)
		callToken("PUT", path+"/pin", nil, token.Token, 403)
		callToken("GET", "/tasks?needs_my_review=true", nil, token.Token, 403)
		callToken("POST", path+"/review", review, token.Token, 403)
		call("POST", path+"/review", map[string]any{"version": 1, "decision": "approve", "reviewer_id": owner}, admin, "admin", 400)
		call("PATCH", path, map[string]any{"column_id": approved.ID}, admin, "admin", 409)
		require.NoError(t, json.Unmarshal(call("GET", "/tasks?needs_my_review=true", nil, admin, "admin", 200), &page))
		require.EqualValues(t, 1, page.Total)
		var result tasks.Review
		require.NoError(t, json.Unmarshal(call("POST", path+"/review", review, admin, "admin", 200), &result))
		require.Len(t, result.Decisions, 1)
		require.Equal(t, admin, result.Decisions[0].ReviewerID)
		call("POST", path+"/review", review, admin, "admin", 409)
		call("GET", "/tasks?needs_my_review=garbage", nil, admin, "admin", 400)
		require.NoError(t, json.Unmarshal(call("GET", "/matters/"+m.ID+"/tasks?pending_review=true", nil, admin, "admin", 200), &page))
		require.Zero(t, page.Total)
	})
	require.NoError(t, svc.SetMatterAccess(ctx, firm.ID, firm.SchemaName, m.ID, owner, true, nil))
	require.NoError(t, json.Unmarshal(call("GET", "/deadlines?period=overdue", nil, viewer, "viewer", 200), &page))
	require.Zero(t, page.Total)
	require.Empty(t, page.Items)
	call("PUT", path+"/pin", nil, viewer, "viewer", 404)
	denied := call("GET", "/tasks/"+task.ID, nil, viewer, "viewer", 404)
	missing := call("GET", "/tasks/"+uuid.NewString(), nil, viewer, "viewer", 404)
	require.Equal(t, missing, denied)
	require.Equal(t, call("GET", "/tasks/"+uuid.NewString()+"/review", nil, viewer, "viewer", 404),
		call("GET", "/tasks/"+task.ID+"/review", nil, viewer, "viewer", 404))
	call(http.MethodGet, "/matters/"+uuid.NewString()+"/tasks/"+task.ID, nil, owner, "owner", 404)
}
