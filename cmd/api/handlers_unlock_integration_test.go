//go:build integration

package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/modules"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/stretchr/testify/require"
)

// unlockFixture wires the real tenant route group with a fake authority and a test "assistant" module.
type unlockFixture struct {
	pool      *pgxpool.Pool
	router    http.Handler
	tokens    *auth.TokenService
	workspace string
	owner     string
	member    string
	priv      ed25519.PrivateKey
	installID string
	confirms  atomic.Int32
	authority *httptest.Server
	online    atomic.Bool
}

func newUnlockFixture(t *testing.T) *unlockFixture {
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

	id := modules.PerpetualModule
	previous, hadPrevious := modules.Installed[id]
	delete(modules.Installed, id)
	modules.Installed.Register(moduleapi.Module{
		ID: id, Version: "1", Migrations: fstest.MapFS{"001.sql": {Data: []byte("SELECT 1")}},
		Routes: []moduleapi.Route{{Method: http.MethodGet, Path: "/status", Handler: func(moduleapi.Services) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }
		}}},
	})
	t.Cleanup(func() {
		delete(modules.Installed, id)
		if hadPrevious {
			modules.Installed[id] = previous
		}
	})

	f.authority = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !f.online.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		var body struct{ Installation, Workspace, Email, Code string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		if r.URL.Path == "/v1/unlock/start" {
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"status":"code_sent"}`))
			return
		}
		if body.Code != "123456" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		f.confirms.Add(1)
		now := time.Now().Unix()
		receipt, _ := modules.Sign(priv, modules.Grant{Scope: modules.Scope{Installation: f.installID, Workspace: body.Workspace, Module: id}, Active: true, Revision: 1, Issued: now, Perpetual: true})
		_, _ = w.Write([]byte(receipt))
	}))
	t.Cleanup(f.authority.Close)
	f.online.Store(true)

	client := f.authority.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	lic := modules.NewLicensingForTest(pool, f.installID, pub, client)
	h := &Handlers{licensing: lic, unlock: modules.NewUnlockForTest(f.installID, f.authority.URL, pub, client), tenantService: tenant.NewService(pool)}
	f.tokens = auth.NewTokenService("synthetic", time.Minute, time.Hour)
	t.Setenv("DEMO_PUBLIC", "false")
	t.Setenv("SIGNUP_FIRST_USER_ONLY", "true")
	f.router = setupRouter(&Config{}, h, f.tokens)
	return f
}

func (f *unlockFixture) call(t *testing.T, userID, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	data, err := json.Marshal(body)
	require.NoError(t, err)
	role := "owner"
	if userID == f.member {
		role = "viewer"
	}
	token, err := f.tokens.GenerateAccessToken(userID, "", f.workspace, role)
	require.NoError(t, err)
	req := httptest.NewRequest(method, "/api/v1/tenants/"+f.workspace+path, bytes.NewReader(data))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, req)
	return w
}

func TestUnlockAcceptance(t *testing.T) {
	f := newUnlockFixture(t)
	const email = "owner@example.invalid"
	route := "/modules/assistant/status"

	t.Run("module route is 404 before unlock", func(t *testing.T) {
		require.Equal(t, http.StatusNotFound, f.call(t, f.owner, http.MethodGet, route, nil).Code)
	})
	t.Run("member cannot start unlock", func(t *testing.T) {
		require.Equal(t, http.StatusForbidden, f.call(t, f.member, http.MethodPost, "/modules/assistant/unlock/start", map[string]string{"email": email}).Code)
	})
	t.Run("owner starts unlock", func(t *testing.T) {
		require.Equal(t, http.StatusAccepted, f.call(t, f.owner, http.MethodPost, "/modules/assistant/unlock/start", map[string]string{"email": email}).Code)
	})
	t.Run("wrong code is refused and does not enable", func(t *testing.T) {
		require.Equal(t, http.StatusForbidden, f.call(t, f.owner, http.MethodPost, "/modules/assistant/unlock/confirm", map[string]string{"email": email, "code": "000000"}).Code)
		require.Equal(t, http.StatusNotFound, f.call(t, f.owner, http.MethodGet, route, nil).Code)
	})
	t.Run("owner confirms and module routes open", func(t *testing.T) {
		require.Equal(t, http.StatusNoContent, f.call(t, f.owner, http.MethodPost, "/modules/assistant/unlock/confirm", map[string]string{"email": email, "code": "123456"}).Code)
		require.Equal(t, http.StatusNoContent, f.call(t, f.owner, http.MethodGet, route, nil).Code)
	})
	t.Run("authority offline does not affect an unlocked install", func(t *testing.T) {
		f.online.Store(false)
		defer f.online.Store(true)
		require.Equal(t, http.StatusNoContent, f.call(t, f.owner, http.MethodGet, route, nil).Code)
	})
	t.Run("confirm forwards to authority once per request", func(t *testing.T) {
		// The authority owns single-use codes; the core must not retry or replay a confirm.
		before := f.confirms.Load()
		require.Equal(t, http.StatusNoContent, f.call(t, f.owner, http.MethodPost, "/modules/assistant/unlock/confirm", map[string]string{"email": "owner@example.invalid", "code": "123456"}).Code)
		require.Equal(t, before+1, f.confirms.Load())
	})
}

func TestUnlockRefusals(t *testing.T) {
	f := newUnlockFixture(t)
	t.Run("hosted install returns 404", func(t *testing.T) {
		t.Setenv("SIGNUP_FIRST_USER_ONLY", "false")
		require.Equal(t, http.StatusNotFound, f.call(t, f.owner, http.MethodPost, "/modules/assistant/unlock/start", map[string]string{"email": "a@example.invalid"}).Code)
	})
	t.Run("public demo returns 404", func(t *testing.T) {
		t.Setenv("SIGNUP_FIRST_USER_ONLY", "true")
		t.Setenv("DEMO_MODE", "true")
		t.Setenv("DEMO_PUBLIC", "true")
		require.Equal(t, http.StatusNotFound, f.call(t, f.owner, http.MethodPost, "/modules/assistant/unlock/start", map[string]string{"email": "a@example.invalid"}).Code)
	})
}

func TestUnlockAIOffStaysBlocked(t *testing.T) {
	f := newUnlockFixture(t)
	off := false
	pool := testutil.SetupTestDB(t)
	settings := tenant.TenantSettings{AIEnabled: &off}
	data, err := json.Marshal(settings)
	require.NoError(t, err)
	_, err = pool.Exec(t.Context(), "UPDATE public.tenants SET settings=$2 WHERE id=$1", f.workspace, data)
	require.NoError(t, err)
	require.Equal(t, http.StatusNoContent, f.call(t, f.owner, http.MethodPost, "/modules/assistant/unlock/confirm", map[string]string{"email": "a@example.invalid", "code": "123456"}).Code)
	// The AI switch still gates the AI routes after an unlock.
	require.Equal(t, http.StatusForbidden, f.call(t, f.owner, http.MethodPost, "/ai/chat", map[string]string{"message": "hi"}).Code)
}

// The assistant module advertises unlock only where email unlock can run.
func TestUnlockFlagOnModuleList(t *testing.T) {
	f := newUnlockFixture(t)
	assistantUnlock := func(t *testing.T) bool {
		t.Helper()
		w := f.call(t, f.owner, http.MethodGet, "/modules", nil)
		require.Equal(t, http.StatusOK, w.Code)
		var list []struct {
			ID     string `json:"id"`
			Unlock bool   `json:"unlock"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
		for _, m := range list {
			if m.ID == modules.PerpetualModule {
				return m.Unlock
			}
		}
		t.Fatalf("assistant module missing from list")
		return false
	}
	require.True(t, assistantUnlock(t))

	t.Setenv("DEMO_PUBLIC", "true")
	t.Setenv("DEMO_MODE", "true")
	require.False(t, assistantUnlock(t), "public demo must not advertise unlock")
}
