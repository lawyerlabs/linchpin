package main

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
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
	for _, bad := range []string{"{}", unlockBody("not-an-email"), unlockBody("Owner <owner@example.com>"), unlockBody(strings.Repeat("a", 250) + "@example.com"), `{"installation":"x","workspace":"y","email":"owner@example.com"}`, strings.Repeat(" ", 4096)} {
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
