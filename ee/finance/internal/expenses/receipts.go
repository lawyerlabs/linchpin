package expenses

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/accounting"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
)

// Receipt is one core document linked to an expense.
type Receipt struct {
	ExpenseID  string    `json:"expense_id"`
	DocumentID string    `json:"document_id"`
	MatterID   string    `json:"matter_id"`
	FileName   string    `json:"file_name"`
	LinkedBy   string    `json:"linked_by"`
	LinkedAt   time.Time `json:"linked_at"`
}

type receiptRow struct {
	TenantID   string    `gorm:"column:tenant_id"`
	MatterID   string    `gorm:"column:matter_id"`
	ExpenseID  string    `gorm:"column:expense_id;primaryKey"`
	DocumentID string    `gorm:"column:document_id;primaryKey"`
	LinkedBy   string    `gorm:"column:linked_by"`
	LinkedAt   time.Time `gorm:"column:linked_at"`
}

// AttachReceipt links a matter-bound core document to an expense in any status. The document must
// pass the journal evidence access rule (accounting.LockReceiptDocument); no review approval is needed.
func (s *Service) AttachReceipt(ctx context.Context, schema, tenantID, userID, expenseID, documentID string) (*Receipt, error) {
	if _, err := s.Get(ctx, schema, tenantID, userID, expenseID, true); err != nil {
		return nil, err
	}
	matterID, err := s.ledger.LockReceiptDocument(ctx, schema, tenantID, userID, documentID)
	if err != nil {
		return nil, err
	}
	t, err := database.TenantTable(s.db.WithContext(ctx), schema, "finance_expense_receipts")
	if err != nil {
		return nil, err
	}
	row := receiptRow{TenantID: tenantID, MatterID: matterID, ExpenseID: expenseID, DocumentID: documentID, LinkedBy: userID, LinkedAt: time.Now().UTC()}
	if err := t.Create(&row).Error; err != nil {
		return nil, fmt.Errorf("insert expense receipt: %w", err)
	}
	list, err := s.ListReceipts(ctx, schema, tenantID, userID, expenseID)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].DocumentID == documentID {
			return &list[i], nil
		}
	}
	return nil, accounting.ErrDocumentNotFound
}

// ListReceipts returns an expense's active receipts. The expense is visible only when every receipt
// matter is, so the listed documents are all visible to the actor.
func (s *Service) ListReceipts(ctx context.Context, schema, tenantID, userID, expenseID string) ([]Receipt, error) {
	if _, err := s.Get(ctx, schema, tenantID, userID, expenseID, false); err != nil {
		return nil, err
	}
	t, err := s.receipts(ctx, schema)
	if err != nil {
		return nil, err
	}
	docs, err := database.QualifiedTable(schema, "documents")
	if err != nil {
		return nil, err
	}
	out := []Receipt{}
	err = t.Select("r.expense_id, r.document_id, r.matter_id, d.file_name, r.linked_by, r.linked_at").
		Joins("JOIN "+docs+" d ON d.id = r.document_id AND d.tenant_id = r.tenant_id AND d.lifecycle_status = 'ACTIVE'").
		Where("r.tenant_id = ? AND r.expense_id = ?", tenantID, expenseID).
		Order("r.linked_at, r.document_id").Scan(&out).Error
	return out, err
}

// DetachReceipt removes a receipt from an unposted expense. Once posted, receipts are the entry's
// evidence and stay.
func (s *Service) DetachReceipt(ctx context.Context, schema, tenantID, userID, expenseID, documentID string) error {
	e, err := s.Get(ctx, schema, tenantID, userID, expenseID, true)
	if err != nil {
		return err
	}
	if e.Status == StatusPosted {
		return fmt.Errorf("%w: receipts cannot be detached from a posted expense", ErrInvalidStatusTransition)
	}
	t, err := database.TenantTable(s.db.WithContext(ctx), schema, "finance_expense_receipts")
	if err != nil {
		return err
	}
	res := t.Where("tenant_id = ? AND expense_id = ? AND document_id = ?", tenantID, expenseID, documentID).Delete(&receiptRow{})
	if res.Error != nil {
		return fmt.Errorf("delete expense receipt: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return accounting.ErrDocumentNotFound
	}
	return nil
}

// visible hides an expense with a receipt on a matter the actor cannot see, as a journal entry with
// such evidence is hidden. q must select from the unaliased expenses table.
func (s *Service) visible(ctx context.Context, q *gorm.DB, schema, tenantID, userID string) (*gorm.DB, error) {
	if userID == "" {
		return nil, fmt.Errorf("%w: expense access requires an actor", accounting.ErrPermissionDenied)
	}
	matters, err := contacts.NewGORMRepository(s.db).VisibleMatterIDs(ctx, schema, tenantID, userID)
	if err != nil {
		return nil, err
	}
	receipts, err := database.QualifiedTable(schema, "finance_expense_receipts")
	if err != nil {
		return nil, err
	}
	return q.Where("NOT EXISTS (SELECT 1 FROM "+receipts+" r WHERE r.tenant_id = expenses.tenant_id AND r.expense_id = expenses.id AND r.matter_id NOT IN (?))", matters), nil
}

// lockReceiptMatters takes the core write lock on every receipt matter, in a stable order. Run it
// after locking the expense, so receipts cannot change underneath.
func (s *Service) lockReceiptMatters(ctx context.Context, schema, tenantID, userID, expenseID string) error {
	t, err := s.receipts(ctx, schema)
	if err != nil {
		return err
	}
	var matterIDs []string
	if err := t.Distinct("r.matter_id").Where("r.tenant_id = ? AND r.expense_id = ?", tenantID, expenseID).
		Order("r.matter_id").Pluck("r.matter_id", &matterIDs).Error; err != nil {
		return fmt.Errorf("list receipt matters: %w", err)
	}
	for _, id := range matterIDs {
		if err := s.ledger.LockWritableMatter(ctx, schema, tenantID, id, userID); err != nil {
			if errors.Is(err, contacts.ErrMatterNotFound) {
				return ErrNotFound
			}
			return err
		}
	}
	return nil
}

// hasActiveReceipt reports whether the expense has a receipt whose document is still ACTIVE. Approve
// calls it after Get has locked the expense and its receipt matters, so a detach cannot race it.
func (s *Service) hasActiveReceipt(ctx context.Context, schema, tenantID, expenseID string) (bool, error) {
	t, err := s.receipts(ctx, schema)
	if err != nil {
		return false, err
	}
	docs, err := database.QualifiedTable(schema, "documents")
	if err != nil {
		return false, err
	}
	var n int64
	err = t.Joins("JOIN "+docs+" d ON d.id = r.document_id AND d.tenant_id = r.tenant_id AND d.lifecycle_status = 'ACTIVE'").
		Where("r.tenant_id = ? AND r.expense_id = ?", tenantID, expenseID).Count(&n).Error
	if err != nil {
		return false, fmt.Errorf("count expense receipts: %w", err)
	}
	return n > 0, nil
}

// receipts selects from finance_expense_receipts aliased r; writes use the unaliased table.
func (s *Service) receipts(ctx context.Context, schema string) (*gorm.DB, error) {
	q, err := database.QualifiedTable(schema, "finance_expense_receipts")
	if err != nil {
		return nil, err
	}
	return s.db.WithContext(ctx).Session(&gorm.Session{NewDB: true}).Table(q + " r"), nil
}
