package feedback

import (
	"bytes"
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type repository interface {
	Reserve(context.Context, *deliveryReceipt) (bool, error)
	MarkSent(context.Context, *deliveryReceipt) error
	Release(context.Context, *deliveryReceipt) error
}

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

type deliveryReceipt struct {
	TenantID    string `gorm:"primaryKey"`
	UserID      string `gorm:"primaryKey"`
	RequestID   string `gorm:"primaryKey"`
	Fingerprint []byte
	Sent        bool
	expected    [32]byte `gorm:"-"`
}

func (deliveryReceipt) TableName() string { return "public.product_feedback_receipts" }

func newReceipt(report Report, fingerprint [32]byte) deliveryReceipt {
	return deliveryReceipt{
		TenantID: report.TenantID, UserID: report.UserID, RequestID: report.ID,
		Fingerprint: fingerprint[:], expected: fingerprint,
	}
}

func (receipt *deliveryReceipt) result() error {
	if !bytes.Equal(receipt.Fingerprint, receipt.expected[:]) {
		return ErrChangedReport
	}
	if receipt.Sent {
		return nil
	}
	return ErrUncertain
}

func (repo *Repository) Reserve(ctx context.Context, receipt *deliveryReceipt) (bool, error) {
	insert := repo.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(receipt)
	if insert.Error != nil || insert.RowsAffected == 1 {
		return insert.RowsAffected == 1, insert.Error
	}
	return false, repo.forReceipt(ctx, receipt).Take(receipt).Error
}

func (repo *Repository) forReceipt(ctx context.Context, receipt *deliveryReceipt) *gorm.DB {
	return repo.db.WithContext(ctx).Model(&deliveryReceipt{}).
		Where("tenant_id = ? AND user_id = ? AND request_id = ?", receipt.TenantID, receipt.UserID, receipt.RequestID)
}

func (repo *Repository) MarkSent(ctx context.Context, receipt *deliveryReceipt) error {
	result := repo.forReceipt(ctx, receipt).Update("sent", true)
	if result.Error == nil && result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return result.Error
}

func (repo *Repository) Release(ctx context.Context, receipt *deliveryReceipt) error {
	return repo.forReceipt(ctx, receipt).Where("NOT sent").Delete(&deliveryReceipt{}).Error
}
