//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http/httptest"
	"net/mail"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/email"
	"github.com/lawyerlabs/linchpin/internal/modules"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/stretchr/testify/require"
)

var sixDigits = regexp.MustCompile(`\d{6}`)

// mailedCode reads the code from an app code mail, whose app name may itself contain digits.
var mailedCode = regexp.MustCompile(`code is (\d{6})\.`)

func TestEmailUnlock(t *testing.T) {
	db := testutil.SetupTestDB(t)
	ctx := t.Context()
	require.NoError(t, ensureSchema(ctx, db))
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	a := newAuthority(db, key, nil, nil)
	a.pepper = []byte("test-pepper-of-at-least-32-bytes")
	var code string
	a.send = func(_ context.Context, _ *mail.Address, m email.Message) error {
		code = sixDigits.FindString(m.Text)
		return nil
	}
	u := unlockRequest{Installation: uuid.NewString(), Workspace: uuid.NewString(), Email: "owner@example.com"}
	t.Cleanup(func() {
		db.Exec(context.Background(), "DELETE FROM email_codes WHERE scope=$1", unlockScope(u))
		db.Exec(context.Background(), "DELETE FROM unlock_leads WHERE installation=$1", u.Installation)
	})
	call := func(h func(w *httptest.ResponseRecorder), want int) string {
		w := httptest.NewRecorder()
		h(w)
		require.Equal(t, want, w.Code, w.Body.String())
		return w.Body.String()
	}
	post := func(path string, body unlockRequest, want int) string {
		data, err := json.Marshal(body)
		require.NoError(t, err)
		return call(func(w *httptest.ResponseRecorder) {
			r := httptest.NewRequest("POST", path, bytes.NewReader(data))
			if strings.HasSuffix(path, "start") {
				a.unlockStart(w, r)
			} else {
				a.unlockConfirm(w, r)
			}
		}, want)
	}
	confirm := func(c string, want int) string { b := u; b.Code = c; return post("/v1/unlock/confirm", b, want) }
	wrong := func() string {
		if code == "000000" {
			return "000001"
		}
		return "000000"
	}

	first := post("/v1/unlock/start", u, 202)
	require.Len(t, code, 6)
	var hash []byte
	require.NoError(t, db.QueryRow(ctx, "SELECT code_hash FROM email_codes WHERE scope=$1", unlockScope(u)).Scan(&hash))
	require.Len(t, hash, 32, "only an HMAC-SHA256 digest is stored")
	require.NotContains(t, string(hash), code, "no plaintext code is stored")

	// Five wrong attempts lock the request, even against the right code.
	for range maxCodeAttempts {
		confirm(wrong(), 403)
	}
	confirm(code, 403)

	// A new code resets the attempts; an expired one fails.
	require.Equal(t, first, post("/v1/unlock/start", u, 202), "same answer for a known address")
	_, err = db.Exec(ctx, "UPDATE email_codes SET expires_at=now()-interval '1 second' WHERE scope=$1", unlockScope(u))
	require.NoError(t, err)
	confirm(code, 403)

	// The next start purges every expired code, including other requests'.
	stale := unlockRequest{Installation: uuid.NewString(), Workspace: u.Workspace, Email: "stale@example.com"}
	require.NoError(t, a.saveCode(ctx, unlockScope(stale), stale.Email, []byte("s"), make([]byte, 32), time.Now().Add(-time.Minute)))
	defer db.Exec(context.Background(), "DELETE FROM email_codes WHERE scope=$1", unlockScope(stale))
	post("/v1/unlock/start", u, 202)
	var left int
	require.NoError(t, db.QueryRow(ctx, "SELECT count(*) FROM email_codes WHERE scope=$1", unlockScope(stale)).Scan(&left))
	require.Zero(t, left, "expired codes are purged")
	confirm(wrong(), 403)
	receipt := confirm(code, 200)
	confirm(code, 403) // A code works once.
	scope := modules.Scope{Installation: u.Installation, Workspace: u.Workspace, Module: "assistant"}
	g, err := modules.Verify(pub, receipt, scope)
	require.NoError(t, err)
	require.True(t, g.Perpetual && g.Active)
	_, err = modules.Verify(pub, receipt, modules.Scope{Installation: u.Installation, Workspace: uuid.NewString(), Module: "assistant"})
	require.Error(t, err)

	var source, consent string
	require.NoError(t, db.QueryRow(ctx, "SELECT source,consent FROM unlock_leads WHERE installation=$1 AND email=$2", u.Installation, u.Email).Scan(&source, &consent))
	require.Equal(t, "self-hosted-unlock", source)
	require.Equal(t, "unlock-v1", consent)

	// Three starts per email in a burst have been used; the fourth trips the limit.
	post("/v1/unlock/start", u, 429)
	// The refused request still spent an IP token: 4 used, 6 left before the per-IP limit of 10.
	other := u
	for i := range 6 {
		other.Email = "other" + string(rune('a'+i)) + "@example.com"
		post("/v1/unlock/start", other, 202)
	}
	other.Email = "last@example.com"
	post("/v1/unlock/start", other, 429)
}
