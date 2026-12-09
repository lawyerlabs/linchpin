//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/credentials"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/documents"
	"github.com/lawyerlabs/linchpin/internal/modules"
	"github.com/lawyerlabs/linchpin/internal/tasks"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/stretchr/testify/require"
)

// recordingDraftProvider stands in for the assistant module's generator and the outbound
// model call. It goes through the real host DraftModel, so credentials and audit run.
type recordingDraftProvider struct {
	inputs    []moduleapi.DraftInput
	parts     [][]moduleapi.ContentPart
	afterCall func()
}

func (p *recordingDraftProvider) generator(ctx context.Context, services moduleapi.AIServices, input moduleapi.DraftInput) (string, error) {
	p.inputs = append(p.inputs, input)
	parts := []moduleapi.ContentPart{{Text: input.Instructions}}
	for i := range input.Files {
		parts = append(parts, moduleapi.ContentPart{File: &input.Files[i]})
	}
	return services.DraftModel().Generate(ctx, "Synthetic system prompt", parts)
}

func (p *recordingDraftProvider) Complete(_ context.Context, _ string, parts []moduleapi.ContentPart) (string, error) {
	p.parts = append(p.parts, parts)
	if p.afterCall != nil {
		p.afterCall()
	}
	return "Synthetic draft for human review.", nil
}

func TestAgentGenerateDraftScoped(t *testing.T) {
	previous, hadPrevious := modules.Installed[aiModuleID]
	delete(modules.Installed, aiModuleID)
	t.Cleanup(func() {
		delete(modules.Installed, aiModuleID)
		if hadPrevious {
			modules.Installed[aiModuleID] = previous
		}
	})

	ctx := t.Context()
	pool := testutil.SetupTestDB(t)
	firm := testutil.CreateTestTenant(t, pool)
	db, err := database.NewGormDBFromPool(ctx, pool)
	require.NoError(t, err)
	repo := tasks.New(db)
	members := tenant.NewGORMRepository(db)
	ownerID := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.invalid")
	testutil.AddUserToTenant(t, pool, firm.ID, ownerID, "owner")
	owner := tasks.Scope{Schema: firm.SchemaName, Tenant: firm.ID, Actor: ownerID}
	agent, err := members.CreateAgentMember(ctx, firm.ID, ownerID, "Drafting agent")
	require.NoError(t, err)
	matters := contacts.NewService(pool)
	client, err := matters.Create(ctx, firm.ID, firm.SchemaName, &contacts.CreateContactRequest{Name: "Example client", ContactType: contacts.ContactTypeCustomer})
	require.NoError(t, err)
	assigned, err := matters.CreateMatter(ctx, firm.ID, firm.SchemaName, client.ID, "Assigned matter")
	require.NoError(t, err)
	sibling, err := matters.CreateMatter(ctx, firm.ID, firm.SchemaName, client.ID, "Sibling matter")
	require.NoError(t, err)
	board, err := repo.SaveBoard(ctx, owner, "", "Work")
	require.NoError(t, err)
	column := func(name string) string {
		col, err := repo.SaveColumn(ctx, owner, tasks.Column{BoardID: board.ID, Name: name})
		require.NoError(t, err)
		return col.ID
	}
	route := auth.AgentReviewRoute{ChangesColumnID: column("Draft"), ReviewColumnID: column("Review"), ApprovedColumnID: column("Done")}
	_, err = repo.SaveColumn(ctx, owner, tasks.Column{ID: route.ChangesColumnID, BoardID: board.ID, Name: "Draft", Handoff: &tasks.ColumnHandoff{
		HandlerID: agent.ID, Instructions: "Summarize the option.", ReviewColumnID: route.ReviewColumnID, NextColumnID: route.ApprovedColumnID, BackColumnID: route.ChangesColumnID,
	}})
	require.NoError(t, err)
	item, err := repo.Create(ctx, owner, tasks.Task{BoardID: board.ID, ColumnID: route.ChangesColumnID, MatterID: assigned.ID, Title: "Draft notice", Description: "Check the attached terms."})
	require.NoError(t, err)
	store, err := documents.NewLocalStore(t.TempDir())
	require.NoError(t, err)
	files := documents.NewWorkspaceFiles(db, store)
	actor := documents.FileActor{TenantID: firm.ID, Schema: firm.SchemaName, UserID: ownerID}
	upload := func(matter, name, content string) documents.WorkspaceFile {
		f, err := files.Upload(ctx, actor, documents.FileScope{Type: "matter", ID: matter}, name, "text/plain", int64(len(content)), strings.NewReader(content))
		require.NoError(t, err)
		return f
	}
	const permittedText = "The option expires on May 15."
	visible := upload(assigned.ID, "option.txt", permittedText)
	const forbiddenText = "Private sibling matter terms."
	removed := upload(sibling.ID, "sibling.txt", forbiddenText)
	dest := documents.FileScope{Type: "task", ID: item.ID}
	_, err = files.Share(ctx, actor, removed.ID, dest)
	require.NoError(t, err)
	cred, err := repo.IssueRunner(ctx, owner, agent.ID)
	require.NoError(t, err)
	svc := auth.NewTokenService("synthetic-only", time.Hour, time.Hour)
	svc.SetAgentTokenValidator(repo)
	const providerKey = "synthetic-workspace-key-223"
	keys, err := credentials.LoadMasterKeys(func(name string) string {
		if name == credentials.EnvMasterKey {
			return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32))
		}
		return ""
	}, nil)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `UPDATE tenants SET settings=settings||'{"practice_description":"Employment law for Ontario employers."}' WHERE id=$1`, firm.ID)
	require.NoError(t, err)
	vault := credentials.NewService(pool, keys)
	require.NoError(t, vault.Put(ctx, firm.ID, ownerID, credentials.ProviderAI, map[string]string{
		credentials.FieldBaseURL: "https://provider.example.invalid", credentials.FieldAPIKey: providerKey, credentials.FieldModel: "synthetic-model",
	}))
	resolve := workspaceDraftResolver(vault)
	provider := &recordingDraftProvider{}
	var resolved []tasks.Scope
	h := &Handlers{taskRepo: repo, agentMembers: members, agentDocumentStore: store, tenantService: tenant.NewService(pool),
		draftCompleter: func(ctx context.Context, tenantID, userID string) (draftCompleter, error) {
			// Exercise the real resolver and consent audit. Replace only its outbound model call.
			if _, err := resolve(ctx, tenantID, userID); err != nil {
				return nil, err
			}
			resolved = append(resolved, tasks.Scope{Schema: firm.SchemaName, Tenant: tenantID, Actor: userID})
			return provider, nil
		}}
	router := setupRouter(&Config{}, h, svc)
	request := func(token, path string, body []byte, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/v1"+path, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Tenant-ID", uuid.NewString())
		req.Header.Set("X-User-ID", ownerID)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, want, w.Code, w.Body.String())
		return w
	}
	claim := func() tasks.RunClaim {
		var run tasks.RunClaim
		require.NoError(t, json.Unmarshal(request(cred.Token, "/agent-runs/claim", nil, http.StatusOK).Body.Bytes(), &run))
		require.NotEmpty(t, run.Token)
		return run
	}
	run := claim()
	require.NoError(t, files.Unshare(ctx, actor, removed.ID, dest))
	generate := "/agent-work/" + item.ID + "/generate-draft"
	// Without the assistant module, core has no draft generator.
	request(run.Token, generate, nil, http.StatusNotFound)
	modules.Installed.Register(moduleapi.Module{ID: aiModuleID, Version: "1", Migrations: fstest.MapFS{}, DraftGenerator: provider.generator})
	defer delete(modules.Installed, aiModuleID)
	request(cred.Token, generate, nil, http.StatusForbidden)
	request(run.Token, "/agent-work/"+uuid.NewString()+"/generate-draft", nil, http.StatusForbidden)
	require.Empty(t, resolved)
	request(run.Token, generate, nil, http.StatusServiceUnavailable)
	// The module ran, but the host refused the unacknowledged provider before any model call.
	require.Empty(t, provider.parts)
	provider.inputs = nil
	require.NoError(t, vault.Acknowledge(ctx, firm.ID, ownerID, credentials.ProviderAI))
	var output generatedAgentDraft
	require.NoError(t, json.Unmarshal(request(run.Token, generate, nil, http.StatusOK).Body.Bytes(), &output))
	request(run.Token, generate, nil, http.StatusConflict)
	require.Equal(t, []tasks.Scope{{Schema: firm.SchemaName, Tenant: firm.ID, Actor: agent.ID}}, resolved)
	require.Len(t, provider.inputs, 1)
	input := provider.inputs[0]
	require.Equal(t, "Summarize the option.", input.Instructions)
	require.Equal(t, item.Title, input.Task)
	require.Equal(t, item.Description, input.Description)
	require.Equal(t, assigned.Name, input.Matter)
	require.Equal(t, client.Name, input.Client)
	require.Equal(t, "Employment law for Ontario employers.", input.Practice)
	require.Len(t, input.Files, 1)
	require.Equal(t, visible.ID, input.Files[0].ID)
	require.Equal(t, visible.FileName, input.Files[0].Name)
	require.Equal(t, []byte(permittedText), input.Files[0].Data)
	prompt, err := json.Marshal(input)
	require.NoError(t, err)
	for _, secret := range []string{cred.Token, run.Token, providerKey, removed.ID, sibling.Name, forbiddenText} {
		require.NotContains(t, string(prompt), secret)
	}
	require.Equal(t, "Synthetic draft for human review.", output.Body)
	require.Equal(t, []string{"document:" + visible.ID}, output.SourceRefs)
	body, err := json.Marshal(map[string]any{"expected_version": 0, "body": output.Body, "source_refs": output.SourceRefs})
	require.NoError(t, err)
	request(run.Token, "/agent-work/"+item.ID+"/drafts", body, http.StatusCreated)
	review, err := repo.Review(ctx, owner, item.ID)
	require.NoError(t, err)
	require.Len(t, review.Drafts, 1)
	require.Equal(t, output.Body, review.Drafts[0].Body)
	require.Equal(t, output.SourceRefs, review.Drafts[0].SourceRefs)
	require.Equal(t, agent.ID, review.Drafts[0].CreatedBy)
	request(run.Token, generate, nil, http.StatusUnauthorized)
	_, err = repo.DecideReview(ctx, owner, item.ID, tasks.ReviewInput{Version: 1, Decision: "request_changes"})
	require.NoError(t, err)
	revoked := claim()
	_, err = files.Share(ctx, actor, removed.ID, dest)
	require.NoError(t, err)
	// A human removes a source while the remote model is generating. Suppress its result.
	provider.afterCall = func() { require.NoError(t, files.Unshare(ctx, actor, removed.ID, dest)) }
	denied := request(revoked.Token, generate, nil, http.StatusForbidden)
	require.NotContains(t, denied.Body.String(), output.Body)
	require.NotContains(t, denied.Body.String(), removed.ID)
	require.Len(t, provider.inputs, 2)
	revision := provider.inputs[1]
	require.Equal(t, output.Body, revision.PreviousDraft)
	require.Equal(t, "request_changes", revision.ReviewFeedback)
	require.Len(t, revision.Files, 2)
	require.Len(t, provider.parts, 2)
	require.Len(t, provider.parts[0], 2)
	var outcomes []string
	require.NoError(t, pool.QueryRow(ctx, `SELECT array_agg(outcome ORDER BY created_at) FROM public.provider_call_audit WHERE tenant_id=$1 AND user_id=$2 AND feature='agent_draft'`, firm.ID, agent.ID).Scan(&outcomes))
	require.Equal(t, []string{"refused", "released", "released"}, outcomes)
	require.NoError(t, repo.RevokeRunner(ctx, owner, agent.ID, cred.ID))
	request(revoked.Token, generate, nil, http.StatusUnauthorized)
	require.Len(t, resolved, 2)
	require.Len(t, provider.inputs, 2)
}
