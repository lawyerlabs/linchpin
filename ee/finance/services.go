// Package finance is the Linchpin finance module (ADR-013). It reaches the core only
// through github.com/lawyerlabs/linchpin/pkg/moduleapi and the host-provided ledger transactions.
package finance

import (
	"context"
	"errors"
	"time"

	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"gorm.io/gorm"
)

// ID is the module ID. The host gives finance ledger transactions only to this module.
const ID = "finance"

// Services adds ledger transactions to the host services. The host binds each callback to
// the authenticated workspace and user in ctx. fn receives a transaction on the same
// connection and the workspace schema name, which callers must qualify explicitly. The
// transaction rolls back when fn returns an error. ReadLedger runs read-only.
type Services interface {
	moduleapi.Services
	ReadLedger(ctx context.Context, fn func(tx *gorm.DB, schema string) error) error
	WriteLedger(ctx context.Context, fn func(tx *gorm.DB, schema string) error) error

	// ReadGroup runs fn in one read-only, repeatable-read transaction after checking, in every
	// member firm, that the firm and the caller's membership are active, the caller is an owner and
	// the Finance receipt allows reads (ADR-014). Any failure returns ErrGroupAccess and fn does not
	// run. Firms are sorted by tenant ID; run per-firm code against each schema with the caller as actor.
	ReadGroup(ctx context.Context, groupID string, fn func(tx *gorm.DB, firms []GroupFirm) error) error
	// WriteGroup runs fn in a read-write transaction after the same owner-of-every-firm checks
	// and revocation locks used by group mutations. Group configuration belongs in public tables,
	// never in a member firm's ledger.
	WriteGroup(ctx context.Context, groupID string, fn func(tx *gorm.DB, firms []GroupFirm) error) error
	// GetGroup is ReadGroup returning the group itself.
	GetGroup(ctx context.Context, groupID string) (Group, error)
	// ListGroups returns the groups where the caller is currently an owner of every member firm.
	ListGroups(ctx context.Context) ([]Group, error)
	// CreateGroup, UpdateGroup and DeleteGroup need the caller to be an owner of every firm the
	// group has and will have. The checks hold the row locks WriteLedger takes.
	CreateGroup(ctx context.Context, in GroupInput) (Group, error)
	UpdateGroup(ctx context.Context, groupID string, in GroupChange) (Group, error)
	DeleteGroup(ctx context.Context, groupID string) error
	// AuditGroupReport records one audit entry in every member firm after the same owner checks.
	AuditGroupReport(ctx context.Context, groupID, report, cutoff, format string) error
}

// ErrGroupAccess refuses a group request. It is the same for a missing group, a firm the caller
// does not own and a revoked firm, so a refusal reveals no firm.
var ErrGroupAccess = errors.New("reporting group unavailable")

// ErrGroupInvalid is a malformed group request. Its message is safe to show.
var ErrGroupInvalid = errors.New("invalid reporting group")

// Group is a reporting group of two or more firms.
type Group struct {
	ID                string      `json:"id"`
	Name              string      `json:"name"`
	ReportingCurrency string      `json:"reporting_currency"`
	Firms             []GroupFirm `json:"firms"`
	CreatedAt         time.Time   `json:"created_at"`
	UpdatedAt         time.Time   `json:"updated_at"`
}

// GroupFirm is one member firm. Schema comes from the tenant row and is never serialized.
type GroupFirm struct {
	TenantID     string `json:"tenant_id"`
	Schema       string `json:"-"`
	BaseCurrency string `json:"base_currency"`
}

// GroupInput creates a group.
type GroupInput struct {
	Name              string   `json:"name"`
	ReportingCurrency string   `json:"reporting_currency"`
	FirmIDs           []string `json:"firm_ids"`
}

// GroupChange renames a group, replaces its firms, or both. Nil fields stay unchanged.
type GroupChange struct {
	Name    *string  `json:"name"`
	FirmIDs []string `json:"firm_ids"`
}
