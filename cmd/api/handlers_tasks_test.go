package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/tasks"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestTaskHTTPAccessErrors(t *testing.T) {
	h := &Handlers{}
	for _, tc := range []struct {
		err    error
		status int
	}{{tasks.ErrForbidden, 403}, {tasks.ErrReviewConflict, 409}, {contacts.ErrMatterNotFound, 404}, {gorm.ErrRecordNotFound, 404}} {
		req := makeAuthenticatedRequest(http.MethodGet, "/", nil, createTestClaims("actor", "actor@example.com", "tenant", "viewer"))
		req = withURLParams(req, map[string]string{"tenantID": "tenant"})
		w := httptest.NewRecorder()
		h.taskEndpoint(func(_ context.Context, s tasks.Scope, _ *http.Request) (any, error) {
			require.Equal(t, "actor", s.Actor)
			return nil, tc.err
		})(w, req)
		require.Equal(t, tc.status, w.Code)
		if tc.status == 404 {
			require.JSONEq(t, `{"error":"Record not found"}`, w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	h.taskEndpoint(nil)(w, httptest.NewRequest(http.MethodGet, "/", nil))
	require.Equal(t, 401, w.Code)
}
