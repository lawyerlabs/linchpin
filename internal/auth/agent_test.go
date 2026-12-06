package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type runCredentialFixture map[string]*Claims

func (m runCredentialFixture) ValidateAPIToken(_ context.Context, token string) (*Claims, error) {
	return m[token], nil
}

func TestIsolatedAgentCredentials(t *testing.T) {
	svc := NewTokenService("fixture", time.Minute, time.Hour)
	fixture := runCredentialFixture{
		"run":                    {UserID: "agent", TenantID: "workspace", Role: RoleAgent, TokenKind: TokenKindAgentRun, TaskID: "task"},
		"runner":                 {UserID: "agent", TenantID: "workspace", Role: RoleAgent, TokenKind: TokenKindAgentRunner},
		"runner with task":       {UserID: "agent", TenantID: "workspace", TaskID: "task", Role: RoleAgent, TokenKind: TokenKindAgentRunner},
		"runner without tenant":  {UserID: "agent", Role: RoleAgent, TokenKind: TokenKindAgentRunner},
		"runner without agent":   {TenantID: "workspace", Role: RoleAgent, TokenKind: TokenKindAgentRunner},
		"runner with admin role": {UserID: "person", TenantID: "workspace", Role: "admin", TokenKind: TokenKindAgentRunner},
		"personal":               {UserID: "agent", TenantID: "workspace", Role: RoleAgent, TokenKind: TokenKindAPIToken},
		"user":                   {UserID: "person", TenantID: "workspace", Role: "admin", TokenKind: TokenKindAPIToken},
		"unbound":                {UserID: "agent", TenantID: "workspace", Role: RoleAgent, TokenKind: TokenKindAgentRun},
		"wrong actor":            {UserID: "person", TenantID: "workspace", Role: "admin", TokenKind: TokenKindAgentRun, TaskID: "task"},
	}
	svc.SetAPITokenValidator(fixture)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	session, err := svc.GenerateAccessToken("human", "", "workspace", "owner")
	require.NoError(t, err)
	for _, tc := range []struct {
		token                      string
		personal, assigned, runner int
	}{
		{"run", 403, 204, 403},
		{"runner", 403, 403, 204},
		{"runner with task", 403, 403, 403},
		{"runner without tenant", 403, 403, 403},
		{"runner without agent", 403, 403, 403},
		{"runner with admin role", 403, 403, 403},
		{"personal", 403, 403, 403},
		{"user", 204, 403, 403},
		{"unbound", 403, 403, 403},
		{"wrong actor", 403, 403, 403},
		{"unknown", 401, 401, 401},
		{session, 204, 403, 403},
	} {
		for _, route := range []struct {
			h      http.Handler
			status int
		}{{svc.Middleware(handler), tc.personal}, {svc.AgentTaskMiddleware(handler), tc.assigned}, {svc.AgentRunnerMiddleware(handler), tc.runner}} {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set("Authorization", "Bearer "+tc.token)
			w := httptest.NewRecorder()
			route.h.ServeHTTP(w, req)
			require.Equal(t, route.status, w.Code)
		}
	}
}
