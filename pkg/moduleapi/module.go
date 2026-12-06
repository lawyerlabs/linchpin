// Package moduleapi defines the compile-time contract for first-party modules.
package moduleapi

import "io/fs"

// A migration filesystem contains ordered, immutable *.sql files relative to its root.
type Module struct {
	Routes       []Route
	ID           string
	Version      string
	Capabilities []string
	Navigation   []NavigationEntry
	Permissions  []string
	Migrations   fs.FS
}

type NavigationEntry struct {
	Label string `json:"label"`
	Path  string `json:"path"`
}

type Host interface {
	Register(Module)
}
