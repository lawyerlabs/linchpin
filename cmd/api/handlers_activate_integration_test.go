//go:build integration

package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/modules"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/stretchr/testify/require"
)

// newActivateFixture wires the real tenant routes with a stub "finance" module and a fake authority that
// implements /v1/activate and /v1/check, signing real receipts. answer forces the /v1/activate status.
func newActivateFixture(t *testing.T) (*unlockFixture, func(int)) {
	t.Helper()
	pool := testutil.SetupTestDB(t)
	f := &unlockFixture{pool: pool, installID: uuid.NewString()}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	f.priv = priv
	f.workspace = testutil.CreateTestTenant(t, pool).ID
	f.owner = testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.invalid")
	f.member = testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.invalid")
	testutil.AddUserToTenant(t, pool, f.workspace, f.owner, "owner")
	testutil.AddUserToTenant(t, pool, f.workspace, f.member, "viewer")

	const id = "finance"
	previous, hadPrevious := modules.Installed[id]
	delete(modules.Installed, id)
	ok := func(moduleapi.Services) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }
	}
	modules.Installed.Register(moduleapi.Module{
		ID: id, Version: "1", Migrations: fstest.MapFS{"001.sql": {Data: []byte("SELECT 1")}},
		Routes: []moduleapi.Route{{Method: http.MethodGet, Path: "/status", Handler: ok}, {Method: http.MethodPost, Path: "/status", Handler: ok}},
	})
	t.Cleanup(func() {
		delete(modules.Installed, id)
		if hadPrevious {
			modules.Installed[id] = previous
		}
		_, _ = pool.Exec(context.Background(), "DELETE FROM public.tenant_modules WHERE tenant_id=$1", f.workspace)
	})

	const token = "0123456789abcdef0123456789abcdef-credential"
	sum := sha256.Sum256([]byte(token))
	var mu sync.Mutex
	forced := 0
	active := &sync.Map{} // workspace -> expiry
	f.authority = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		status := forced
		mu.Unlock()
		switch r.URL.Path {
		case "/v1/activate":
			var body struct {
				Installation, Workspace, Module, Code string
				Hash                                  string `json:"installation_token_sha256"`
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.Module != id || body.Installation != f.installID || body.Hash != hex.EncodeToString(sum[:]) {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if status != 0 {
				if status == http.StatusTooManyRequests {
					w.Header().Set("Retry-After", "60")
				}
				w.WriteHeader(status)
				return
			}
			if !strings.HasPrefix(strings.ToUpper(body.Code), "K7Q2M") {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			active.Store(body.Workspace, time.Now().Add(time.Hour).Unix())
			w.WriteHeader(http.StatusNoContent)
		case "/v1/check":
			var s modules.Scope
			_ = json.NewDecoder(r.Body).Decode(&s)
			expires, ok := active.Load(s.Workspace)
			if r.Header.Get("Authorization") != "Bearer "+token || !ok {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			now := time.Now()
			receipt, _ := modules.Sign(priv, modules.Grant{Scope: s, Active: true, Revision: now.UnixNano(), Issued: now.Unix(), Expires: expires.(int64)})
			_, _ = w.Write([]byte(receipt))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.authority.Close)

	client := f.authority.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	lic := modules.NewLicensingWithAuthorityForTest(pool, f.installID, f.authority.URL, token, pub, client)
	h := &Handlers{licensing: lic, tenantService: tenant.NewService(pool)}
	f.tokens = auth.NewTokenService("synthetic", time.Minute, time.Hour)
	t.Setenv("DEMO_PUBLIC", "false")
	t.Setenv("SIGNUP_FIRST_USER_ONLY", "true")
	f.router = setupRouter(&Config{}, h, f.tokens)
	return f, func(status int) { mu.Lock(); forced = status; mu.Unlock() }
}

func TestActivateModuleAcceptance(t *testing.T) {
	f, answer := newActivateFixture(t)
	activate := func(user, code string) *httptest.ResponseRecorder {
		return f.call(t, user, http.MethodPost, "/modules/finance/activate", map[string]string{"code": code})
	}
	listed := func() (bool, modules.Access) {
		w := f.call(t, f.owner, http.MethodGet, "/modules", nil)
		require.Equal(t, http.StatusOK, w.Code)
		var list []struct {
			ID       string         `json:"id"`
			Activate bool           `json:"activate"`
			Access   modules.Access `json:"access"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
		for _, m := range list {
			if m.ID == "finance" {
				return m.Activate, m.Access
			}
		}
		t.Fatal("finance missing from the module list")
		return false, modules.Access{}
	}

	can, access := listed()
	require.True(t, can, "a self-hosted install advertises activation")
	require.Equal(t, modules.Access{}, access)
	require.Equal(t, http.StatusNotFound, f.call(t, f.owner, http.MethodGet, "/modules/finance/status", nil).Code)

	t.Run("viewer cannot activate", func(t *testing.T) {
		require.Equal(t, http.StatusForbidden, activate(f.member, activateTestCode).Code)
	})
	for status, want := range map[int]int{
		http.StatusBadRequest:          http.StatusBadRequest,
		http.StatusForbidden:           http.StatusForbidden,
		http.StatusConflict:            http.StatusConflict,
		http.StatusTooManyRequests:     http.StatusTooManyRequests,
		http.StatusServiceUnavailable:  http.StatusServiceUnavailable,
		http.StatusInternalServerError: http.StatusServiceUnavailable,
	} {
		answer(status)
		w := activate(f.owner, activateTestCode)
		require.Equal(t, want, w.Code, "authority answered %d", status)
		require.NotContains(t, w.Body.String(), activateTestCode)
		require.NotContains(t, w.Body.String(), f.authority.URL)
	}
	answer(0)
	require.Equal(t, http.StatusForbidden, activate(f.owner, "ZZZZZ-9XWFD-3HTRP-B6YNC").Code, "a refused code")
	_, access = listed()
	require.Equal(t, modules.Access{}, access, "failures enable nothing")

	require.Equal(t, http.StatusNoContent, activate(f.owner, activateTestCode).Code)
	_, access = listed()
	require.Equal(t, modules.Access{Enabled: true, Read: true, Write: true}, access)
	require.Equal(t, http.StatusNoContent, f.call(t, f.owner, http.MethodPost, "/modules/finance/status", nil).Code)

	t.Run("lapsed workspace can still activate", func(t *testing.T) {
		past := time.Now().Add(-time.Minute).Unix()
		lapsed, err := modules.Sign(f.priv, modules.Grant{Scope: modules.Scope{Installation: f.installID, Workspace: f.workspace, Module: "finance"}, Active: true, Revision: time.Now().UnixNano(), Issued: past - 60, Expires: past})
		require.NoError(t, err)
		_, err = f.pool.Exec(t.Context(), "UPDATE public.tenant_modules SET receipt=$1 WHERE tenant_id=$2 AND module_id='finance'", lapsed, f.workspace)
		require.NoError(t, err)
		_, access := listed()
		require.Equal(t, modules.Access{Enabled: true, Read: true, Write: false}, access)
		require.Equal(t, http.StatusForbidden, f.call(t, f.owner, http.MethodPost, "/modules/finance/status", nil).Code, "module writes are read-only")

		require.Equal(t, http.StatusNoContent, activate(f.owner, "K7Q2M-AAAAA-BBBBB-CCCCC").Code)
		_, access = listed()
		require.Equal(t, modules.Access{Enabled: true, Read: true, Write: true}, access)
	})

	t.Run("public demo neither advertises nor serves activation", func(t *testing.T) {
		t.Setenv("DEMO_MODE", "true")
		t.Setenv("DEMO_PUBLIC", "true")
		can, _ := listed()
		require.False(t, can)
		require.Equal(t, http.StatusNotFound, activate(f.owner, activateTestCode).Code)
	})
}
