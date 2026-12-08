// These files are governed by ee/LICENSE, not the Apache License. Use requires an official
// Linchpin build unlocked through the official LawyerLabs licensing service. Removing or
// bypassing the licence check is a breach of that license (ee/LICENSE section 7).

// Package assistant is the Linchpin assistant module (ADR-012). It reaches the
// core only through github.com/lawyerlabs/linchpin/pkg/moduleapi.
package assistant

import (
	"embed"
	"io/fs"
	"net/http"

	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
)

const (
	ID      = "assistant"
	Version = "0.1.0"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Migrations holds the module's ordered *.sql files at the FS root, as MigrateModules expects.
var Migrations = mustSub(migrationFiles, "migrations")

func mustSub(f fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(f, dir)
	if err != nil {
		panic(err)
	}
	return sub
}

// Register is called by the ee build's generated imports file.
func Register(h moduleapi.Host) { h.Register(Module()) }

// Module returns the descriptor. Navigation stays empty: the panel lives in the root layout, not a page.
func Module() moduleapi.Module {
	return moduleapi.Module{
		ID:             ID,
		Version:        Version,
		Capabilities:   []string{"assistant"},
		Migrations:     Migrations,
		DraftGenerator: generateDraft,
		Routes: []moduleapi.Route{
			// Core gates /ai/chat on the same permission.
			{Method: http.MethodPost, Path: "/chat", Handler: withAI(chat), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/conversations", Handler: withAI(listConversations)},
			{Method: http.MethodGet, Path: "/conversations/{id}", Handler: withAI(getConversation)},
			{Method: http.MethodDelete, Path: "/conversations/{id}", Handler: withAI(deleteConversation)},
		},
	}
}

// withAI hands routes the host AI services. A host that gives none fails closed with 503.
func withAI(fn func(moduleapi.AIServices, http.ResponseWriter, *http.Request)) func(moduleapi.Services) http.HandlerFunc {
	return func(s moduleapi.Services) http.HandlerFunc {
		ai := s.AI()
		return func(w http.ResponseWriter, r *http.Request) {
			if ai == nil {
				respondError(w, http.StatusServiceUnavailable, "The assistant is unavailable")
				return
			}
			fn(ai, w, r)
		}
	}
}
