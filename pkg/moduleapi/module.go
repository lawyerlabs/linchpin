// Package moduleapi defines the compile-time contract for first-party modules.
package moduleapi

import (
	"context"
	"io/fs"
)

// A migration filesystem contains ordered, immutable *.sql files relative to its root.
type Module struct {
	Routes       []Route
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
