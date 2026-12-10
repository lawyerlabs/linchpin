package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/credentials"
	"github.com/lawyerlabs/linchpin/internal/tenant"
)

const (
	openRouterTestOrigin = "https://app.example.com"
	openRouterTestKey    = "sk-or-v1-fake-test-key-0123456789"
	openRouterTestCode   = "fake-auth-code"
)

// openRouterAgree is the start body of an admin who agreed to data sharing.
var openRouterAgree = map[string]bool{"acknowledge_data_sharing": true}

// fakeOpenRouter answers the key exchange like openrouter.ai, checking the PKCE verifier
// against the challenge sent to the authorization page.
type fakeOpenRouter struct {
	challenge string
	status    int
	calls     int
}

func (f *fakeOpenRouter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.calls++
	if r.Method != http.MethodPost || r.URL.Path != "/api/v1/auth/keys" || r.Header.Get("Content-Type") != "application/json" {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var body map[string]string
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if f.status != 0 {
		if f.status == http.StatusFound {
			// A redirect back to the exchange would succeed if it were followed.
			f.status = 0
			w.Header().Set("Location", "/api/v1/auth/keys")
			w.WriteHeader(http.StatusFound)
			return
		}
		w.WriteHeader(f.status)
		_, _ = w.Write([]byte(`{"error":{"message":"upstream detail ` + openRouterTestKey + `"}}`))
		return
	}
	sum := sha256.Sum256([]byte(body["code_verifier"]))
	if body["code"] != openRouterTestCode || body["code_challenge_method"] != "S256" || base64.RawURLEncoding.EncodeToString(sum[:]) != f.challenge {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"key": openRouterTestKey})
}

func setupOpenRouterHandlers(t *testing.T) (*Handlers, *memoryCredentialRepo, *mockTenantRepository, *fakeOpenRouter) {
	t.Helper()
	h, repo, tenantRepo := setupCredentialHandlers(t)
	fake := &fakeOpenRouter{}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	h.allowedOrigins = []string{"http://localhost:5173", openRouterTestOrigin}
	h.openRouterURL = server.URL
	return h, repo, tenantRepo, fake
}

func openRouterRequest(tenantID string, body any, claims *auth.Claims, cookie *http.Cookie) *http.Request {
	req := makeAuthenticatedRequest(http.MethodPost, openRouterCookiePath(tenantID)+"/start", body, claims)
	req.Header.Set("Origin", openRouterTestOrigin)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	return withURLParams(req, map[string]string{"tenantID": tenantID})
}

// startOpenRouter runs start and returns the sign-in cookie and the authorization URL.
func startOpenRouter(t *testing.T, h *Handlers, claims *auth.Claims) (*http.Cookie, *url.URL) {
	t.Helper()
	w := httptest.NewRecorder()
	h.StartOpenRouterConnect(w, openRouterRequest("tenant-1", openRouterAgree, claims, nil))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var reply struct {
		AuthorizationURL string `json:"authorization_url"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &reply))
	authURL, err := url.Parse(reply.AuthorizationURL)
	require.NoError(t, err)
	cookies := w.Result().Cookies()
	require.Len(t, cookies, 1)
	return cookies[0], authURL
}

func completeOpenRouter(h *Handlers, tenantID string, claims *auth.Claims, cookie *http.Cookie, code string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.CompleteOpenRouterConnect(w, openRouterRequest(tenantID, map[string]string{"code": code}, claims, cookie))
	return w
}

// captureLogs sends the global logger to a buffer for the rest of the test.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	previous := log.Logger
	log.Logger = zerolog.New(&buf)
	t.Cleanup(func() { log.Logger = previous })
	return &buf
}

func TestStartOpenRouterConnect(t *testing.T) {
	h, _, _, _ := setupOpenRouterHandlers(t)
	admin := createTestClaims("admin-1", "a@example.com", "tenant-1", tenant.RoleAdmin)

	cookie, authURL := startOpenRouter(t, h, admin)
	require.Equal(t, "https", authURL.Scheme)
	require.Equal(t, "openrouter.ai", authURL.Host)
	require.Equal(t, "/auth", authURL.Path)
	query := authURL.Query()
	require.Equal(t, openRouterTestOrigin+"/settings/api-access/openrouter/callback", query.Get("callback_url"))
	require.Equal(t, "S256", query.Get("code_challenge_method"))
	require.Len(t, query.Get("code_challenge"), 43, "base64url SHA-256 without padding")

	require.Equal(t, openRouterCookieName, cookie.Name)
	require.Equal(t, "/api/v1/tenants/tenant-1/credentials/openrouter/connect", cookie.Path)
	require.True(t, cookie.HttpOnly)
	require.True(t, cookie.Secure)
	require.Equal(t, http.SameSiteLaxMode, cookie.SameSite)
	require.Equal(t, 600, cookie.MaxAge)
	require.WithinDuration(t, time.Now().Add(10*time.Minute), cookie.Expires, time.Minute)

	// The cookie is encrypted: it must not reveal the verifier, user or tenant.
	state, ok := h.openOpenRouterState(openRouterRequest("tenant-1", nil, admin, cookie), "tenant-1", "admin-1")
	require.True(t, ok)
	require.NotContains(t, cookie.Value, state.Verifier)
	sum := sha256.Sum256([]byte(state.Verifier))
	require.Equal(t, base64.RawURLEncoding.EncodeToString(sum[:]), query.Get("code_challenge"))
	raw, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "admin-1")
	require.NotContains(t, string(raw), "tenant-1")

	for name, origin := range map[string]string{"missing": "", "unknown": "https://evil.example", "with path": openRouterTestOrigin + "/x"} {
		t.Run("origin "+name, func(t *testing.T) {
			w := httptest.NewRecorder()
			req := openRouterRequest("tenant-1", openRouterAgree, admin, nil)
			req.Header.Set("Origin", origin)
			h.StartOpenRouterConnect(w, req)
			require.Equal(t, http.StatusBadRequest, w.Code)
			require.Empty(t, w.Result().Cookies())
		})
	}

	for name, body := range map[string]any{"no agreement": map[string]bool{"acknowledge_data_sharing": false}, "empty body": map[string]any{}} {
		t.Run(name, func(t *testing.T) {
			w := httptest.NewRecorder()
			h.StartOpenRouterConnect(w, openRouterRequest("tenant-1", body, admin, nil))
			require.Equal(t, http.StatusBadRequest, w.Code)
			require.Contains(t, w.Body.String(), "Agree to data sharing")
			require.Empty(t, w.Result().Cookies(), "no sign-in starts without the agreement")
		})
	}
}

func TestCompleteOpenRouterConnectStoresEntry(t *testing.T) {
	h, repo, tenantRepo, fake := setupOpenRouterHandlers(t)
	logs := captureLogs(t)
	owner := createTestClaims("owner-1", "o@example.com", "tenant-1", tenant.RoleOwner)

	cookie, authURL := startOpenRouter(t, h, owner)
	fake.challenge = authURL.Query().Get("code_challenge")
	w := completeOpenRouter(h, "tenant-1", owner, cookie, openRouterTestCode)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, 1, fake.calls)
	require.NotContains(t, w.Body.String(), openRouterTestKey)

	var status credentials.ProviderStatus
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &status))
	require.Equal(t, "ai.openrouter", status.ID)
	require.True(t, status.Configured)
	fields := map[string]credentials.FieldStatus{}
	for _, field := range status.Fields {
		fields[field.Name] = field
	}
	require.Equal(t, "OpenRouter", fields["label"].Value)
	require.Equal(t, "https://openrouter.ai/api", fields["base_url"].Value)
	require.False(t, fields["model"].Configured, "the admin picks a model after the connection test")
	require.True(t, fields["api_key"].Configured)
	require.Equal(t, openRouterTestKey[len(openRouterTestKey)-4:], fields["api_key"].Last4)

	// The cookie is cleared, so the same sign-in cannot be completed twice.
	cleared := w.Result().Cookies()
	require.Len(t, cleared, 1)
	require.Equal(t, openRouterCookieName, cleared[0].Name)
	require.Less(t, cleared[0].MaxAge, 0)

	// The agreement given at start is recorded with the key, by the admin who gave it.
	require.NotNil(t, status.Acknowledgement)
	require.Equal(t, "owner-1", status.Acknowledgement.AcknowledgedBy)

	// The stored key is the one OpenRouter returned, stored like any other ai.<slug> entry,
	// and it can be released without a separate acknowledgement step.
	require.Len(t, repo.creds, 3)
	values, err := h.credentialService.Resolve(t.Context(), credentials.Call{TenantID: "tenant-1", Provider: "ai.openrouter", Feature: "test"})
	require.NoError(t, err)
	require.Equal(t, map[string]string{"label": "OpenRouter", "base_url": "https://openrouter.ai/api", "api_key": openRouterTestKey}, values)

	events := tenantRepo.auditEvents["tenant-1"]
	require.Len(t, events, 2)
	// Newest first: the key is saved, then the agreement is recorded.
	require.Equal(t, tenant.AuditActionProviderAcknowledged, events[0].Action)
	require.Equal(t, tenant.AuditActionProviderKeysUpdated, events[1].Action)
	for _, event := range events {
		require.Equal(t, "ai.openrouter", event.TargetID)
		require.Equal(t, "owner-1", event.ActorUserID)
		require.Equal(t, "openrouter_oauth", event.Metadata["source"])
		require.NotContains(t, mustJSON(t, event), openRouterTestKey)
	}
	require.NotContains(t, logs.String(), openRouterTestKey)
}

func TestCompleteOpenRouterConnectRejectsBadSignIn(t *testing.T) {
	h, repo, _, fake := setupOpenRouterHandlers(t)
	owner := createTestClaims("owner-1", "o@example.com", "tenant-1", tenant.RoleOwner)
	otherAdmin := createTestClaims("admin-2", "b@example.com", "tenant-1", tenant.RoleAdmin)
	otherTenantOwner := createTestClaims("owner-1", "o@example.com", "tenant-2", tenant.RoleOwner)

	sealed := func(t *testing.T, state openRouterConnectState) *http.Cookie {
		t.Helper()
		payload, err := json.Marshal(state)
		require.NoError(t, err)
		ciphertext, nonce, err := h.credentialService.Seal(t.Context(), state.TenantID, openRouterSealPurpose(state.UserID), string(payload))
		require.NoError(t, err)
		return &http.Cookie{Name: openRouterCookieName, Value: base64.RawURLEncoding.EncodeToString(append(nonce, ciphertext...))}
	}

	cases := []struct {
		name   string
		tenant string
		claims *auth.Claims
		cookie func(t *testing.T) *http.Cookie
	}{
		{"missing cookie", "tenant-1", owner, func(*testing.T) *http.Cookie { return nil }},
		{"garbage cookie", "tenant-1", owner, func(*testing.T) *http.Cookie {
			return &http.Cookie{Name: openRouterCookieName, Value: "not-base64!"}
		}},
		{"tampered cookie", "tenant-1", owner, func(t *testing.T) *http.Cookie {
			cookie, _ := startOpenRouter(t, h, owner)
			raw, err := base64.RawURLEncoding.DecodeString(cookie.Value)
			require.NoError(t, err)
			raw[len(raw)-1] ^= 1
			cookie.Value = base64.RawURLEncoding.EncodeToString(raw)
			return cookie
		}},
		{"expired cookie", "tenant-1", owner, func(t *testing.T) *http.Cookie {
			return sealed(t, openRouterConnectState{TenantID: "tenant-1", UserID: "owner-1", Verifier: "v", ExpiresAt: time.Now().Add(-time.Second).Unix(), Acknowledged: true})
		}},
		{"sign-in without the agreement", "tenant-1", owner, func(t *testing.T) *http.Cookie {
			// A cookie from before the agreement was required carries no flag.
			return sealed(t, openRouterConnectState{TenantID: "tenant-1", UserID: "owner-1", Verifier: "v", ExpiresAt: time.Now().Add(time.Minute).Unix()})
		}},
		{"different user", "tenant-1", otherAdmin, func(t *testing.T) *http.Cookie {
			cookie, _ := startOpenRouter(t, h, owner)
			return cookie
		}},
		{"different tenant", "tenant-2", otherTenantOwner, func(t *testing.T) *http.Cookie {
			cookie, _ := startOpenRouter(t, h, owner)
			return cookie
		}},
		{"state for another user", "tenant-1", owner, func(t *testing.T) *http.Cookie {
			// Sealed for owner-1 but claiming admin-2 inside: the payload must match the caller too.
			payload, err := json.Marshal(openRouterConnectState{TenantID: "tenant-1", UserID: "admin-2", Verifier: "v", ExpiresAt: time.Now().Add(time.Minute).Unix(), Acknowledged: true})
			require.NoError(t, err)
			ciphertext, nonce, err := h.credentialService.Seal(t.Context(), "tenant-1", openRouterSealPurpose("owner-1"), string(payload))
			require.NoError(t, err)
			return &http.Cookie{Name: openRouterCookieName, Value: base64.RawURLEncoding.EncodeToString(append(nonce, ciphertext...))}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := completeOpenRouter(h, tc.tenant, tc.claims, tc.cookie(t), openRouterTestCode)
			require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
			require.Contains(t, w.Body.String(), "Start again")
		})
	}
	require.Zero(t, fake.calls, "OpenRouter is never called without a valid sign-in")

	t.Run("missing code", func(t *testing.T) {
		cookie, _ := startOpenRouter(t, h, owner)
		w := completeOpenRouter(h, "tenant-1", owner, cookie, " ")
		require.Equal(t, http.StatusBadRequest, w.Code)
		require.Contains(t, w.Body.String(), "authorization code")
	})
	require.Zero(t, fake.calls)
	require.Empty(t, repo.creds)
	require.Empty(t, repo.acks)
}

func TestCompleteOpenRouterConnectUpstreamErrors(t *testing.T) {
	h, repo, _, fake := setupOpenRouterHandlers(t)
	logs := captureLogs(t)
	owner := createTestClaims("owner-1", "o@example.com", "tenant-1", tenant.RoleOwner)

	cases := []struct {
		upstream int
		status   int
		message  string
	}{
		{http.StatusForbidden, http.StatusBadRequest, "did not accept"},
		{http.StatusBadRequest, http.StatusBadRequest, "did not accept"},
		{http.StatusInternalServerError, http.StatusBadGateway, "unavailable"},
		{http.StatusFound, http.StatusBadGateway, "unavailable"},
	}
	for _, tc := range cases {
		cookie, _ := startOpenRouter(t, h, owner)
		fake.status = tc.upstream
		w := completeOpenRouter(h, "tenant-1", owner, cookie, openRouterTestCode)
		require.Equal(t, tc.status, w.Code, "upstream %d", tc.upstream)
		require.Contains(t, w.Body.String(), tc.message)
		require.NotContains(t, w.Body.String(), "upstream detail")
	}

	// An unreachable OpenRouter is reported as unavailable.
	h.openRouterURL = "http://127.0.0.1:1"
	cookie, _ := startOpenRouter(t, h, owner)
	w := completeOpenRouter(h, "tenant-1", owner, cookie, openRouterTestCode)
	require.Equal(t, http.StatusBadGateway, w.Code)

	require.Empty(t, repo.creds)
	require.Empty(t, repo.acks, "a failed sign-in records no agreement")
	require.NotContains(t, logs.String(), openRouterTestKey)
	require.NotContains(t, logs.String(), openRouterTestCode)
}

// failingAuditRepo fails the nth audit write, so a test can break the transaction part way through.
type failingAuditRepo struct {
	*mockTenantRepository
	failOn, writes int
}

func (f *failingAuditRepo) CreateTenantAuditEvent(ctx context.Context, event *tenant.TenantAuditEvent) error {
	f.writes++
	if f.writes == f.failOn {
		return errors.New("audit store down")
	}
	return f.mockTenantRepository.CreateTenantAuditEvent(ctx, event)
}

func TestCompleteOpenRouterConnectRollsBackOnAuditFailure(t *testing.T) {
	// 1: the key's event fails before the agreement is written; 2: the agreement's event fails after
	// the key, the agreement and the first event were written.
	for _, failOn := range []int{1, 2} {
		t.Run(fmt.Sprintf("audit write %d fails", failOn), func(t *testing.T) {
			h, repo, tenantRepo, fake := setupOpenRouterHandlers(t)
			h.tenantService = tenant.NewServiceWithRepository(&failingAuditRepo{mockTenantRepository: tenantRepo, failOn: failOn})
			owner := createTestClaims("owner-1", "o@example.com", "tenant-1", tenant.RoleOwner)

			cookie, authURL := startOpenRouter(t, h, owner)
			fake.challenge = authURL.Query().Get("code_challenge")
			w := completeOpenRouter(h, "tenant-1", owner, cookie, openRouterTestCode)
			require.Equal(t, http.StatusInternalServerError, w.Code, w.Body.String())
			require.NotContains(t, w.Body.String(), openRouterTestKey)
			// The key and the agreement are saved together or not at all. The in-memory audit log is not
			// transactional; in Postgres the events share the same transaction.
			require.Empty(t, repo.creds)
			require.Empty(t, repo.acks)
		})
	}
}

func TestOpenRouterConnectAuthorization(t *testing.T) {
	h, _, _, fake := setupOpenRouterHandlers(t)
	handlers := map[string]http.HandlerFunc{"start": h.StartOpenRouterConnect, "complete": h.CompleteOpenRouterConnect}
	cases := []struct {
		name   string
		claims *auth.Claims
		body   string
	}{
		{"viewer", createTestClaims("u", "u@example.com", "tenant-1", tenant.RoleViewer), "owners and admins"},
		{"accountant", createTestClaims("u", "u@example.com", "tenant-1", tenant.RoleAccountant), "owners and admins"},
		{"api token", &auth.Claims{UserID: "u", TenantID: "tenant-1", Role: tenant.RoleOwner, TokenKind: auth.TokenKindAPIToken}, "API tokens cannot manage provider keys"},
	}
	for _, tc := range cases {
		for name, handler := range handlers {
			t.Run(tc.name+" "+name, func(t *testing.T) {
				w := httptest.NewRecorder()
				handler(w, openRouterRequest("tenant-1", map[string]string{"code": openRouterTestCode}, tc.claims, nil))
				require.Equal(t, http.StatusForbidden, w.Code)
				require.Contains(t, w.Body.String(), tc.body)
				require.Empty(t, w.Result().Cookies())
			})
		}
	}
	require.Zero(t, fake.calls)
}

func TestOpenRouterHTTPClientRefusesRedirects(t *testing.T) {
	client := newOpenRouterHTTPClient()
	require.Equal(t, openRouterExchangeWait, client.Timeout)
	require.ErrorIs(t, client.CheckRedirect(nil, nil), http.ErrUseLastResponse)
	require.True(t, strings.HasPrefix(openRouterSite, "https://"))
}
