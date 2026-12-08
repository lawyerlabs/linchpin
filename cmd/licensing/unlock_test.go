package main

import (
	"encoding/base64"
	"fmt"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"
)

func unlockBody(email string) string {
	return `{"installation":"` + uuid.NewString() + `","workspace":"` + uuid.NewString() + `","email":"` + email + `"}`
}

func TestUnlockStartValidatesAndNeedsSMTP(t *testing.T) {
	a := newAuthority(nil, nil, nil, nil)
	post := func(body string) int {
		w := httptest.NewRecorder()
		a.unlockStart(w, httptest.NewRequest("POST", "/v1/unlock/start", strings.NewReader(body)))
		return w.Code
	}
	require.Equal(t, 503, post(unlockBody("owner@example.com")))
	for _, bad := range []string{"{}", unlockBody("not-an-email"), unlockBody("Owner <owner@example.com>"), unlockBody(strings.Repeat("a", 250) + "@example.com"), `{"installation":"x","workspace":"y","email":"owner@example.com"}`, `{"installation":"` + uuid.NewString() + `","workspace":"` + uuid.NewString() + `","email":"owner@example.com","code":"` + strings.Repeat("1", 2048) + `"}`} {
		require.Equal(t, 400, post(bad), bad)
	}
}

func TestLimiterTrips(t *testing.T) {
	l := newLimiter(10*60e9, 3)
	for range 3 {
		require.True(t, l.allow("owner@example.com"))
	}
	require.False(t, l.allow("owner@example.com"))
	require.True(t, l.allow("other@example.com"))
}

func TestUnlockSMTPConfig(t *testing.T) {
	t.Setenv("LINCHPIN_LICENSING_SMTP_HOST", "")
	c, err := loadUnlockSMTP()
	require.NoError(t, err)
	require.Nil(t, c)
	t.Setenv("LINCHPIN_LICENSING_SMTP_HOST", "smtp.example.com")
	t.Setenv("LINCHPIN_LICENSING_SMTP_FROM", "Linchpin <no-reply@example.com>")
	c, err = loadUnlockSMTP()
	require.NoError(t, err)
	require.Equal(t, 587, c.Port)
	require.True(t, c.UseTLS)
	require.Equal(t, "no-reply@example.com", c.FromEmail)
	t.Setenv("LINCHPIN_LICENSING_SMTP_TLS", "none")
	_, err = loadUnlockSMTP()
	require.Error(t, err, "plaintext is refused")
	t.Setenv("LINCHPIN_LICENSING_SMTP_TLS", "implicit")
	_, err = loadUnlockSMTP()
	require.Error(t, err, "implicit TLS needs port 465")
	t.Setenv("LINCHPIN_LICENSING_SMTP_PORT", "465")
	c, err = loadUnlockSMTP()
	require.NoError(t, err)
	require.Equal(t, 465, c.Port)
	t.Setenv("LINCHPIN_LICENSING_SMTP_TLS", "")
	_, err = loadUnlockSMTP()
	require.Error(t, err, "STARTTLS cannot run on 465")
	t.Setenv("LINCHPIN_LICENSING_SMTP_FROM", "")
	_, err = loadUnlockSMTP()
	require.Error(t, err)
}

func TestReadUnlockCanonicalisesScope(t *testing.T) {
	id, ws := uuid.New(), uuid.New()
	for _, form := range []func(uuid.UUID) string{
		func(u uuid.UUID) string { return u.String() },
		func(u uuid.UUID) string { return strings.ToUpper(u.String()) },
		func(u uuid.UUID) string { return "{" + u.String() + "}" },
		func(u uuid.UUID) string { return "urn:uuid:" + u.String() },
	} {
		body := `{"installation":"` + form(id) + `","workspace":"` + form(ws) + `","email":"Owner@Example.com"}`
		u, ok := readUnlock(httptest.NewRecorder(), httptest.NewRequest("POST", "/", strings.NewReader(body)))
		require.True(t, ok, body)
		require.Equal(t, unlockRequest{Installation: id.String(), Workspace: ws.String(), Email: "owner@example.com"}, u)
	}
}

func TestIPKeyGroupsIPv6By64(t *testing.T) {
	require.Equal(t, ipKey("2001:db8:1:2:aaaa::1"), ipKey("2001:db8:1:2:bbbb::2"))
	require.NotEqual(t, ipKey("2001:db8:1:2::1"), ipKey("2001:db8:1:3::1"))
	require.Equal(t, "192.0.2.1", ipKey("192.0.2.1"))
	require.Equal(t, "192.0.2.1", ipKey("::ffff:192.0.2.1"))
}

func TestStartLimits(t *testing.T) {
	a := newAuthority(nil, nil, nil, nil)
	start := func(email, ip string) bool {
		r := httptest.NewRequest("POST", "/v1/unlock/start", nil)
		r.RemoteAddr = net.JoinHostPort(ip, "1234")
		return a.allowStart(r, "", email)
	}
	// Global cap: 30 in a burst across distinct IPs and emails.
	for i := range 30 {
		require.True(t, start(fmt.Sprintf("user%d@example.com", i), fmt.Sprintf("192.0.2.%d", i)))
	}
	require.False(t, start("late@example.com", "198.51.100.1"))

	// IPv6 neighbors in one /64 share the per-IP bucket of 10.
	a = newAuthority(nil, nil, nil, nil)
	for i := range 10 {
		require.True(t, start(fmt.Sprintf("v6-%d@example.com", i), fmt.Sprintf("2001:db8::%x", i+1)))
	}
	require.False(t, start("v6-x@example.com", "2001:db8::ffff"))
	require.True(t, start("v6-y@example.com", "2001:db8:0:1::1"))
}

func TestLimiterEvictsOnlyIdleBuckets(t *testing.T) {
	l := newLimiter(time.Hour, 2)
	for i := range maxBuckets {
		l.buckets[fmt.Sprint(i)] = rate.NewLimiter(rate.Every(time.Hour), 2)
	}
	require.True(t, l.allow("spent"))
	require.True(t, l.allow("spent"))
	// Every idle bucket is full, so the next new key evicts them but keeps the spent one.
	require.True(t, l.allow("new"))
	require.False(t, l.allow("spent"))
}

func TestPepperRequiredWithSMTP(t *testing.T) {
	t.Setenv("LINCHPIN_LICENSING_SMTP_HOST", "")
	a := newAuthority(nil, nil, nil, nil)
	require.NoError(t, a.configureUnlock(nil))
	require.Nil(t, a.send)
	t.Setenv("LINCHPIN_LICENSING_SMTP_HOST", "smtp.example.com")
	t.Setenv("LINCHPIN_LICENSING_SMTP_FROM", "no-reply@example.com")
	t.Setenv("LINCHPIN_LICENSING_CODE_PEPPER", "")
	require.Error(t, a.configureUnlock(nil))
	t.Setenv("LINCHPIN_LICENSING_CODE_PEPPER", base64.StdEncoding.EncodeToString(make([]byte, 31)))
	require.Error(t, a.configureUnlock(nil))
	t.Setenv("LINCHPIN_LICENSING_CODE_PEPPER", base64.StdEncoding.EncodeToString([]byte(strings.Repeat("p", 32))))
	require.NoError(t, a.configureUnlock(nil))
	require.NotNil(t, a.send)
	require.Len(t, a.pepper, 32)
	require.NotEqual(t, hashCode(a.pepper, []byte("salt"), "123456"), hashCode(nil, []byte("salt"), "123456"))
}
