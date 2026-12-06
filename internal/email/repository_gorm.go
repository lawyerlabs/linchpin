package email

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/lawyerlabs/linchpin/internal/database"
	"gorm.io/gorm"
)

// tenantSettings is a model for reading tenant settings from public schema
type tenantSettings struct {
	ID       string `gorm:"column:id;primaryKey"`
	Settings []byte `gorm:"column:settings;type:jsonb"`
}

func (tenantSettings) TableName() string {
	return "tenants"
}

type emailLogRecord struct {
	ID             string `gorm:"column:id;primaryKey"`
	TenantID       string `gorm:"column:tenant_id"`
	EmailType      string `gorm:"column:email_type"`
	RecipientEmail string `gorm:"column:recipient_email"`
	RecipientName  string `gorm:"column:recipient_name"`
	Subject        string `gorm:"column:subject"`
	Status         EmailStatus
	SentAt         *time.Time `gorm:"column:sent_at"`
	ErrorMessage   string     `gorm:"column:error_message"`
	CreatedAt      time.Time  `gorm:"column:created_at"`
}

// GORMRepository implements Repository using GORM
type GORMRepository struct {
	db *gorm.DB
}

// NewGORMRepository creates a new GORM repository
func NewGORMRepository(db *gorm.DB) *GORMRepository {
	return &GORMRepository{db: db}
}

func (r *GORMRepository) tenantTable(ctx context.Context, schemaName, tableName string) (*gorm.DB, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("email repository database is not configured")
	}
	return database.TenantTable(r.db.WithContext(ctx), schemaName, tableName)
}

// GetTenantSettings retrieves tenant settings JSON from public schema
func (r *GORMRepository) GetTenantSettings(ctx context.Context, tenantID string) ([]byte, error) {
	db, err := r.tenantTable(ctx, "public", "tenants")
	if err != nil {
		return nil, err
	}

	var tenant tenantSettings
	err = db.
		Select("id", "settings").
		Where("id = ?", tenantID).
		First(&tenant).Error

	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrSettingsNotFound
	}
	if err != nil {
		return nil, err
	}

	return tenant.Settings, nil
}

// SetSealedSMTPPassword swaps the plaintext password for its sealed form, only if the plaintext is still there.
func (r *GORMRepository) SetSealedSMTPPassword(ctx context.Context, tenantID string, ciphertext, nonce []byte) error {
	db, err := r.tenantTable(ctx, "public", "tenants")
	if err != nil {
		return err
	}
	value, err := json.Marshal(SealedPassword{Ciphertext: ciphertext, Nonce: nonce})
	if err != nil {
		return err
	}
	return db.Where("id = ? AND settings->'smtp_password' IS NOT NULL AND settings->'smtp_password_sealed' IS NULL", tenantID).
		Update("settings", gorm.Expr(`(settings - 'smtp_password') || jsonb_build_object('smtp_password_sealed', ?::jsonb)`, string(value))).Error
}

// UpdateTenantSettings merges the given keys into the current settings row, so a stale read cannot undo another writer.
// A patch carrying smtp_password_sealed also removes any legacy plaintext smtp_password.
func (r *GORMRepository) UpdateTenantSettings(ctx context.Context, tenantID string, settingsJSON []byte) error {
	db, err := r.tenantTable(ctx, "public", "tenants")
	if err != nil {
		return err
	}

	return db.
		Where("id = ?", tenantID).
		Updates(map[string]interface{}{
			"settings": gorm.Expr(`(COALESCE(settings, '{}'::jsonb) - CASE WHEN (?::jsonb)->'smtp_password_sealed' IS NULL THEN '' ELSE 'smtp_password' END) || ?::jsonb`,
				string(settingsJSON), string(settingsJSON)),
			"updated_at": time.Now(),
		}).Error
}

// CreateEmailLog creates a new email log entry
func (r *GORMRepository) CreateEmailLog(ctx context.Context, schemaName string, log *EmailLog) error {
	db, err := r.tenantTable(ctx, schemaName, "email_log")
	if err != nil {
		return err
	}
	return db.Create(emailLogToRecord(log)).Error
}

// UpdateEmailLogStatus updates email log status
func (r *GORMRepository) UpdateEmailLogStatus(ctx context.Context, schemaName, logID string, status EmailStatus, sentAt *time.Time, errorMessage string) error {
	db, err := r.tenantTable(ctx, schemaName, "email_log")
	if err != nil {
		return err
	}

	return db.Where("id = ?", logID).
		Updates(map[string]interface{}{
			"status":        status,
			"sent_at":       sentAt,
			"error_message": errorMessage,
		}).Error
}

// GetEmailLog retrieves email logs for a tenant
func (r *GORMRepository) GetEmailLog(ctx context.Context, schemaName, tenantID string, limit int) ([]EmailLog, error) {
	if limit <= 0 {
		limit = 50
	}

	db, err := r.tenantTable(ctx, schemaName, "email_log")
	if err != nil {
		return nil, err
	}

	var records []emailLogRecord
	err = db.Where("tenant_id = ?", tenantID).
		Order("created_at DESC").
		Limit(limit).
		Find(&records).Error
	if err != nil {
		return nil, err
	}

	logs := make([]EmailLog, 0, len(records))
	for _, record := range records {
		logs = append(logs, record.toEmailLog())
	}
	return logs, nil
}

func emailLogToRecord(log *EmailLog) *emailLogRecord {
	record := emailLogRecord(*log)
	return &record
}

func (r emailLogRecord) toEmailLog() EmailLog {
	return EmailLog(r)
}
