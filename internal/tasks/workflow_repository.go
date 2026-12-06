package tasks

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/database"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Board struct {
	ID       string `json:"id"`
	TenantID string `json:"tenant_id"`
	Name     string `json:"name"`
}
type Column struct {
	Handoff   *ColumnHandoff `json:"handoff,omitempty" gorm:"-"`
	ID        string         `json:"id"`
	TenantID  string         `json:"tenant_id"`
	BoardID   string         `json:"board_id"`
	Name      string         `json:"name"`
	Position  int            `json:"position"`
	Completed bool           `json:"completed"`
}
type Item struct {
	ColumnID    string `json:"column_id"`
	Title       string `json:"title"`
	Description string `json:"description"`
}
type Template struct {
	ID       string `json:"id"`
	TenantID string `json:"tenant_id"`
	BoardID  string `json:"board_id"`
	Name     string `json:"name"`
	Items    []Item `json:"items" gorm:"-"`
}

func (r *Repository) member(ctx context.Context, s Scope, manage bool) error {
	db := database.Session(ctx, r.db)
	var role string
	q := db.Table("public.tenant_users AS m").Select("m.role").Joins("JOIN public.users u ON u.id=m.user_id").Where("m.tenant_id=? AND m.user_id=? AND m.is_active AND u.is_active", s.Tenant, s.Actor)
	if manage {
		q = q.Clauses(clause.Locking{Strength: "SHARE"})
	}
	if err := q.Take(&role).Error; err != nil {
		return err
	}
	if manage && role != "owner" && role != "admin" {
		return ErrForbidden
	}
	return nil
}
func (r *Repository) Boards(ctx context.Context, s Scope) ([]Board, error) {
	if err := r.member(ctx, s, false); err != nil {
		return nil, err
	}
	t, err := r.table(ctx, s, "task_boards")
	if err != nil {
		return nil, err
	}
	rows := []Board{}
	err = t.Where("tenant_id=?", s.Tenant).Order("name,id").Find(&rows).Error
	return rows, err
}
func (r *Repository) Columns(ctx context.Context, s Scope, board string) ([]Column, error) {
	if err := r.member(ctx, s, false); err != nil {
		return nil, err
	}
	t, err := r.table(ctx, s, "task_columns")
	if err != nil {
		return nil, err
	}
	rows := []Column{}
	if err = t.Where("tenant_id=? AND board_id=?", s.Tenant, board).Order("position,id").Find(&rows).Error; err != nil {
		return nil, err
	}
	q, err := r.handoffs(ctx, s, board)
	if err != nil {
		return nil, err
	}
	var policies []ColumnHandoff
	if err = q.Find(&policies).Error; err != nil {
		return nil, err
	}
	byColumn := make(map[string]*ColumnHandoff, len(policies))
	for i := range policies {
		byColumn[policies[i].ColumnID] = &policies[i]
	}
	for i := range rows {
		rows[i].Handoff = byColumn[rows[i].ID]
	}
	return rows, nil
}
func (r *Repository) manage(ctx context.Context, s Scope, fn func(context.Context) error) error {
	return database.InTransaction(ctx, r.db, func(ctx context.Context) error {
		if err := r.member(ctx, s, true); err != nil {
			return err
		}
		return fn(ctx)
	})
}
func affected(result *gorm.DB) error {
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}
func (r *Repository) SaveBoard(ctx context.Context, s Scope, id, name string) (Board, error) {
	b := Board{ID: id, TenantID: s.Tenant, Name: strings.TrimSpace(name)}
	err := r.manage(ctx, s, func(ctx context.Context) error {
		t, err := r.table(ctx, s, "task_boards")
		if err != nil {
			return err
		}
		if id == "" {
			b.ID = uuid.NewString()
			return t.Create(&b).Error
		}
		return affected(t.Where("tenant_id=? AND id=?", s.Tenant, id).Update("name", b.Name))
	})
	return b, err
}
func (r *Repository) SaveColumn(ctx context.Context, s Scope, c Column) (Column, error) {
	err := r.manage(ctx, s, func(ctx context.Context) error {
		t, err := r.table(ctx, s, "task_columns")
		if err != nil {
			return err
		}
		c.TenantID = s.Tenant
		if c.ID == "" {
			c.ID = uuid.NewString()
			err = t.Create(&c).Error
		} else {
			err = affected(t.Where("tenant_id=? AND board_id=? AND id=?", s.Tenant, c.BoardID, c.ID).Updates(map[string]any{"name": c.Name, "position": c.Position, "completed": c.Completed}))
		}
		if err != nil {
			return err
		}
		if err = r.saveHandoff(ctx, s, c); err != nil {
			return err
		}
		c.Handoff, err = r.columnHandoff(ctx, s, c.BoardID, c.ID)
		return err
	})
	return c, err
}
func (r *Repository) DeleteColumn(ctx context.Context, s Scope, board, id string) error {
	return r.manage(ctx, s, func(ctx context.Context) error {
		t, err := r.table(ctx, s, "task_columns")
		if err != nil {
			return err
		}
		match := func() *gorm.DB { return t.Where("tenant_id=? AND board_id=? AND id=?", s.Tenant, board, id) }
		// An edited handoff can leave a queued run as the last reference to a review destination.
		var column Column
		if err := match().Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).Take(&column).Error; err != nil {
			return err
		}
		var used bool
		runs := database.Session(ctx, r.db).Table("public.agent_runs").Select("1").Where("tenant_id=? AND (status='queued' OR (status='claimed' AND expires_at>clock_timestamp()))", s.Tenant).Where("? IN (review_column_id,approved_column_id,changes_column_id)", id)
		if err := database.Session(ctx, r.db).Raw("SELECT EXISTS (?)", runs).Scan(&used).Error; err != nil {
			return err
		}
		if used {
			return ErrReviewConflict
		}
		return affected(match().Delete(&Column{}))
	})
}
func (r *Repository) SaveTemplate(ctx context.Context, s Scope, v Template) (Template, error) {
	err := r.manage(ctx, s, func(ctx context.Context) error {
		if len(v.Items) == 0 {
			return ErrInvalid
		}
		t, err := r.table(ctx, s, "task_templates")
		if err != nil {
			return err
		}
		v.TenantID = s.Tenant
		if v.ID == "" {
			v.ID = uuid.NewString()
			err = t.Create(&v).Error
		} else {
			err = affected(t.Where("tenant_id=? AND board_id=? AND id=?", s.Tenant, v.BoardID, v.ID).Update("name", v.Name))
		}
		if err != nil {
			return err
		}
		items, err := r.table(ctx, s, "task_template_items")
		if err != nil {
			return err
		}
		if err := items.Where("template_id=?", v.ID).Delete(map[string]any{}).Error; err != nil {
			return err
		}
		for i, item := range v.Items {
			if err := items.Create(map[string]any{"tenant_id": s.Tenant, "board_id": v.BoardID, "template_id": v.ID, "position": i, "column_id": item.ColumnID, "title": item.Title, "description": item.Description}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	return v, err
}
func (r *Repository) Templates(ctx context.Context, s Scope, board string) ([]Template, error) {
	if err := r.member(ctx, s, false); err != nil {
		return nil, err
	}
	t, err := r.table(ctx, s, "task_templates")
	if err != nil {
		return nil, err
	}
	rows := []Template{}
	if err = t.Where("tenant_id=? AND board_id=?", s.Tenant, board).Order("name,id").Find(&rows).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		items, err := r.table(ctx, s, "task_template_items")
		if err != nil {
			return nil, err
		}
		if err = items.Where("template_id=?", rows[i].ID).Order("position").Find(&rows[i].Items).Error; err != nil {
			return nil, err
		}
	}
	return rows, nil
}
func (r *Repository) ApplyTemplate(ctx context.Context, s Scope, id, matter string) ([]Task, error) {
	rows := []Task{}
	err := database.InTransaction(ctx, r.db, func(ctx context.Context) error {
		if _, err := r.writable(ctx, s, matter); err != nil {
			return err
		}
		t, err := r.table(ctx, s, "task_templates")
		if err != nil {
			return err
		}
		var v Template
		if err := t.Where("tenant_id=? AND id=?", s.Tenant, id).Clauses(clause.Locking{Strength: "SHARE"}).Take(&v).Error; err != nil {
			return err
		}
		items, err := r.table(ctx, s, "task_template_items")
		if err != nil {
			return err
		}
		if err := items.Where("template_id=?", id).Order("position").Find(&v.Items).Error; err != nil {
			return err
		}
		for _, item := range v.Items {
			task, err := r.Create(ctx, s, Task{MatterID: matter, BoardID: v.BoardID, ColumnID: item.ColumnID, Title: item.Title, Description: item.Description})
			if err != nil {
				return err
			}
			rows = append(rows, task)
		}
		return nil
	})
	return rows, err
}
