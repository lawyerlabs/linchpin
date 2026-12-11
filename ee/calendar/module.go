// These files are governed by ee/LICENSE, not the Apache License. Use requires an official
// Linchpin build with Calendar enabled through the official LawyerLabs licensing service.
// Removing or bypassing the license check is a breach of that license (ee/LICENSE section 7).

package calendar

import (
	"embed"
	"io/fs"

	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
)

const (
	ID      = "calendar"
	Version = "0.1.0"
)

//go:embed public/*.sql
var publicFiles embed.FS

var Migrations = mustSub(publicFiles, "public")

//go:embed migrations/*.sql
var tenantMigrationFiles embed.FS

var TenantMigrations = mustSub(tenantMigrationFiles, "migrations")

func mustSub(f fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(f, dir)
	if err != nil {
		panic(err)
	}
	return sub
}

// Register is called by the ee build's generated imports file.
func Register(h moduleapi.Host) { h.Register(Module()) }

// Module returns the descriptor. Routes run under /modules/calendar on the host.
func Module() moduleapi.Module {
	return moduleapi.Module{
		ID:               ID,
		Version:          Version,
		Navigation:       []moduleapi.NavigationEntry{{Label: "Calendar", Path: "/calendar"}},
		Permissions:      []string{string(moduleapi.PermViewReports), string(moduleapi.PermManageSettings)},
		Migrations:       Migrations,
		TenantMigrations: TenantMigrations,
		Routes:           []moduleapi.Route{},
	}
}
