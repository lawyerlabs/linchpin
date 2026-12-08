//nolint:misspell // Keep the existing licence_grants table name.
package main

import (
	"context"
	"crypto/hmac"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lawyerlabs/linchpin/internal/modules"
)

func ensureSchema(ctx context.Context, pool *pgxpool.Pool) error {
	// unlock_codes is replaced by email_codes; codes live 10 minutes, so dropping it loses only in-flight codes.
	_, err := pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS licence_grants(installation uuid NOT NULL,workspace uuid NOT NULL,module text NOT NULL,revision bigint NOT NULL,active boolean NOT NULL,paid_through bigint NOT NULL,token_hash bytea NOT NULL,PRIMARY KEY(installation,workspace,module));
DROP TABLE IF EXISTS unlock_codes;
CREATE TABLE IF NOT EXISTS email_codes(scope text NOT NULL,email text NOT NULL,salt bytea NOT NULL,code_hash bytea NOT NULL,attempts int NOT NULL DEFAULT 0,expires_at timestamptz NOT NULL,PRIMARY KEY(scope,email));
CREATE TABLE IF NOT EXISTS unlock_leads(email text NOT NULL,installation uuid NOT NULL,workspace uuid NOT NULL,confirmed_at timestamptz NOT NULL,source text NOT NULL,consent text NOT NULL,PRIMARY KEY(email,installation,workspace));
CREATE TABLE IF NOT EXISTS code_apps(id text PRIMARY KEY,key_hash bytea NOT NULL UNIQUE,display_name text,from_address text NOT NULL,subject text NOT NULL,consent text,created_at timestamptz NOT NULL DEFAULT now(),disabled boolean NOT NULL DEFAULT false);
CREATE TABLE IF NOT EXISTS code_leads(app text NOT NULL,email text NOT NULL,ref text NOT NULL,confirmed_at timestamptz NOT NULL,consent text NOT NULL,PRIMARY KEY(app,email,ref))`)
	return err
}

// saveCode replaces any earlier code for (scope, email), so a new code also resets its attempt count.
// Expired codes are purged here, so the table stays bounded without a cleanup job.
func (a *authority) saveCode(ctx context.Context, scope, email string, salt, hash []byte, expires time.Time) error {
	return pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "DELETE FROM email_codes WHERE expires_at < now()"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO email_codes(scope,email,salt,code_hash,expires_at) VALUES($1,$2,$3,$4,$5)
 ON CONFLICT(scope,email) DO UPDATE SET salt=excluded.salt,code_hash=excluded.code_hash,attempts=0,expires_at=excluded.expires_at`, scope, email, salt, hash, expires)
		return err
	})
}

// confirmCode counts the attempt, and on a match consumes the code and runs onMatch in the same transaction.
func (a *authority) confirmCode(ctx context.Context, scope, email, code string, onMatch func(pgx.Tx) error) error {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var salt, hash []byte
	var attempts int
	var expires time.Time
	err = tx.QueryRow(ctx, "SELECT salt,code_hash,attempts,expires_at FROM email_codes WHERE scope=$1 AND email=$2 FOR UPDATE", scope, email).Scan(&salt, &hash, &attempts, &expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return errBadCode
	}
	if err != nil {
		return err
	}
	if attempts >= maxCodeAttempts || !time.Now().Before(expires) {
		return errBadCode
	}
	if !hmac.Equal(hashCode(a.pepper, salt, code), hash) {
		if _, err = tx.Exec(ctx, "UPDATE email_codes SET attempts=attempts+1 WHERE scope=$1 AND email=$2", scope, email); err != nil {
			return err
		}
		if err = tx.Commit(ctx); err != nil {
			return err
		}
		return errBadCode
	}
	if _, err = tx.Exec(ctx, "DELETE FROM email_codes WHERE scope=$1 AND email=$2", scope, email); err != nil {
		return err
	}
	if err = onMatch(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func recordUnlockLead(ctx context.Context, tx pgx.Tx, u unlockRequest) error {
	_, err := tx.Exec(ctx, `INSERT INTO unlock_leads(email,installation,workspace,confirmed_at,source,consent) VALUES($1,$2,$3,now(),$4,$5)
 ON CONFLICT(email,installation,workspace) DO UPDATE SET confirmed_at=excluded.confirmed_at,source=excluded.source,consent=excluded.consent`, u.Email, u.Installation, u.Workspace, unlockSource, unlockConsent)
	return err
}

func (a *authority) loadCodeApp(ctx context.Context, keyHash []byte, app *codeApp, name **string, from *string, stored *[]byte) error {
	return a.db.QueryRow(ctx, "SELECT id,display_name,from_address,subject,consent,key_hash FROM code_apps WHERE key_hash=$1 AND NOT disabled", keyHash).Scan(&app.ID, name, from, &app.Subject, &app.Consent, stored)
}

func recordCodeLead(ctx context.Context, tx pgx.Tx, app, email, ref, consent string) error {
	_, err := tx.Exec(ctx, `INSERT INTO code_leads(app,email,ref,confirmed_at,consent) VALUES($1,$2,$3,now(),$4)
 ON CONFLICT(app,email,ref) DO UPDATE SET confirmed_at=excluded.confirmed_at,consent=excluded.consent`, app, email, ref, consent)
	return err
}

func insertCodeApp(ctx context.Context, db *pgxpool.Pool, id string, keyHash []byte, name, from, subject string, consent *string) error {
	_, err := db.Exec(ctx, "INSERT INTO code_apps(id,key_hash,display_name,from_address,subject,consent) VALUES($1,$2,NULLIF($3,''),$4,$5,$6)", id, keyHash, name, from, subject, consent)
	return err
}

func setCodeAppKey(ctx context.Context, db *pgxpool.Pool, id string, keyHash []byte) error {
	return updateCodeApp(ctx, db, "UPDATE code_apps SET key_hash=$2 WHERE id=$1", id, keyHash)
}

func disableCodeApp(ctx context.Context, db *pgxpool.Pool, id string) error {
	return updateCodeApp(ctx, db, "UPDATE code_apps SET disabled=true WHERE id=$1", id)
}

func updateCodeApp(ctx context.Context, db *pgxpool.Pool, sql string, args ...any) error {
	tag, err := db.Exec(ctx, sql, args...)
	if err == nil && tag.RowsAffected() == 0 {
		err = errors.New("no such app")
	}
	return err
}

// codeAppRow is one `app list` line; it never carries the key hash.
type codeAppRow struct {
	ID, Name, From, Subject, Consent string
	Disabled                         bool
	Created                          time.Time
}

func loadCodeApps(ctx context.Context, db *pgxpool.Pool) ([]codeAppRow, error) {
	rows, err := db.Query(ctx, "SELECT id,coalesce(display_name,''),from_address,subject,coalesce(consent,''),disabled,created_at FROM code_apps ORDER BY id")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[codeAppRow])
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
