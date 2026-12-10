package modules

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/stretchr/testify/require"
)

const testActivationCode = "K7Q2M-9XWFD-3HTRP-B6YNC"

func TestValidActivationCode(t *testing.T) {
	for _, code := range []string{testActivationCode, "k7q2m-9xwfd-3htrp-b6ync", "K7Q2M 9XWFD 3HTRP B6YNC", "K7Q2M9XWFD3HTRPB6YNC", " 0123456789ABCDEFGHJK "} {
		require.True(t, ValidActivationCode(code), code)
	}
	for _, code := range []string{"", "K7Q2M-9XWFD-3HTRP-B6YN", "K7Q2M-9XWFD-3HTRP-B6YNCA", "K7Q2M-9XWFD-3HTRP-B6YNI", "L7Q2M-9XWFD-3HTRP-B6YNC", "O7Q2M-9XWFD-3HTRP-B6YNC", "U7Q2M-9XWFD-3HTRP-B6YNC", "K7Q2M_9XWFD_3HTRP_B6YNC", "ſ7Q2M-9XWFD-3HTRP-B6YNC", "K7Q2M-9XWFD-3HTRP-B6YNé"} {
		require.False(t, ValidActivationCode(code), code)
	}
}

// registerTestModule installs a stub paid module for one test.
func registerTestModule(t *testing.T) string {
	t.Helper()
	id := "test-" + uuid.NewString()
	Installed.Register(moduleapi.Module{ID: id, Version: "1", Migrations: fstest.MapFS{"001.sql": {Data: []byte("SELECT 1")}}})
	t.Cleanup(func() { delete(Installed, id) })
	return id
}

func TestActivateStatusMapping(t *testing.T) {
	ctx := context.Background()
	id := registerTestModule(t)
	installation, workspace := uuid.NewString(), uuid.NewString()
	const token = "0123456789abcdef0123456789abcdef-credential"
	sum := sha256.Sum256([]byte(token))
	for status, want := range map[int]error{
		http.StatusBadRequest:          ErrActivationInput,
		http.StatusForbidden:           ErrActivationRejected,
		http.StatusConflict:            ErrActivationConflict,
		http.StatusTooManyRequests:     ErrActivationRateLimited,
		http.StatusServiceUnavailable:  ErrActivationUnavailable,
		http.StatusOK:                  ErrActivationUnavailable,
		http.StatusFound:               ErrActivationUnavailable,
		http.StatusInternalServerError: ErrActivationUnavailable,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			require.Equal(t, "/v1/activate", r.URL.Path)
			require.Equal(t, http.MethodPost, r.Method)
			require.Empty(t, r.Header.Get("Authorization"), "the bearer token is never sent to /v1/activate")
			var body map[string]string
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			require.Equal(t, map[string]string{
				"installation": installation, "workspace": workspace, "module": id, "code": "k7q2m 9xwfd-3htrp-b6ync",
				"installation_token_sha256": hex.EncodeToString(sum[:]),
			}, body, "the code goes as typed; the authority normalises it")
			if status == http.StatusFound {
				w.Header().Set("Location", "https://example.invalid/")
			}
			if status == http.StatusTooManyRequests {
				w.Header().Set("Retry-After", "60")
			}
			w.WriteHeader(status)
			_, _ = w.Write([]byte("authority detail " + testActivationCode))
		}))
		client := srv.Client()
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		l := NewLicensingWithAuthorityForTest(nil, installation, srv.URL, token, nil, client)
		err := l.Activate(ctx, workspace, id, uuid.NewString(), "k7q2m 9xwfd-3htrp-b6ync")
		require.ErrorIs(t, err, want, "status %d", status)
		require.NotContains(t, err.Error(), "authority detail")
		require.NotContains(t, err.Error(), srv.URL)
		srv.Close()
	}
}

func TestActivateRefusesBeforeCallingTheAuthority(t *testing.T) {
	ctx := context.Background()
	id := registerTestModule(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("authority called for %s", r.URL.Path)
	}))
	defer srv.Close()
	l := NewLicensingWithAuthorityForTest(nil, uuid.NewString(), srv.URL, "credential-credential-credential-1", nil, srv.Client())
	workspace := uuid.NewString()

	require.ErrorIs(t, l.Activate(ctx, workspace, PerpetualModule, "actor", testActivationCode), ErrActivationNotSupported)
	require.ErrorIs(t, l.Activate(ctx, workspace, "not-installed", "actor", testActivationCode), ErrUnknownModule)
	require.ErrorIs(t, l.Activate(ctx, workspace, id, "actor", "123456"), ErrActivationInput)
	var none *Licensing
	require.Error(t, none.Activate(ctx, workspace, id, "actor", testActivationCode))
	noToken := NewLicensingWithAuthorityForTest(nil, uuid.NewString(), srv.URL, "", nil, srv.Client())
	require.ErrorIs(t, noToken.Activate(ctx, workspace, id, "actor", testActivationCode), ErrNoCredential)
}

func TestActivateUnreachableAuthority(t *testing.T) {
	id := registerTestModule(t)
	srv := httptest.NewServer(http.NotFoundHandler())
	base := srv.URL
	srv.Close()
	l := NewLicensingWithAuthorityForTest(nil, uuid.NewString(), base, "credential-credential-credential-1", nil, http.DefaultClient)
	err := l.Activate(context.Background(), uuid.NewString(), id, "actor", testActivationCode)
	require.ErrorIs(t, err, ErrActivationUnavailable)
	require.NotContains(t, err.Error(), base)
}

func TestNewInstallationToken(t *testing.T) {
	a, b := newInstallationToken(), newInstallationToken()
	require.Len(t, a, 43)
	require.NotEqual(t, a, b)
	require.NotContains(t, a, "=")
}
