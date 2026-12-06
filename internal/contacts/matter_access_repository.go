package contacts

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/lawyerlabs/linchpin/internal/database"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (r *GORMRepository) visibleMatters(ctx context.Context, schema, tenantID, userID string) (*gorm.DB, error) {
	matters, err := r.tenantTable(ctx, schema, "matters")
	if err != nil {
		return nil, err
	}
	access, err := database.QualifiedTable(schema, "matter_access")
	if err != nil {
		return nil, err
	}
	return matters.Select("matters.*").Joins("JOIN public.tenant_users membership ON membership.tenant_id = matters.tenant_id AND membership.user_id = ?", userID).
		Joins("JOIN public.users member_user ON member_user.id = membership.user_id").
		Where("matters.tenant_id = ? AND membership.is_active AND member_user.is_active", tenantID).
		Where("NOT matters.restricted OR membership.role = 'owner' OR EXISTS (SELECT 1 FROM " + access + " grant_entry WHERE grant_entry.tenant_id = matters.tenant_id AND grant_entry.matter_id = matters.id AND grant_entry.user_id = membership.user_id)"), nil
}

// VisibleMatterIDs returns a subquery for books repositories that reference matters.
func (r *GORMRepository) VisibleMatterIDs(ctx context.Context, schema, tenantID, userID string) (*gorm.DB, error) {
	query, err := r.visibleMatters(ctx, schema, tenantID, userID)
	if err != nil {
		return nil, err
	}
	return query.Select("matters.id"), nil
}

func (r *GORMRepository) GetVisibleMatter(ctx context.Context, schema, tenantID, matterID, userID string) (*Matter, error) {
	query, err := r.visibleMatters(ctx, schema, tenantID, userID)
	if err != nil {
		return nil, err
	}
	var matter Matter
	err = query.Where("matters.id = ?", matterID).Take(&matter).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrMatterNotFound
	}
	if err != nil {
		return nil, err
	}
	return &matter, nil
}

// LockWritableMatter must run inside the caller's write transaction.
func (r *GORMRepository) LockWritableMatter(ctx context.Context, schema, tenantID, matterID, actorID string) error {
	matters, err := r.tenantTable(ctx, schema, "matters")
	if err != nil {
		return err
	}
	var id string
	err = matters.Select("matters.id").
		Joins("JOIN public.tenant_users member ON member.tenant_id = matters.tenant_id AND member.user_id = ?", actorID).
		Joins("JOIN public.users actor ON actor.id = member.user_id").
		Where("matters.tenant_id = ? AND matters.id = ? AND actor.is_active AND member.is_active AND member.role IN ('owner', 'admin', 'accountant')", tenantID, matterID).
		Clauses(clause.Locking{Strength: "SHARE"}).Take(&id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrMatterNotFound
	}
	if err != nil {
		return err
	}
	// Read grants after acquiring the matter lock so a revocation we waited for is visible.
	_, err = r.GetVisibleMatter(ctx, schema, tenantID, matterID, actorID)
	return err
}

func (r *GORMRepository) ListVisibleMatters(ctx context.Context, schema, tenantID, contactID, userID string) ([]Matter, error) {
	query, err := r.visibleMatters(ctx, schema, tenantID, userID)
	if err != nil {
		return nil, err
	}
	var matters []Matter
	err = query.Where("matters.contact_id = ?", contactID).Order("matters.name, matters.id").Find(&matters).Error
	return matters, err
}

func (r *GORMRepository) CanViewMatter(ctx context.Context, schema, tenantID, matterID, userID string) (bool, error) {
	_, err := r.GetVisibleMatter(ctx, schema, tenantID, matterID, userID)
	if errors.Is(err, ErrMatterNotFound) {
		return false, nil
	}
	return err == nil, err
}

func (r *GORMRepository) GetMatterAccess(ctx context.Context, schema, tenantID, matterID, actorID string) (*MatterAccess, error) {
	matters, err := r.tenantTable(ctx, schema, "matters")
	if err != nil {
		return nil, err
	}
	access, err := database.QualifiedTable(schema, "matter_access")
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Restricted bool
		UserID     *string
	}
	err = matters.Select("matters.restricted, grants.user_id").
		Joins("JOIN public.tenant_users manager ON manager.tenant_id = matters.tenant_id AND manager.user_id = ? AND manager.is_active AND manager.role IN ('owner','admin')", actorID).
		Joins("JOIN public.users actor ON actor.id = manager.user_id AND actor.is_active").
		Joins("LEFT JOIN "+access+" grants ON grants.tenant_id = matters.tenant_id AND grants.matter_id = matters.id").
		Where("matters.tenant_id = ? AND matters.id = ?", tenantID, matterID).
		Order("grants.user_id").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrMatterNotFound
	}
	state := &MatterAccess{Restricted: rows[0].Restricted, UserIDs: []string{}}
	for _, row := range rows {
		if row.UserID != nil {
			state.UserIDs = append(state.UserIDs, *row.UserID)
		}
	}
	return state, nil
}

func (r *GORMRepository) SetMatterAccess(ctx context.Context, schema, tenantID, matterID, actorID string, restricted bool, userIDs []string) error {
	db, err := r.tenantTable(ctx, schema, "matters")
	if err != nil {
		return err
	}
	return db.Session(&gorm.Session{NewDB: true}).Transaction(func(tx *gorm.DB) error {
		var actor struct{ Role string }
		err := tx.Table("public.tenant_users AS membership").Select("membership.role").
			Joins("JOIN public.users actor_user ON actor_user.id = membership.user_id").
			Clauses(clause.Locking{Strength: "SHARE"}).
			Where("membership.tenant_id = ? AND membership.user_id = ? AND membership.is_active AND actor_user.is_active AND membership.role IN ?", tenantID, actorID, []string{"owner", "admin"}).Take(&actor).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrMatterAccessForbidden
		}
		if err != nil {
			return err
		}
		matters, err := database.TenantTable(tx, schema, "matters")
		if err != nil {
			return err
		}
		var matter Matter
		err = matters.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND id = ?", tenantID, matterID).Take(&matter).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrMatterNotFound
		}
		if err != nil {
			return err
		}
		if len(userIDs) > 0 {
			var members []string
			err = tx.Table("public.tenant_users AS memberships").Select("memberships.user_id").Joins("JOIN public.users ON users.id = memberships.user_id").
				Clauses(clause.Locking{Strength: "SHARE"}).
				Where("memberships.tenant_id = ? AND memberships.user_id IN ? AND memberships.is_active AND users.is_active", tenantID, userIDs).Scan(&members).Error
			if err != nil {
				return err
			}
			if len(members) != len(userIDs) {
				return ErrMatterAccessMembers
			}
		}
		access, err := database.TenantTable(tx, schema, "matter_access")
		if err != nil {
			return err
		}
		if err = access.Where("tenant_id = ? AND matter_id = ?", tenantID, matterID).Delete(map[string]interface{}{}).Error; err != nil {
			return err
		}
		for _, userID := range userIDs {
			if err = access.Create(map[string]interface{}{"tenant_id": tenantID, "matter_id": matterID, "user_id": userID}).Error; err != nil {
				return err
			}
		}
		matters, err = database.TenantTable(tx, schema, "matters")
		if err != nil {
			return err
		}
		if err = matters.Where("tenant_id = ? AND id = ?", tenantID, matterID).Update("restricted", restricted).Error; err != nil {
			return err
		}
		ids, err := json.Marshal(userIDs)
		if err != nil {
			return err
		}
		events, err := database.TenantTable(tx, schema, "matter_access_events")
		if err != nil {
			return err
		}
		return events.Create(map[string]interface{}{"tenant_id": tenantID, "matter_id": matterID, "actor_user_id": actorID, "restricted": restricted, "user_ids": string(ids)}).Error
	})
}
