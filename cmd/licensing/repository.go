//nolint:misspell // Keep the existing licence_grants table name.
package main

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lawyerlabs/linchpin/internal/modules"
)

func ensureSchema(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS licence_grants(installation uuid NOT NULL,workspace uuid NOT NULL,module text NOT NULL,revision bigint NOT NULL,active boolean NOT NULL,paid_through bigint NOT NULL,token_hash bytea NOT NULL,PRIMARY KEY(installation,workspace,module))`)
	return err
}

func (a *authority) applyEvent(ctx context.Context, e event, hash []byte) (bool, error) {
	// A revision belongs to one authoritative purchase state across retries and transports.
	tag, err := a.db.Exec(ctx, `INSERT INTO licence_grants(installation,workspace,module,revision,active,paid_through,token_hash) VALUES($1,$2,$3,$4,$5,$6,$7)
 ON CONFLICT(installation,workspace,module) DO UPDATE SET revision=excluded.revision,active=excluded.active,paid_through=excluded.paid_through,token_hash=excluded.token_hash WHERE licence_grants.revision<excluded.revision`, e.Installation, e.Workspace, e.Module, e.Revision, e.Active, e.PaidThrough, hash)
	if err != nil || tag.RowsAffected() != 0 {
		return false, err
	}
	var conflict bool
	err = a.db.QueryRow(ctx, `SELECT revision=$4 AND (active<>$5 OR paid_through<>$6 OR token_hash<>$7) FROM licence_grants WHERE installation=$1 AND workspace=$2 AND module=$3`, e.Installation, e.Workspace, e.Module, e.Revision, e.Active, e.PaidThrough, hash).Scan(&conflict)
	return conflict, err
}

func (a *authority) loadGrant(ctx context.Context, s modules.Scope, g *modules.Grant, until *int64, stored *[]byte) error {
	return a.db.QueryRow(ctx, "SELECT revision,active,paid_through,token_hash FROM licence_grants WHERE installation=$1 AND workspace=$2 AND module=$3", s.Installation, s.Workspace, s.Module).Scan(&g.Revision, &g.Active, until, stored)
}
