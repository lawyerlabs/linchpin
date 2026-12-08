package modules

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestReceiptBindingAndSignature(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	scope := Scope{uuid.NewString(), uuid.NewString(), "matter-notes"}
	now := time.Now().Unix()
	receipt, err := Sign(priv, Grant{scope, true, 1, now, now + 60, false})
	require.NoError(t, err)
	_, err = Verify(pub, receipt, scope)
	require.NoError(t, err)
	for _, other := range []Scope{{uuid.NewString(), scope.Workspace, "matter-notes"}, {scope.Installation, uuid.NewString(), "matter-notes"}, {scope.Installation, scope.Workspace, "trust"}} {
		_, err = Verify(pub, receipt, other)
		require.Error(t, err)
	}
	_, err = Verify(pub, strings.Split(receipt, ".")[0]+".AA", scope)
	require.Error(t, err)
	require.False(t, RequestAccess(WithAccess(context.Background(), Access{Read: true})).Write)
}

func TestPerpetualReceiptOnlyForAssistant(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	// Issued an hour ago, past the one-hour check-in window: still valid, with no network.
	issued := time.Now().Add(-time.Hour).Unix()
	sign := func(g Grant) string { receipt, err := Sign(priv, g); require.NoError(t, err); return receipt }
	assistant := Scope{uuid.NewString(), uuid.NewString(), PerpetualModule}
	receipt := sign(Grant{assistant, true, 1, issued, 0, true})
	g, err := Verify(pub, receipt, assistant)
	require.NoError(t, err)
	require.True(t, g.Perpetual)

	other := assistant
	other.Workspace = uuid.NewString()
	_, err = Verify(pub, receipt, other)
	require.Error(t, err, "wrong scope")
	// Tampered: a revision-2 body under the revision-1 signature.
	_, sig, _ := strings.Cut(receipt, ".")
	body, _, _ := strings.Cut(sign(Grant{assistant, true, 2, issued, 0, true}), ".")
	_, err = Verify(pub, body+"."+sig, assistant)
	require.Error(t, err, "tampered")

	finance := Scope{assistant.Installation, assistant.Workspace, "finance"}
	_, err = Verify(pub, sign(Grant{finance, true, 1, issued, 0, true}), finance)
	require.Error(t, err, "perpetual non-assistant")
	_, err = Verify(pub, sign(Grant{assistant, true, 1, issued, 0, false}), assistant)
	require.Error(t, err, "no expiry without marker")
	_, err = Verify(pub, sign(Grant{assistant, true, 1, issued, issued + 60, true}), assistant)
	require.Error(t, err, "marker with an expiry")
}

func TestReceiptAccessWritesWithPerpetualReceipt(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	l := &Licensing{installation: uuid.NewString(), key: pub}
	workspace := uuid.NewString()
	issued := time.Now().Add(-2 * time.Hour).Unix()
	receipt, err := Sign(priv, Grant{l.scope(workspace, PerpetualModule), true, 1, issued, 0, true})
	require.NoError(t, err)
	a, err := l.ReceiptAccess(workspace, PerpetualModule, true, receipt)
	require.NoError(t, err)
	require.True(t, a.Write)

	expired, err := Sign(priv, Grant{l.scope(workspace, "finance"), true, 1, issued, issued + 60, false})
	require.NoError(t, err)
	a, err = l.ReceiptAccess(workspace, "finance", true, expired)
	require.NoError(t, err)
	require.True(t, a.Read)
	require.False(t, a.Write)
}

func TestDefaultLicensingKeyDecodes(t *testing.T) {
	key, err := base64.StdEncoding.DecodeString(DefaultLicensingPublicKey)
	require.NoError(t, err)
	require.Len(t, key, ed25519.PublicKeySize)
}

// These settings are rejected before the database is read, so no pool is needed.
func TestOpenLicensingRejectsBadSettings(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	key := base64.StdEncoding.EncodeToString(pub)
	cases := map[string][4]string{ // URL, key, installation ID, token
		"url without key":  {"https://licensing.example.invalid", "", "", ""},
		"key without url":  {"", key, "", ""},
		"plain http":       {"http://licensing.example.invalid", key, "", ""},
		"userinfo":         {"https://u:p@licensing.example.invalid", key, "", ""},
		"query":            {"https://licensing.example.invalid/?x=1", key, "", ""},
		"bad key":          {"https://licensing.example.invalid", "not-base64", "", ""},
		"bad installation": {"", "", "not-a-uuid", ""},
		"short token":      {"", "", "", strings.Repeat("a", 31)},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Setenv("LINCHPIN_LICENSING_URL", c[0])
			t.Setenv("LINCHPIN_LICENSING_PUBLIC_KEY", c[1])
			t.Setenv("LINCHPIN_INSTALLATION_ID", c[2])
			t.Setenv("LINCHPIN_INSTALLATION_TOKEN", c[3])
			l, err := OpenLicensing(context.Background(), nil)
			require.Error(t, err)
			require.Nil(t, l)
		})
	}
}

func TestRefreshWithoutCredentialMakesNoCall(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer srv.Close()
	l := &Licensing{installation: uuid.NewString(), base: srv.URL, client: srv.Client()}
	require.ErrorIs(t, l.Refresh(context.Background(), uuid.NewString(), "finance"), ErrNoCredential)
	// RefreshEnabled returns before reading the database, so the nil pool is never touched.
	require.NoError(t, l.RefreshEnabled(context.Background()))
	require.Zero(t, calls.Load())
}
