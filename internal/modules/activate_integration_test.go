//go:build integration

package modules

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
	"time"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestOpenLicensingGeneratesAndKeepsInstallationToken(t *testing.T) {
	db := unboundInstallation(t)
	ctx := t.Context()
	stored := func() string {
		var token *string
		require.NoError(t, db.QueryRow(ctx, "SELECT installation_token FROM public.module_installation").Scan(&token))
		if token == nil {
			return ""
		}
		return *token
	}

	l, err := OpenLicensing(ctx, db)
	require.NoError(t, err)
	require.Len(t, l.token, 43, "32 random bytes, base64url")
	require.Equal(t, l.token, stored())

	again, err := OpenLicensing(ctx, db)
	require.NoError(t, err)
	require.Equal(t, l.token, again.token, "a restart reuses the stored credential")

	t.Setenv("LINCHPIN_INSTALLATION_TOKEN", "0123456789abcdef0123456789abcdef-from-env")
	env, err := OpenLicensing(ctx, db)
	require.NoError(t, err)
	require.Equal(t, "0123456789abcdef0123456789abcdef-from-env", env.token, "the environment credential wins")
	require.Equal(t, l.token, stored(), "and leaves the stored one alone")

	t.Setenv("LINCHPIN_INSTALLATION_TOKEN", "")
	back, err := OpenLicensing(ctx, db)
	require.NoError(t, err)
	require.Equal(t, l.token, back.token)
}

func TestOpenLicensingAddsTokenToExistingInstallation(t *testing.T) {
	db := unboundInstallation(t)
	ctx := t.Context()
	installation := uuid.NewString()
	// An install bound before the column existed has a row with no credential.
	_, err := db.Exec(ctx, "INSERT INTO public.module_installation(singleton,installation_id) VALUES(true,$1)", installation)
	require.NoError(t, err)
	l, err := OpenLicensing(ctx, db)
	require.NoError(t, err)
	require.Equal(t, installation, l.installation)
	require.Len(t, l.token, 43)
}

// fakeAuthority implements /v1/activate and /v1/check from the contract, signing real receipts.
type fakeAuthority struct {
	*httptest.Server
	priv         ed25519.PrivateKey
	pub          ed25519.PublicKey
	installation string
	token        string
	mu           sync.Mutex
	used         map[string]string // normalised code -> workspace/module it activated
	active       map[string]int64  // workspace/module -> expiry
	status       int               // forced /v1/activate answer when non-zero
}

func newFakeAuthority(t *testing.T, installation, token string) *fakeAuthority {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	a := &fakeAuthority{priv: priv, pub: pub, installation: installation, token: token, used: map[string]string{}, active: map[string]int64{}}
	a.Server = httptest.NewServer(http.HandlerFunc(a.serve))
	t.Cleanup(a.Close)
	return a
}

func (a *fakeAuthority) serve(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch r.URL.Path {
	case "/v1/activate":
		var body struct {
			Installation, Workspace, Module, Code string
			Hash                                  string `json:"installation_token_sha256"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if a.status != 0 {
			w.WriteHeader(a.status)
			return
		}
		sum := sha256.Sum256([]byte(a.token))
		if body.Installation != a.installation || body.Hash != hex.EncodeToString(sum[:]) {
			w.WriteHeader(http.StatusConflict)
			return
		}
		code := strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(body.Code))
		key := body.Workspace + "/" + body.Module
		if prev, ok := a.used[code]; ok && prev != key || !strings.HasPrefix(code, "K7Q2M") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		a.used[code] = key
		a.active[key] = time.Now().Add(time.Hour).Unix()
		w.WriteHeader(http.StatusNoContent)
	case "/v1/check":
		if r.Header.Get("Authorization") != "Bearer "+a.token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var s Scope
		_ = json.NewDecoder(r.Body).Decode(&s)
		expires, ok := a.active[s.Workspace+"/"+s.Module]
		if !ok || s.Installation != a.installation {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		now := time.Now()
		receipt, _ := Sign(a.priv, Grant{Scope: s, Active: true, Revision: now.UnixNano(), Issued: now.Unix(), Expires: expires})
		_, _ = w.Write([]byte(receipt))
	default:
		http.NotFound(w, r)
	}
}

func TestActivateEnablesModuleAndRenewsALapsedWorkspace(t *testing.T) {
	db := testutil.SetupTestDB(t)
	ctx := t.Context()
	workspace := testutil.CreateTestTenant(t, db).ID
	actor := testutil.CreateTestUser(t, db, uuid.NewString()+"@example.invalid")
	testutil.AddUserToTenant(t, db, workspace, actor, "owner")
	id := registerTestModule(t)
	t.Cleanup(func() {
		_, _ = db.Exec(context.Background(), "DELETE FROM public.tenant_modules WHERE tenant_id=$1", workspace)
		_, _ = db.Exec(context.Background(), "DELETE FROM public.module_requirements WHERE module_id=$1", id)
	})
	installation := uuid.NewString()
	const token = "0123456789abcdef0123456789abcdef-credential"
	auth := newFakeAuthority(t, installation, token)
	l := NewLicensingWithAuthorityForTest(db, installation, auth.URL, token, auth.pub, auth.Client())
	access := func() Access {
		a, err := l.Access(ctx, workspace, id)
		require.NoError(t, err)
		return a
	}

	require.Equal(t, Access{}, access())
	require.ErrorIs(t, l.Activate(ctx, workspace, id, actor, "ZZZZZ-9XWFD-3HTRP-B6YNC"), ErrActivationRejected)
	require.Equal(t, Access{}, access(), "a refused code enables nothing")

	require.NoError(t, l.Activate(ctx, workspace, id, actor, testActivationCode))
	require.Equal(t, Access{true, true, true}, access())
	require.NoError(t, l.Activate(ctx, workspace, id, actor, "k7q2m9xwfd3htrpb6ync"), "a retry of the same code is accepted")

	// The paid period ends: the stored receipt expires and the workspace is read-only.
	past := time.Now().Add(-time.Minute).Unix()
	lapsed, err := Sign(auth.priv, Grant{Scope: l.scope(workspace, id), Active: true, Revision: time.Now().UnixNano(), Issued: past - 60, Expires: past})
	require.NoError(t, err)
	_, err = db.Exec(ctx, "UPDATE public.tenant_modules SET receipt=$1 WHERE tenant_id=$2 AND module_id=$3", lapsed, workspace, id)
	require.NoError(t, err)
	require.Equal(t, Access{true, true, false}, access())

	require.NoError(t, l.Activate(ctx, workspace, id, actor, "K7Q2M-AAAAA-BBBBB-CCCCC"), "a new code renews it")
	require.Equal(t, Access{true, true, true}, access())

	// A different credential for the same installation is bound elsewhere.
	other := NewLicensingWithAuthorityForTest(db, installation, auth.URL, "another-credential-another-credential", auth.pub, auth.Client())
	require.ErrorIs(t, other.Activate(ctx, workspace, id, actor, testActivationCode), ErrActivationConflict)
}
