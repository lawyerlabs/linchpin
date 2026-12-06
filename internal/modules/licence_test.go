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
	receipt, err := Sign(priv, Grant{scope, true, 1, now, now + 60})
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
