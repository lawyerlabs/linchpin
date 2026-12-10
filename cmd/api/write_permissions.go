package main

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/tenant"
)

// writeRule describes the permission a state-changing tenant request needs.
type writeRule struct {
	check  func(tenant.RolePermissions) bool
	exempt bool // handler enforces its own checks, or the route is user self-service
}

func canCreateEntriesRule(p tenant.RolePermissions) bool  { return p.CanCreateEntries }
func canApproveEntriesRule(p tenant.RolePermissions) bool { return p.CanApproveEntries }
func canViewReportsRule(p tenant.RolePermissions) bool    { return p.CanViewReports }

// exemptSegments are tenant resources whose handlers enforce their own authorization
// (invitations, user admin) or that are the caller's own self-service.
var exemptSegments = map[string]bool{
	"users":               true,
	"api-tokens":          true,
	"credentials":         true,
	"invitations":         true,
	"complete-onboarding": true,
}

// tenantWriteRule maps a state-changing method and tenant-relative path
// (e.g. "contacts/{id}") to the permission it requires. Unclassified
// writes default to CanCreateEntries so new routes are deny-by-default for viewers.
func tenantWriteRule(method, subPath string) writeRule {
	subPath = strings.Trim(subPath, "/")
	if subPath == "" {
		return writeRule{exempt: true} // tenant update: handler checks its own permission
	}
	segments := strings.Split(subPath, "/")
	first := segments[0]
	last := segments[len(segments)-1]

	// Personal pins are checked against the authenticated actor and visible task.
	if len(segments) == 3 && first == "tasks" && last == "pin" && (method == http.MethodPut || method == http.MethodDelete) {
		return writeRule{exempt: true}
	}

	// The Workspace Guide is read-only.
	if method == http.MethodPost && subPath == "ai/chat" {
		return writeRule{exempt: true}
	}
	if method == http.MethodPost && (subPath == "modules/assistant/unlock/start" || subPath == "modules/assistant/unlock/confirm") {
		return writeRule{exempt: true} // handlers enforce owner/admin and self-hosted state
	}
	// Activation checks owner/admin and self-hosted state itself, and must work while a paid module is read-only.
	if method == http.MethodPost && len(segments) == 3 && first == "modules" && last == "activate" {
		return writeRule{exempt: true}
	}
	// Assistant module chat is read-only for workspace data, and history deletes are
	// scoped to the caller's own conversations by the host.
	if (method == http.MethodPost && subPath == "modules/assistant/chat") ||
		(method == http.MethodDelete && len(segments) == 4 && subPath == "modules/assistant/conversations/"+last) {
		return writeRule{exempt: true}
	}
	if exemptSegments[first] {
		return writeRule{exempt: true}
	}
	if first == "contacts" {
		return writeRule{check: func(p tenant.RolePermissions) bool { return p.CanManageContacts }}
	}
	return writeRule{check: canCreateEntriesRule}
}

// tenantSubPath returns the part of the request path after /tenants/{tenantID}.
func tenantSubPath(r *http.Request) string {
	marker := "/tenants/" + chi.URLParam(r, "tenantID")
	idx := strings.Index(r.URL.Path, marker)
	if idx < 0 {
		return ""
	}
	return strings.TrimPrefix(r.URL.Path[idx+len(marker):], "/")
}

// RequireTenantWritePermission enforces role permissions on every state-changing
// request in the tenant route group. It must run after TenantContext, which sets the
// caller's current role from live tenant membership (stale token roles are ignored).
func (h *Handlers) RequireTenantWritePermission(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}

		rule := tenantWriteRule(r.Method, tenantSubPath(r))
		if rule.exempt {
			next.ServeHTTP(w, r)
			return
		}

		claims, ok := auth.GetClaims(r.Context())
		if !ok {
			respondError(w, http.StatusUnauthorized, "Authentication required")
			return
		}
		if rule.check == nil || !rule.check(tenant.GetRolePermissions(claims.Role)) {
			respondError(w, http.StatusForbidden, "Insufficient permissions")
			return
		}
		next.ServeHTTP(w, r)
	})
}
