//go:build integration

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/credentials"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/stretchr/testify/require"
)

// The second insert violates PostgreSQL's primary key after the first audit write succeeds.
type duplicateProviderAudit struct{ tenant.Repository }

func (r duplicateProviderAudit) CreateTenantAuditEvent(ctx context.Context, event *tenant.TenantAuditEvent) error {
	if err := r.Repository.CreateTenantAuditEvent(ctx, event); err != nil {
		return err
	}
	return r.Repository.CreateTenantAuditEvent(ctx, event)
}

func TestProviderAdminWritesAndAuditRollbackTogether(t *testing.T) {
	ctx := t.Context()
	pool := testutil.SetupTestDB(t)
	firm := testutil.CreateTestTenant(t, pool)
	admin := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.invalid")
	testutil.AddUserToTenant(t, pool, firm.ID, admin, tenant.RoleAdmin)
	db, err := database.NewGormDBFromPool(ctx, pool)
	require.NoError(t, err)
	repo := tenant.NewGORMRepository(db)
	keys, err := credentials.LoadMasterKeys(func(name string) string {
		if name == credentials.EnvMasterKey {
			return "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
		}
		return ""
	}, nil)
	require.NoError(t, err)
	h := &Handlers{credentialService: credentials.NewService(pool, keys), tenantService: tenant.NewServiceWithRepository(duplicateProviderAudit{repo})}
	owner := createTestClaims(admin, "", firm.ID, tenant.RoleAdmin)
	check := func(handler http.HandlerFunc, method string, fields map[string]string, expected int) {
		t.Helper()
		req := makeAuthenticatedRequest(method, "/", map[string]any{"values": fields}, owner)
		w := httptest.NewRecorder()
		handler(w, withURLParams(req, map[string]string{"tenantID": firm.ID, "provider": "ai"}))
		require.Equal(t, expected, w.Code, w.Body.String())
	}
	count := func(table string, expected int) {
		t.Helper()
		var n int
		require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM public."+table+" WHERE tenant_id=$1", firm.ID).Scan(&n))
		require.Equal(t, expected, n, table)
	}
	values := map[string]string{"base_url": "https://provider.example", "model": "original", "api_key": "synthetic-secret"}
	check(h.PutCredentials, "PUT", values, 500)
	check(h.AcknowledgeProvider, "PUT", nil, 500)
	for _, table := range []string{"tenant_data_keys", "tenant_credentials", "tenant_provider_acknowledgements", "tenant_audit_events"} {
		count(table, 0)
	}

	h.tenantService = tenant.NewServiceWithRepository(repo)
	check(h.PutCredentials, "PUT", values, 200)
	check(h.AcknowledgeProvider, "PUT", nil, 200)
	h.tenantService = tenant.NewServiceWithRepository(duplicateProviderAudit{repo})
	check(h.PutCredentials, "PUT", map[string]string{"model": "replacement"}, 500)
	check(h.DeleteCredentials, "DELETE", nil, 500)
	check(h.WithdrawProviderAcknowledgement, "DELETE", nil, 500)
	stored, err := h.credentialService.Resolve(ctx, credentials.Call{TenantID: firm.ID, UserID: admin, Provider: "ai", Feature: "integration"})
	require.NoError(t, err)
	require.Equal(t, values, stored)
	count("tenant_audit_events", 2)

	h.tenantService = tenant.NewServiceWithRepository(repo)
	check(h.WithdrawProviderAcknowledgement, "DELETE", nil, 200)
	check(h.DeleteCredentials, "DELETE", nil, 200)
	count("tenant_credentials", 0)
	count("tenant_provider_acknowledgements", 0)
	count("tenant_audit_events", 4)
}
