package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/passkey"
	"github.com/lawyerlabs/linchpin/internal/passkey/passkeytest"
	"github.com/lawyerlabs/linchpin/internal/tenant"
)

const passkeyTestOrigin = "http://localhost:5173"

type passkeyFixture struct {
	h      *Handlers
	repo   *mockTenantRepository
	store  *passkeytest.MemStore
	router http.Handler
	userID string
	auth   *passkeytest.Authenticator
	audit  *mockSecurityAuditService
}

func newPasskeyFixture(t *testing.T) *passkeyFixture {
	t.Helper()
	h, repo := setupAuthTestHandlers()
	store := passkeytest.NewMemStore()
	svc, err := passkey.NewService(passkey.Config{RPID: "localhost", Origins: []string{passkeyTestOrigin}}, store)
	require.NoError(t, err)
	h.passkeyService = svc
	h.loginAttemptLimiter = auth.NewLoginAttemptLimiter(3, time.Minute, time.Minute)

	userID := uuid.NewString()
	repo.addTestUser(userID, "alice@example.com", "Alice", "correct-horse", true)
	repo.addTestTenant("tenant-1", "Firm", "firm")
	repo.tenantUsers["tenant-1"] = []tenant.TenantUser{{TenantID: "tenant-1", UserID: userID, Role: tenant.RoleOwner, IsActive: true, CreatedAt: time.Now()}}

	r := chi.NewRouter()
	r.Post("/auth/passkeys/login/begin", h.BeginPasskeyLogin)
	r.Post("/auth/passkeys/login/finish", h.FinishPasskeyLogin)
	r.Group(func(r chi.Router) {
		r.Use(h.tokenService.Middleware)
		r.Get("/me/passkeys", h.ListPasskeys)
		r.Post("/me/passkeys/register/begin", h.BeginPasskeyRegistration)
		r.Post("/me/passkeys/register/finish", h.FinishPasskeyRegistration)
		r.Delete("/me/passkeys/{passkeyID}", h.DeletePasskey)
	})
	return &passkeyFixture{h: h, repo: repo, store: store, router: r, userID: userID, auth: passkeytest.New(passkeyTestOrigin), audit: h.securityAuditService.(*mockSecurityAuditService)}
}

func (f *passkeyFixture) accessToken(t *testing.T, userID string) string {
	t.Helper()
	token, err := f.h.tokenService.GenerateAccessToken(userID, "alice@example.com", "", "")
	require.NoError(t, err)
	return token
}

func (f *passkeyFixture) do(t *testing.T, method, path, bearer string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		switch b := body.(type) {
		case string:
			buf.WriteString(b)
		default:
			require.NoError(t, json.NewEncoder(&buf).Encode(body))
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	return rec
}

func decodeBegin[T any](t *testing.T, rec *httptest.ResponseRecorder) (string, *T) {
	t.Helper()
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var resp struct {
		Ceremony string `json:"ceremony"`
		Options  T      `json:"options"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	require.NotEmpty(t, resp.Ceremony)
	return resp.Ceremony, &resp.Options
}

func (f *passkeyFixture) enroll(t *testing.T) string {
	t.Helper()
	bearer := f.accessToken(t, f.userID)
	ceremony, options := decodeBegin[protocol.CredentialCreation](t, f.do(t, http.MethodPost, "/me/passkeys/register/begin", bearer, map[string]string{"password": "correct-horse"}))
	credential, err := f.auth.Create(options)
	require.NoError(t, err)
	rec := f.do(t, http.MethodPost, "/me/passkeys/register/finish", bearer, map[string]any{"ceremony": ceremony, "credential": json.RawMessage(credential), "label": "Laptop"})
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var summary passkey.Summary
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &summary))
	return summary.ID
}

func (f *passkeyFixture) passkeyLogin(t *testing.T, tenantID string) *httptest.ResponseRecorder {
	t.Helper()
	ceremony, options := decodeBegin[protocol.CredentialAssertion](t, f.do(t, http.MethodPost, "/auth/passkeys/login/begin", "", nil))
	assertion, err := f.auth.Get(options)
	require.NoError(t, err)
	return f.do(t, http.MethodPost, "/auth/passkeys/login/finish", "", map[string]any{"ceremony": ceremony, "credential": json.RawMessage(assertion), "tenant_id": tenantID})
}

func TestPasskeyEnrollLoginAndRemove(t *testing.T) {
	f := newPasskeyFixture(t)
	passkeyID := f.enroll(t)
	require.Equal(t, auth.SecurityAuditActionPasskeyRegistered, f.audit.events[0].Action)

	rec := f.passkeyLogin(t, "tenant-1")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var resp map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	require.NotEmpty(t, resp["refresh_token"])
	require.Equal(t, "Bearer", resp["token_type"])
	claims, err := f.h.tokenService.ValidateAccessToken(resp["access_token"].(string))
	require.NoError(t, err)
	require.Equal(t, f.userID, claims.UserID)
	require.Equal(t, "tenant-1", claims.TenantID)
	require.Equal(t, tenant.RoleOwner, claims.Role)

	login := f.audit.events[0]
	require.Equal(t, auth.SecurityAuditActionLogin, login.Action)
	require.Equal(t, "passkey", login.Metadata["auth_method"])
	require.Equal(t, "tenant-1", login.Metadata["tenant_id"])
	for _, event := range f.audit.events {
		for _, v := range event.Metadata {
			require.NotContains(t, v, "challenge")
		}
	}

	bearer := f.accessToken(t, f.userID)
	list := f.do(t, http.MethodGet, "/me/passkeys", bearer, nil)
	require.Equal(t, http.StatusOK, list.Code)
	require.Contains(t, list.Body.String(), "Laptop")
	require.NotContains(t, list.Body.String(), "publicKey")
	require.NotContains(t, list.Body.String(), "credential")

	require.Equal(t, http.StatusForbidden, f.do(t, http.MethodDelete, "/me/passkeys/"+passkeyID, bearer, map[string]string{"password": "wrong"}).Code)
	require.Equal(t, http.StatusNoContent, f.do(t, http.MethodDelete, "/me/passkeys/"+passkeyID, bearer, map[string]string{"password": "correct-horse"}).Code)
	require.Equal(t, auth.SecurityAuditActionPasskeyRemoved, f.audit.events[0].Action)

	rec = f.passkeyLogin(t, "")
	require.Equal(t, http.StatusUnauthorized, rec.Code, "revoked passkey must not sign in")
	require.Equal(t, auth.SecurityAuditActionLoginFailed, f.audit.events[0].Action)
	require.Equal(t, "invalid_passkey", f.audit.events[0].Metadata["reason"])
}

func TestPasskeyLoginReplayAndTenantChecks(t *testing.T) {
	f := newPasskeyFixture(t)
	f.enroll(t)

	ceremony, options := decodeBegin[protocol.CredentialAssertion](t, f.do(t, http.MethodPost, "/auth/passkeys/login/begin", "", nil))
	assertion, err := f.auth.Get(options)
	require.NoError(t, err)
	body := map[string]any{"ceremony": ceremony, "credential": json.RawMessage(assertion)}
	require.Equal(t, http.StatusOK, f.do(t, http.MethodPost, "/auth/passkeys/login/finish", "", body).Code)
	require.Equal(t, http.StatusUnauthorized, f.do(t, http.MethodPost, "/auth/passkeys/login/finish", "", body).Code, "replay")

	rec := f.passkeyLogin(t, "tenant-other")
	require.Equal(t, http.StatusForbidden, rec.Code)
	require.Equal(t, "tenant_access_denied", f.audit.events[0].Metadata["reason"])
	require.Equal(t, "passkey", f.audit.events[0].Metadata["auth_method"])

	f.repo.tenantUsers["tenant-1"][0].IsActive = false
	require.Equal(t, http.StatusForbidden, f.passkeyLogin(t, "tenant-1").Code)

	f.repo.users[f.userID].IsActive = false
	rec = f.passkeyLogin(t, "")
	require.Equal(t, http.StatusForbidden, rec.Code)
	require.Contains(t, rec.Body.String(), "Account is disabled")
}

func TestPasskeyLoginNoSessionWhenRefreshSessionFails(t *testing.T) {
	f := newPasskeyFixture(t)
	f.enroll(t)
	f.h.refreshSessionService.(*mockRefreshSessionService).createErr = errors.New("db down")
	rec := f.passkeyLogin(t, "")
	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.NotContains(t, rec.Body.String(), "access_token")
}

func TestPasskeyLoginUnknownUserAndBadInput(t *testing.T) {
	f := newPasskeyFixture(t)
	f.enroll(t)
	f.repo.getUserByIDErr = errors.New("gone")
	require.Equal(t, http.StatusUnauthorized, f.passkeyLogin(t, "").Code)
	f.repo.getUserByIDErr = nil

	require.Equal(t, http.StatusBadRequest, f.do(t, http.MethodPost, "/auth/passkeys/login/finish", "", "{").Code)
	require.Equal(t, http.StatusUnauthorized, f.do(t, http.MethodPost, "/auth/passkeys/login/finish", "", map[string]string{"ceremony": "x"}).Code)
}

func TestPasskeyManagementRequiresPersonalSession(t *testing.T) {
	f := newPasskeyFixture(t)
	passkeyID := f.enroll(t)

	apiTokenRouter := chi.NewRouter()
	apiTokenRouter.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), auth.ClaimsContextKey, &auth.Claims{UserID: f.userID, TokenKind: auth.TokenKindAPIToken})
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	})
	apiTokenRouter.Get("/me/passkeys", f.h.ListPasskeys)
	apiTokenRouter.Post("/me/passkeys/register/begin", f.h.BeginPasskeyRegistration)
	apiTokenRouter.Post("/me/passkeys/register/finish", f.h.FinishPasskeyRegistration)
	apiTokenRouter.Delete("/me/passkeys/{passkeyID}", f.h.DeletePasskey)
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/me/passkeys"},
		{http.MethodPost, "/me/passkeys/register/begin"},
		{http.MethodPost, "/me/passkeys/register/finish"},
		{http.MethodDelete, "/me/passkeys/" + passkeyID},
	} {
		rec := httptest.NewRecorder()
		apiTokenRouter.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(`{"password":"correct-horse"}`)))
		require.Equal(t, http.StatusForbidden, rec.Code, tc.path)
	}

	// No claims at all.
	rec := httptest.NewRecorder()
	f.h.ListPasskeys(rec, httptest.NewRequest(http.MethodGet, "/me/passkeys", nil))
	require.Equal(t, http.StatusUnauthorized, rec.Code)
}

func TestPasskeyCrossUserManagementDenied(t *testing.T) {
	f := newPasskeyFixture(t)
	passkeyID := f.enroll(t)

	bobID := uuid.NewString()
	f.repo.addTestUser(bobID, "bob@example.com", "Bob", "bob-password", true)
	bob := f.accessToken(t, bobID)

	list := f.do(t, http.MethodGet, "/me/passkeys", bob, nil)
	require.Equal(t, http.StatusOK, list.Code)
	require.JSONEq(t, "[]", list.Body.String())
	require.Equal(t, http.StatusNotFound, f.do(t, http.MethodDelete, "/me/passkeys/"+passkeyID, bob, map[string]string{"password": "bob-password"}).Code)

	// Bob cannot finish Alice's enrollment ceremony.
	alice := f.accessToken(t, f.userID)
	ceremony, options := decodeBegin[protocol.CredentialCreation](t, f.do(t, http.MethodPost, "/me/passkeys/register/begin", alice, map[string]string{"password": "correct-horse"}))
	credential, err := passkeytest.New(passkeyTestOrigin).Create(options)
	require.NoError(t, err)
	rec := f.do(t, http.MethodPost, "/me/passkeys/register/finish", bob, map[string]any{"ceremony": ceremony, "credential": json.RawMessage(credential)})
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Len(t, f.store.Creds, 1)
}

func TestPasskeyEnrollmentRequiresPasswordAndIsRateLimited(t *testing.T) {
	f := newPasskeyFixture(t)
	bearer := f.accessToken(t, f.userID)

	require.Equal(t, http.StatusBadRequest, f.do(t, http.MethodPost, "/me/passkeys/register/begin", bearer, "{").Code)
	for i := 0; i < 3; i++ { // limiter allows 3 failures; the 4th locks
		require.Equal(t, http.StatusForbidden, f.do(t, http.MethodPost, "/me/passkeys/register/begin", bearer, map[string]string{"password": "nope"}).Code)
	}
	require.Equal(t, http.StatusTooManyRequests, f.do(t, http.MethodPost, "/me/passkeys/register/begin", bearer, map[string]string{"password": "nope"}).Code)
	require.Equal(t, http.StatusTooManyRequests, f.do(t, http.MethodPost, "/me/passkeys/register/begin", bearer, map[string]string{"password": "correct-horse"}).Code, "locked even with the right password")

	f.repo.users[f.userID].IsActive = false
	require.Equal(t, http.StatusUnauthorized, f.do(t, http.MethodPost, "/me/passkeys/register/begin", f.accessToken(t, f.userID), map[string]string{"password": "correct-horse"}).Code)
}

func TestPasskeyRegistrationFinishErrors(t *testing.T) {
	f := newPasskeyFixture(t)
	bearer := f.accessToken(t, f.userID)
	require.Equal(t, http.StatusBadRequest, f.do(t, http.MethodPost, "/me/passkeys/register/finish", bearer, "{").Code)

	ceremony, options := decodeBegin[protocol.CredentialCreation](t, f.do(t, http.MethodPost, "/me/passkeys/register/begin", bearer, map[string]string{"password": "correct-horse"}))
	credential, err := f.auth.Create(options)
	require.NoError(t, err)
	long := make([]byte, 101)
	for i := range long {
		long[i] = 'x'
	}
	rec := f.do(t, http.MethodPost, "/me/passkeys/register/finish", bearer, map[string]any{"ceremony": ceremony, "credential": json.RawMessage(credential), "label": string(long)})
	require.Equal(t, http.StatusBadRequest, rec.Code)

	f.store.FailCreate = errors.New("db down")
	rec = f.do(t, http.MethodPost, "/me/passkeys/register/finish", bearer, map[string]any{"ceremony": ceremony, "credential": json.RawMessage(credential)})
	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.Empty(t, f.store.Creds)

	f.repo.users[f.userID].IsActive = false
	require.Equal(t, http.StatusUnauthorized, f.do(t, http.MethodPost, "/me/passkeys/register/finish", bearer, map[string]any{"ceremony": ceremony}).Code)
}

func TestPasskeyEndpointsDisabled(t *testing.T) {
	h, _ := setupAuthTestHandlers()
	for _, handler := range []http.HandlerFunc{h.BeginPasskeyLogin, h.FinishPasskeyLogin, h.ListPasskeys, h.BeginPasskeyRegistration, h.FinishPasskeyRegistration, h.DeletePasskey} {
		rec := httptest.NewRecorder()
		handler(rec, httptest.NewRequest(http.MethodPost, "/", nil))
		require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	}
}

func TestRespondPasskeyErrorMapping(t *testing.T) {
	h := &Handlers{}
	for err, status := range map[error]int{
		passkey.ErrVerification: http.StatusUnauthorized,
		passkey.ErrNotFound:     http.StatusNotFound,
		passkey.ErrLimit:        http.StatusConflict,
		passkey.ErrDuplicate:    http.StatusConflict,
		passkey.ErrInvalidLabel: http.StatusBadRequest,
		passkey.ErrBusy:         http.StatusTooManyRequests,
		errors.New("boom"):      http.StatusInternalServerError,
	} {
		rec := httptest.NewRecorder()
		h.respondPasskeyError(rec, err)
		require.Equal(t, status, rec.Code, err.Error())
		require.NotContains(t, rec.Body.String(), "boom")
	}
}

func TestPasswordLoginAuditRecordsMethod(t *testing.T) {
	f := newPasskeyFixture(t)
	req := httptest.NewRequest(http.MethodPost, "/auth/login", bytes.NewBufferString(`{"email":"alice@example.com","password":"correct-horse"}`))
	w := httptest.NewRecorder()
	f.h.Login(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "password", f.audit.events[0].Metadata["auth_method"])
}
