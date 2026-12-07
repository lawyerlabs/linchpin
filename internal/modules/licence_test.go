package modules

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"strings"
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
