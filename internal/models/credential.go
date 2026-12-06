package models

import "time"

// TenantDataKey is a tenant's credential data key, wrapped by the operator master key.
type TenantDataKey struct {
	TenantID         string    `gorm:"column:tenant_id;type:uuid;primaryKey"`
	WrappedKey       []byte    `gorm:"column:wrapped_key;not null"`
	WrapNonce        []byte    `gorm:"column:wrap_nonce;not null"`
	MasterKeyVersion int       `gorm:"column:master_key_version;not null"`
	CreatedAt        time.Time `gorm:"column:created_at;not null;default:now()"`
	UpdatedAt        time.Time `gorm:"column:updated_at;not null;default:now()"`
}

// TableName returns the table name for GORM.
func (TenantDataKey) TableName() string {
	return "tenant_data_keys"
}

// TenantCredential is one encrypted credential field of a provider for a tenant.
type TenantCredential struct {
	TenantID   string    `gorm:"column:tenant_id;type:uuid;primaryKey"`
	Provider   string    `gorm:"column:provider;primaryKey"`
	Field      string    `gorm:"column:field;primaryKey"`
	Ciphertext []byte    `gorm:"column:ciphertext;not null"`
	Nonce      []byte    `gorm:"column:nonce;not null"`
	Last4      string    `gorm:"column:last4;not null"`
	UpdatedBy  *string   `gorm:"column:updated_by;type:uuid"`
	UpdatedAt  time.Time `gorm:"column:updated_at;not null"`
}

// TableName returns the table name for GORM.
func (TenantCredential) TableName() string {
	return "tenant_credentials"
}

// TenantProviderAcknowledgement records consent to send workspace data to a provider.
type TenantProviderAcknowledgement struct {
	TenantID       string    `gorm:"column:tenant_id;type:uuid;primaryKey"`
	Provider       string    `gorm:"column:provider;primaryKey"`
	AcknowledgedBy *string   `gorm:"column:acknowledged_by;type:uuid"`
	AcknowledgedAt time.Time `gorm:"column:acknowledged_at;not null"`
}

// TableName returns the table name for GORM.
func (TenantProviderAcknowledgement) TableName() string {
	return "tenant_provider_acknowledgements"
}

// ProviderCallAudit is one release of credentials for an outbound call. It holds no content.
type ProviderCallAudit struct {
	ID        string    `gorm:"type:uuid;primaryKey;default:uuid_generate_v4()"`
	TenantID  string    `gorm:"column:tenant_id;type:uuid;not null"`
	UserID    *string   `gorm:"column:user_id;type:uuid"`
	Provider  string    `gorm:"column:provider;not null"`
	Feature   string    `gorm:"column:feature;not null"`
	Outcome   string    `gorm:"column:outcome;not null"`
	CreatedAt time.Time `gorm:"column:created_at;not null"`
}

// TableName returns the table name for GORM.
func (ProviderCallAudit) TableName() string {
	return "provider_call_audit"
}

// AgentModelAssignment selects the workspace AI provider entry and model one chat agent uses.
type AgentModelAssignment struct {
	TenantID  string    `gorm:"column:tenant_id;type:uuid;primaryKey"`
	AgentID   string    `gorm:"column:agent_id;primaryKey"`
	Provider  string    `gorm:"column:provider;not null"`
	Model     string    `gorm:"column:model;not null"`
	UpdatedBy *string   `gorm:"column:updated_by;type:uuid"`
	UpdatedAt time.Time `gorm:"column:updated_at;not null"`
}

// TableName returns the table name for GORM.
func (AgentModelAssignment) TableName() string {
	return "agent_model_assignments"
}
