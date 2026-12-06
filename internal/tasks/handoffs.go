package tasks

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/database"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

type ColumnHandoff struct {
	ColumnID       string `json:"-"`
	HandlerID      string `json:"handler_id"`
	HandlerName    string `json:"handler_name,omitempty" gorm:"->"`
	HandlerRole    string `json:"handler_role,omitempty" gorm:"->"`
	Instructions   string `json:"instructions"`
	ReviewColumnID string `json:"review_column_id,omitempty"`
	NextColumnID   string `json:"next_column_id,omitempty"`
	BackColumnID   string `json:"back_column_id,omitempty"`
}

const activeHandler = "m.is_active AND ((m.role='agent' AND NOT u.is_active) OR (m.role<>'agent' AND u.is_active))"

func (r *Repository) handoffs(ctx context.Context, s Scope, board string) (*gorm.DB, error) {
	table, err := r.table(ctx, s, "task_column_handoffs")
	if err != nil {
		return nil, err
	}
	return table.Select("task_column_handoffs.*, u.name AS handler_name, m.role AS handler_role").
		Joins("JOIN public.tenant_users m ON m.tenant_id=task_column_handoffs.tenant_id AND m.user_id=handler_id").
		Joins("JOIN public.users u ON u.id=m.user_id").
		Where("task_column_handoffs.tenant_id=? AND board_id=?", s.Tenant, board).Where(activeHandler), nil
}

func (r *Repository) columnHandoff(ctx context.Context, s Scope, board, id string) (*ColumnHandoff, error) {
	q, err := r.handoffs(ctx, s, board)
	if err != nil {
		return nil, err
	}
	var h ColumnHandoff
	result := q.Where("column_id=?", id).Clauses(clause.Locking{Strength: "SHARE"}).Limit(1).Find(&h)
	if result.Error != nil || result.RowsAffected == 0 {
		return nil, result.Error
	}
	return &h, nil
}

func (r *Repository) saveHandoff(ctx context.Context, s Scope, c Column) error {
	h := c.Handoff
	// Older clients can edit a column without replacing its handoff.
	if h == nil {
		return nil
	}
	table, err := r.table(ctx, s, "task_column_handoffs")
	if err != nil {
		return err
	}
	if h.HandlerID == "" {
		if h.Instructions != "" || h.ReviewColumnID != "" || h.NextColumnID != "" || h.BackColumnID != "" {
			return ErrInvalid
		}
		return table.Where("tenant_id=? AND column_id=?", s.Tenant, c.ID).Delete(map[string]any{}).Error
	}
	if uuid.Validate(h.HandlerID) != nil || len(h.Instructions) > 16384 || strings.ContainsRune(h.Instructions, 0) {
		return ErrInvalid
	}
	db := database.Session(ctx, r.db)
	var role string
	if err := db.Table("public.tenant_users m").Select("m.role").Joins("JOIN public.users u ON u.id=m.user_id").
		Where("m.tenant_id=? AND m.user_id=?", s.Tenant, h.HandlerID).Where(activeHandler).
		Clauses(clause.Locking{Strength: "SHARE"}).Take(&role).Error; err != nil {
		return err
	}
	if role == auth.RoleAgent {
		if h.ReviewColumnID == c.ID {
			return ErrInvalid
		}
		if err := r.validateReviewRoute(ctx, s, c.BoardID, h.ReviewColumnID, h.NextColumnID, h.BackColumnID); err != nil {
			return err
		}
	}
	values := map[string]any{"tenant_id": s.Tenant, "board_id": c.BoardID, "column_id": c.ID, "handler_id": h.HandlerID, "instructions": h.Instructions}
	for key, id := range map[string]string{"review_column_id": h.ReviewColumnID, "next_column_id": h.NextColumnID, "back_column_id": h.BackColumnID} {
		if id == "" {
			values[key] = nil
			continue
		}
		if role != auth.RoleAgent {
			if uuid.Validate(id) != nil {
				return ErrInvalid
			}
			if _, err := r.column(ctx, s, c.BoardID, id); err != nil {
				return err
			}
		}
		values[key] = id
	}
	// Avoid logging the bound drafting instructions on a slow write or database error.
	return table.Session(&gorm.Session{Logger: logger.Discard}).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "column_id"}}, DoUpdates: clause.AssignmentColumns([]string{"handler_id", "instructions", "review_column_id", "next_column_id", "back_column_id"})}).Create(values).Error
}

// Apply the destination policy inside the same transaction as the task move.
func (r *Repository) enterColumn(ctx context.Context, s Scope, t *Task) error {
	h, err := r.columnHandoff(ctx, s, t.BoardID, t.ColumnID)
	if err != nil || h == nil {
		return err
	}
	if h.HandlerRole == auth.RoleAgent && t.WholeMatter {
		return ErrStepTaskRequired
	}
	prior := t.AssigneeUserID
	t.AssigneeName = h.HandlerName
	t.AssigneeUserID = &h.HandlerID
	if err := r.validateTarget(ctx, s, *t, true); err != nil {
		return err
	}
	if prior == nil || *prior != h.HandlerID {
		table, err := r.table(ctx, s, "matter_tasks")
		if err != nil {
			return err
		}
		if err = affected(table.Where("tenant_id=? AND id=?", s.Tenant, t.ID).Update("assignee_user_id", h.HandlerID)); err != nil {
			return err
		}
		if err = r.audit(ctx, s, t.ID, "assignee", prior, h.HandlerID); err != nil {
			return err
		}
	}
	event := map[string]any{"column_id": t.ColumnID, "handler_id": h.HandlerID, "handler_name": h.HandlerName, "handler_role": h.HandlerRole}
	if h.HandlerRole == auth.RoleAgent {
		queued, err := r.EnqueueAgentRun(ctx, s, t.ID, h.HandlerID, h.Instructions, auth.AgentReviewRoute{ReviewColumnID: h.ReviewColumnID, ApprovedColumnID: h.NextColumnID, ChangesColumnID: h.BackColumnID})
		if err != nil {
			return err
		}
		event["queued"] = queued
		if queued {
			t.RunStatus = "queued"
			t.RunProgress = ""
		}
	}
	return r.audit(ctx, s, t.ID, "handoff", nil, event)
}
