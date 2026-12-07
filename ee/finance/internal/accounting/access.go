package accounting

import (
	"context"
	"errors"
	"fmt"

	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
	"gorm.io/gorm"
)

// ErrReportAccess is returned when a report would include an entry the caller may not see.
var ErrReportAccess = errors.New("report access denied for restricted ledger entries")

// ledgerOwnedSources are the source types this slice owns: manual entries, template entries, and
// the reversals that voiding creates internally. Any other source links to a record outside Finance
// (invoices, payments, banking), which this slice does not port. Such entries are refused rather than guessed at.
var ledgerOwnedSources = []string{"", SourceTypeJournalTemplate, sourceTypeVoid}

// ledgerOwned restricts a journal_entries query (unaliased) to ledger-owned sources. Mutation paths
// use it before taking locks; they authorize the actor's matters under the entry lock instead.
func ledgerOwned(db *gorm.DB) *gorm.DB {
	return db.Where("COALESCE(journal_entries.source_type, '') IN ?", ledgerOwnedSources)
}

// actorScope is the SQL visibility rule for one actor: the matters they can see right now.
type actorScope struct {
	schema  string
	matters *gorm.DB // subquery of visible matter IDs
}

// scopeFor builds the actor's visibility scope. An empty actor fails closed.
func (r *GORMRepository) scopeFor(ctx context.Context, schemaName, tenantID, userID string) (*actorScope, error) {
	if userID == "" {
		return nil, fmt.Errorf("%w: ledger access requires an actor", ErrPermissionDenied)
	}
	if r.db == nil {
		return nil, fmt.Errorf("accounting repository database is not configured")
	}
	visible, err := contacts.NewGORMRepository(database.Session(ctx, r.db)).VisibleMatterIDs(ctx, schemaName, tenantID, userID)
	if err != nil {
		return nil, err
	}
	return &actorScope{schema: schemaName, matters: visible}, nil
}

// hiddenSQL is true when the entry, or for a reversal its original, links evidence on a matter the
// actor cannot see. Reversals carry no links of their own, so they inherit the original's.
func (a *actorScope) hiddenSQL(alias string) string {
	return "EXISTS (SELECT 1 FROM " + qualifiedTableAfterSchemaValidated(a.schema, "finance_journal_evidence") + " ev" +
		" WHERE ev.tenant_id = " + alias + ".tenant_id" +
		" AND ev.journal_entry_id = CASE WHEN " + alias + ".source_type = '" + sourceTypeVoid + "' THEN " + alias + ".source_id ELSE " + alias + ".id END" +
		" AND ev.matter_id NOT IN (?))"
}

// entries restricts a journal_entries query (unaliased) to ledger-owned entries the actor can see.
func (a *actorScope) entries(db *gorm.DB) *gorm.DB {
	return ledgerOwned(db).Where("NOT "+a.hiddenSQL("journal_entries"), a.matters)
}

// restrictedExpr is true for a report group containing any entry that is not ledger-owned or not
// visible to the actor. Reports refuse the whole result instead of leaking its totals.
func (a *actorScope) restrictedExpr() string {
	return "COALESCE(BOOL_OR(COALESCE(je.source_type, '') NOT IN ('', '" + SourceTypeJournalTemplate + "', '" + sourceTypeVoid + "') OR " + a.hiddenSQL("je") + "), FALSE)"
}

// lockEntryMatters takes the core write lock on every matter linked to the entry (or, for a
// reversal, its original). Callers hold the entry lock first, so links cannot change underneath.
func lockEntryMatters(ctx context.Context, tx *gorm.DB, schemaName, tenantID, userID, entryID string) error {
	if userID == "" {
		return fmt.Errorf("%w: ledger access requires an actor", ErrPermissionDenied)
	}
	db, err := database.TenantTable(tx.WithContext(ctx), schemaName, "finance_journal_evidence")
	if err != nil {
		return err
	}
	entries := qualifiedTableAfterSchemaValidated(schemaName, "journal_entries")
	var matterIDs []string
	if err := db.Distinct("matter_id").
		Where("tenant_id = ? AND journal_entry_id = (SELECT CASE WHEN source_type = ? THEN source_id ELSE id END FROM "+entries+" WHERE tenant_id = ? AND id = ?)",
			tenantID, sourceTypeVoid, tenantID, entryID).
		Order("matter_id").Pluck("matter_id", &matterIDs).Error; err != nil {
		return fmt.Errorf("list entry matters: %w", err)
	}
	matters := contacts.NewGORMRepository(tx)
	for _, id := range matterIDs {
		if err := matters.LockWritableMatter(ctx, schemaName, tenantID, id, userID); err != nil {
			return err
		}
	}
	return nil
}

// LockEntryMatters authorizes the actor against every matter linked to the entry. Run it in the
// caller's transaction after locking the entry.
func (r *GORMRepository) LockEntryMatters(ctx context.Context, schemaName, tenantID, userID, entryID string) error {
	if r.db == nil {
		return fmt.Errorf("accounting repository database is not configured")
	}
	return lockEntryMatters(ctx, database.Session(ctx, r.db), schemaName, tenantID, userID, entryID)
}
