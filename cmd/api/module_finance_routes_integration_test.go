//go:build ee && integration

package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lawyerlabs/linchpin/ee/finance"
	"github.com/lawyerlabs/linchpin/internal/apitoken"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/modules"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/stretchr/testify/require"
)

// financeRouterEnv drives the production router (setupRouter) with a real TokenService, the
// real API-token validator, and the real finance module installed with a signed receipt.
type financeRouterEnv struct {
	t       *testing.T
	pool    *pgxpool.Pool
	router  http.Handler
	tokens  *auth.TokenService
	apiSvc  *apitoken.Service
	tenant  *testutil.TestTenant
	other   *testutil.TestTenant
	install string
}

func newFinanceRouterEnv(t *testing.T) *financeRouterEnv {
	t.Helper()
	pool := testutil.SetupTestDB(t)
	// Migrate each tenant schema with the finance tenant SQL, as startup does for installed modules.
	migrate := func(ctx context.Context, tx pgx.Tx, schema string) error {
		return database.MigrateTenantSchema(ctx, tx, schema, map[string]moduleapi.Module{finance.ID: finance.Module()})
	}
	a := testutil.CreateTestTenant(t, pool, migrate)
	b := testutil.CreateTestTenant(t, pool, migrate)

	prev, hadPrev := modules.Installed[finance.ID]
	modules.Installed[finance.ID] = finance.Module()
	t.Cleanup(func() {
		if hadPrev {
			modules.Installed[finance.ID] = prev
		} else {
			delete(modules.Installed, finance.ID)
		}
	})
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DELETE FROM public.tenant_modules WHERE module_id=$1", finance.ID)
	})

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	install := uuid.NewString()
	lic := modules.NewLicensingForTest(pool, install, pub, nil)
	db, err := database.NewGormDBFromPool(t.Context(), pool)
	require.NoError(t, err)

	tokens := auth.NewTokenService("synthetic-finance-routes", time.Hour, time.Hour)
	apiSvc := apitoken.NewService(pool)
	tokens.SetAPITokenValidator(apiSvc)
	repo := tenant.NewRepository(pool)
	h := &Handlers{moduleDB: db, licensing: lic, tenantService: tenant.NewServiceWithRepository(repo), apiTokenService: apiSvc}

	env := &financeRouterEnv{t: t, pool: pool, tokens: tokens, apiSvc: apiSvc, tenant: a, other: b, install: install,
		router: setupRouter(&Config{}, h, tokens)}
	for _, tn := range []*testutil.TestTenant{a, b} {
		g := modules.Grant{Scope: modules.Scope{Installation: install, Workspace: tn.ID, Module: finance.ID}, Active: true, Revision: 1, Issued: time.Now().Unix() - 60, Expires: time.Now().Unix() + 300}
		receipt, err := modules.Sign(priv, g)
		require.NoError(t, err)
		_, err = pool.Exec(t.Context(), `INSERT INTO public.tenant_modules(tenant_id,module_id,revision,issued_at,receipt,enabled) VALUES($1,$2,1,0,$3,true)
			ON CONFLICT(tenant_id,module_id) DO UPDATE SET receipt=excluded.receipt, enabled=excluded.enabled, revision=excluded.revision, issued_at=excluded.issued_at`, tn.ID, finance.ID, receipt)
		require.NoError(t, err)
	}
	return env
}

// signIn creates a user with role in tenantID and returns a bearer access token for that tenant.
func (e *financeRouterEnv) signIn(tenantID, role string) string {
	e.t.Helper()
	email := uuid.NewString() + "@example.invalid"
	id := testutil.CreateTestUser(e.t, e.pool, email)
	testutil.AddUserToTenant(e.t, e.pool, tenantID, id, role)
	token, err := e.tokens.GenerateAccessToken(id, email, tenantID, role)
	require.NoError(e.t, err)
	return token
}

// apiToken mints a real API token for userID scoped to tenantID.
func (e *financeRouterEnv) apiToken(userID, tenantID string) string {
	e.t.Helper()
	res, err := e.apiSvc.CreateToken(e.t.Context(), userID, tenantID, &apitoken.CreateRequest{Name: "finance-test"})
	require.NoError(e.t, err)
	return res.Token
}

func (e *financeRouterEnv) call(token, method, path, body string) (int, []byte) {
	e.t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}

const accountBody = `{"code":"1000","name":"Cash","account_type":"ASSET"}`

// A viewer can read through the production chain but cannot write, and the write never reaches the module.
func TestFinanceRoutesViewerDeniedWriteThroughProductionMiddleware(t *testing.T) {
	env := newFinanceRouterEnv(t)
	viewer := env.signIn(env.tenant.ID, "viewer")
	base := "/api/v1/tenants/" + env.tenant.ID + "/modules/finance"

	status, body := env.call(viewer, http.MethodPost, base+"/accounts", accountBody)
	require.Equal(t, http.StatusForbidden, status, string(body))
	status, body = env.call(viewer, http.MethodGet, base+"/accounts", "")
	require.Equal(t, http.StatusOK, status, string(body))
}

// A member of tenant B cannot reach tenant A's finance routes, even with a valid token.
func TestFinanceRoutesCrossTenantDenied(t *testing.T) {
	env := newFinanceRouterEnv(t)
	ownerB := env.signIn(env.other.ID, "owner")
	base := "/api/v1/tenants/" + env.tenant.ID + "/modules/finance"

	status, body := env.call(ownerB, http.MethodGet, base+"/accounts", "")
	require.Equal(t, http.StatusForbidden, status, string(body))
	status, body = env.call(ownerB, http.MethodPost, base+"/accounts", accountBody)
	require.Equal(t, http.StatusForbidden, status, string(body))
}

// An API token minted for tenant A works on A and is refused on tenant B.
func TestFinanceRoutesAPITokenScopedToTenant(t *testing.T) {
	env := newFinanceRouterEnv(t)
	owner := env.signIn(env.tenant.ID, "owner")
	ownerID := env.userIDFromToken(t, owner)
	tokenA := env.apiToken(ownerID, env.tenant.ID)

	okPath := "/api/v1/tenants/" + env.tenant.ID + "/modules/finance/accounts"
	status, body := env.call(tokenA, http.MethodGet, okPath, "")
	require.Equal(t, http.StatusOK, status, string(body))

	otherPath := "/api/v1/tenants/" + env.other.ID + "/modules/finance/accounts"
	status, body = env.call(tokenA, http.MethodGet, otherPath, "")
	require.Equal(t, http.StatusForbidden, status, string(body))
}

// userIDFromToken reads the subject from a just-minted access token.
func (e *financeRouterEnv) userIDFromToken(t *testing.T, token string) string {
	t.Helper()
	claims, err := e.tokens.ValidateAccessToken(token)
	require.NoError(t, err)
	return claims.UserID
}
