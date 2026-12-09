package license

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// The licensing authority signs with this package and installs verify with it, so the wire format is pinned here.
func TestSignVerifyRoundTripAndScopeBinding(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	scope := Scope{Installation: uuid.NewString(), Workspace: uuid.NewString(), Module: "finance"}
	now := time.Now().Unix()
	receipt, err := Sign(priv, Grant{Scope: scope, Active: true, Revision: 1, Issued: now, Expires: now + 60})
	require.NoError(t, err)

	g, err := Verify(pub, receipt, scope)
	require.NoError(t, err)
	require.True(t, g.Current(now))
	require.False(t, g.Current(now+61))

	other := scope
	other.Module = "assistant"
	_, err = Verify(pub, receipt, other)
	require.Error(t, err)

	wrongPub, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	_, err = Verify(wrongPub, receipt, scope)
	require.Error(t, err)
}

func TestValidModuleID(t *testing.T) {
	require.True(t, ValidModuleID("finance"))
	require.True(t, ValidModuleID("matter-notes"))
	require.False(t, ValidModuleID("Finance"))
	require.False(t, ValidModuleID("9lives"))
	require.False(t, ValidModuleID(""))
}
