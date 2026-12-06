//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/internal/apitoken"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/lawyerlabs/linchpin/internal/testutil"
)

// Two users and two workspaces: personal tokens stay with their owner and
// workspace, and a revoked token is rejected on its next call.
func TestPersonalAPITokensIsolationAndRevocation(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	ctx := context.Background()
	firmOne := testutil.CreateTestTenant(t, pool)
	firmTwo := testutil.CreateTestTenant(t, pool)
	alice := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.com")
	bob := testutil.CreateTestUser(t, pool, uuid.NewString()+"@example.com")
	_, err := pool.Exec(ctx, `INSERT INTO public.tenant_users (tenant_id, user_id, role) VALUES ($1, $3, 'owner'), ($2, $3, 'owner'), ($1, $4, 'accountant')`, firmOne.ID, firmTwo.ID, alice, bob)
	require.NoError(t, err)

	tokens := auth.NewTokenService("integration-secret-at-least-32-bytes!!", time.Hour, time.Hour)
	apiTokens := apitoken.NewService(pool)
	tokens.SetAPITokenValidator(apiTokens)
	h := &Handlers{tenantService: tenant.NewService(pool), apiTokenService: apiTokens, securityAuditService: auth.NewSecurityAuditService(pool)}

	router := chi.NewRouter()
	router.Use(tokens.Middleware)
	router.Route("/tenants/{tenantID}", func(r chi.Router) {
		r.Use(h.TenantContext)
		r.Get("/api-tokens", h.ListAPITokens)
		r.Post("/api-tokens", h.CreateAPIToken)
		r.Delete("/api-tokens/{tokenID}", h.RevokeAPIToken)
		r.Get("/probe", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	})

	session := func(userID, tenantID, role string) string {
		bearer, err := tokens.GenerateAccessToken(userID, userID+"@example.com", tenantID, role)
		require.NoError(t, err)
		return bearer
	}
	call := func(bearer, method, path string, body any) *httptest.ResponseRecorder {
		var payload bytes.Buffer
		if body != nil {
			require.NoError(t, json.NewEncoder(&payload).Encode(body))
		}
		req := httptest.NewRequest(method, path, &payload)
		req.Header.Set("Authorization", "Bearer "+bearer)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	create := func(bearer, tenantID, name string) apitoken.CreateResult {
		w := call(bearer, http.MethodPost, "/tenants/"+tenantID+"/api-tokens", map[string]string{"name": name})
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		var result apitoken.CreateResult
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
		return result
	}
	list := func(bearer, tenantID string) []apitoken.APIToken {
		w := call(bearer, http.MethodGet, "/tenants/"+tenantID+"/api-tokens", nil)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var listed []apitoken.APIToken
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &listed))
		return listed
	}

	aliceOne := session(alice, firmOne.ID, "owner")
	aliceTwo := session(alice, firmTwo.ID, "owner")
	bobOne := session(bob, firmOne.ID, "accountant")

	aliceToken := create(aliceOne, firmOne.ID, "alice firm one")
	aliceSecondWorkspace := create(aliceTwo, firmTwo.ID, "alice firm two")
	bobToken := create(bobOne, firmOne.ID, "bob firm one")

	// Each list holds only the caller's own tokens for that workspace, without secrets.
	aliceListed := list(aliceOne, firmOne.ID)
	require.Len(t, aliceListed, 1)
	require.Equal(t, aliceToken.APIToken.ID, aliceListed[0].ID)
	require.NotContains(t, mustJSON(t, aliceListed), aliceToken.Token)
	require.Equal(t, []string{aliceSecondWorkspace.APIToken.ID}, ids(list(aliceTwo, firmTwo.ID)))
	require.Equal(t, []string{bobToken.APIToken.ID}, ids(list(bobOne, firmOne.ID)))

	// Bob cannot revoke Alice's token, and Bob has no access to workspace two.
	require.Equal(t, http.StatusBadRequest, call(bobOne, http.MethodDelete, "/tenants/"+firmOne.ID+"/api-tokens/"+aliceToken.APIToken.ID, nil).Code)
	require.Equal(t, http.StatusForbidden, call(bobOne, http.MethodGet, "/tenants/"+firmTwo.ID+"/api-tokens", nil).Code)

	// Tokens work only in their own workspace.
	require.Equal(t, http.StatusNoContent, call(aliceToken.Token, http.MethodGet, "/tenants/"+firmOne.ID+"/probe", nil).Code)
	require.Equal(t, http.StatusForbidden, call(aliceToken.Token, http.MethodGet, "/tenants/"+firmTwo.ID+"/probe", nil).Code)

	// Revocation takes effect on the next call and leaves other tokens working.
	require.Equal(t, http.StatusOK, call(aliceOne, http.MethodDelete, "/tenants/"+firmOne.ID+"/api-tokens/"+aliceToken.APIToken.ID, nil).Code)
	require.Equal(t, http.StatusUnauthorized, call(aliceToken.Token, http.MethodGet, "/tenants/"+firmOne.ID+"/probe", nil).Code)
	require.Empty(t, list(aliceOne, firmOne.ID))
	require.Equal(t, http.StatusNoContent, call(bobToken.Token, http.MethodGet, "/tenants/"+firmOne.ID+"/probe", nil).Code)
	require.Equal(t, http.StatusNoContent, call(aliceSecondWorkspace.Token, http.MethodGet, "/tenants/"+firmTwo.ID+"/probe", nil).Code)
}

func ids(tokens []apitoken.APIToken) []string {
	out := make([]string, len(tokens))
	for i, token := range tokens {
		out[i] = token.ID
	}
	return out
}
