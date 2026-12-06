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
}

type Transaction interface {
	SaveOperationResult(operationID string, result json.RawMessage) error
	Audit(action, targetType, targetID string, metadata map[string]string) error
}

type Route struct {
	Method, Path string
	Handler      func(Services) http.HandlerFunc
}
