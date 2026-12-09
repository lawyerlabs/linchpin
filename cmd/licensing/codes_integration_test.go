//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/email"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/stretchr/testify/require"
	gomail "github.com/wneessen/go-mail"
)

type fakeMailer struct{ from, to, subject, text string }

func (f *fakeMailer) SendMail(c *email.SMTPConfig, m *gomail.Msg) error {
	f.from = c.FromEmail
	var buf bytes.Buffer
	if _, err := m.WriteTo(&buf); err != nil {
		return err
	}
	f.text = buf.String()
	f.to = m.GetToString()[0]
	f.subject = strings.Join(m.GetGenHeader(gomail.HeaderSubject), "")
	return nil
}

func TestEmailCodesForApps(t *testing.T) {
	db := testutil.SetupTestDB(t)
	ctx := t.Context()
	require.NoError(t, ensureSchema(ctx, db))
	a := newAuthority(db, nil, nil, nil)
	a.pepper = []byte("test-pepper-of-at-least-32-bytes")
	mailer := &fakeMailer{}
	a.send = smtpSender(&email.SMTPConfig{Host: "smtp.example.com", Port: 587, FromEmail: "default@example.com", FromName: "Linchpin"}, mailer)

	suffix := strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	addApp := func(id string, extra ...string) string {
		var out bytes.Buffer
		args := append([]string{"add", id, "--name", "App " + id, "--from", "App <codes-" + id + "@example.com>", "--subject", "Your " + id + " code"}, extra...)
		require.NoError(t, appCommand(ctx, db, args, &out))
		lines := strings.Split(strings.TrimSpace(out.String()), "\n")
		require.Len(t, lines, 1, "add prints only the key line")
		key, ok := strings.CutPrefix(lines[0], "CODE_APP_KEY=")
		require.True(t, ok)
		return key
	}
	idA, idB, idC := "a-"+suffix, "b-"+suffix, "c-"+suffix
	t.Cleanup(func() {
		for _, id := range []string{idA, idB, idC} {
			db.Exec(context.Background(), "DELETE FROM code_apps WHERE id=$1", id)
			db.Exec(context.Background(), "DELETE FROM code_leads WHERE app=$1", id)
			db.Exec(context.Background(), "DELETE FROM email_codes WHERE scope LIKE $1", "app:"+id+":%")
		}
	})
	keyA := addApp(idA, "--consent", "signup-v1")
	keyB := addApp(idB)

	// Only the digest is stored.
	var stored []byte
	require.NoError(t, db.QueryRow(ctx, "SELECT key_hash FROM code_apps WHERE id=$1", idA).Scan(&stored))
	require.Equal(t, appKeyHash(keyA), stored)
	var out bytes.Buffer
	require.NoError(t, appCommand(ctx, db, []string{"list"}, &out))
	require.Contains(t, out.String(), idA)
	require.NotContains(t, out.String(), keyA)
	require.Error(t, appCommand(ctx, db, []string{"add", "c-" + suffix, "--from", "nope", "--subject", "s"}, &bytes.Buffer{}))
	require.Error(t, appCommand(ctx, db, []string{"add", "Bad_ID", "--from", "a@example.com", "--subject", "s"}, &bytes.Buffer{}))

	type result struct {
		code int
		body string
	}
	call := func(h http.HandlerFunc, key string, body codeRequest) result {
		data, err := json.Marshal(body)
		require.NoError(t, err)
		r := httptest.NewRequest("POST", "/", bytes.NewReader(data))
		if key != "" {
			r.Header.Set("Authorization", "Bearer "+key)
		}
		w := httptest.NewRecorder()
		h(w, r)
		return result{w.Code, w.Body.String()}
	}
	start := func(key, mail, ref string) result { return call(a.codesStart, key, codeRequest{Email: mail, Ref: ref}) }
	verify := func(key, mail, ref, code string) result {
		return call(a.codesVerify, key, codeRequest{Email: mail, Ref: ref, Code: code})
	}
	// The app name comes first in the mail and its random suffix can contain six digits, so
	// read the code after "code is", not the first six digits.
	lastCode := func() string {
		m := mailedCode.FindStringSubmatch(mailer.text)
		require.Len(t, m, 2, mailer.text)
		return m[1]
	}
	wrong := func(c string) string {
		if c == "000000" {
			return "000001"
		}
		return "000000"
	}

	// Round trip on app A records a lead with its consent; the mail uses A's sender and subject.
	require.Equal(t, result{202, `{"status":"code_sent"}`}, start(keyA, "Owner@Example.com", "signup-1"))
	require.Equal(t, "codes-"+idA+"@example.com", mailer.from)
	require.Contains(t, mailer.to, "owner@example.com")
	require.Equal(t, "Your "+idA+" code", mailer.subject)
	require.Contains(t, mailer.text, "App "+idA)
	code := lastCode()
	require.Len(t, code, 6)
	// A's code cannot verify for app B or for another ref.
	require.Equal(t, 403, verify(keyB, "owner@example.com", "signup-1", code).code)
	require.Equal(t, 403, verify(keyA, "owner@example.com", "signup-2", code).code)
	got := verify(keyA, "owner@example.com", "signup-1", code)
	require.Equal(t, 200, got.code, got.body)
	require.JSONEq(t, `{"verified":true,"email":"owner@example.com","ref":"signup-1"}`, got.body)
	require.Equal(t, result{403, `{"verified":false}`}, verify(keyA, "owner@example.com", "signup-1", code), "a code works once")
	var consent string
	require.NoError(t, db.QueryRow(ctx, "SELECT consent FROM code_leads WHERE app=$1 AND email=$2 AND ref=$3", idA, "owner@example.com", "signup-1").Scan(&consent))
	require.Equal(t, "signup-v1", consent)

	// App B has no consent label: verification works but records no lead.
	require.Equal(t, 202, start(keyB, "owner@example.com", "").code)
	require.Equal(t, "codes-"+idB+"@example.com", mailer.from)
	require.Equal(t, 200, verify(keyB, "owner@example.com", "", lastCode()).code)
	var leads int
	require.NoError(t, db.QueryRow(ctx, "SELECT count(*) FROM code_leads WHERE app=$1", idB).Scan(&leads))
	require.Zero(t, leads)

	// Five wrong attempts lock the code, even against the right one.
	require.Equal(t, 202, start(keyB, "lock@example.com", "r").code)
	code = lastCode()
	for range maxCodeAttempts {
		require.Equal(t, result{403, `{"verified":false}`}, verify(keyB, "lock@example.com", "r", wrong(code)))
	}
	require.Equal(t, 403, verify(keyB, "lock@example.com", "r", code).code)

	// Per-app per-email limit: A has used one start for owner@; two more pass, then 429. B's bucket is separate.
	require.Equal(t, 202, start(keyA, "owner@example.com", "x").code)
	require.Equal(t, 202, start(keyA, "owner@example.com", "y").code)
	require.Equal(t, 429, start(keyA, "owner@example.com", "z").code)
	require.Equal(t, 202, start(keyB, "owner@example.com", "z").code)

	// Bad input and auth failures.
	require.Equal(t, 400, start(keyA, "not-an-email", "").code)
	require.Equal(t, 400, verify(keyA, "owner@example.com", "", "12").code)
	require.Equal(t, 401, start("", "owner@example.com", "").code)
	require.Equal(t, 401, start("unknown-key", "owner@example.com", "").code)
	require.Equal(t, 401, verify("unknown-key", "owner@example.com", "", "123456").code)

	// Rotate: old key stops working, new key works.
	out.Reset()
	require.NoError(t, appCommand(ctx, db, []string{"rotate", idB}, &out))
	newB, ok := strings.CutPrefix(strings.TrimSpace(out.String()), "CODE_APP_KEY=")
	require.True(t, ok)
	require.NotEqual(t, keyB, newB)
	require.Equal(t, 401, start(keyB, "rotate@example.com", "").code)
	require.Equal(t, 202, start(newB, "rotate@example.com", "").code)

	// Disable: the key stops working.
	require.NoError(t, appCommand(ctx, db, []string{"disable", idB}, &bytes.Buffer{}))
	require.Equal(t, 401, start(newB, "rotate@example.com", "").code)
	require.Error(t, appCommand(ctx, db, []string{"rotate", idC}, &bytes.Buffer{}), "unknown app")

	// No SMTP: 503 after auth.
	a.send = nil
	require.Equal(t, 503, start(keyA, "nosmtp@example.com", "").code)
}

func TestCodesVerifyIsLimitedPerIP(t *testing.T) {
	db := testutil.SetupTestDB(t)
	ctx := t.Context()
	require.NoError(t, ensureSchema(ctx, db))
	a := newAuthority(db, nil, nil, nil)
	id := "v-" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	t.Cleanup(func() { db.Exec(context.Background(), "DELETE FROM code_apps WHERE id=$1", id) })
	var out bytes.Buffer
	require.NoError(t, appCommand(ctx, db, []string{"add", id, "--from", "codes@example.com", "--subject", "Code"}, &out))
	key := strings.TrimPrefix(strings.TrimSpace(out.String()), "CODE_APP_KEY=")
	status := func() int {
		r := httptest.NewRequest("POST", "/", strings.NewReader(`{"email":"guess@example.com","code":"123456"}`))
		r.Header.Set("Authorization", "Bearer "+key)
		w := httptest.NewRecorder()
		a.codesVerify(w, r)
		return w.Code
	}
	for range 20 {
		require.Equal(t, 403, status())
	}
	require.Equal(t, 429, status())
}
