package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/stretchr/testify/require"
)

func TestMatterAccessManagementRequiresOwnerOrAdmin(t *testing.T) {
	h := &Handlers{}
	for _, role := range []string{"viewer", "accountant"} {
		for _, method := range []string{http.MethodGet, http.MethodPut} {
			req := makeAuthenticatedRequest(method, "/", nil, createTestClaims(uuid.NewString(), "user@example.com", uuid.NewString(), role))
			req = withURLParams(req, map[string]string{"tenantID": uuid.NewString(), "matterID": uuid.NewString()})
			w := httptest.NewRecorder()
			if method == http.MethodGet {
				h.GetMatterAccess(w, req)
			} else {
				h.SetMatterAccess(w, req)
			}
			require.Equal(t, http.StatusForbidden, w.Code)
		}
	}
}
