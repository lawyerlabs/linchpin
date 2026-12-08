package main

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAppKeyHashing(t *testing.T) {
	key, err := newAppKey()
	require.NoError(t, err)
	require.Len(t, key, 43, "32 bytes, unpadded base64url")
	other, err := newAppKey()
	require.NoError(t, err)
	require.NotEqual(t, key, other)
	stored := appKeyHash(key)
	require.Len(t, stored, 32)
	require.NotContains(t, string(stored), key)
	require.True(t, appKeyMatches(key, stored))
	require.False(t, appKeyMatches(other, stored))
	require.False(t, appKeyMatches(key, nil))
}

func TestAppIDAndFromValidation(t *testing.T) {
	for _, ok := range []string{"ab", "signal-lawyers", "app2", strings.Repeat("a", 40)} {
		require.True(t, appIDPattern.MatchString(ok), ok)
	}
	for _, bad := range []string{"a", "Signal", "a:b", "a_b", "a b", strings.Repeat("a", 41), ""} {
		require.False(t, appIDPattern.MatchString(bad), bad)
	}
	addr, err := parseFrom("Signal <codes@example.com>")
	require.NoError(t, err)
	require.Equal(t, "codes@example.com", addr.Address)
	require.Equal(t, "Signal", addr.Name)
	for _, bad := range []string{"", "not-an-email", "a@b.com, c@d.com"} {
		_, err = parseFrom(bad)
		require.Error(t, err, bad)
	}
}

func TestScopesDoNotCollide(t *testing.T) {
	require.Equal(t, "app:signal:user-1", appScope("signal", "user-1"))
	require.Equal(t, "unlock:i:w", unlockScope(unlockRequest{Installation: "i", Workspace: "w"}))
	// App ids hold no colon, so a crafted ref cannot reach another app's scope.
	require.NotEqual(t, appScope("ab", "c:x"), appScope("ab-c", "x"))
	require.False(t, strings.HasPrefix(appScope("ab", ""), "unlock:"))
}

func TestAppMessage(t *testing.T) {
	app := codeApp{ID: "signal", Name: "Signal Lawyers", Subject: "Your Signal code"}
	m := app.message("123456")
	require.Equal(t, "Your Signal code", m.Subject)
	require.Contains(t, m.Text, "Your Signal Lawyers code is 123456.")
	require.Contains(t, m.Text, "10 minutes")
	app.Name = ""
	require.Contains(t, app.message("123456").Text, "Your signal code is 123456.")
}

func TestCodeRequestValidation(t *testing.T) {
	read := func(body string) (codeRequest, bool) {
		return readCodeRequest(httptest.NewRecorder(), httptest.NewRequest("POST", "/", strings.NewReader(body)))
	}
	c, ok := read(`{"email":"Owner@Example.com","ref":"u-1"}`)
	require.True(t, ok)
	require.Equal(t, codeRequest{Email: "owner@example.com", Ref: "u-1"}, c)
	for _, bad := range []string{"{}", `{"email":"x"}`, `{"email":"Owner <o@example.com>"}`, `{"email":"o@example.com","ref":"` + strings.Repeat("r", 129) + `"}`} {
		_, ok = read(bad)
		require.False(t, ok, bad)
	}
}

func TestCodesNeedBearer(t *testing.T) {
	a := newAuthority(nil, nil, nil, nil)
	for _, h := range []string{"", "Bearer ", "Basic abc"} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/v1/codes/start", strings.NewReader(`{"email":"o@example.com"}`))
		if h != "" {
			r.Header.Set("Authorization", h)
		}
		a.codesStart(w, r)
		require.Equal(t, 401, w.Code)
	}
}
