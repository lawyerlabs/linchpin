package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/stretchr/testify/require"
)

type fixtureRunValidator struct{ claims *auth.Claims }

func (v fixtureRunValidator) ValidateAPIToken(context.Context, string) (*auth.Claims, error) {
	return v.claims, nil
}

func TestAgentWorkOnlyAllowsBoundTaskRoutes(t *testing.T) {
	svc := auth.NewTokenService("test", time.Minute, time.Hour)
	svc.SetAPITokenValidator(fixtureRunValidator{&auth.Claims{Role: auth.RoleAgent, TokenKind: auth.TokenKindAgentRun, TenantID: "tenant", UserID: "agent", TaskID: "assigned"}})
	t.Setenv("DEMO_MODE", "true")
	t.Setenv("DEMO_PUBLIC", "false")
	router := setupRouter(&Config{}, &Handlers{}, svc)
	personal := map[string]string{}
	param := regexp.MustCompile(`\{[^}]+\}`)
	// Exercise every registered tenant route in the actual build, including licensed modules.
	err := chi.Walk(router, func(method, pattern string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if strings.HasPrefix(pattern, "/api/v1/tenants") || strings.HasPrefix(pattern, "/api/v1/admin/") || strings.HasPrefix(pattern, "/api/v1/me") {
			path := param.ReplaceAllString(pattern, "example")
			personal[method+" "+path] = method
		}
		return nil
	})
	require.NoError(t, err)
	require.Contains(t, personal, "POST /api/v1/tenants/example/tasks/example/review")
	require.Contains(t, personal, "POST /api/v1/tenants/example/api-tokens")
	for _, route := range []string{"GET /api/v1/agent-work/other", "POST /api/v1/agent-work/other/drafts", "PATCH /api/v1/agent-work/other/column", "GET /api/v1/agent-work/other/documents/d", "POST /api/v1/agent-work/assigned/drafts"} {
		method, _, _ := strings.Cut(route, " ")
		personal[route] = method
	}
	for route, method := range personal {
		t.Run(route, func(t *testing.T) {
			_, path, _ := strings.Cut(route, " ")
			req := httptest.NewRequest(method, path, nil)
			req.Header.Set("Authorization", "Bearer synthetic")
			req.Header.Set("X-Tenant-ID", "other")
			req.Header.Set("X-User-ID", "owner")
			req.Header.Set("X-Role", "admin")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			require.Equal(t, http.StatusForbidden, w.Code)
		})
	}
}
