package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/credentials"
	"github.com/lawyerlabs/linchpin/internal/models"
	"github.com/lawyerlabs/linchpin/internal/tenant"
)

// memoryCredentialRepo is a small in-memory credentials.Repository for handler tests.
type memoryCredentialRepo struct {
	dataKeys map[string]models.TenantDataKey
	creds    map[string]models.TenantCredential
	acks     map[string]models.TenantProviderAcknowledgement
	assigns  map[string]models.AgentModelAssignment
	audits   []models.ProviderCallAudit
	failAll  error
}

func (m *memoryCredentialRepo) InTransaction(ctx context.Context, fn func(context.Context) error) error {
	keys, credentials, acknowledgements, assignments := maps.Clone(m.dataKeys), maps.Clone(m.creds), maps.Clone(m.acks), maps.Clone(m.assigns)
	if err := fn(ctx); err != nil {
		m.dataKeys, m.creds, m.acks, m.assigns = keys, credentials, acknowledgements, assignments
		return err
	}
	return nil
}

func newMemoryCredentialRepo() *memoryCredentialRepo {
	return &memoryCredentialRepo{dataKeys: map[string]models.TenantDataKey{}, creds: map[string]models.TenantCredential{}, acks: map[string]models.TenantProviderAcknowledgement{}, assigns: map[string]models.AgentModelAssignment{}}
}

func (m *memoryCredentialRepo) GetDataKey(_ context.Context, tenantID string) (*models.TenantDataKey, error) {
	if m.failAll != nil {
		return nil, m.failAll
	}
	key, ok := m.dataKeys[tenantID]
	if !ok {
		return nil, credentials.ErrNotFound
	}
	return &key, nil
}
func (m *memoryCredentialRepo) CreateDataKey(_ context.Context, key *models.TenantDataKey) error {
	m.dataKeys[key.TenantID] = *key
	return nil
}
func (m *memoryCredentialRepo) ListDataKeys(context.Context) ([]models.TenantDataKey, error) {
	return nil, nil
}
func (m *memoryCredentialRepo) UpdateDataKey(context.Context, *models.TenantDataKey) error {
	return nil
}
func (m *memoryCredentialRepo) ListCredentials(_ context.Context, tenantID string) ([]models.TenantCredential, error) {
	if m.failAll != nil {
		return nil, m.failAll
	}
	var rows []models.TenantCredential
	for _, row := range m.creds {
		if row.TenantID == tenantID {
			rows = append(rows, row)
		}
	}
	return rows, nil
}
func (m *memoryCredentialRepo) UpsertCredentials(_ context.Context, rows []models.TenantCredential) error {
	for _, row := range rows {
		m.creds[row.TenantID+"|"+row.Provider+"|"+row.Field] = row
	}
	return nil
}
func (m *memoryCredentialRepo) DeleteProvider(_ context.Context, tenantID, provider string) (int64, error) {
	var n int64
	for key, row := range m.creds {
		if row.TenantID == tenantID && row.Provider == provider {
			delete(m.creds, key)
			n++
		}
	}
	return n, nil
}
func (m *memoryCredentialRepo) ListAcknowledgements(_ context.Context, tenantID string) ([]models.TenantProviderAcknowledgement, error) {
	if m.failAll != nil {
		return nil, m.failAll
	}
	var rows []models.TenantProviderAcknowledgement
	for _, row := range m.acks {
		if row.TenantID == tenantID {
			rows = append(rows, row)
		}
	}
	return rows, nil
}
func (m *memoryCredentialRepo) UpsertAcknowledgement(_ context.Context, ack *models.TenantProviderAcknowledgement) error {
	if m.failAll != nil {
		return m.failAll
	}
	m.acks[ack.TenantID+"|"+ack.Provider] = *ack
	return nil
}
func (m *memoryCredentialRepo) DeleteAcknowledgement(_ context.Context, tenantID, provider string) (int64, error) {
	if _, ok := m.acks[tenantID+"|"+provider]; !ok {
		return 0, nil
	}
	delete(m.acks, tenantID+"|"+provider)
	return 1, nil
}
func (m *memoryCredentialRepo) ListAssignments(_ context.Context, tenantID string) ([]models.AgentModelAssignment, error) {
	var rows []models.AgentModelAssignment
	for _, row := range m.assigns {
		if row.TenantID == tenantID {
			rows = append(rows, row)
		}
	}
	return rows, nil
}
func (m *memoryCredentialRepo) GetAssignment(_ context.Context, tenantID, agentID string) (*models.AgentModelAssignment, error) {
	row, ok := m.assigns[tenantID+"|"+agentID]
	if !ok {
		return nil, credentials.ErrNotFound
	}
	return &row, nil
}
func (m *memoryCredentialRepo) UpsertAssignment(_ context.Context, row *models.AgentModelAssignment) error {
	m.assigns[row.TenantID+"|"+row.AgentID] = *row
	return nil
}
func (m *memoryCredentialRepo) DeleteAssignment(_ context.Context, tenantID, agentID string) (int64, error) {
	if _, ok := m.assigns[tenantID+"|"+agentID]; !ok {
		return 0, nil
	}
	delete(m.assigns, tenantID+"|"+agentID)
	return 1, nil
}
func (m *memoryCredentialRepo) InsertCallAudit(_ context.Context, row *models.ProviderCallAudit) error {
	m.audits = append(m.audits, *row)
	return nil
}

func testCredentialService(t *testing.T) (*credentials.Service, *memoryCredentialRepo) {
	t.Helper()
	keys, err := credentials.LoadMasterKeys(func(name string) string {
		if name == credentials.EnvMasterKey {
			return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{4}, 32))
		}
		return ""
	}, nil)
	require.NoError(t, err)
	repo := newMemoryCredentialRepo()
	return credentials.NewServiceWithRepository(repo, keys), repo
}

func setupCredentialHandlers(t *testing.T) (*Handlers, *memoryCredentialRepo, *mockTenantRepository) {
	t.Helper()
	svc, repo := testCredentialService(t)
	tenantRepo := newMockTenantRepository()
	return &Handlers{credentialService: svc, tenantService: tenant.NewServiceWithRepository(tenantRepo)}, repo, tenantRepo
}

func credentialRequest(method, provider string, body any, claims *auth.Claims) *http.Request {
	params := map[string]string{"tenantID": "tenant-1"}
	if provider != "" {
		params["provider"] = provider
	}
	return withURLParams(makeAuthenticatedRequest(method, "/tenants/tenant-1/credentials", body, claims), params)
}

const handlerTestSecret = "sk-handler-secret-123456"

func TestCredentialHandlersLifecycle(t *testing.T) {
	h, repo, tenantRepo := setupCredentialHandlers(t)
	admin := createTestClaims("admin-1", "admin@example.com", "tenant-1", tenant.RoleAdmin)

	call := func(handler http.HandlerFunc, method, provider string, body any) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		handler(w, credentialRequest(method, provider, body, admin))
		return w
	}

	w := call(h.PutCredentials, http.MethodPut, "ai", map[string]any{"values": map[string]string{"base_url": "https://llm.example", "model": "m1", "api_key": handlerTestSecret}})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Len(t, repo.creds, 3)
	event := tenantRepo.auditEvents["tenant-1"][0]
	require.Equal(t, tenant.AuditActionProviderKeysUpdated, event.Action)
	require.Equal(t, "api_key,base_url,model", event.Metadata["fields"])
	require.NotContains(t, mustJSON(t, event), handlerTestSecret)

	w = call(h.AcknowledgeProvider, http.MethodPut, "ai", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	w = call(h.ListCredentials, http.MethodGet, "", nil)
	require.Equal(t, http.StatusOK, w.Code)
	require.NotContains(t, w.Body.String(), handlerTestSecret)
	var statuses []credentials.ProviderStatus
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &statuses))
	require.True(t, statuses[0].Configured)
	require.Equal(t, "admin-1", statuses[0].Acknowledgement.AcknowledgedBy)
	require.Equal(t, "3456", statuses[0].Fields[2].Last4)

	w = call(h.WithdrawProviderAcknowledgement, http.MethodDelete, "ai", nil)
	require.Equal(t, http.StatusOK, w.Code)
	w = call(h.WithdrawProviderAcknowledgement, http.MethodDelete, "ai", nil)
	require.Equal(t, http.StatusNotFound, w.Code)

	w = call(h.DeleteCredentials, http.MethodDelete, "ai", nil)
	require.Equal(t, http.StatusOK, w.Code)
	require.Empty(t, repo.creds)
	w = call(h.DeleteCredentials, http.MethodDelete, "ai", nil)
	require.Equal(t, http.StatusNotFound, w.Code)
	require.Len(t, tenantRepo.auditEvents["tenant-1"], 4)
}

func TestCredentialHandlersAuthorization(t *testing.T) {
	h, _, _ := setupCredentialHandlers(t)
	handlers := map[string]http.HandlerFunc{
		"list": h.ListCredentials, "put": h.PutCredentials, "delete": h.DeleteCredentials,
		"ack": h.AcknowledgeProvider, "withdraw": h.WithdrawProviderAcknowledgement,
	}
	cases := []struct {
		name   string
		claims *auth.Claims
		status int
		body   string
	}{
		{"viewer", createTestClaims("u", "u@example.com", "tenant-1", tenant.RoleViewer), http.StatusForbidden, "owners and admins"},
		{"accountant", createTestClaims("u", "u@example.com", "tenant-1", tenant.RoleAccountant), http.StatusForbidden, "owners and admins"},
		{"api token", &auth.Claims{UserID: "u", TenantID: "tenant-1", Role: tenant.RoleOwner, TokenKind: auth.TokenKindAPIToken}, http.StatusForbidden, "API tokens cannot manage provider keys"},
	}
	for _, tc := range cases {
		for name, handler := range handlers {
			t.Run(tc.name+" "+name, func(t *testing.T) {
				w := httptest.NewRecorder()
				handler(w, credentialRequest(http.MethodPut, "ai", map[string]any{"values": map[string]string{"api_key": "x"}}, tc.claims))
				require.Equal(t, tc.status, w.Code)
				require.Contains(t, w.Body.String(), tc.body)
			})
		}
	}

	w := httptest.NewRecorder()
	h.ListCredentials(w, withURLParams(httptest.NewRequest(http.MethodGet, "/", nil), map[string]string{"tenantID": "tenant-1"}))
	require.Equal(t, http.StatusUnauthorized, w.Code)

	h.credentialService = credentials.NewServiceWithRepository(newMemoryCredentialRepo(), nil)
	w = httptest.NewRecorder()
	h.ListCredentials(w, credentialRequest(http.MethodGet, "", nil, createTestClaims("a", "a@example.com", "tenant-1", tenant.RoleOwner)))
	require.Equal(t, http.StatusServiceUnavailable, w.Code)
	require.Contains(t, w.Body.String(), credentials.EnvMasterKey)
}

func TestCredentialHandlersErrors(t *testing.T) {
	h, repo, tenantRepo := setupCredentialHandlers(t)
	owner := createTestClaims("owner-1", "o@example.com", "tenant-1", tenant.RoleOwner)
	run := func(handler http.HandlerFunc, provider string, body any) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		handler(w, credentialRequest(http.MethodPut, provider, body, owner))
		return w
	}

	w := httptest.NewRecorder()
	req := credentialRequest(http.MethodPut, "ai", nil, owner)
	req.Body = http.NoBody
	h.PutCredentials(w, req)
	require.Equal(t, http.StatusBadRequest, w.Code)
	require.Contains(t, w.Body.String(), "Invalid request body")

	w = run(h.PutCredentials, "ai", map[string]any{"values": map[string]string{"api_key": handlerTestSecret}})
	require.Equal(t, http.StatusBadRequest, w.Code)
	require.Contains(t, w.Body.String(), "Base URL is required")
	require.NotContains(t, w.Body.String(), handlerTestSecret)

	w = run(h.PutCredentials, "nope", map[string]any{"values": map[string]string{"x": "y"}})
	require.Equal(t, http.StatusNotFound, w.Code)
	w = run(h.AcknowledgeProvider, "nope", nil)
	require.Equal(t, http.StatusNotFound, w.Code)

	w = run(h.PutCredentials, "ai", map[string]any{"values": map[string]string{"api_key": strings.Repeat("k", 70<<10)}})
	require.Equal(t, http.StatusBadRequest, w.Code, "oversized bodies are rejected before parsing")

	// Seed records so failed delete and withdrawal exercise their audit paths.
	valid := map[string]any{"values": map[string]string{"base_url": "https://llm.example", "model": "m", "api_key": handlerTestSecret}}
	require.Equal(t, http.StatusOK, run(h.PutCredentials, "ai", valid).Code)
	require.Equal(t, http.StatusOK, run(h.AcknowledgeProvider, "ai", nil).Code)
	tenantRepo.createAuditEventErr = errors.New("audit down")
	for _, handler := range []http.HandlerFunc{h.PutCredentials, h.AcknowledgeProvider, h.WithdrawProviderAcknowledgement, h.DeleteCredentials} {
		require.Equal(t, http.StatusInternalServerError, run(handler, "ai", valid).Code)
	}
	tenantRepo.createAuditEventErr = nil

	repo.failAll = errors.New("db down")
	for name, handler := range map[string]http.HandlerFunc{"list": h.ListCredentials, "put": h.PutCredentials, "ack": h.AcknowledgeProvider} {
		w = run(handler, "ai", valid)
		require.Equal(t, http.StatusInternalServerError, w.Code, name)
		require.NotContains(t, w.Body.String(), "db down", name)
	}
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	require.NoError(t, err)
	return string(encoded)
}

func (m *memoryCredentialRepo) LockProvider(context.Context, string, string) error { return nil }
