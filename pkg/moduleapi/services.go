package moduleapi

import (
	"context"
	"encoding/json"
	"net/http"
)

// Services binds module work to the authenticated workspace and user in ctx.
// The callback owns the transaction boundary. Returning an error rolls back
// the operation result and audit together. Callbacks must finish before returning.
type Services interface {
	Transaction(context.Context, func(Transaction) error) error
	// AI returns the host AI services, bound like every other method to ctx. It returns nil
	// for every module except "assistant" (ADR-012 amendment).
	AI() AIServices
}

type Transaction interface {
	SaveOperationResult(operationID string, result json.RawMessage) error
	Audit(action, targetType, targetID string, metadata map[string]string) error
}

type Route struct {
	Method, Path string
	Handler      func(Services) http.HandlerFunc
	// Permission is an optional workspace role permission the host checks before
	// Handler runs. Use one of the Perm constants. Empty means no extra check.
	// The host refuses to start with any other value.
	Permission Permission
}

// Permission names a workspace role permission.
type Permission string

const (
	PermManageUsers    Permission = "manage_users"
	PermManageSettings Permission = "manage_settings"
	PermCreateEntries  Permission = "create_entries"
	PermApproveEntries Permission = "approve_entries" // ledger-final actions; owner and admin only
	PermViewReports    Permission = "view_reports"
	PermManageContacts Permission = "manage_contacts"
)
