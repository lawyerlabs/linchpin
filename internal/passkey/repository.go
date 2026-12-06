package passkey

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/lawyerlabs/linchpin/internal/models"
)

// credentialRow maps public.passkey_credentials. Tables are global: a passkey authenticates a
// person across all of their tenants.
type credentialRow struct {
	ID           string          `gorm:"type:uuid;primaryKey"`
	UserID       string          `gorm:"type:uuid"`
	CredentialID []byte          `gorm:"column:credential_id"`
	Credential   json.RawMessage `gorm:"type:jsonb"`
	Label        string
	CreatedAt    time.Time
	LastUsedAt   *time.Time
}

func (credentialRow) TableName() string { return "public.passkey_credentials" }

// ceremonyRow maps public.passkey_ceremonies.
type ceremonyRow struct {
	ID             string `gorm:"type:uuid;primaryKey"`
	Purpose        string
	UserID         *string         `gorm:"type:uuid"`
	BrowserBinding string          `gorm:"column:browser_binding"`
	SessionData    json.RawMessage `gorm:"column:session_data;type:jsonb"`
	ExpiresAt      time.Time
}

func (ceremonyRow) TableName() string { return "public.passkey_ceremonies" }

// GORMRepository is the PostgreSQL Store.
type GORMRepository struct {
	db *gorm.DB
}

// NewGORMRepository returns a Store backed by db.
func NewGORMRepository(db *gorm.DB) *GORMRepository { return &GORMRepository{db: db} }

// CreateCeremony implements Store.
func (r *GORMRepository) CreateCeremony(ctx context.Context, c *Ceremony, maxOutstandingLogins int) error {
	session, err := json.Marshal(c.Session)
	if err != nil {
		return fmt.Errorf("encode session: %w", err)
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("expires_at <= ?", time.Now()).Delete(&ceremonyRow{}).Error; err != nil {
			return err
		}
		row := ceremonyRow{ID: c.ID, Purpose: c.Purpose, BrowserBinding: c.BindingHash, SessionData: session, ExpiresAt: c.ExpiresAt}
		if c.Purpose == PurposeRegistration {
			row.UserID = &c.UserID
			// One pending enrollment per user; a new begin supersedes the old one.
			if err := tx.Where("user_id = ?", c.UserID).Delete(&ceremonyRow{}).Error; err != nil {
				return err
			}
		} else {
			var pending int64
			if err := tx.Model(&ceremonyRow{}).Where("purpose = ?", PurposeLogin).Count(&pending).Error; err != nil {
				return err
			}
			if pending >= int64(maxOutstandingLogins) {
				return ErrBusy
			}
		}
		return tx.Create(&row).Error
	})
}

// ConsumeCeremony implements Store. DELETE ... RETURNING makes consumption single-use even when
// two API instances race on the same ceremony.
func (r *GORMRepository) ConsumeCeremony(ctx context.Context, id, purpose, bindingHash string) (*Ceremony, error) {
	var rows []ceremonyRow
	err := r.db.WithContext(ctx).Clauses(clause.Returning{}).
		Where("id = ? AND purpose = ? AND browser_binding = ?", id, purpose, bindingHash).
		Delete(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 {
		return nil, ErrNotFound
	}
	row := rows[0]
	c := &Ceremony{ID: row.ID, Purpose: row.Purpose, BindingHash: row.BrowserBinding, ExpiresAt: row.ExpiresAt}
	if row.UserID != nil {
		c.UserID = *row.UserID
	}
	if err := json.Unmarshal(row.SessionData, &c.Session); err != nil {
		return nil, fmt.Errorf("decode session: %w", err)
	}
	return c, nil
}

// ListCredentials implements Store.
func (r *GORMRepository) ListCredentials(ctx context.Context, userID string) ([]StoredCredential, error) {
	var rows []credentialRow
	if err := r.db.WithContext(ctx).Where("user_id = ?", userID).Order("created_at, id").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]StoredCredential, 0, len(rows))
	for _, row := range rows {
		c := StoredCredential{ID: row.ID, UserID: row.UserID, Label: row.Label, CreatedAt: row.CreatedAt, LastUsedAt: row.LastUsedAt}
		if err := json.Unmarshal(row.Credential, &c.Credential); err != nil {
			return nil, fmt.Errorf("decode credential: %w", err)
		}
		out = append(out, c)
	}
	return out, nil
}

// CredentialOwner implements Store.
func (r *GORMRepository) CredentialOwner(ctx context.Context, credentialID []byte) (string, error) {
	var row credentialRow
	err := r.db.WithContext(ctx).Select("user_id").Where("credential_id = ?", credentialID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", ErrNotFound
	}
	return row.UserID, err
}

// CreateCredential implements Store. The user row is locked so concurrent enrollments cannot
// exceed maxPerUser.
func (r *GORMRepository) CreateCredential(ctx context.Context, c *StoredCredential, maxPerUser int) error {
	raw, err := json.Marshal(c.Credential)
	if err != nil {
		return fmt.Errorf("encode credential: %w", err)
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user models.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("id = ?", c.UserID).Take(&user).Error; err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&credentialRow{}).Where("user_id = ?", c.UserID).Count(&count).Error; err != nil {
			return err
		}
		if count >= int64(maxPerUser) {
			return ErrLimit
		}
		err := tx.Create(&credentialRow{
			ID: c.ID, UserID: c.UserID, CredentialID: c.Credential.ID, Credential: raw, Label: c.Label, CreatedAt: c.CreatedAt,
		}).Error
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ErrDuplicate
		}
		return err
	})
}

// UpdateCredentialAfterLogin implements Store.
func (r *GORMRepository) UpdateCredentialAfterLogin(ctx context.Context, userID string, c webauthn.Credential, usedAt time.Time) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return fmt.Errorf("encode credential: %w", err)
	}
	result := r.db.WithContext(ctx).Model(&credentialRow{}).
		Where("credential_id = ? AND user_id = ?", c.ID, userID).
		Updates(map[string]any{"credential": json.RawMessage(raw), "last_used_at": usedAt})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteCredential implements Store.
func (r *GORMRepository) DeleteCredential(ctx context.Context, userID, id string) error {
	result := r.db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).Delete(&credentialRow{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}
