package accounting

import (
	"errors"
	"fmt"
	"time"

	"github.com/lawyerlabs/linchpin/internal/database"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrPeriodLocked is returned when an entry is dated on or before the tenant's period lock date.
var ErrPeriodLocked = errors.New("accounting period is closed")

// ErrConcurrencyConflict is returned when a row changed state between read and write.
var ErrConcurrencyConflict = errors.New("concurrent update conflict")

// ErrEvidenceNotApproved is returned when a post lacks required approved evidence or has an unapproved link.
var ErrEvidenceNotApproved = errors.New("journal evidence is not an approved supporting document")

// evidenceDocumentTypes are the core document types that may support a journal entry.
var evidenceDocumentTypes = []string{"supporting_document", "payroll_register", "receipt", "tax_support"}

// lockPeriod takes FOR SHARE on the tenant's finance_settings singleton and rejects an entry dated
// on or before period_lock_date. The row is upserted first so the first close serializes against
// writes even before any period exists. Closes take UPDATE on the same row and wait for writes.
func lockPeriod(tx *gorm.DB, schemaName, tenantID string, entryDate time.Time) error {
	lock, err := shareSettings(tx, schemaName, tenantID)
	if err != nil {
		return err
	}
	if lock.PeriodLockDate != nil && !calendarDay(entryDate).After(*lock.PeriodLockDate) {
		return fmt.Errorf("%w: %s is on or before lock date %s", ErrPeriodLocked,
			entryDate.Format("2006-01-02"), lock.PeriodLockDate.Format("2006-01-02"))
	}
	return nil
}

// calendarDay drops the time of day so comparisons match the SQL date columns, which read back as
// midnight UTC. The day is taken in the value's own location, as the date column stores it.
func calendarDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

type sharedSettings struct {
	PeriodLockDate  *time.Time
	DefaultCurrency string
}

// shareSettings upserts the settings singleton and takes FOR SHARE on it, so a currency change or
// period close waits for this transaction.
func shareSettings(tx *gorm.DB, schemaName, tenantID string) (*sharedSettings, error) {
	settingsDB, err := database.TenantTable(tx, schemaName, "finance_settings")
	if err != nil {
		return nil, err
	}
	if err := settingsDB.Exec("INSERT INTO "+settingsTable(schemaName)+" (tenant_id) VALUES (?) ON CONFLICT (tenant_id) DO NOTHING", tenantID).Error; err != nil {
		return nil, fmt.Errorf("ensure finance settings: %w", err)
	}
	var row sharedSettings
	if err := settingsDB.Clauses(clause.Locking{Strength: "SHARE"}).
		Select("period_lock_date", "default_currency").Where("tenant_id = ?", tenantID).Take(&row).Error; err != nil {
		return nil, fmt.Errorf("lock finance settings: %w", err)
	}
	return &row, nil
}

// requireActiveAccounts locks the accounts FOR SHARE and rejects any that are missing or inactive,
// so a deactivation waits for the write instead of racing it.
func requireActiveAccounts(tx *gorm.DB, schemaName, tenantID string, accountIDs []string) error {
	ids := make([]string, 0, len(accountIDs))
	seen := make(map[string]bool, len(accountIDs))
	for _, id := range accountIDs {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	accounts, err := database.TenantTable(tx, schemaName, "accounts")
	if err != nil {
		return err
	}
	var active []string
	if err := accounts.Clauses(clause.Locking{Strength: "SHARE"}).
		Where("tenant_id = ? AND id IN ? AND is_active", tenantID, ids).Pluck("id", &active).Error; err != nil {
		return fmt.Errorf("lock accounts: %w", err)
	}
	if len(active) != len(ids) {
		return fmt.Errorf("%w: every line must use an active account", ErrInvalidInput)
	}
	return nil
}

func settingsTable(schemaName string) string {
	t, _ := database.QualifiedTable(schemaName, "finance_settings")
	return t
}

// checkEvidence enforces evidence on post. Every linked document must be ACTIVE, APPROVED, and an
// allowed type, and the link rows and documents are locked FOR SHARE so a status revocation waits
// for the post. An entry with requires_evidence needs at least one approved link.
func checkEvidence(tx *gorm.DB, schemaName, tenantID, entryID string, requiresEvidence bool) error {
	linkTable, err := database.QualifiedTable(schemaName, "finance_journal_evidence")
	if err != nil {
		return err
	}
	docTable, err := database.QualifiedTable(schemaName, "documents")
	if err != nil {
		return err
	}
	// Lock link rows first. FOR SHARE cannot apply to the nullable side of an outer join, so
	// documents are read in a second locked query and any link without a document fails closed.
	var links []struct{ DocumentID, MatterID string }
	if err := tx.Raw(`SELECT document_id, matter_id FROM `+linkTable+`
		WHERE tenant_id = ? AND journal_entry_id = ? FOR SHARE`, tenantID, entryID).Scan(&links).Error; err != nil {
		return fmt.Errorf("lock journal evidence links: %w", err)
	}
	docIDs := make([]string, len(links))
	matterOf := make(map[string]string, len(links))
	for i, l := range links {
		docIDs[i] = l.DocumentID
		matterOf[l.DocumentID] = l.MatterID
	}
	if len(docIDs) == 0 {
		if requiresEvidence {
			return fmt.Errorf("%w: entry requires evidence and has no approved document", ErrEvidenceNotApproved)
		}
		return nil
	}
	var docs []struct {
		ID              string
		LifecycleStatus string
		ReviewStatus    string
		DocumentType    string
		EntityType      string
		EntityID        *string
	}
	if err := tx.Raw(`SELECT id, lifecycle_status, review_status, document_type, entity_type, entity_id FROM `+docTable+`
		WHERE tenant_id = ? AND id IN ? FOR SHARE`, tenantID, docIDs).Scan(&docs).Error; err != nil {
		return fmt.Errorf("lock linked documents: %w", err)
	}
	byID := make(map[string]int, len(docs))
	for _, d := range docs {
		byID[d.ID] = 1
		if d.LifecycleStatus != "ACTIVE" || d.ReviewStatus != "APPROVED" || !containsString(evidenceDocumentTypes, d.DocumentType) {
			return fmt.Errorf("%w: linked document %s is not an active approved supporting document", ErrEvidenceNotApproved, d.ID)
		}
		// A document moved off the matter after attach would carry evidence across a visibility boundary.
		if d.EntityType != "matter" || d.EntityID == nil || *d.EntityID != matterOf[d.ID] {
			return fmt.Errorf("%w: linked document %s no longer belongs to the linked matter", ErrEvidenceNotApproved, d.ID)
		}
	}
	for _, id := range docIDs {
		if byID[id] == 0 {
			return fmt.Errorf("%w: linked document %s was not found", ErrEvidenceNotApproved, id)
		}
	}
	approved := len(docIDs)
	if requiresEvidence && approved == 0 {
		return fmt.Errorf("%w: entry requires evidence and has no approved document", ErrEvidenceNotApproved)
	}
	return nil
}

func containsString(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}
