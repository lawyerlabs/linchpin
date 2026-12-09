//go:build ee && integration

package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lawyerlabs/linchpin/ee/finance"
	"github.com/lawyerlabs/linchpin/internal/apitoken"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/contacts"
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
	h       *Handlers
}

func newFinanceRouterEnv(t *testing.T) *financeRouterEnv {
	t.Helper()
	pool := testutil.SetupTestDB(t)
	// Migrate each tenant schema with the finance tenant SQL, as startup does for installed modules.
	migrate := func(ctx context.Context, tx pgx.Tx, schema string) error {
		return database.MigrateTenantSchema(ctx, tx, schema, map[string]moduleapi.Module{finance.ID: finance.Module()})
	}
	// Apply Finance's public SQL (reporting groups), as startup does for installed modules.
	require.NoError(t, database.MigrateModules(t.Context(), pool, map[string]moduleapi.Module{finance.ID: finance.Module()}))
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
	h := &Handlers{moduleDB: db, licensing: lic, tenantService: tenant.NewServiceWithRepository(repo), apiTokenService: apiSvc,
		contactsService: contacts.NewService(pool)}

	env := &financeRouterEnv{t: t, pool: pool, h: h, tokens: tokens, apiSvc: apiSvc, tenant: a, other: b, install: install,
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

// postMultipartCSV posts csv as the single "file" part through the production router.
func (e *financeRouterEnv) postMultipartCSV(token, path, csvBody string) (int, []byte) {
	e.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile("file", "import.csv")
	require.NoError(e.t, err)
	_, err = io.WriteString(part, csvBody)
	require.NoError(e.t, err)
	require.NoError(e.t, mw.Close())
	req := httptest.NewRequest(http.MethodPost, path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}

// tenantTableCount counts rows in a tenant-schema table through the pool.
func (e *financeRouterEnv) tenantTableCount(tenant *testutil.TestTenant, table string) int {
	e.t.Helper()
	var n int
	require.NoError(e.t, e.pool.QueryRow(e.t.Context(), fmt.Sprintf("SELECT COUNT(*) FROM %q.%s", tenant.SchemaName, table)).Scan(&n))
	return n
}

// Accountants may preview CSV imports, but a revoked membership or viewer role cannot commit.
// The tenant table must stay empty after the refused commit.
func TestFinanceCSVCommitDeniedAfterAccessRevoked(t *testing.T) {
	cases := []struct {
		name   string
		table  string
		path   string
		csv    string
		revoke func(e *financeRouterEnv, tenantID, userID string)
	}{
		{
			name:  "assets membership revoked",
			table: "fixed_assets",
			path:  "/assets/import",
			csv: "import_key,name,purchase_date,purchase_cost,useful_life_months\n" +
				"a-1,Laptop,2026-01-01,1000.00,36\n",
			revoke: revokeMembership,
		},
		{
			name:  "expenses membership revoked",
			table: "expenses",
			path:  "/expenses/import",
			csv: "import_key,expense_date,merchant,amount,expense_account_id,payment_account_id\n" +
				"e-1,2026-11-01,Staples,120.00,EXP_ACCT,PAY_ACCT\n",
			revoke: revokeMembership,
		},
		{
			name:  "recurring membership revoked",
			table: "recurring_invoices",
			path:  "/recurring-invoices/import",
			csv: "import_key,name,contact_id,frequency,start_date,line_description,quantity,unit_price\n" +
				"r-1,Retainer,CONTACT_ID,MONTHLY,2026-04-01,Services,1,100\n",
			revoke: revokeMembership,
		},
		{
			name:  "assets role changed to viewer",
			table: "fixed_assets",
			path:  "/assets/import",
			csv: "import_key,name,purchase_date,purchase_cost,useful_life_months\n" +
				"a-2,Printer,2026-01-01,500.00,24\n",
			revoke: downgradeToViewer,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newFinanceRouterEnv(t)
			tn := env.tenant
			accountant := env.signIn(tn.ID, "accountant")
			accountantID := env.userIDFromToken(t, accountant)
			base := "/api/v1/tenants/" + tn.ID + "/modules/finance"

			// Seed through the real routes so the CSV rows reference valid accounts and contacts.
			exp := env.createAccount(accountant, base, "6100", "EXPENSE")
			pay := env.createAccount(accountant, base, "1900", "ASSET")
			contactID := uuid.NewString()
			_, err := env.pool.Exec(t.Context(), fmt.Sprintf(`INSERT INTO %q.contacts (id, tenant_id, name, contact_type) VALUES ($1,$2,'Client','CUSTOMER')`, tn.SchemaName), contactID, tn.ID)
			require.NoError(t, err)

			csv := strings.NewReplacer("EXP_ACCT", exp, "PAY_ACCT", pay, "CONTACT_ID", contactID).Replace(tc.csv)

			status, body := env.postMultipartCSV(accountant, base+tc.path+"?preview=true", csv)
			require.Equal(t, http.StatusOK, status, string(body))
			require.Equal(t, 0, env.tenantTableCount(tn, tc.table), "preview must not write")

			tc.revoke(env, tn.ID, accountantID)

			status, body = env.postMultipartCSV(accountant, base+tc.path, csv)
			require.Equal(t, http.StatusForbidden, status, string(body))
			require.Equal(t, 0, env.tenantTableCount(tn, tc.table), "refused commit must not write")
		})
	}
}

func revokeMembership(e *financeRouterEnv, tenantID, userID string) {
	_, err := e.pool.Exec(e.t.Context(), "DELETE FROM public.tenant_users WHERE tenant_id=$1 AND user_id=$2", tenantID, userID)
	require.NoError(e.t, err)
}

func downgradeToViewer(e *financeRouterEnv, tenantID, userID string) {
	_, err := e.pool.Exec(e.t.Context(), "UPDATE public.tenant_users SET role='viewer' WHERE tenant_id=$1 AND user_id=$2", tenantID, userID)
	require.NoError(e.t, err)
}

// createAccount creates a ledger account through the production route and returns its ID.
func (e *financeRouterEnv) createAccount(token, base, code, typ string) string {
	e.t.Helper()
	status, body := e.call(token, http.MethodPost, base+"/accounts", fmt.Sprintf(`{"code":%q,"name":"Acct %s","account_type":%q}`, code, code, typ))
	require.Equal(e.t, http.StatusCreated, status, string(body))
	var a struct {
		ID string `json:"id"`
	}
	require.NoError(e.t, json.Unmarshal(body, &a))
	return a.ID
}

// userIDFromToken reads the subject from a just-minted access token.
func (e *financeRouterEnv) userIDFromToken(t *testing.T, token string) string {
	t.Helper()
	claims, err := e.tokens.ValidateAccessToken(token)
	require.NoError(t, err)
	return claims.UserID
}
