//go:build integration

package main

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/modules"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestPurchaseEventsAndCheckIn(t *testing.T) {
	db := testutil.SetupTestDB(t)
	require.NoError(t, ensureSchema(t.Context(), db))
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	a := newAuthority(db, key, []byte("billing-secret"), nil)
	scope := modules.Scope{Installation: uuid.NewString(), Workspace: uuid.NewString(), Module: "finance"}
	defer db.Exec(t.Context(), "DELETE FROM licence_grants WHERE installation=$1", scope.Installation) //nolint:misspell // Existing database identifier.
	digest := sha256.Sum256([]byte("installation-token"))
	e := event{scope, 1, true, time.Now().Add(time.Hour).Unix(), hex.EncodeToString(digest[:])}
	send := func(want int) {
		body, err := json.Marshal(e)
		require.NoError(t, err)
		mac := hmac.New(sha256.New, a.billing)
		mac.Write(body)
		req := httptest.NewRequest("POST", "/v1/events", strings.NewReader(string(body)))
		req.Header.Set("X-Linchpin-Signature", hex.EncodeToString(mac.Sum(nil)))
		w := httptest.NewRecorder()
		a.billingEvent(w, req)
		require.Equal(t, want, w.Code, w.Body.String())
	}
	check := func(active bool) {
		body, err := json.Marshal(scope)
		require.NoError(t, err)
		req := httptest.NewRequest("POST", "/v1/check", strings.NewReader(string(body)))
		req.Header.Set("Authorization", "Bearer installation-token")
		w := httptest.NewRecorder()
		a.check(w, req)
		require.Equal(t, 200, w.Code)
		g, err := modules.Verify(pub, w.Body.String(), scope)
		require.NoError(t, err)
		require.Equal(t, active, g.Active)
	}
	send(204)
	send(204)
	check(true)
	e.Active = false
	send(409)
	e.Revision++
	send(204)
	check(false)
	e.Revision--
	e.Active = true
	send(204)
	check(false)
	e.Revision = 3
	send(204)
	check(true)
}
