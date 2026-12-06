package modules

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
)

type Registry map[string]moduleapi.Module

func (r Registry) Register(m moduleapi.Module) {
	if !moduleIDPattern.MatchString(m.ID) || m.Version == "" || m.Migrations == nil {
		panic("incomplete module descriptor")
	}
	if _, ok := r[m.ID]; ok {
		panic("duplicate module " + m.ID)
	}
	r[m.ID] = m
}

var Installed = Registry{}

func Guard(ctx context.Context, pool *pgxpool.Pool) error {
	return database.GuardModules(ctx, pool, Installed)
}
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	return database.MigrateModules(ctx, pool, Installed)
}
