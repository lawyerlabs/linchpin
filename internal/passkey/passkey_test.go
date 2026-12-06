package passkey_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/internal/passkey"
	"github.com/lawyerlabs/linchpin/internal/passkey/passkeytest"
)

const origin = "https://app.example.com"

func newService(t *testing.T, store passkey.Store) *passkey.Service {
	t.Helper()
	svc, err := passkey.NewService(passkey.Config{RPID: "example.com", RPDisplayName: "Linchpin", Origins: []string{origin}}, store)
	require.NoError(t, err)
	return svc
}

func newUser() passkey.User {
	return passkey.User{ID: uuid.NewString(), Email: "user@example.com", Name: "Test User"}
}

func enroll(t *testing.T, svc *passkey.Service, user passkey.User, auth *passkeytest.Authenticator) *passkey.Summary {
	t.Helper()
	ctx := context.Background()
	options, token, err := svc.BeginRegistration(ctx, user)
	require.NoError(t, err)
	body, err := auth.Create(options)
	require.NoError(t, err)
	summary, err := svc.FinishRegistration(ctx, user, token, body, "Laptop")
	require.NoError(t, err)
	return summary
}

func login(svc *passkey.Service, auth *passkeytest.Authenticator) (string, error) {
	ctx := context.Background()
	options, token, err := svc.BeginLogin(ctx)
	if err != nil {
		return "", err
	}
	body, err := auth.Get(options)
	if err != nil {
		return "", err
	}
	return svc.FinishLogin(ctx, token, body)
}

func TestEnrollAndLogin(t *testing.T) {
	store := passkeytest.NewMemStore()
	svc := newService(t, store)
	user := newUser()
	auth := passkeytest.New(origin)

	summary := enroll(t, svc, user, auth)
	require.Equal(t, "Laptop", summary.Label)

	userID, err := login(svc, auth)
	require.NoError(t, err)
	require.Equal(t, user.ID, userID)

	list, err := svc.List(context.Background(), user.ID)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.NotNil(t, list[0].LastUsedAt)
	require.Equal(t, uint32(1), store.Creds[0].Credential.Authenticator.SignCount)

	// The user handle is the raw user UUID, never the email.
	id := uuid.MustParse(user.ID)
	require.Equal(t, id[:], auth.UserHandle(0))
}

func TestSyncedPasskeyWithZeroCounterLogsInRepeatedly(t *testing.T) {
	store := passkeytest.NewMemStore()
	svc := newService(t, store)
	user := newUser()
	auth := passkeytest.New(origin)
	auth.Synced = true
	enroll(t, svc, user, auth)

	for i := 0; i < 3; i++ {
		userID, err := login(svc, auth)
		require.NoError(t, err)
		require.Equal(t, user.ID, userID)
	}
	require.Equal(t, uint32(0), store.Creds[0].Credential.Authenticator.SignCount)
	require.False(t, store.Creds[0].Credential.Authenticator.CloneWarning)
}

func TestRegressedCounterIsRejected(t *testing.T) {
	svc := newService(t, passkeytest.NewMemStore())
	auth := passkeytest.New(origin)
	enroll(t, svc, newUser(), auth)
	_, err := login(svc, auth)
	require.NoError(t, err)
	_, err = login(svc, auth)
	require.NoError(t, err)

	auth.SetCounter(0, 0) // next assertion carries counter 1 < stored 2
	_, err = login(svc, auth)
	require.ErrorIs(t, err, passkey.ErrVerification)
}

func TestCeremonyIsSingleUse(t *testing.T) {
	svc := newService(t, passkeytest.NewMemStore())
	auth := passkeytest.New(origin)
	enroll(t, svc, newUser(), auth)

	ctx := context.Background()
	options, token, err := svc.BeginLogin(ctx)
	require.NoError(t, err)
	body, err := auth.Get(options)
	require.NoError(t, err)

	_, err = svc.FinishLogin(ctx, token, body)
	require.NoError(t, err)
	_, err = svc.FinishLogin(ctx, token, body)
	require.ErrorIs(t, err, passkey.ErrVerification, "replayed assertion must fail")
}

func TestConcurrentFinishSucceedsOnce(t *testing.T) {
	svc := newService(t, passkeytest.NewMemStore())
	auth := passkeytest.New(origin)
	enroll(t, svc, newUser(), auth)

	ctx := context.Background()
	options, token, err := svc.BeginLogin(ctx)
	require.NoError(t, err)
	body, err := auth.Get(options)
	require.NoError(t, err)

	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := svc.FinishLogin(ctx, token, body); err == nil {
				mu.Lock()
				successes++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	require.Equal(t, 1, successes)
}

func TestLoginRejections(t *testing.T) {
	ctx := context.Background()

	cases := map[string]func(t *testing.T, svc *passkey.Service, auth *passkeytest.Authenticator) error{
		"wrong origin": func(t *testing.T, svc *passkey.Service, auth *passkeytest.Authenticator) error {
			auth.Origin = "https://evil.example.net"
			_, err := login(svc, auth)
			return err
		},
		"wrong rp id": func(t *testing.T, svc *passkey.Service, auth *passkeytest.Authenticator) error {
			options, token, err := svc.BeginLogin(ctx)
			require.NoError(t, err)
			auth.RPID = "evil.example.net"
			body, err := auth.AssertWith(0, options)
			require.NoError(t, err)
			_, err = svc.FinishLogin(ctx, token, body)
			return err
		},
		"missing user verification": func(t *testing.T, svc *passkey.Service, auth *passkeytest.Authenticator) error {
			auth.SkipUV = true
			_, err := login(svc, auth)
			return err
		},
		"wrong purpose": func(t *testing.T, svc *passkey.Service, auth *passkeytest.Authenticator) error {
			user := newUser()
			_, regToken, err := svc.BeginRegistration(ctx, user)
			require.NoError(t, err)
			options, _, err := svc.BeginLogin(ctx)
			require.NoError(t, err)
			body, err := auth.Get(options)
			require.NoError(t, err)
			_, err = svc.FinishLogin(ctx, regToken, body)
			return err
		},
		"wrong browser binding": func(t *testing.T, svc *passkey.Service, auth *passkeytest.Authenticator) error {
			options, token, err := svc.BeginLogin(ctx)
			require.NoError(t, err)
			body, err := auth.Get(options)
			require.NoError(t, err)
			id, _, _ := strings.Cut(token, ".")
			_, err = svc.FinishLogin(ctx, id+".AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", body)
			return err
		},
		"malformed token": func(t *testing.T, svc *passkey.Service, auth *passkeytest.Authenticator) error {
			_, err := svc.FinishLogin(ctx, "not-a-token", []byte("{}"))
			return err
		},
		"malformed body": func(t *testing.T, svc *passkey.Service, auth *passkeytest.Authenticator) error {
			_, token, err := svc.BeginLogin(ctx)
			require.NoError(t, err)
			_, err = svc.FinishLogin(ctx, token, []byte("{"))
			return err
		},
		"forged user handle": func(t *testing.T, svc *passkey.Service, auth *passkeytest.Authenticator) error {
			other := uuid.New()
			auth.SetUserHandle(0, other[:])
			_, err := login(svc, auth)
			return err
		},
		"unknown credential": func(t *testing.T, svc *passkey.Service, auth *passkeytest.Authenticator) error {
			stranger := passkeytest.New(origin)
			other := newService(t, passkeytest.NewMemStore())
			enroll(t, other, newUser(), stranger)
			_, err := login(svc, stranger)
			return err
		},
	}

	for name, run := range cases {
		t.Run(name, func(t *testing.T) {
			svc := newService(t, passkeytest.NewMemStore())
			auth := passkeytest.New(origin)
			enroll(t, svc, newUser(), auth)
			err := run(t, svc, auth)
			require.ErrorIs(t, err, passkey.ErrVerification)
		})
	}
}

func TestExpiredCeremonyIsRejected(t *testing.T) {
	store := passkeytest.NewMemStore()
	svc, err := passkey.NewService(passkey.Config{RPID: "example.com", Origins: []string{origin}, Timeout: time.Millisecond}, store)
	require.NoError(t, err)
	auth := passkeytest.New(origin)
	user := newUser()

	ctx := context.Background()
	options, token, err := svc.BeginRegistration(ctx, user)
	require.NoError(t, err)
	body, err := auth.Create(options)
	require.NoError(t, err)
	time.Sleep(5 * time.Millisecond)
	_, err = svc.FinishRegistration(ctx, user, token, body, "")
	require.ErrorIs(t, err, passkey.ErrVerification)
	require.Empty(t, store.Creds)
}

func TestRevokedCredentialCannotLogIn(t *testing.T) {
	svc := newService(t, passkeytest.NewMemStore())
	user := newUser()
	auth := passkeytest.New(origin)
	summary := enroll(t, svc, user, auth)

	require.NoError(t, svc.Delete(context.Background(), user.ID, summary.ID))
	_, err := login(svc, auth)
	require.ErrorIs(t, err, passkey.ErrVerification)
}

func TestRevokedBetweenLookupAndSaveIsRejected(t *testing.T) {
	store := passkeytest.NewMemStore()
	svc := newService(t, store)
	auth := passkeytest.New(origin)
	enroll(t, svc, newUser(), auth)
	store.FailUpdate = passkey.ErrNotFound
	_, err := login(svc, auth)
	require.ErrorIs(t, err, passkey.ErrVerification)
}

func TestRegistrationBoundToUser(t *testing.T) {
	svc := newService(t, passkeytest.NewMemStore())
	alice, mallory := newUser(), newUser()
	ctx := context.Background()

	options, token, err := svc.BeginRegistration(ctx, alice)
	require.NoError(t, err)
	body, err := passkeytest.New(origin).Create(options)
	require.NoError(t, err)

	_, err = svc.FinishRegistration(ctx, mallory, token, body, "")
	require.ErrorIs(t, err, passkey.ErrVerification)
	_, err = svc.FinishRegistration(ctx, alice, token, body, "")
	require.ErrorIs(t, err, passkey.ErrVerification, "ceremony was consumed by the failed attempt")
}

func TestRegistrationRejectsMissingUVAndWrongOrigin(t *testing.T) {
	for name, mutate := range map[string]func(*passkeytest.Authenticator){
		"missing uv":   func(a *passkeytest.Authenticator) { a.SkipUV = true },
		"wrong origin": func(a *passkeytest.Authenticator) { a.Origin = "https://evil.example.net" },
		"wrong rp":     func(a *passkeytest.Authenticator) { a.RPID = "evil.example.net" },
	} {
		t.Run(name, func(t *testing.T) {
			store := passkeytest.NewMemStore()
			svc := newService(t, store)
			user := newUser()
			auth := passkeytest.New(origin)
			mutate(auth)
			options, token, err := svc.BeginRegistration(context.Background(), user)
			require.NoError(t, err)
			body, err := auth.Create(options)
			require.NoError(t, err)
			_, err = svc.FinishRegistration(context.Background(), user, token, body, "")
			require.ErrorIs(t, err, passkey.ErrVerification)
			require.Empty(t, store.Creds)
		})
	}
}

func TestFailedPersistenceStoresNothing(t *testing.T) {
	store := passkeytest.NewMemStore()
	store.FailCreate = errors.New("disk full")
	svc := newService(t, store)
	user := newUser()
	options, token, err := svc.BeginRegistration(context.Background(), user)
	require.NoError(t, err)
	body, err := passkeytest.New(origin).Create(options)
	require.NoError(t, err)
	_, err = svc.FinishRegistration(context.Background(), user, token, body, "")
	require.EqualError(t, err, "disk full")
	require.NotErrorIs(t, err, passkey.ErrVerification)
	require.Empty(t, store.Creds)
}

func TestLoginPersistenceFailureIsNotVerificationError(t *testing.T) {
	store := passkeytest.NewMemStore()
	svc := newService(t, store)
	auth := passkeytest.New(origin)
	enroll(t, svc, newUser(), auth)
	store.FailUpdate = errors.New("db down")
	_, err := login(svc, auth)
	require.Error(t, err)
	require.NotErrorIs(t, err, passkey.ErrVerification)
}

func TestLabelAndLimits(t *testing.T) {
	store := passkeytest.NewMemStore()
	svc := newService(t, store)
	user := newUser()
	ctx := context.Background()

	_, _, err := svc.BeginRegistration(ctx, passkey.User{ID: "not-a-uuid"})
	require.Error(t, err)

	options, token, err := svc.BeginRegistration(ctx, user)
	require.NoError(t, err)
	body, err := passkeytest.New(origin).Create(options)
	require.NoError(t, err)
	_, err = svc.FinishRegistration(ctx, user, token, body, strings.Repeat("x", 101))
	require.ErrorIs(t, err, passkey.ErrInvalidLabel)
	summary, err := svc.FinishRegistration(ctx, user, token, body, "  ")
	require.NoError(t, err, "label validation happens before the ceremony is consumed")
	require.Equal(t, "Passkey", summary.Label)

	for len(store.Creds) < passkey.MaxPasskeysPerUser {
		enroll(t, svc, user, passkeytest.New(origin))
	}
	_, _, err = svc.BeginRegistration(ctx, user)
	require.ErrorIs(t, err, passkey.ErrLimit)

	require.ErrorIs(t, svc.Delete(ctx, user.ID, "bad"), passkey.ErrNotFound)
	require.ErrorIs(t, svc.Delete(ctx, uuid.NewString(), store.Creds[0].ID), passkey.ErrNotFound, "cannot delete another user's passkey")
}

func TestDuplicateCredentialRejected(t *testing.T) {
	store := passkeytest.NewMemStore()
	svc := newService(t, store)
	user := newUser()
	auth := passkeytest.New(origin)
	enroll(t, svc, user, auth)

	options, token, err := svc.BeginRegistration(context.Background(), user)
	require.NoError(t, err)
	body, err := auth.Create(options)
	require.NoError(t, err)
	// Pretend the authenticator ignored excludeCredentials and returned an already-enrolled ID.
	store.Creds[0].Credential.ID = auth.LastCredentialID()
	_, err = svc.FinishRegistration(context.Background(), user, token, body, "")
	require.ErrorIs(t, err, passkey.ErrDuplicate)
}

func TestOutstandingLoginsAreBounded(t *testing.T) {
	store := passkeytest.NewMemStore()
	svc := newService(t, store)
	for i := 0; i < passkey.MaxOutstandingLogins; i++ {
		store.Ceremonies[uuid.NewString()] = passkey.Ceremony{Purpose: passkey.PurposeLogin}
	}
	_, _, err := svc.BeginLogin(context.Background())
	require.ErrorIs(t, err, passkey.ErrBusy)
}

func TestConfigFromEnv(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

	cfg, err := passkey.ConfigFromEnv(env(nil), true)
	require.NoError(t, err)
	require.False(t, cfg.Enabled())

	cfg, err = passkey.ConfigFromEnv(env(map[string]string{
		"WEBAUTHN_RP_ID":      "example.com",
		"WEBAUTHN_RP_ORIGINS": "https://app.example.com, https://example.com",
	}), true)
	require.NoError(t, err)
	require.True(t, cfg.Enabled())
	require.Equal(t, "Linchpin", cfg.RPDisplayName)
	require.Equal(t, []string{"https://app.example.com", "https://example.com"}, cfg.Origins)

	cfg, err = passkey.ConfigFromEnv(env(map[string]string{"WEBAUTHN_RP_ID": "localhost", "WEBAUTHN_RP_ORIGINS": "http://localhost:5173"}), false)
	require.NoError(t, err)
	require.True(t, cfg.Enabled())

	for name, m := range map[string]map[string]string{
		"origins without id": {"WEBAUTHN_RP_ORIGINS": "https://app.example.com"},
		"id without origins": {"WEBAUTHN_RP_ID": "example.com"},
		"http in production": {"WEBAUTHN_RP_ID": "example.com", "WEBAUTHN_RP_ORIGINS": "http://app.example.com"},
		"origin outside rp":  {"WEBAUTHN_RP_ID": "example.com", "WEBAUTHN_RP_ORIGINS": "https://example.net"},
		"suffix trick":       {"WEBAUTHN_RP_ID": "example.com", "WEBAUTHN_RP_ORIGINS": "https://badexample.com"},
		"path not origin":    {"WEBAUTHN_RP_ID": "example.com", "WEBAUTHN_RP_ORIGINS": "https://example.com/app"},
		"not a url":          {"WEBAUTHN_RP_ID": "example.com", "WEBAUTHN_RP_ORIGINS": "example.com"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := passkey.ConfigFromEnv(env(m), true)
			require.Error(t, err)
		})
	}

	_, err = passkey.NewService(passkey.Config{}, passkeytest.NewMemStore())
	require.Error(t, err)
}
