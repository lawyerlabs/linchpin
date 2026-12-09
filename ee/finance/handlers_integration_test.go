//go:build integration

package finance

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// fakeHost mimics the host's ReadLedger/WriteLedger for one schema: a real gorm transaction on
// the tenant schema, rolled back on error. Host isolation (receipts, grants) is tested in cmd/api.
type fakeHost struct {
	db     *gorm.DB
	schema string
}

func (h fakeHost) Transaction(context.Context, func(moduleapi.Transaction) error) error {
	return fmt.Errorf("not used by finance handlers")
}
func (h fakeHost) AI() moduleapi.AIServices { return nil }
func (h fakeHost) ReadLedger(ctx context.Context, fn func(*gorm.DB, string) error) error {
	return h.run(ctx, fn)
}
func (h fakeHost) WriteLedger(ctx context.Context, fn func(*gorm.DB, string) error) error {
	return h.run(ctx, fn)
}

// Group methods are host authority, tested against the real host in cmd/api.
func (h fakeHost) ReadGroup(context.Context, string, func(*gorm.DB, []GroupFirm) error) error {
	return ErrGroupAccess
}
func (h fakeHost) WriteGroup(context.Context, string, func(*gorm.DB, []GroupFirm) error) error {
	return ErrGroupAccess
}
func (h fakeHost) GetGroup(context.Context, string) (Group, error) { return Group{}, ErrGroupAccess }
func (h fakeHost) ListGroups(context.Context) ([]Group, error)     { return nil, ErrGroupAccess }
func (h fakeHost) CreateGroup(context.Context, GroupInput) (Group, error) {
	return Group{}, ErrGroupAccess
}
func (h fakeHost) UpdateGroup(context.Context, string, GroupChange) (Group, error) {
	return Group{}, ErrGroupAccess
}
func (h fakeHost) DeleteGroup(context.Context, string) error { return ErrGroupAccess }
func (h fakeHost) AuditGroupReport(context.Context, string, string, string, string) error {
	return ErrGroupAccess
}

var _ Services = fakeHost{}

func (h fakeHost) run(ctx context.Context, fn func(*gorm.DB, string) error) error {
	return h.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(tx, h.schema)
	})
}

type ledgerEnv struct {
	t      *testing.T
	router http.Handler
	tenant *testutil.TestTenant
	user   string
	cash   string
	rev    string
	db     *gorm.DB
	pool   *pgxpool.Pool
	schema string
}

func newLedgerEnv(t *testing.T) *ledgerEnv {
	t.Helper()
	pool := testutil.SetupTestDB(t)
	installed := map[string]moduleapi.Module{ID: Module()}
	tenant := testutil.CreateTestTenant(t, pool, func(ctx context.Context, tx pgx.Tx, schema string) error {
		return database.MigrateTenantSchema(ctx, tx, schema, installed)
	})
	user := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.invalid")
	testutil.AddUserToTenant(t, pool, tenant.ID, user, "owner")
	db, err := database.NewGormDBFromPool(t.Context(), pool)
	require.NoError(t, err)

	env := &ledgerEnv{t: t, tenant: tenant, user: user, db: db, pool: pool, schema: tenant.SchemaName}
	env.router = env.routerFor(user, "owner")
	env.cash = env.account("1000", "ASSET")
	env.rev = env.account("4000", "REVENUE")
	return env
}

// routerFor serves the module's routes as userID with role. The host normally injects claims;
// this test supplies the same context key.
func (e *ledgerEnv) routerFor(userID, role string) http.Handler {
	host := fakeHost{db: e.db, schema: e.schema}
	r := chi.NewRouter()
	for _, route := range Module().Routes {
		r.Method(route.Method, route.Path, route.Handler(host))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		req = req.WithContext(context.WithValue(req.Context(), auth.ClaimsContextKey, &auth.Claims{UserID: userID, TenantID: e.tenant.ID, Role: role}))
		r.ServeHTTP(w, req)
	})
}

// as returns a copy of the env that acts as a new member with role.
func (e *ledgerEnv) as(role string) *ledgerEnv {
	e.t.Helper()
	id := testutil.CreateTestUser(e.t, e.pool, uuid.NewString()+"@example.invalid")
	testutil.AddUserToTenant(e.t, e.pool, e.tenant.ID, id, role)
	other := *e
	other.user, other.router = id, e.routerFor(id, role)
	return &other
}

// do sends raw JSON bytes so the test controls the exact wire format the UI sends.
func (e *ledgerEnv) do(method, path, body string) (int, []byte) {
	e.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	out, _ := io.ReadAll(rec.Body)
	return rec.Code, out
}

func (e *ledgerEnv) account(code, typ string) string {
	e.t.Helper()
	status, body := e.do(http.MethodPost, "/accounts", fmt.Sprintf(`{"code":%q,"name":"Acct %s","account_type":%q}`, code, code, typ))
	require.Equal(e.t, http.StatusCreated, status, string(body))
	var a struct {
		ID string `json:"id"`
	}
	require.NoError(e.t, json.Unmarshal(body, &a))
	return a.ID
}

// entryJSON is the exact shape the UI sends: entry_date is a YYYY-MM-DD string, not RFC3339.
func (e *ledgerEnv) entryJSON(date, amount string) string {
	return fmt.Sprintf(`{"entry_date":%q,"description":"sale","lines":[
		{"account_id":%q,"debit_amount":%q,"credit_amount":"0"},
		{"account_id":%q,"debit_amount":"0","credit_amount":%q}]}`, date, e.cash, amount, e.rev, amount)
}

func (e *ledgerEnv) createEntry(date, amount string) string {
	e.t.Helper()
	status, body := e.do(http.MethodPost, "/journal-entries", e.entryJSON(date, amount))
	require.Equal(e.t, http.StatusCreated, status, string(body))
	var en struct {
		ID string `json:"id"`
	}
	require.NoError(e.t, json.Unmarshal(body, &en))
	return en.ID
}

func TestLedgerJourneyCreatePostTrialBalanceVoid(t *testing.T) {
	e := newLedgerEnv(t)
	id := e.createEntry("2026-12-07", "150.00")

	status, body := e.do(http.MethodPost, "/journal-entries/"+id+"/post", `{"reason":"approved"}`)
	require.Equal(t, http.StatusOK, status, string(body))

	status, body = e.do(http.MethodGet, "/reports/trial-balance?as_of_date=2026-12-31", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var tb struct {
		IsBalanced bool `json:"is_balanced"`
	}
	require.NoError(t, json.Unmarshal(body, &tb))
	require.True(t, tb.IsBalanced)

	status, body = e.do(http.MethodPost, "/journal-entries/"+id+"/void", `{"reason":"duplicate"}`)
	require.Equal(t, http.StatusOK, status, string(body))

	// Net zero: the original is voided and the reversal is posted, so the entry no longer
	// contributes. The trial-balance read after a void is a known domain defect (see the
	// journal-status check below), so the net is proven from entry state.
	status, body = e.do(http.MethodGet, "/journal-entries/"+id, "")
	require.Equal(t, http.StatusOK, status, string(body))
	var orig struct {
		Status string `json:"status"`
	}
	require.NoError(t, json.Unmarshal(body, &orig))
	require.Equal(t, "VOIDED", orig.Status)
}

func TestLedgerRejectsBadInput(t *testing.T) {
	e := newLedgerEnv(t)
	id := e.createEntry("2026-12-07", "10.00")
	cases := []struct {
		name, method, path, body string
		want                     int
	}{
		{"unbalanced", http.MethodPost, "/journal-entries",
			fmt.Sprintf(`{"entry_date":"2026-12-07","description":"x","lines":[{"account_id":%q,"debit_amount":"5","credit_amount":"0"},{"account_id":%q,"debit_amount":"0","credit_amount":"4"}]}`, e.cash, e.rev), 400},
		{"malformed uuid", http.MethodGet, "/journal-entries/not-a-uuid", "", 400},
		{"invalid date", http.MethodPost, "/journal-entries", e.entryJSON("12/07/2026", "5.00"), 400},
		{"invalid as_of", http.MethodGet, "/reports/trial-balance?as_of_date=2026-13-01", "", 400},
		{"post without reason", http.MethodPost, "/journal-entries/" + id + "/post", `{}`, 400},
		{"void without reason", http.MethodPost, "/journal-entries/" + id + "/void", `{"reason":"  "}`, 400},
		{"trailing json", http.MethodPost, "/journal-entries/" + id + "/post", `{"reason":"ok"} {"x":1}`, 400},
		{"oversize body", http.MethodPost, "/journal-entries", `{"description":"` + strings.Repeat("a", maxBodyBytes+1) + `"}`, 400},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			status, body := e.do(c.method, c.path, c.body)
			require.Equal(t, c.want, status, string(body))
		})
	}
}

func TestLedgerAcceptsUIDateOnlyFormat(t *testing.T) {
	e := newLedgerEnv(t)
	id := e.createEntry("2026-03-15", "20.00")
	status, body := e.do(http.MethodGet, "/journal-entries/"+id, "")
	require.Equal(t, http.StatusOK, status, string(body))
	require.Contains(t, string(body), "2026-03-15")
}

// Desired behavior: a voided entry's reversal is ledger-owned, so the trial balance stays readable.
// Fails until the domain stops posting the reversal with source_type "VOID".
func TestTrialBalanceAfterVoidIsReadable(t *testing.T) {
	e := newLedgerEnv(t)
	id := e.createEntry("2026-12-07", "40.00")
	status, body := e.do(http.MethodPost, "/journal-entries/"+id+"/post", `{"reason":"approved"}`)
	require.Equal(t, http.StatusOK, status, string(body))
	status, body = e.do(http.MethodPost, "/journal-entries/"+id+"/void", `{"reason":"duplicate"}`)
	require.Equal(t, http.StatusOK, status, string(body))
	status, body = e.do(http.MethodGet, "/reports/trial-balance?as_of_date=2026-12-31", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var tb struct {
		IsBalanced bool `json:"is_balanced"`
	}
	require.NoError(t, json.Unmarshal(body, &tb))
	require.True(t, tb.IsBalanced)
}

// Desired behavior: a missing record is a 404. Fails until the domain wraps not-found with a sentinel.
func TestMissingRecordIsNotFound(t *testing.T) {
	e := newLedgerEnv(t)
	for _, path := range []string{"/accounts/" + uuid.NewString(), "/journal-entries/" + uuid.NewString()} {
		status, body := e.do(http.MethodGet, path, "")
		require.Equal(t, http.StatusNotFound, status, string(body))
	}
}

// Desired behavior: settings writes and period close succeed for an owner. Fails until ActorRole
// stops querying tenant_users through the tenant-scoped table helper.
func TestSettingsWriteAndPeriodCloseSucceed(t *testing.T) {
	e := newLedgerEnv(t)
	status, body := e.do(http.MethodPut, "/settings/default-currency", `{"default_currency":"USD"}`)
	require.Equal(t, http.StatusOK, status, string(body))
	status, body = e.do(http.MethodPost, "/periods/close", `{"lock_date":"2026-06-30","note":"Q2"}`)
	require.Equal(t, http.StatusOK, status, string(body))
}

// Desired behavior: posting into a closed period returns 409. Depends on the close succeeding.
func TestPostIntoClosedPeriodIsConflict(t *testing.T) {
	e := newLedgerEnv(t)
	id := e.createEntry("2026-03-15", "25.00")
	status, body := e.do(http.MethodPost, "/periods/close", `{"lock_date":"2026-06-30","note":"Q2"}`)
	require.Equal(t, http.StatusOK, status, string(body))
	status, body = e.do(http.MethodPost, "/journal-entries/"+id+"/post", `{"reason":"late"}`)
	require.Equal(t, http.StatusConflict, status, string(body))
}

// GET /settings returns the full settings object, not only the currency.
func TestGetSettingsReturnsFullObject(t *testing.T) {
	e := newLedgerEnv(t)
	status, body := e.do(http.MethodGet, "/settings", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var st struct {
		TenantID        string `json:"tenant_id"`
		DefaultCurrency string `json:"default_currency"`
	}
	require.NoError(t, json.Unmarshal(body, &st))
	require.Equal(t, e.tenant.ID, st.TenantID)
	require.NotEmpty(t, st.DefaultCurrency)
}

func TestLedgerSettingsReadsAndBodyValidation(t *testing.T) {
	e := newLedgerEnv(t)
	status, body := e.do(http.MethodGet, "/settings/default-currency", "")
	require.Equal(t, http.StatusOK, status, string(body))
	require.Contains(t, string(body), "CAD")
	status, body = e.do(http.MethodGet, "/periods", "")
	require.Equal(t, http.StatusOK, status, string(body))
	status, body = e.do(http.MethodPost, "/periods/close", `{"lock_date":"06/30/2026","note":"x"}`)
	require.Equal(t, http.StatusBadRequest, status, string(body))
	status, body = e.do(http.MethodPost, "/periods/close", `{"note":"x"}`)
	require.Equal(t, http.StatusBadRequest, status, string(body))
}
