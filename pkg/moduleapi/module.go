// Package moduleapi defines the compile-time contract for first-party modules.
package moduleapi

import (
	"context"
	"io/fs"
	"time"
)

// A migration filesystem contains ordered, immutable *.sql files relative to its root.
type Module struct {
	Routes       []Route
	Jobs         []Job
	AIReadTools  []AIReadTool
	ID           string
	Version      string
	Capabilities []string
	Navigation   []NavigationEntry
	Permissions  []string
	Migrations   fs.FS
	// TenantMigrations holds ordered *.sql files applied inside each firm schema, not public.
	// They are forward-only: there is no down step. Only *.sql files at the FS root are read;
	// files in subdirectories are ignored.
	TenantMigrations fs.FS
	// DraftGenerator, when set on the "assistant" module, writes ADR-010 agent drafts for
	// POST /agent-work/{taskID}/generate-draft. The host checks run access, file limits,
	// the attempt reservation and the AI switch first, and revalidates access after it
	// returns. Other modules' generators are ignored. Errors from DraftModel.Generate
	// (ErrAIOff, ErrProviderUnavailable) should be returned unwrapped or with %w.
	DraftGenerator func(ctx context.Context, ai AIServices, input DraftInput) (string, error)
}

type NavigationEntry struct {
	Label string `json:"label"`
	Path  string `json:"path"`
}

type Host interface {
	Register(Module)
}

// Job runs for each active firm with current write access to the module.
// The host starts a transaction, serializes replicas per firm and job, and rolls
// back all callbacks when Run returns an error. Run must finish before returning.
type Job struct {
	Name  string
	Every time.Duration
	Run   func(context.Context, Services, JobRun) error
}

// JobRun describes a firm and its non-login module actor. Today represents the
// firm's local calendar date as UTC midnight so it can be compared with SQL DATEs.
type JobRun struct {
	WorkspaceID string
	ActorID     string
	Today       time.Time
}
