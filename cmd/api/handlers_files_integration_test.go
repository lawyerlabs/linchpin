//go:build integration

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/documents"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestRoutedWorkspaceFiles(t *testing.T) {
	ctx := t.Context()
	pool := testutil.SetupTestDB(t)
	ws := testutil.CreateTestTenant(t, pool)
	other := testutil.CreateTestTenant(t, pool)
	sessions := auth.NewTokenService(uuid.NewString(), time.Minute, time.Hour)
	member := func(role string) (string, string) {
		email := uuid.NewString() + "@example.invalid"
		id := testutil.CreateTestUser(t, pool, email)
		testutil.AddUserToTenant(t, pool, ws.ID, id, role)
		testutil.AddUserToTenant(t, pool, other.ID, id, role)
		token, err := sessions.GenerateAccessToken(id, email, ws.ID, role)
		require.NoError(t, err)
		return id, token
	}
	owner, ownerToken := member("owner")
	viewer, viewerToken := member("viewer")
	db, err := database.NewGormDBFromPool(ctx, pool)
	require.NoError(t, err)
	store, err := documents.NewLocalStore(t.TempDir())
	require.NoError(t, err)
	contactsSvc := contacts.NewService(pool)
	c, err := contactsSvc.Create(ctx, ws.ID, ws.SchemaName, &contacts.CreateContactRequest{Name: "Synthetic file client", ContactType: contacts.ContactTypeCustomer})
	require.NoError(t, err)
	matter := func(name string, grants []string) string {
		m, err := contactsSvc.CreateMatter(ctx, ws.ID, ws.SchemaName, c.ID, name)
		require.NoError(t, err)
		require.NoError(t, contactsSvc.SetMatterAccess(ctx, ws.ID, ws.SchemaName, m.ID, owner, true, grants))
		return m.ID
	}
	source := matter("Restricted source", nil)
	destination := matter("Shared destination", []string{viewer})
	repo := documents.NewWorkspaceFiles(db, store)
	handlers := &Handlers{workspaceFiles: repo, tenantService: tenant.NewService(pool)}
	t.Setenv("DEMO_MODE", "true")
	router := setupRouter(&Config{}, handlers, sessions)
	request := func(token, tenantID, method, path, contentType string, body io.Reader, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1/tenants/"+tenantID+"/files"+path, body)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", contentType)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, "%s %s: %.300s", method, path, w.Body.String())
		return w
	}
	content := []byte("Synthetic lease\x00\xff")
	upload := func(token, kind, id string, status int) documents.WorkspaceFile {
		t.Helper()
		var data bytes.Buffer
		writer := multipart.NewWriter(&data)
		require.NoError(t, writer.WriteField("scope", kind))
		require.NoError(t, writer.WriteField("scope_id", id))
		f, err := writer.CreateFormFile("file", "lease.pdf")
		require.NoError(t, err)
		_, err = f.Write(content)
		require.NoError(t, err)
		require.NoError(t, writer.Close())
		w := request(token, ws.ID, "POST", "", writer.FormDataContentType(), &data, status)
		var file documents.WorkspaceFile
		if status == 201 {
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &file))
		}
		return file
	}
	list := func(token, workspace, path string) []documents.WorkspaceFile {
		t.Helper()
		w := request(token, workspace, "GET", path, "", nil, 200)
		var rows []documents.WorkspaceFile
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &rows))
		return rows
	}
	uploaded := upload(ownerToken, "matter", source, 201)
	require.NotEmpty(t, uploaded.ID)
	upload(viewerToken, "matter", destination, 403)
	download := "/" + uploaded.ID + "/download"
	request(viewerToken, ws.ID, "GET", download, "", nil, 404)
	request(ownerToken, other.ID, "GET", download, "", nil, 404)
	require.Empty(t, list(viewerToken, ws.ID, ""))
	require.Empty(t, list(ownerToken, other.ID, ""))
	request(ownerToken, ws.ID, "GET", "?scope=matter", "", nil, 400)
	share := func(confirmed bool, status int) {
		t.Helper()
		req := fmt.Sprintf(`{"scope":"matter","scope_id":%q,"confirmed":%t}`, destination, confirmed)
		request(ownerToken, ws.ID, "POST", "/"+uploaded.ID+"/shares", "application/json", strings.NewReader(req), status)
	}
	share(false, 400)
	require.Empty(t, list(viewerToken, ws.ID, ""))
	share(true, 200)
	share(true, 200)
	rows := list(viewerToken, ws.ID, "?scope=matter&scope_id="+destination)
	require.Len(t, rows, 1)
	require.Equal(t, uploaded.ID, rows[0].ID)
	require.Len(t, rows[0].Scopes, 1)
	require.Equal(t, destination, rows[0].Scopes[0].ID)
	result := request(viewerToken, ws.ID, "GET", download, "", nil, 200)
	require.Equal(t, content, result.Body.Bytes())
	require.Equal(t, "attachment; filename=lease.pdf", result.Header().Get("Content-Disposition"))
	require.Contains(t, result.Header().Get("Cache-Control"), "no-store")
	request(ownerToken, ws.ID, "DELETE", "/"+uploaded.ID+"/shares/matter/"+source, "", nil, 400)
	request(ownerToken, ws.ID, "DELETE", "/"+uploaded.ID+"/shares/matter/"+destination, "", nil, 204)
	request(viewerToken, ws.ID, "GET", download, "", nil, 404)
	require.Equal(t, content, request(ownerToken, ws.ID, "GET", download, "", nil, 200).Body.Bytes())

}
