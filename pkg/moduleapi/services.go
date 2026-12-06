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
	// AI returns the host AI services, bound like every other method to ctx.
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
	// Handler runs. Allowed values: "manage_users", "manage_settings",
	// "create_entries", "view_reports", "manage_contacts". Empty means no extra check.
	// The host refuses to start with any other value.
	Permission string
}
