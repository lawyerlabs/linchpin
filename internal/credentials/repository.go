package credentials

import (
	"context"
	"errors"
	"fmt"

	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Repository stores wrapped data keys and sealed credential values.
type Repository interface {
	InTransaction(context.Context, func(context.Context) error) error
	GetDataKey(ctx context.Context, tenantID string) (*models.TenantDataKey, error)
	CreateDataKey(ctx context.Context, key *models.TenantDataKey) error
	ListDataKeys(ctx context.Context) ([]models.TenantDataKey, error)
	UpdateDataKey(ctx context.Context, key *models.TenantDataKey) error
	ListCredentials(ctx context.Context, tenantID string) ([]models.TenantCredential, error)
	UpsertCredentials(ctx context.Context, rows []models.TenantCredential) error
	DeleteProvider(ctx context.Context, tenantID, provider string) (int64, error)
	ListAcknowledgements(ctx context.Context, tenantID string) ([]models.TenantProviderAcknowledgement, error)
	UpsertAcknowledgement(ctx context.Context, ack *models.TenantProviderAcknowledgement) error
	DeleteAcknowledgement(ctx context.Context, tenantID, provider string) (int64, error)
	InsertCallAudit(ctx context.Context, row *models.ProviderCallAudit) error
	ListAssignments(ctx context.Context, tenantID string) ([]models.AgentModelAssignment, error)
	GetAssignment(ctx context.Context, tenantID, agentID string) (*models.AgentModelAssignment, error)
	UpsertAssignment(ctx context.Context, row *models.AgentModelAssignment) error
	DeleteAssignment(ctx context.Context, tenantID, agentID string) (int64, error)
	// LockProvider serializes assignment and removal of one provider until the transaction ends.
	LockProvider(ctx context.Context, tenantID, provider string) error
}

// GORMRepository is the ORM-backed repository.
type GORMRepository struct {
	db *gorm.DB
}

// NewGORMRepository creates an ORM-backed credential repository.
func NewGORMRepository(db *gorm.DB) *GORMRepository {
	return &GORMRepository{db: db}
}

func (r *GORMRepository) dbWithContext(ctx context.Context) (*gorm.DB, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("credential repository database is not configured")
	}
	return database.Session(ctx, r.db), nil
}

func (r *GORMRepository) InTransaction(ctx context.Context, fn func(context.Context) error) error {
	db, err := r.dbWithContext(ctx)
	if err != nil {
		return err
	}
	return database.InTransaction(ctx, db, fn)
}

// GetDataKey returns ErrNotFound when the tenant has no data key yet.
func (r *GORMRepository) GetDataKey(ctx context.Context, tenantID string) (*models.TenantDataKey, error) {
	db, err := r.dbWithContext(ctx)
	if err != nil {
		return nil, err
	}
	var key models.TenantDataKey
	if err := db.Where("tenant_id = ?", tenantID).Take(&key).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get data key: %w", err)
	}
	return &key, nil
}

// CreateDataKey inserts a data key unless another request created one first.
func (r *GORMRepository) CreateDataKey(ctx context.Context, key *models.TenantDataKey) error {
	db, err := r.dbWithContext(ctx)
	if err != nil {
		return err
	}
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(key).Error; err != nil {
		return fmt.Errorf("create data key: %w", err)
	}
	return nil
}

// ListDataKeys returns every tenant's wrapped data key, for master-key rotation.
func (r *GORMRepository) ListDataKeys(ctx context.Context) ([]models.TenantDataKey, error) {
	db, err := r.dbWithContext(ctx)
	if err != nil {
		return nil, err
	}
	var keys []models.TenantDataKey
	if err := db.Order("tenant_id").Find(&keys).Error; err != nil {
		return nil, fmt.Errorf("list data keys: %w", err)
	}
	return keys, nil
}

// UpdateDataKey stores a re-wrapped data key.
func (r *GORMRepository) UpdateDataKey(ctx context.Context, key *models.TenantDataKey) error {
	db, err := r.dbWithContext(ctx)
	if err != nil {
		return err
	}
	if err := db.Model(&models.TenantDataKey{}).Where("tenant_id = ?", key.TenantID).Updates(map[string]any{
		"wrapped_key":        key.WrappedKey,
		"wrap_nonce":         key.WrapNonce,
		"master_key_version": key.MasterKeyVersion,
		"updated_at":         key.UpdatedAt,
	}).Error; err != nil {
		return fmt.Errorf("update data key: %w", err)
	}
	return nil
}

// ListCredentials returns a tenant's sealed credential rows.
func (r *GORMRepository) ListCredentials(ctx context.Context, tenantID string) ([]models.TenantCredential, error) {
	db, err := r.dbWithContext(ctx)
	if err != nil {
		return nil, err
	}
	var rows []models.TenantCredential
	if err := db.Where("tenant_id = ?", tenantID).Order("provider, field").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("list credentials: %w", err)
	}
	return rows, nil
}

// UpsertCredentials writes all rows in one transaction.
func (r *GORMRepository) UpsertCredentials(ctx context.Context, rows []models.TenantCredential) error {
	db, err := r.dbWithContext(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		for i := range rows {
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "provider"}, {Name: "field"}},
				DoUpdates: clause.AssignmentColumns([]string{"ciphertext", "nonce", "last4", "updated_by", "updated_at"}),
			}).Create(&rows[i]).Error; err != nil {
				return fmt.Errorf("save credential: %w", err)
			}
		}
		return nil
	})
}

// DeleteProvider removes every field of one provider and reports how many rows went.
func (r *GORMRepository) DeleteProvider(ctx context.Context, tenantID, provider string) (int64, error) {
	db, err := r.dbWithContext(ctx)
	if err != nil {
		return 0, err
	}
	result := db.Where("tenant_id = ? AND provider = ?", tenantID, provider).Delete(&models.TenantCredential{})
	if result.Error != nil {
		return 0, fmt.Errorf("delete credentials: %w", result.Error)
	}
	return result.RowsAffected, nil
}

// LockProvider takes a transaction-scoped advisory lock; outside a transaction it is released at once.
func (r *GORMRepository) LockProvider(ctx context.Context, tenantID, provider string) error {
	db, err := r.dbWithContext(ctx)
	if err != nil {
		return err
	}
	if err := db.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", "provider|"+tenantID+"|"+provider).Error; err != nil {
		return fmt.Errorf("lock provider: %w", err)
	}
	return nil
}

// ListAcknowledgements returns a tenant's data-sharing acknowledgements.
func (r *GORMRepository) ListAcknowledgements(ctx context.Context, tenantID string) ([]models.TenantProviderAcknowledgement, error) {
	db, err := r.dbWithContext(ctx)
	if err != nil {
		return nil, err
	}
	var rows []models.TenantProviderAcknowledgement
	if err := db.Where("tenant_id = ?", tenantID).Order("provider").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("list acknowledgements: %w", err)
	}
	return rows, nil
}

// UpsertAcknowledgement records or renews an acknowledgement.
func (r *GORMRepository) UpsertAcknowledgement(ctx context.Context, ack *models.TenantProviderAcknowledgement) error {
	db, err := r.dbWithContext(ctx)
	if err != nil {
		return err
	}
	if err := db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "provider"}},
		DoUpdates: clause.AssignmentColumns([]string{"acknowledged_by", "acknowledged_at"}),
	}).Create(ack).Error; err != nil {
		return fmt.Errorf("save acknowledgement: %w", err)
	}
	return nil
}

// DeleteAcknowledgement withdraws an acknowledgement and reports how many rows went.
func (r *GORMRepository) DeleteAcknowledgement(ctx context.Context, tenantID, provider string) (int64, error) {
	db, err := r.dbWithContext(ctx)
	if err != nil {
		return 0, err
	}
	result := db.Where("tenant_id = ? AND provider = ?", tenantID, provider).Delete(&models.TenantProviderAcknowledgement{})
	if result.Error != nil {
		return 0, fmt.Errorf("delete acknowledgement: %w", result.Error)
	}
	return result.RowsAffected, nil
}

// InsertCallAudit records one release of credentials for an outbound call.
func (r *GORMRepository) InsertCallAudit(ctx context.Context, row *models.ProviderCallAudit) error {
	db, err := r.dbWithContext(ctx)
	if err != nil {
		return err
	}
	if err := db.Create(row).Error; err != nil {
		return fmt.Errorf("record provider call: %w", err)
	}
	return nil
}

// ListAssignments returns a tenant's chat agent model assignments.
func (r *GORMRepository) ListAssignments(ctx context.Context, tenantID string) ([]models.AgentModelAssignment, error) {
	db, err := r.dbWithContext(ctx)
	if err != nil {
		return nil, err
	}
	var rows []models.AgentModelAssignment
	if err := db.Where("tenant_id = ?", tenantID).Order("agent_id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("list agent model assignments: %w", err)
	}
	return rows, nil
}

// GetAssignment returns ErrNotFound when the agent has no assignment.
func (r *GORMRepository) GetAssignment(ctx context.Context, tenantID, agentID string) (*models.AgentModelAssignment, error) {
	db, err := r.dbWithContext(ctx)
	if err != nil {
		return nil, err
	}
	var row models.AgentModelAssignment
	if err := db.Where("tenant_id = ? AND agent_id = ?", tenantID, agentID).Take(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get agent model assignment: %w", err)
	}
	return &row, nil
}

// UpsertAssignment assigns or reassigns one agent.
func (r *GORMRepository) UpsertAssignment(ctx context.Context, row *models.AgentModelAssignment) error {
	db, err := r.dbWithContext(ctx)
	if err != nil {
		return err
	}
	if err := db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "agent_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"provider", "model", "updated_by", "updated_at"}),
	}).Create(row).Error; err != nil {
		return fmt.Errorf("save agent model assignment: %w", err)
	}
	return nil
}

// DeleteAssignment removes one agent's assignment and reports how many rows went.
func (r *GORMRepository) DeleteAssignment(ctx context.Context, tenantID, agentID string) (int64, error) {
	db, err := r.dbWithContext(ctx)
	if err != nil {
		return 0, err
	}
	result := db.Where("tenant_id = ? AND agent_id = ?", tenantID, agentID).Delete(&models.AgentModelAssignment{})
	if result.Error != nil {
		return 0, fmt.Errorf("delete agent model assignment: %w", result.Error)
	}
	return result.RowsAffected, nil
}
