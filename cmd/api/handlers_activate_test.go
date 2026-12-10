package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/modules"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const activateTestCode = "K7Q2M-9XWFD-3HTRP-B6YNC"

func activateRequest(t *testing.T, h *Handlers, claims *auth.Claims, module string, body any) *httptest.ResponseRecorder {
	t.Helper()
	req := makeAuthenticatedRequest(http.MethodPost, "/api/v1/tenants/t1/modules/"+module+"/activate", body, claims)
	req = withURLParams(req, map[string]string{"tenantID": "t1", "moduleID": module})
	w := httptest.NewRecorder()
	h.activateModule(w, req)
	return w
}

func TestActivateModuleGate(t *testing.T) {
	id := "test-activate-gate"
	modules.Installed.Register(moduleapi.Module{ID: id, Version: "1", Migrations: fstest.MapFS{"001.sql": {Data: []byte("SELECT 1")}}})
	t.Cleanup(func() { delete(modules.Installed, id) })
	t.Setenv("SIGNUP_FIRST_USER_ONLY", "true")
	t.Setenv("DEMO_MODE", "false")
	t.Setenv("DEMO_PUBLIC", "false")
	// A Licensing with no authority: every case here must stop before calling it.
	h := &Handlers{licensing: &modules.Licensing{}}
	owner := &auth.Claims{UserID: "u1", TenantID: "t1", Role: tenant.RoleOwner}
	body := map[string]string{"code": activateTestCode}

	t.Run("no licensing is 404", func(t *testing.T) {
		assert.Equal(t, http.StatusNotFound, activateRequest(t, &Handlers{}, owner, id, body).Code)
	})
	t.Run("hosted install is 404", func(t *testing.T) {
		t.Setenv("SIGNUP_FIRST_USER_ONLY", "false")
		assert.Equal(t, http.StatusNotFound, activateRequest(t, h, owner, id, body).Code)
	})
	t.Run("public demo is 404", func(t *testing.T) {
		t.Setenv("DEMO_MODE", "true")
		t.Setenv("DEMO_PUBLIC", "true")
		assert.Equal(t, http.StatusNotFound, activateRequest(t, h, owner, id, body).Code)
	})
	t.Run("unauthenticated is 401", func(t *testing.T) {
		assert.Equal(t, http.StatusUnauthorized, activateRequest(t, h, nil, id, body).Code)
	})
	t.Run("API token is refused", func(t *testing.T) {
		token := *owner
		token.TokenKind = auth.TokenKindAPIToken
		w := activateRequest(t, h, &token, id, body)
		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.Contains(t, w.Body.String(), "API tokens cannot activate modules")
	})
	for _, role := range []string{tenant.RoleViewer, tenant.RoleAccountant} {
		t.Run(role+" is refused", func(t *testing.T) {
			w := activateRequest(t, h, &auth.Claims{UserID: "u1", TenantID: "t1", Role: role}, id, body)
			assert.Equal(t, http.StatusForbidden, w.Code)
			assert.Contains(t, w.Body.String(), "owner or admin")
		})
	}
	t.Run("missing code is 400", func(t *testing.T) {
		assert.Equal(t, http.StatusBadRequest, activateRequest(t, h, owner, id, map[string]string{}).Code)
	})
	t.Run("malformed code is 400 and not echoed", func(t *testing.T) {
		w := activateRequest(t, h, owner, id, map[string]string{"code": "SECRET-123"})
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.NotContains(t, w.Body.String(), "SECRET")
	})
	t.Run("assistant is refused", func(t *testing.T) {
		assert.Equal(t, http.StatusBadRequest, activateRequest(t, h, owner, modules.PerpetualModule, body).Code)
	})
	t.Run("unknown module is 404", func(t *testing.T) {
		assert.Equal(t, http.StatusNotFound, activateRequest(t, h, owner, "not-installed", body).Code)
	})
}

func TestRespondActivateError(t *testing.T) {
	for _, tc := range []struct {
		err     error
		status  int
		message string
	}{
		{modules.ErrActivationInput, http.StatusBadRequest, "This activation code is not valid"},
		{modules.ErrActivationRejected, http.StatusForbidden, "This activation code is not valid"},
		{modules.ErrActivationConflict, http.StatusConflict, "This workspace is activated on another installation"},
		{modules.ErrActivationRateLimited, http.StatusTooManyRequests, "Too many activation attempts; try again later"},
		{modules.ErrActivationUnavailable, http.StatusServiceUnavailable, "Licensing service unavailable"},
		{modules.ErrModuleAdminRequired, http.StatusForbidden, "Workspace owner or admin required"},
		{modules.ErrNoEntitlement, http.StatusForbidden, "No current workspace entitlement"},
		{modules.ErrActivationNotSupported, http.StatusBadRequest, "This module is not activated with a code"},
		{errors.New("dial tcp https://licensing.example.invalid " + activateTestCode), http.StatusServiceUnavailable, "Licensing service unavailable"},
	} {
		w := httptest.NewRecorder()
		respondActivateError(w, httptest.NewRequest(http.MethodPost, "/", nil), tc.err)
		require.Equal(t, tc.status, w.Code, tc.err.Error())
		require.Contains(t, w.Body.String(), tc.message)
		require.NotContains(t, w.Body.String(), activateTestCode)
	}
}
