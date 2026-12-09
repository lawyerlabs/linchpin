//go:build ee && integration

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/ee/finance"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// groupEnv is two synthetic firms with Finance, and a user who owns both.
type groupEnv struct {
	*financeRouterEnv
	owner  string // user ID
	tokenA string // owner's session in firm A
	tokenB string // owner's session in firm B
	baseA  string
	baseB  string
}

func newGroupEnv(t *testing.T) *groupEnv {
	t.Helper()
	env := newFinanceRouterEnv(t)
	email := uuid.NewString() + "@example.invalid"
	owner := testutil.CreateTestUser(t, env.pool, email)
	testutil.AddUserToTenant(t, env.pool, env.tenant.ID, owner, "owner")
	testutil.AddUserToTenant(t, env.pool, env.other.ID, owner, "owner")
	g := &groupEnv{financeRouterEnv: env, owner: owner,
		baseA: "/api/v1/tenants/" + env.tenant.ID + "/modules/finance",
		baseB: "/api/v1/tenants/" + env.other.ID + "/modules/finance"}
	var err error
	g.tokenA, err = env.tokens.GenerateAccessToken(owner, email, env.tenant.ID, "owner")
	require.NoError(t, err)
	g.tokenB, err = env.tokens.GenerateAccessToken(owner, email, env.other.ID, "owner")
	require.NoError(t, err)
	return g
}

// post books debit cash / credit revenue for amount in the firm behind token and returns the entry ID.
func (g *groupEnv) post(token, base, cash, revenue, amount string) string {
	g.t.Helper()
	status, body := g.call(token, http.MethodPost, base+"/journal-entries", fmt.Sprintf(`{"entry_date":"2026-03-01","description":"sale","lines":[
		{"account_id":%q,"debit_amount":%q,"credit_amount":"0"},{"account_id":%q,"debit_amount":"0","credit_amount":%q}]}`, cash, amount, revenue, amount))
	require.Equal(g.t, http.StatusCreated, status, string(body))
	var en struct{ ID string }
	require.NoError(g.t, json.Unmarshal(body, &en))
	status, body = g.call(token, http.MethodPost, base+"/journal-entries/"+en.ID+"/post", `{"reason":"test"}`)
	require.Equal(g.t, http.StatusOK, status, string(body))
	return en.ID
}

// seedBooks gives firm A 100 and firm B 250 of revenue in the same account codes.
func (g *groupEnv) seedBooks() {
	g.t.Helper()
	g.post(g.tokenA, g.baseA, g.createAccount(g.tokenA, g.baseA, "1000", "ASSET"), g.createAccount(g.tokenA, g.baseA, "4000", "REVENUE"), "100.00")
	g.post(g.tokenB, g.baseB, g.createAccount(g.tokenB, g.baseB, "1000", "ASSET"), g.createAccount(g.tokenB, g.baseB, "4000", "REVENUE"), "250.00")
}

func (g *groupEnv) createGroup(token, base string, firms ...string) (int, []byte) {
	g.t.Helper()
	ids, _ := json.Marshal(firms)
	return g.call(token, http.MethodPost, base+"/groups", fmt.Sprintf(`{"name":"Holdings","reporting_currency":"CAD","firm_ids":%s}`, ids))
}

func (g *groupEnv) mustGroup() string {
	g.t.Helper()
	status, body := g.createGroup(g.tokenA, g.baseA, g.tenant.ID, g.other.ID)
	require.Equal(g.t, http.StatusCreated, status, string(body))
	var out finance.Group
	require.NoError(g.t, json.Unmarshal(body, &out))
	require.Len(g.t, out.Firms, 2)
	return out.ID
}

func (g *groupEnv) trialBalance(token, base, id string) (int, []byte) {
	return g.call(token, http.MethodGet, base+"/groups/"+id+"/reports/trial-balance?as_of_date=2026-12-31", "")
}

// requireNamesNoFirm asserts a refusal body reveals neither firm's ID, name nor schema.
func (g *groupEnv) requireNamesNoFirm(body []byte) {
	g.t.Helper()
	for _, tn := range []*testutil.TestTenant{g.tenant, g.other} {
		for _, secret := range []string{tn.ID, tn.Name, tn.SchemaName} {
			require.NotContains(g.t, string(body), secret)
		}
	}
}

func (g *groupEnv) auditCount(tenantID, groupID string) int {
	g.t.Helper()
	var n int
	require.NoError(g.t, g.pool.QueryRow(g.t.Context(), `SELECT COUNT(*) FROM public.tenant_audit_events
		WHERE tenant_id=$1 AND action='finance.group-report' AND target_id=$2 AND actor_user_id=$3
		AND metadata->>'report'='trial-balance' AND metadata->>'cutoff'='2026-12-31' AND metadata->>'group_id'=$2`, tenantID, groupID, g.owner).Scan(&n))
	return n
}

// (a) and (e): an owner of both firms gets both trial balances and the combined total, and each
// firm records one audit entry with no amounts.
func TestGroupTrialBalanceCombinesBothFirms(t *testing.T) {
	g := newGroupEnv(t)
	g.seedBooks()
	id := g.mustGroup()

	status, body := g.trialBalance(g.tokenA, g.baseA, id)
	require.Equal(t, http.StatusOK, status, string(body))
	var tb finance.GroupTrialBalance
	require.NoError(t, json.Unmarshal(body, &tb))
	require.Equal(t, "combined", tb.Basis)
	require.Len(t, tb.Firms, 2)
	totals := map[string]string{}
	for _, f := range tb.Firms {
		totals[f.TenantID] = f.TrialBalance.TotalDebits.String()
	}
	require.Equal(t, map[string]string{g.tenant.ID: "100", g.other.ID: "250"}, totals)
	require.NotNil(t, tb.Combined)
	require.Equal(t, "CAD", tb.Combined.Currency)
	byCode := map[string]finance.CombinedAccount{}
	for _, a := range tb.Combined.Accounts {
		byCode[a.AccountCode] = a
	}
	require.True(t, byCode["1000"].DebitBalance.Equal(decimal.NewFromInt(350)), "%v", byCode)
	require.True(t, byCode["4000"].CreditBalance.Equal(decimal.NewFromInt(350)), "%v", byCode)
	require.True(t, tb.Combined.TotalDebits.Equal(tb.Combined.TotalCredits))

	require.Equal(t, 1, g.auditCount(g.tenant.ID, id))
	require.Equal(t, 1, g.auditCount(g.other.ID, id))
	// Each firm's entry holds only user, group, report, cutoff and format: no amounts.
	for _, tenantID := range []string{g.tenant.ID, g.other.ID} {
		var meta string
		require.NoError(t, g.pool.QueryRow(t.Context(), "SELECT metadata::text FROM public.tenant_audit_events WHERE tenant_id=$1 AND action='finance.group-report'", tenantID).Scan(&meta))
		require.JSONEq(t, fmt.Sprintf(`{"group_id":%q,"report":"trial-balance","cutoff":"2026-12-31","format":"json"}`, id), meta)
	}

	// The same group is reachable from either firm's URL.
	status, body = g.call(g.tokenB, http.MethodGet, g.baseB+"/groups", "")
	require.Equal(t, http.StatusOK, status, string(body))
	require.Contains(t, string(body), id)
}

// (b): revoking ownership in one firm, the membership or the firm refuses reports and management
// with a body that names no firm.
func TestGroupRefusedAfterRevocationInOneFirm(t *testing.T) {
	cases := map[string]string{
		"demoted to admin":       "UPDATE public.tenant_users SET role='admin' WHERE tenant_id=$1 AND user_id=$2",
		"membership deactivated": "UPDATE public.tenant_users SET is_active=false WHERE tenant_id=$1 AND user_id=$2",
		"firm deactivated":       "UPDATE public.tenants SET is_active=false WHERE id=$1 AND $2::uuid IS NOT NULL",
	}
	for name, revoke := range cases {
		t.Run(name, func(t *testing.T) {
			g := newGroupEnv(t)
			g.seedBooks()
			id := g.mustGroup()
			_, err := g.pool.Exec(t.Context(), revoke, g.other.ID, g.owner)
			require.NoError(t, err)
			t.Cleanup(func() {
				_, _ = g.pool.Exec(context.Background(), "UPDATE public.tenants SET is_active=true WHERE id=$1", g.other.ID)
			})

			for _, req := range []struct{ method, path, body string }{
				{http.MethodGet, "/groups/" + id + "/reports/trial-balance?as_of_date=2026-12-31", ""},
				{http.MethodGet, "/groups/" + id, ""},
				{http.MethodPut, "/groups/" + id, `{"name":"Renamed"}`},
				{http.MethodDelete, "/groups/" + id, ""},
				{http.MethodPost, "/groups", fmt.Sprintf(`{"name":"Again","reporting_currency":"CAD","firm_ids":[%q,%q]}`, g.tenant.ID, g.other.ID)},
			} {
				status, body := g.call(g.tokenA, req.method, g.baseA+req.path, req.body)
				require.Equal(t, http.StatusForbidden, status, "%s %s: %s", req.method, req.path, body)
				g.requireNamesNoFirm(body)
			}
			status, body := g.call(g.tokenA, http.MethodGet, g.baseA+"/groups", "")
			require.Equal(t, http.StatusOK, status, string(body))
			require.JSONEq(t, "[]", string(body))
			require.Equal(t, 0, g.auditCount(g.tenant.ID, id), "a refused report writes no audit")
		})
	}
}

// (c): an owner of only one firm cannot create a group with both, read one, or learn the other firm.
func TestGroupRefusesOwnerOfOneFirm(t *testing.T) {
	g := newGroupEnv(t)
	g.seedBooks()
	id := g.mustGroup()

	email := uuid.NewString() + "@example.invalid"
	solo := testutil.CreateTestUser(t, g.pool, email)
	testutil.AddUserToTenant(t, g.pool, g.tenant.ID, solo, "owner")
	testutil.AddUserToTenant(t, g.pool, g.other.ID, solo, "accountant")
	token, err := g.tokens.GenerateAccessToken(solo, email, g.tenant.ID, "owner")
	require.NoError(t, err)

	status, body := g.createGroup(token, g.baseA, g.tenant.ID, g.other.ID)
	require.Equal(t, http.StatusForbidden, status, string(body))
	g.requireNamesNoFirm(body)
	// An unknown firm gets the same answer as a firm the caller doesn't own.
	status, unknown := g.createGroup(token, g.baseA, g.tenant.ID, uuid.NewString())
	require.Equal(t, http.StatusForbidden, status)
	require.Equal(t, string(body), string(unknown))

	for _, path := range []string{"/groups/" + id, "/groups/" + id + "/reports/trial-balance"} {
		status, body = g.call(token, http.MethodGet, g.baseA+path, "")
		require.Equal(t, http.StatusForbidden, status, string(body))
		g.requireNamesNoFirm(body)
	}
	status, body = g.call(token, http.MethodGet, g.baseA+"/groups", "")
	require.Equal(t, http.StatusOK, status, string(body))
	require.JSONEq(t, "[]", string(body))

	var groups int
	require.NoError(t, g.pool.QueryRow(t.Context(), "SELECT COUNT(*) FROM public.finance_reporting_groups WHERE created_by=$1", solo).Scan(&groups))
	require.Zero(t, groups)
}

// (d): each firm's report applies its own rules. An owner sees restricted matters, as in the firm's
// own report; an entry the firm's report refuses refuses the whole group.
func TestGroupAppliesPerFirmReportRules(t *testing.T) {
	g := newGroupEnv(t)
	g.post(g.tokenA, g.baseA, g.createAccount(g.tokenA, g.baseA, "1000", "ASSET"), g.createAccount(g.tokenA, g.baseA, "4000", "REVENUE"), "100.00")
	entry := g.post(g.tokenB, g.baseB, g.createAccount(g.tokenB, g.baseB, "1000", "ASSET"), g.createAccount(g.tokenB, g.baseB, "4000", "REVENUE"), "40.00")
	id := g.mustGroup()

	// Link firm B's entry to a restricted matter: owners still see it.
	contact, matter := uuid.NewString(), uuid.NewString()
	schema := g.other.SchemaName
	_, err := g.pool.Exec(t.Context(), fmt.Sprintf(`INSERT INTO %q.contacts (id, tenant_id, name, contact_type) VALUES ($1,$2,'Client','CUSTOMER')`, schema), contact, g.other.ID)
	require.NoError(t, err)
	_, err = g.pool.Exec(t.Context(), fmt.Sprintf(`INSERT INTO %q.matters (id, tenant_id, contact_id, name, restricted) VALUES ($1,$2,$3,'Matter',true)`, schema), matter, g.other.ID, contact)
	require.NoError(t, err)
	_, err = g.pool.Exec(t.Context(), fmt.Sprintf(`INSERT INTO %q.finance_journal_evidence (tenant_id, matter_id, journal_entry_id, document_id, linked_by) VALUES ($1,$2,$3,$4,$5)`, schema), g.other.ID, matter, entry, uuid.NewString(), g.owner)
	require.NoError(t, err)
	status, body := g.trialBalance(g.tokenA, g.baseA, id)
	require.Equal(t, http.StatusOK, status, string(body))

	// An entry firm B's own report refuses (not ledger-owned) refuses the group report too.
	_, err = g.pool.Exec(t.Context(), fmt.Sprintf(`UPDATE %q.journal_entries SET source_type='TRUST' WHERE id=$1`, schema), entry)
	require.NoError(t, err)
	status, body = g.call(g.tokenB, http.MethodGet, g.baseB+"/reports/trial-balance?as_of_date=2026-12-31", "")
	require.Equal(t, http.StatusForbidden, status, string(body))
	status, body = g.trialBalance(g.tokenA, g.baseA, id)
	require.Equal(t, http.StatusForbidden, status, string(body))
	g.requireNamesNoFirm(body)
	require.Equal(t, 1, g.auditCount(g.other.ID, id), "only the earlier allowed report is audited")
}

// Management: rename, replace members, delete; a group keeps at least two firms.
func TestGroupManagement(t *testing.T) {
	g := newGroupEnv(t)
	id := g.mustGroup()

	status, body := g.call(g.tokenA, http.MethodPut, g.baseA+"/groups/"+id, `{"name":"Renamed"}`)
	require.Equal(t, http.StatusOK, status, string(body))
	require.Contains(t, string(body), `"name":"Renamed"`)

	status, body = g.call(g.tokenA, http.MethodPut, g.baseA+"/groups/"+id, fmt.Sprintf(`{"firm_ids":[%q]}`, g.tenant.ID))
	require.Equal(t, http.StatusBadRequest, status, string(body))

	// Adding a firm the caller doesn't own is refused and leaves the members unchanged.
	third := testutil.CreateTestTenant(t, g.pool)
	status, body = g.call(g.tokenA, http.MethodPut, g.baseA+"/groups/"+id, fmt.Sprintf(`{"firm_ids":[%q,%q,%q]}`, g.tenant.ID, g.other.ID, third.ID))
	require.Equal(t, http.StatusForbidden, status, string(body))
	require.NotContains(t, string(body), third.ID)
	var members int
	require.NoError(t, g.pool.QueryRow(t.Context(), "SELECT COUNT(*) FROM public.finance_reporting_group_firms WHERE group_id=$1", id).Scan(&members))
	require.Equal(t, 2, members)

	status, body = g.call(g.tokenA, http.MethodDelete, g.baseA+"/groups/"+id, "")
	require.Equal(t, http.StatusNoContent, status, string(body))
	status, _ = g.call(g.tokenA, http.MethodGet, g.baseA+"/groups/"+id, "")
	require.Equal(t, http.StatusForbidden, status)
}

// Workspace API tokens stay in their own firm and cannot use groups.
func TestGroupRefusesAPIToken(t *testing.T) {
	g := newGroupEnv(t)
	id := g.mustGroup()
	token := g.apiToken(g.owner, g.tenant.ID)
	status, body := g.trialBalance(token, g.baseA, id)
	require.Equal(t, http.StatusForbidden, status, string(body))
}

// A group write holds the share locks WriteLedger takes: a revocation in a member firm waits
// until the write commits.
func TestGroupWriteBlocksRevocation(t *testing.T) {
	g := newGroupEnv(t)
	id := g.mustGroup()
	host := financeHost{moduleHost{g.h, finance.ID}}
	tx := host.h.moduleDB.Begin()
	t.Cleanup(func() { tx.Rollback() })
	_, err := host.groupAccess(tx, g.owner, id, true)
	require.NoError(t, err)

	conn, err := g.pool.Acquire(t.Context())
	require.NoError(t, err)
	defer conn.Release()
	_, err = conn.Exec(t.Context(), "SET lock_timeout = '300ms'")
	require.NoError(t, err)
	_, err = conn.Exec(t.Context(), "UPDATE public.tenant_users SET role='admin' WHERE tenant_id=$1 AND user_id=$2", g.other.ID, g.owner)
	require.ErrorContains(t, err, "lock timeout")
	_, _ = conn.Exec(context.Background(), "RESET lock_timeout")
}

// WriteGroup takes the same access locks as the existing group mutations, so configuration
// writes cannot race a member-firm owner revocation.
func TestWriteGroupBlocksRevocation(t *testing.T) {
	g := newGroupEnv(t)
	id := g.mustGroup()
	host := financeHost{moduleHost{g.h, finance.ID}}
	entered, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- host.WriteGroup(contextWithClaims(t.Context(), &auth.Claims{UserID: g.owner, TokenKind: auth.TokenKindAccessToken}), id, func(*gorm.DB, []finance.GroupFirm) error {
			close(entered)
			<-release
			return nil
		})
	}()
	<-entered

	conn, err := g.pool.Acquire(t.Context())
	require.NoError(t, err)
	defer conn.Release()
	_, err = conn.Exec(t.Context(), "SET lock_timeout = '300ms'")
	require.NoError(t, err)
	_, err = conn.Exec(t.Context(), "UPDATE public.tenant_users SET role='admin' WHERE tenant_id=$1 AND user_id=$2", g.other.ID, g.owner)
	require.ErrorContains(t, err, "lock timeout")
	_, _ = conn.Exec(context.Background(), "RESET lock_timeout")
	close(release)
	require.NoError(t, <-done)
}

// ReadGroup refuses a caller without session claims.
func TestReadGroupRequiresSession(t *testing.T) {
	host := financeHost{moduleHost{&Handlers{}, finance.ID}}
	called := false
	err := host.ReadGroup(contextWithClaims(t.Context(), &auth.Claims{UserID: uuid.NewString(), TokenKind: auth.TokenKindAPIToken}), uuid.NewString(), func(*gorm.DB, []finance.GroupFirm) error {
		called = true
		return nil
	})
	require.ErrorIs(t, err, finance.ErrGroupAccess)
	require.False(t, called)
}
