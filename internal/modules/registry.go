package modules

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/pkg/licence"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
)

type Registry map[string]moduleapi.Module

func (r Registry) Register(m moduleapi.Module) {
	if !licence.ValidModuleID(m.ID) || m.Version == "" || m.Migrations == nil {
		panic("incomplete module descriptor")
	}
	if _, ok := r[m.ID]; ok {
		panic("duplicate module " + m.ID)
	}
	names := make(map[string]bool, len(m.Jobs))
	for _, job := range m.Jobs {
		if !licence.ValidModuleID(job.Name) || job.Every <= 0 || job.Run == nil || names[job.Name] {
			panic("invalid or duplicate job on module " + m.ID)
		}
		names[job.Name] = true
	}
	r[m.ID] = m
}

var Installed = Registry{}

func Guard(ctx context.Context, pool *pgxpool.Pool) error {
	return database.GuardModules(ctx, pool, Installed)
}

// Migrate applies shared module SQL first, then tenant SQL to every existing firm.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	if err := database.MigrateModules(ctx, pool, Installed); err != nil {
		return err
	}
	return database.MigrateTenantSchemas(ctx, pool, Installed)
}

// CheckTenants is read-only; it fails if any firm lacks shipped tenant module SQL.
func CheckTenants(ctx context.Context, pool *pgxpool.Pool) error {
	return database.CheckTenantModules(ctx, pool, Installed)
}
