package tenant

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type AgentMember struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Revoked bool   `json:"revoked"`
}

type AgentRoster struct {
	Paused bool          `json:"paused"`
	Agents []AgentMember `json:"agents"`
}

var (
	ErrAgentName       = errors.New("agent name must contain 1 to 255 characters")
	ErrAgentNotFound   = errors.New("agent member not found")
	ErrAgentMembership = errors.New("agent identities must be managed through agent members")
)

func agentName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 255 || strings.ContainsRune(name, 0) {
		return "", ErrAgentName
	}
	return name, nil
}

func (r *GORMRepository) AgentMembers(ctx context.Context, tenantID string) (AgentRoster, error) {
	roster := AgentRoster{Agents: []AgentMember{}}
	db, err := r.dbWithContext(ctx)
	if err != nil {
		return roster, err
	}
	if err := db.Model(&models.Tenant{}).Select("agents_paused").Where("id=?", tenantID).Take(&roster.Paused).Error; err != nil {
		return roster, err
	}
	err = db.Table("public.tenant_users AS m").Select("u.id, u.name, NOT m.is_active AS revoked").Joins("JOIN public.users u ON u.id=m.user_id").
		Where("m.tenant_id=? AND m.role=?", tenantID, auth.RoleAgent).Order("u.name, u.id").Find(&roster.Agents).Error
	return roster, err
}

func (r *GORMRepository) CreateAgentMember(ctx context.Context, tenantID, actorID, name string) (AgentMember, error) {
	name, err := agentName(name)
	if err != nil {
		return AgentMember{}, err
	}
	db, err := r.dbWithContext(ctx)
	if err != nil {
		return AgentMember{}, err
	}
	member := AgentMember{ID: uuid.NewString(), Name: name}
	err = db.Transaction(func(tx *gorm.DB) error {
		// Map insertion keeps is_active=false despite the human model's default of true.
		account := map[string]any{
			"id": member.ID, "email": member.ID + "@agents.linchpin.invalid",
			"name": name, "password_hash": "!", "is_active": false,
		}
		if err := tx.Model(&models.User{}).Create(account).Error; err != nil {
			return err
		}
		if err := tx.Create(&models.TenantUserModel{TenantID: tenantID, UserID: member.ID, Role: auth.RoleAgent, IsActive: true}).Error; err != nil {
			return err
		}
		return auditAgentChange(tx, tenantID, actorID, member.ID, "agent", "agent_created")
	})
	return member, err
}

func (r *GORMRepository) RenameAgentMember(ctx context.Context, tenantID, actorID, id, name string) error {
	name, err := agentName(name)
	if err != nil {
		return err
	}
	db, err := r.dbWithContext(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		member := tx.Model(&models.TenantUserModel{}).Select("user_id").Where("tenant_id=? AND user_id=? AND role=? AND is_active", tenantID, id, auth.RoleAgent).Clauses(clause.Locking{Strength: "SHARE"})
		result := tx.Model(&models.User{}).Where("id IN (?)", member).Update("name", name)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrAgentNotFound
		}
		return auditAgentChange(tx, tenantID, actorID, id, "agent", "agent_renamed")
	})
}

func (r *GORMRepository) RevokeAgentMember(ctx context.Context, tenantID, actorID, id string) error {
	db, err := r.dbWithContext(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&models.TenantUserModel{}).Where("tenant_id=? AND user_id=? AND role=? AND is_active", tenantID, id, auth.RoleAgent).Update("is_active", false)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrAgentNotFound
		}
		return auditAgentChange(tx, tenantID, actorID, id, "agent", "agent_revoked")
	})
}

func (r *GORMRepository) SetAgentsPaused(ctx context.Context, tenantID, actorID string, paused bool) error {
	db, err := r.dbWithContext(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&models.Tenant{}).Where("id=?", tenantID).Update("agents_paused", paused)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrTenantNotFound
		}
		action := "agents_resumed"
		if paused {
			action = "agents_paused"
		}
		return auditAgentChange(tx, tenantID, actorID, tenantID, "tenant", action)
	})
}

func auditAgentChange(tx *gorm.DB, tenantID, actorID, targetID, kind, action string) error {
	return NewGORMRepository(tx).CreateTenantAuditEvent(tx.Statement.Context, &TenantAuditEvent{ID: uuid.NewString(), TenantID: tenantID, ActorUserID: actorID, TargetType: kind, TargetID: targetID, Action: action})
}
