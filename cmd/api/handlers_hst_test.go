package main

import (
	"net/http"
	"testing"

	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/stretchr/testify/require"
)

func TestHSTWritePermissionRules(t *testing.T) {
	for _, role := range []string{"viewer", "accountant", "owner"} {
		p := tenant.GetRolePermissions(role)
		for _, path := range []string{"tax/hst/workpapers", "tax/hst/workpapers/id/approve"} {
			rule := tenantWriteRule(http.MethodPost, path)
			require.False(t, rule.exempt)
			require.Equal(t, role != "viewer", rule.check(p), "%s %s", role, path)
		}
	}
}
