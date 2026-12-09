package accounting

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
	"gorm.io/gorm"
)

// ErrReportAccess is returned when a report would include an entry the caller may not see.
var ErrReportAccess = errors.New("report access denied for restricted ledger entries")

// documentOwnedSources belong to a document (invoice, payment, bank transaction, expense, fixed
// asset) whose routes alone may create, post or void their entries. One per line so each slice
// appends its own.
var documentOwnedSources = []string{
	SourceTypeInvoice,
	SourceTypePayment,
	SourceTypeBankTransaction,
	SourceTypeExpense,
	SourceTypeAssetDepreciation,
	SourceTypeAssetDisposal,
}

// ledgerOwnedSources are the source types Finance owns: manual and template entries, document
// postings, and the reversals that voiding creates internally. Any other source links to a record
// Finance does not port yet. Such entries are refused rather than guessed at.
var ledgerOwnedSources = append([]string{"", SourceTypeJournalTemplate, sourceTypeVoid}, documentOwnedSources...)

// DocumentOwned reports whether a source type belongs to a document whose routes alone may create,
// post or void its entries.
func DocumentOwned(sourceType string) bool {
	return slices.Contains(documentOwnedSources, sourceType)
}

// EntryMattersSQL is entryMattersSQL for other finance packages. The schema must be a valid
// identifier; tenant and entryID are SQL expressions.
func EntryMattersSQL(schema, tenant, entryID string) (string, error) {
	if err := database.ValidateIdentifier(schema); err != nil {
		return "", err
	}
	return entryMattersSQL(schema, tenant, entryID), nil
}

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

// entryMattersSQL lists the matters an entry belongs to: those of its evidence links, those of the
// receipts on the expense it posts, that of the invoice it posts, and those of the invoices a
// payment it posts is allocated to. Reversals carry none of these, so they inherit the original's
// (the alias's source_id).
func entryMattersSQL(schema, tenant, entryID string) string {
	return "SELECT ev.matter_id FROM " + qualifiedTableAfterSchemaValidated(schema, "finance_journal_evidence") + " ev" +
		" WHERE ev.tenant_id = " + tenant + " AND ev.journal_entry_id = " + entryID +
		" UNION ALL SELECT er.matter_id FROM " + qualifiedTableAfterSchemaValidated(schema, "finance_expense_receipts") + " er" +
		" JOIN " + qualifiedTableAfterSchemaValidated(schema, "expenses") + " x ON x.id = er.expense_id AND x.tenant_id = er.tenant_id" +
		" WHERE x.tenant_id = " + tenant + " AND x.journal_entry_id = " + entryID +
		" UNION ALL SELECT inv.matter_id FROM " + qualifiedTableAfterSchemaValidated(schema, "invoices") + " inv" +
		" WHERE inv.tenant_id = " + tenant + " AND inv.journal_entry_id = " + entryID + " AND inv.matter_id IS NOT NULL" +
		" UNION ALL SELECT pinv.matter_id FROM " + qualifiedTableAfterSchemaValidated(schema, "payments") + " p" +
		" JOIN " + qualifiedTableAfterSchemaValidated(schema, "payment_allocations") + " pa ON pa.payment_id = p.id AND pa.tenant_id = p.tenant_id" +
		" JOIN " + qualifiedTableAfterSchemaValidated(schema, "invoices") + " pinv ON pinv.id = pa.invoice_id AND pinv.tenant_id = p.tenant_id" +
		" WHERE p.tenant_id = " + tenant + " AND p.journal_entry_id = " + entryID + " AND pinv.matter_id IS NOT NULL"
}

// hiddenSQL is true when the entry, or for a reversal its original, belongs to a matter the actor
// cannot see.
func (a *actorScope) hiddenSQL(alias string) string {
	original := "CASE WHEN " + alias + ".source_type = '" + sourceTypeVoid + "' THEN " + alias + ".source_id ELSE " + alias + ".id END"
	return "EXISTS (SELECT 1 FROM (" + entryMattersSQL(a.schema, alias+".tenant_id", original) + ") m WHERE m.matter_id NOT IN (?))"
}

// entries restricts a journal_entries query (unaliased) to ledger-owned entries the actor can see.
func (a *actorScope) entries(db *gorm.DB) *gorm.DB {
	return ledgerOwned(db).Where("NOT "+a.hiddenSQL("journal_entries"), a.matters)
}

// restrictedExpr is true for a report group containing any entry that is not ledger-owned or not
// visible to the actor. Reports refuse the whole result instead of leaking its totals.
func (a *actorScope) restrictedExpr() string {
	return "COALESCE(BOOL_OR(" + a.hiddenEntryExpr("je") + "), FALSE)"
}

// hiddenEntryExpr is true for one entry that is not ledger-owned or not visible to the actor.
func (a *actorScope) hiddenEntryExpr(alias string) string {
	return "(COALESCE(" + alias + ".source_type, '') NOT IN ('" + strings.Join(ledgerOwnedSources, "', '") + "') OR " + a.hiddenSQL(alias) + ")"
}

// lockEntryMatters takes the core write lock on every matter linked to the entry (or, for a
// reversal, its original). Callers hold the entry lock first, so links cannot change underneath.
func lockEntryMatters(ctx context.Context, tx *gorm.DB, schemaName, tenantID, userID, entryID string) error {
	if userID == "" {
		return fmt.Errorf("%w: ledger access requires an actor", ErrPermissionDenied)
	}
	if err := database.ValidateIdentifier(schemaName); err != nil {
		return err
	}
	entries := qualifiedTableAfterSchemaValidated(schemaName, "journal_entries")
	original := "(SELECT CASE WHEN source_type = @void THEN source_id ELSE id END FROM " + entries + " WHERE tenant_id = @tenant AND id = @entry)"
	var matterIDs []string
	if err := tx.WithContext(ctx).Raw("SELECT DISTINCT matter_id FROM ("+entryMattersSQL(schemaName, "@tenant", original)+") m ORDER BY matter_id",
		map[string]any{"void": sourceTypeVoid, "tenant": tenantID, "entry": entryID}).
		Scan(&matterIDs).Error; err != nil {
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
