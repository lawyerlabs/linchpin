package modules

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/stretchr/testify/require"
)

// testUnlock points a client at srv, bypassing NewUnlockFromEnv's HTTPS check so httptest can serve it.
func testUnlock(t *testing.T, srv *httptest.Server, pub ed25519.PublicKey, installation string) *Unlock {
	t.Helper()
	client := srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Unlock{installation: installation, base: srv.URL, key: pub, client: client}
}

func signedReceipt(t *testing.T, priv ed25519.PrivateKey, installation, workspace string) string {
	t.Helper()
	now := time.Now().Unix()
	r, err := Sign(priv, Grant{Scope{installation, workspace, PerpetualModule}, true, 1, now, 0, true})
	require.NoError(t, err)
	return r
}

func TestUnlockStatusMapping(t *testing.T) {
	ctx := context.Background()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	installation, workspace := uuid.NewString(), uuid.NewString()
	receipt := signedReceipt(t, priv, installation, workspace)
	cases := []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"code sent", http.StatusAccepted, `{"status":"code_sent"}`, nil},
		{"bad input", http.StatusBadRequest, "invalid", ErrUnlockInput},
		{"wrong code", http.StatusForbidden, "bad code", ErrUnlockRejected},
		{"rate limited", http.StatusTooManyRequests, "slow down", ErrUnlockRateLimited},
		{"send failed", http.StatusBadGateway, "email unavailable", ErrUnlockSendFailed},
		{"smtp unset", http.StatusServiceUnavailable, "not configured", ErrUnlockNotConfigured},
		{"server error", http.StatusInternalServerError, "boom", ErrUnlockUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			u := testUnlock(t, srv, pub, installation)
			err := u.Start(ctx, workspace, "person@example.invalid")
			if tc.want == nil {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, tc.want)
			}
		})
	}

	t.Run("confirm returns verified receipt", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			require.Equal(t, "/v1/unlock/confirm", r.URL.Path)
			_, _ = w.Write([]byte(receipt + "\n"))
		}))
		defer srv.Close()
		got, g, err := testUnlock(t, srv, pub, installation).Confirm(ctx, workspace, "person@example.invalid", "123456")
		require.NoError(t, err)
		require.Equal(t, receipt, got)
		require.True(t, g.Perpetual)
	})

	t.Run("confirm refuses a receipt that does not verify", func(t *testing.T) {
		other := signedReceipt(t, priv, installation, uuid.NewString())
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(other))
		}))
		defer srv.Close()
		_, _, err := testUnlock(t, srv, pub, installation).Confirm(ctx, workspace, "person@example.invalid", "123456")
		require.ErrorIs(t, err, ErrUnlockReceipt)
	})

	t.Run("oversized response is refused", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(strings.Repeat("a", 9000)))
		}))
		defer srv.Close()
		_, _, err := testUnlock(t, srv, pub, installation).Confirm(ctx, workspace, "person@example.invalid", "123456")
		require.ErrorIs(t, err, ErrUnlockUnavailable)
	})

	t.Run("timeout is unavailable", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
		}))
		defer srv.Close()
		u := testUnlock(t, srv, pub, installation)
		u.client.Timeout = 50 * time.Millisecond
		require.ErrorIs(t, u.Start(ctx, workspace, "person@example.invalid"), ErrUnlockUnavailable)
	})

	t.Run("redirects are not followed", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://elsewhere.invalid/", http.StatusFound)
		}))
		defer srv.Close()
		require.ErrorIs(t, testUnlock(t, srv, pub, installation).Start(ctx, workspace, "p@example.invalid"), ErrUnlockUnavailable)
	})
}

func TestNewUnlockFromEnvRefusesInsecureConfig(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	installation := uuid.NewString()
	encoded := base64.StdEncoding.EncodeToString(pub)

	cases := map[string]string{
		"plain http": "http://licensing.example.invalid",
		"userinfo":   "https://user:pw@licensing.example.invalid",
		"query":      "https://licensing.example.invalid/?x=1",
		"empty":      "",
		"fragment":   "https://licensing.example.invalid/#f",
	}
	for name, url := range cases {
		t.Run(name, func(t *testing.T) {
			t.Setenv("LINCHPIN_INSTALLATION_ID", installation)
			t.Setenv("LINCHPIN_LICENSING_URL", url)
			t.Setenv("LINCHPIN_LICENSING_PUBLIC_KEY", encoded)
			require.Nil(t, NewUnlockFromEnv())
		})
	}

	t.Run("https with valid settings", func(t *testing.T) {
		t.Setenv("LINCHPIN_INSTALLATION_ID", installation)
		t.Setenv("LINCHPIN_LICENSING_URL", "https://licensing.example.invalid/")
		t.Setenv("LINCHPIN_LICENSING_PUBLIC_KEY", encoded)
		u := NewUnlockFromEnv()
		require.NotNil(t, u)
		require.Equal(t, "https://licensing.example.invalid", u.base)
		require.Equal(t, installation, u.Installation())
	})
}

func TestEnableUnlockRefusesBadOrInactiveReceipt(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	l := &Licensing{installation: uuid.NewString(), key: pub}
	workspace := uuid.NewString()
	// Both refusals happen before the database is touched, so no pool is needed.
	if _, ok := Installed[PerpetualModule]; !ok {
		Installed.Register(moduleapi.Module{ID: PerpetualModule, Version: "1", Migrations: fstest.MapFS{"001.sql": {Data: []byte("SELECT 1")}}})
		defer delete(Installed, PerpetualModule)
	}
	require.ErrorIs(t, l.EnableUnlock(context.Background(), workspace, PerpetualModule, uuid.NewString(), "garbage"), ErrUnlockReceipt)
	inactive, err := Sign(priv, Grant{Scope{l.installation, workspace, PerpetualModule}, false, 1, time.Now().Unix(), 0, true})
	require.NoError(t, err)
	require.ErrorIs(t, l.EnableUnlock(context.Background(), workspace, PerpetualModule, uuid.NewString(), inactive), ErrNoEntitlement)
}
