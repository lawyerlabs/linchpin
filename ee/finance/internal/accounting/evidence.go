package accounting

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrUnsupportedEvidenceEntity is returned for evidence bound to anything other than a matter.
// Core has no task-visibility helper, so task-bound documents are refused rather than guessed at.
var ErrUnsupportedEvidenceEntity = errors.New("only matter-bound documents can support a journal entry")

// ErrDocumentNotFound is returned when a document is missing or not visible to the actor.
var ErrDocumentNotFound = errors.New("document not found")

// JournalEvidence is one document linked to a journal entry.
type JournalEvidence struct {
	JournalEntryID string    `json:"journal_entry_id"`
	DocumentID     string    `json:"document_id"`
	MatterID       string    `json:"matter_id"`
	LinkedBy       string    `json:"linked_by"`
	LinkedAt       time.Time `json:"linked_at"`
}

// JournalEvidenceRow is the GORM row for finance_journal_evidence.
type JournalEvidenceRow struct {
	TenantID       string    `gorm:"column:tenant_id"`
	MatterID       string    `gorm:"column:matter_id"`
	JournalEntryID string    `gorm:"column:journal_entry_id;primaryKey"`
	DocumentID     string    `gorm:"column:document_id;primaryKey"`
	LinkedBy       string    `gorm:"column:linked_by"`
	LinkedAt       time.Time `gorm:"column:linked_at"`
}

func (JournalEvidenceRow) TableName() string { return "finance_journal_evidence" }

// documentRef is the subset of a core document Finance needs to bind evidence.
type documentRef struct {
	ID           string
	EntityType   string
	EntityID     string
	ReviewStatus string
	DocumentType string
}

// AttachEvidence links a matter-bound document to a draft entry. The actor must be able to write
// the matter, and the entry and document are locked in the same transaction as the insert.
func (s *Service) AttachEvidence(ctx context.Context, schemaName, tenantID, userID, entryID, documentID string) (*JournalEvidence, error) {
	if err := validateUUIDs(map[string]string{"journal_entry_id": entryID, "document_id": documentID}); err != nil {
		return nil, err
	}
	var out *JournalEvidence
	err := s.repo.WithTransaction(ctx, func(ctx context.Context) error {
		if err := s.lockDraftEntry(ctx, schemaName, tenantID, entryID, "attached to"); err != nil {
			return err
		}
		if err := s.repo.LockEntryMatters(ctx, schemaName, tenantID, userID, entryID); err != nil {
			return err
		}
		doc, err := s.lockMatterDocument(ctx, schemaName, tenantID, userID, documentID)
		if err != nil {
			return err
		}
		if doc.ReviewStatus != "APPROVED" || !containsString(evidenceDocumentTypes, doc.DocumentType) {
			return fmt.Errorf("%w: document %s is not an approved supporting document", ErrEvidenceNotApproved, documentID)
		}
		out, err = s.repo.InsertEvidence(ctx, schemaName, tenantID, userID, entryID, doc.EntityID, documentID)
		return err
	})
	return out, err
}

// lockMatterDocument locks a matter-bound document and takes the core write lock on its matter.
// The matter is authorized before any document-specific check, so a restricted document's review
// status and type are not revealed.
func (s *Service) lockMatterDocument(ctx context.Context, schemaName, tenantID, userID, documentID string) (*documentRef, error) {
	doc, err := s.repo.LockEvidenceDocument(ctx, schemaName, tenantID, documentID)
	if err != nil {
		return nil, err
	}
	if doc.EntityType != "matter" {
		return nil, ErrUnsupportedEvidenceEntity
	}
	if err := s.repo.LockWritableMatter(ctx, schemaName, tenantID, doc.EntityID, userID); err != nil {
		return nil, err
	}
	return doc, nil
}

// LockReceiptDocument applies the evidence access rule to an expense receipt and returns the
// document's matter. Unlike evidence it needs no review approval. Every refusal (missing, not
// matter-bound, or a matter the actor cannot write) is ErrDocumentNotFound, so a restricted
// document's existence is not revealed.
func (s *Service) LockReceiptDocument(ctx context.Context, schemaName, tenantID, userID, documentID string) (string, error) {
	if err := validateUUIDs(map[string]string{"document_id": documentID}); err != nil {
		return "", err
	}
	doc, err := s.lockMatterDocument(ctx, schemaName, tenantID, userID, documentID)
	if errors.Is(err, ErrUnsupportedEvidenceEntity) || errors.Is(err, contacts.ErrMatterNotFound) {
		return "", ErrDocumentNotFound
	}
	if err != nil {
		return "", err
	}
	return doc.EntityID, nil
}

// LockWritableMatter takes the core write lock on a matter for the actor in the caller's transaction.
func (s *Service) LockWritableMatter(ctx context.Context, schemaName, tenantID, matterID, userID string) error {
	return s.repo.LockWritableMatter(ctx, schemaName, tenantID, matterID, userID)
}

// ListEvidence returns the documents linked to an entry that the actor can see. A link whose matter
// is not visible is omitted, not reported, so restricted matters stay hidden.
func (s *Service) ListEvidence(ctx context.Context, schemaName, tenantID, userID, entryID string) ([]JournalEvidence, error) {
	if err := validateUUIDs(map[string]string{"journal_entry_id": entryID}); err != nil {
		return nil, err
	}
	if _, err := s.repo.GetJournalEntryByID(ctx, schemaName, tenantID, userID, entryID); err != nil {
		return nil, err
	}
	return s.repo.ListVisibleEvidence(ctx, schemaName, tenantID, userID, entryID)
}

// DetachEvidence removes a link from a draft entry. It requires write access to the linked matter.
func (s *Service) DetachEvidence(ctx context.Context, schemaName, tenantID, userID, entryID, documentID string) error {
	if err := validateUUIDs(map[string]string{"journal_entry_id": entryID, "document_id": documentID}); err != nil {
		return err
	}
	return s.repo.WithTransaction(ctx, func(ctx context.Context) error {
		if err := s.lockDraftEntry(ctx, schemaName, tenantID, entryID, "detached from"); err != nil {
			return err
		}
		if err := s.repo.LockEntryMatters(ctx, schemaName, tenantID, userID, entryID); err != nil {
			return err
		}
		link, err := s.repo.LockEvidenceLink(ctx, schemaName, tenantID, entryID, documentID)
		if err != nil {
			return err
		}
		if err := s.repo.LockWritableMatter(ctx, schemaName, tenantID, link.MatterID, userID); err != nil {
			return err
		}
		return s.repo.DeleteEvidence(ctx, schemaName, tenantID, entryID, documentID)
	})
}

// validateUUIDs rejects malformed identifiers before they reach Postgres uuid casts.
// lockDraftEntry takes the same UPDATE lock on the entry that post takes, so an attach or detach and
// a post on one entry serialize. Status is checked under that lock, not on an earlier unlocked read.
func (s *Service) lockDraftEntry(ctx context.Context, schemaName, tenantID, entryID, verb string) error {
	status, err := s.repo.LockJournalEntryStatus(ctx, schemaName, tenantID, entryID)
	if err != nil {
		return err
	}
	if status != StatusDraft {
		return fmt.Errorf("%w: evidence can only be %s a draft entry", ErrStateConflict, verb)
	}
	return nil
}

func validateUUIDs(fields map[string]string) error {
	for name, v := range fields {
		if _, err := uuid.Parse(v); err != nil {
			return fmt.Errorf("%w: %s must be a UUID", ErrInvalidInput, name)
		}
	}
	return nil
}

// LockWritableMatter delegates to the contacts repository so the matter rule has one owner.
func (r *GORMRepository) LockWritableMatter(ctx context.Context, schemaName, tenantID, matterID, userID string) error {
	return contacts.NewGORMRepository(r.db).LockWritableMatter(ctx, schemaName, tenantID, matterID, userID)
}

// LockJournalEntryStatus locks the entry UPDATE and returns its status. Post takes the same lock.
func (r *GORMRepository) LockJournalEntryStatus(ctx context.Context, schemaName, tenantID, entryID string) (JournalEntryStatus, error) {
	db, err := r.tenantTable(ctx, schemaName, "journal_entries")
	if err != nil {
		return "", err
	}
	var row struct{ Status JournalEntryStatus }
	err = ledgerOwned(db).Select("status").
		Where("id = ? AND tenant_id = ?", entryID, tenantID).
		Clauses(clause.Locking{Strength: "UPDATE"}).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return row.Status, nil
}

// LockEvidenceDocument locks a core document FOR SHARE so revocation waits for the attach.
func (r *GORMRepository) LockEvidenceDocument(ctx context.Context, schemaName, tenantID, documentID string) (*documentRef, error) {
	db, err := r.tenantTable(ctx, schemaName, "documents")
	if err != nil {
		return nil, err
	}
	var doc documentRef
	err = db.Select("id", "entity_type", "entity_id", "review_status", "document_type").
		Where("tenant_id = ? AND id = ? AND lifecycle_status = 'ACTIVE'", tenantID, documentID).
		Clauses(clause.Locking{Strength: "SHARE"}).Take(&doc).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrDocumentNotFound
	}
	if err != nil {
		return nil, err
	}
	return &doc, nil
}

// InsertEvidence writes one link. Duplicate links fail on the primary key.
func (r *GORMRepository) InsertEvidence(ctx context.Context, schemaName, tenantID, userID, entryID, matterID, documentID string) (*JournalEvidence, error) {
	db, err := r.tenantTable(ctx, schemaName, "finance_journal_evidence")
	if err != nil {
		return nil, err
	}
	row := JournalEvidenceRow{
		TenantID: tenantID, MatterID: matterID, JournalEntryID: entryID,
		DocumentID: documentID, LinkedBy: userID,
	}
	if err := db.Create(&row).Error; err != nil {
		return nil, fmt.Errorf("insert journal evidence: %w", err)
	}
	return &JournalEvidence{JournalEntryID: entryID, DocumentID: documentID, MatterID: matterID, LinkedBy: userID, LinkedAt: row.LinkedAt}, nil
}

// ListVisibleEvidence joins links to matters the actor can see. Links to restricted, invisible matters
// are excluded in SQL, so they never reach the caller.
func (r *GORMRepository) ListVisibleEvidence(ctx context.Context, schemaName, tenantID, userID, entryID string) ([]JournalEvidence, error) {
	contactsRepo := contacts.NewGORMRepository(r.db)
	visible, err := contactsRepo.VisibleMatterIDs(ctx, schemaName, tenantID, userID)
	if err != nil {
		return nil, err
	}
	db, err := r.tenantTable(ctx, schemaName, "finance_journal_evidence")
	if err != nil {
		return nil, err
	}
	docs, err := database.QualifiedTable(schemaName, "documents")
	if err != nil {
		return nil, err
	}
	var rows []JournalEvidenceRow
	err = db.Where("tenant_id = ? AND journal_entry_id = ? AND matter_id IN (?)", tenantID, entryID, visible).
		Where("document_id IN (SELECT id FROM "+docs+" WHERE tenant_id = ? AND lifecycle_status = 'ACTIVE')", tenantID).
		Order("linked_at, document_id").Find(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]JournalEvidence, 0, len(rows))
	for _, row := range rows {
		out = append(out, JournalEvidence{JournalEntryID: row.JournalEntryID, DocumentID: row.DocumentID, MatterID: row.MatterID, LinkedBy: row.LinkedBy, LinkedAt: row.LinkedAt})
	}
	return out, nil
}

// LockEvidenceLink locks one link FOR UPDATE so detach and post serialize on it.
func (r *GORMRepository) LockEvidenceLink(ctx context.Context, schemaName, tenantID, entryID, documentID string) (*JournalEvidenceRow, error) {
	db, err := r.tenantTable(ctx, schemaName, "finance_journal_evidence")
	if err != nil {
		return nil, err
	}
	var row JournalEvidenceRow
	err = db.Where("tenant_id = ? AND journal_entry_id = ? AND document_id = ?", tenantID, entryID, documentID).
		Clauses(clause.Locking{Strength: "UPDATE"}).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// DeleteEvidence removes one link.
func (r *GORMRepository) DeleteEvidence(ctx context.Context, schemaName, tenantID, entryID, documentID string) error {
	db, err := r.tenantTable(ctx, schemaName, "finance_journal_evidence")
	if err != nil {
		return err
	}
	return db.Where("tenant_id = ? AND journal_entry_id = ? AND document_id = ?", tenantID, entryID, documentID).
		Delete(&JournalEvidenceRow{}).Error
}
