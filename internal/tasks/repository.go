// Package tasks owns practice workflows and their matter-scoped tasks.
package tasks

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrInvalid = errors.New("invalid task input")
var ErrForbidden = errors.New("insufficient permissions")

type Scope struct{ Schema, Tenant, Actor string }
type Repository struct{ db *gorm.DB }

func New(db *gorm.DB) *Repository { return &Repository{db} }

type Task struct {
	RunStatus      string    `gorm:"->" json:"run_status,omitempty"`
	RunProgress    string    `gorm:"->" json:"run_progress,omitempty"`
	HighPriority   bool      `json:"high_priority"`
	Pinned         bool      `gorm:"->" json:"pinned"`
	AssigneeName   string    `gorm:"->" json:"assignee_name,omitempty"`
	WholeMatter    bool      `json:"whole_matter"`
	ID             string    `json:"id"`
	TenantID       string    `json:"tenant_id"`
	ContactID      string    `json:"contact_id"`
	MatterID       string    `json:"matter_id"`
	BoardID        string    `json:"board_id"`
	ColumnID       string    `json:"column_id"`
	Title          string    `json:"title"`
	Description    string    `json:"description"`
	AssigneeUserID *string   `json:"assignee_user_id"`
	DueDate        *string   `json:"due_date"`
	CreatedBy      string    `json:"created_by"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}
type Filter struct {
	MatterID, BoardID, ColumnID, Assignee, DueBefore, DueAfter, Search string
	Incomplete, PendingReview, NeedsMyReview, WholeMatter              bool
	Limit, Offset                                                      int
}

func (r *Repository) table(ctx context.Context, s Scope, name string) (*gorm.DB, error) {
	return database.TenantTable(database.Session(ctx, r.db), s.Schema, name)
}
func (r *Repository) query(ctx context.Context, s Scope) (*gorm.DB, error) {
	t, err := r.table(ctx, s, "matter_tasks")
	if err != nil {
		return nil, err
	}
	visible, err := contacts.NewGORMRepository(database.Session(ctx, r.db)).VisibleMatterIDs(ctx, s.Schema, s.Tenant, s.Actor)
	if err != nil {
		return nil, err
	}
	pins, err := r.table(ctx, s, "task_pins")
	if err != nil {
		return nil, err
	}
	pin := pins.Select("1").Where("task_pins.tenant_id=matter_tasks.tenant_id AND task_id=matter_tasks.id AND user_id=?", s.Actor)
	return t.Joins("LEFT JOIN LATERAL (SELECT "+agentRunStatusExpr+" AS run_status, "+agentRunProgressExpr+" AS run_progress FROM public.agent_runs WHERE tenant_id=matter_tasks.tenant_id AND task_id=matter_tasks.id ORDER BY created_at DESC,id DESC LIMIT 1) latest_run ON true").
		Select(taskFields+", run_status,run_progress, EXISTS (?) AS pinned, (SELECT name FROM public.users WHERE id=matter_tasks.assignee_user_id) AS assignee_name", pin).Where("matter_tasks.tenant_id=? AND matter_tasks.matter_id IN (?)", s.Tenant, visible), nil
}

const taskFields = "id,high_priority,whole_matter,tenant_id,contact_id,matter_id,board_id,column_id,title,description,assignee_user_id,created_by,created_at,updated_at,to_char(matter_tasks.due_date,'YYYY-MM-DD') AS due_date"

type Page struct {
	Items  []Task `json:"items"`
	Total  int64  `json:"total"`
	Limit  int    `json:"limit"`
	Offset int    `json:"offset"`
}

func (r *Repository) List(ctx context.Context, s Scope, f Filter) (Page, error) {
	page := Page{Items: []Task{}}
	err := database.InTransaction(ctx, r.db, func(ctx context.Context) error {
		q, err := r.query(ctx, s)
		if err != nil {
			return err
		}
		if f.MatterID != "" {
			if _, err := contacts.NewGORMRepository(database.Session(ctx, r.db)).GetVisibleMatter(ctx, s.Schema, s.Tenant, f.MatterID, s.Actor); err != nil {
				return err
			}
			q = q.Where("matter_id=?", f.MatterID)
		}
		for column, value := range map[string]string{"board_id": f.BoardID, "column_id": f.ColumnID, "assignee_user_id": f.Assignee} {
			if value != "" {
				q = q.Where(clause.Eq{Column: column, Value: value})
			}
		}
		if f.DueBefore != "" {
			q = q.Where("due_date<=?", f.DueBefore)
		}
		if f.DueAfter != "" {
			q = q.Where("due_date>=?", f.DueAfter)
		}
		if f.WholeMatter {
			q = q.Where("whole_matter")
		}
		if f.Search != "" {
			q = q.Where("matter_tasks.title ILIKE ?", database.ContainsPattern(f.Search))
		}
		if f.PendingReview || f.NeedsMyReview {
			pending, err := r.table(ctx, s, "pending_task_reviews")
			if err != nil {
				return err
			}
			q = q.Where("id IN (?)", pending.Select("task_id").Where("tenant_id=?", s.Tenant))
			if f.NeedsMyReview {
				eligible, err := r.reviewerMatters(ctx, s)
				if err != nil {
					return err
				}
				q = q.Where("matter_id IN (?)", eligible)
			}
		}
		if f.Incomplete {
			columns, err := r.table(ctx, s, "task_columns")
			if err != nil {
				return err
			}
			q = q.Where("column_id IN (?)", columns.Select("id").Where("tenant_id=? AND NOT completed", s.Tenant))
		}
		if f.Limit == 0 {
			f.Limit = 50
		}
		if f.Limit < 1 || f.Limit > 200 || f.Offset < 0 {
			return ErrInvalid
		}
		page.Limit, page.Offset = f.Limit, f.Offset
		if err := q.Session(&gorm.Session{}).Count(&page.Total).Error; err != nil {
			return err
		}
		return q.Order("matter_tasks.due_date ASC NULLS LAST,matter_tasks.id").Limit(f.Limit).Offset(f.Offset).Find(&page.Items).Error
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return page, err
}
func (r *Repository) Get(ctx context.Context, s Scope, id, matter string) (Task, error) {
	var task Task
	q, err := r.query(ctx, s)
	if err != nil {
		return task, err
	}
	if matter != "" {
		q = q.Where("matter_id=?", matter)
	}
	err = q.Where("id=?", id).Take(&task).Error
	return task, err
}
func (r *Repository) audit(ctx context.Context, s Scope, id, field string, old, next any) error {
	table, err := r.table(ctx, s, "matter_task_events")
	if err != nil {
		return err
	}
	a, err := json.Marshal(old)
	if err != nil {
		return err
	}
	b, err := json.Marshal(next)
	if err != nil {
		return err
	}
	return table.Create(map[string]any{"tenant_id": s.Tenant, "task_id": id, "actor_user_id": s.Actor, "field": field, "old_value": gorm.Expr("?::jsonb", string(a)), "new_value": gorm.Expr("?::jsonb", string(b))}).Error
}
func (r *Repository) writable(ctx context.Context, s Scope, matter string) (*contacts.Matter, error) {
	db := database.Session(ctx, r.db)
	repo := contacts.NewGORMRepository(db)
	if _, err := repo.GetVisibleMatter(ctx, s.Schema, s.Tenant, matter, s.Actor); err != nil {
		return nil, err
	}
	var role string
	if err := db.Table("public.tenant_users").Select("role").Where("tenant_id=? AND user_id=? AND is_active", s.Tenant, s.Actor).Take(&role).Error; err != nil {
		return nil, err
	}
	if role == "viewer" {
		return nil, ErrForbidden
	}
	if err := repo.LockWritableMatter(ctx, s.Schema, s.Tenant, matter, s.Actor); err != nil {
		return nil, err
	}
	return repo.GetVisibleMatter(ctx, s.Schema, s.Tenant, matter, s.Actor)
}
func (r *Repository) column(ctx context.Context, s Scope, board, id string) (Column, error) {
	var c Column
	table, err := r.table(ctx, s, "task_columns")
	if err != nil {
		return c, err
	}
	err = table.Where("tenant_id=? AND board_id=? AND id=?", s.Tenant, board, id).Clauses(clause.Locking{Strength: "SHARE"}).Take(&c).Error
	return c, err
}
func (r *Repository) validateTarget(ctx context.Context, s Scope, t Task, checkAssignee bool) error {
	if t.DueDate != nil {
		if _, err := time.Parse(time.DateOnly, *t.DueDate); err != nil {
			return ErrInvalid
		}
	}
	var role string
	if checkAssignee && t.AssigneeUserID != nil {
		db := database.Session(ctx, r.db)
		if err := db.Table("public.tenant_users AS m").Select("m.role").Joins("JOIN public.users u ON u.id=m.user_id").Where("m.tenant_id=? AND m.user_id=?", s.Tenant, *t.AssigneeUserID).Where(activeHandler).Clauses(clause.Locking{Strength: "SHARE"}).Take(&role).Error; err != nil {
			return err
		}
		// Assignment itself grants an agent access to this task, including on a restricted matter.
		if role == auth.RoleAgent {
			return nil
		}
		if _, err := contacts.NewGORMRepository(db).GetVisibleMatter(ctx, s.Schema, s.Tenant, t.MatterID, *t.AssigneeUserID); err != nil {
			return err
		}
	}
	return nil
}
func (r *Repository) Create(ctx context.Context, s Scope, t Task) (Task, error) {
	err := database.InTransaction(ctx, r.db, func(ctx context.Context) error {
		m, err := r.writable(ctx, s, t.MatterID)
		if err != nil {
			return err
		}
		t.ID, t.ContactID, t.TenantID, t.CreatedBy = uuid.NewString(), m.ContactID, s.Tenant, s.Actor
		if err := r.validateTarget(ctx, s, t, true); err != nil {
			return err
		}
		tab, err := r.table(ctx, s, "matter_tasks")
		if err != nil {
			return err
		}
		column, err := r.column(ctx, s, t.BoardID, t.ColumnID)
		if err != nil {
			return err
		}
		if err := tab.Create(&t).Error; err != nil {
			return err
		}
		if err = r.audit(ctx, s, t.ID, "creation", nil, map[string]any{"whole_matter": t.WholeMatter, "column": column, "assignee_user_id": t.AssigneeUserID, "due_date": t.DueDate}); err != nil {
			return err
		}
		return r.enterColumn(ctx, s, &t)
	})
	return t, err
}

// Patch accepts only mutable fields. A JSON null clears an assignee or due date.
func (r *Repository) Patch(ctx context.Context, s Scope, id, matter string, fields map[string]json.RawMessage) (Task, error) {
	var t Task
	err := database.InTransaction(ctx, r.db, func(ctx context.Context) error {
		var err error
		t, err = r.lockTask(ctx, s, id, matter)
		if err != nil {
			return err
		}
		priorColumn := t.ColumnID
		changes := map[string]any{}
		for field, raw := range fields {
			if field == "high_priority" {
				var priority *bool
				if json.Unmarshal(raw, &priority) != nil || priority == nil {
					return ErrInvalid
				}
				if t.HighPriority != *priority {
					if err := r.audit(ctx, s, id, field, t.HighPriority, *priority); err != nil {
						return err
					}
					t.HighPriority = *priority
					changes[field] = *priority
				}
				continue
			}
			if field == "whole_matter" {
				var whole *bool
				if err := json.Unmarshal(raw, &whole); err != nil || whole == nil {
					return ErrInvalid
				}
				if *whole == t.WholeMatter {
					continue
				}
				if *whole {
					drafts, err := r.table(ctx, s, "task_drafts")
					if err != nil {
						return err
					}
					var count int64
					if err = drafts.Where("tenant_id=? AND task_id=?", s.Tenant, id).Count(&count).Error; err != nil {
						return err
					}
					if count != 0 {
						return ErrStepTaskRequired
					}
				}
				if err = r.audit(ctx, s, id, field, t.WholeMatter, *whole); err != nil {
					return err
				}
				t.WholeMatter = *whole
				changes[field] = *whole
				continue
			}
			var value *string
			if err := json.Unmarshal(raw, &value); err != nil {
				return ErrInvalid
			}
			var before any
			switch field {
			case "title", "description", "column_id":
				if value == nil {
					return ErrInvalid
				}
				switch field {
				case "title":
					t.Title = *value
				case "description":
					t.Description = *value
				case "column_id":
					before = t.ColumnID
					t.ColumnID = *value
				}
			case "assignee_user_id":
				before = t.AssigneeUserID
				t.AssigneeUserID = value
			case "due_date":
				before = t.DueDate
				t.DueDate = value
			default:
				return ErrInvalid
			}
			if field == "column_id" || field == "assignee_user_id" || field == "due_date" {
				old, _ := json.Marshal(before)
				next, _ := json.Marshal(value)
				if string(old) == string(next) {
					continue
				}
				var after any = value
				if field == "column_id" {
					if err = r.guardReviewMove(ctx, s, id, *value); err != nil {
						return err
					}
					before, err = r.column(ctx, s, t.BoardID, priorColumn)
					if err != nil {
						return err
					}
					after, err = r.column(ctx, s, t.BoardID, *value)
					if err != nil {
						return err
					}
				}
				if err := r.audit(ctx, s, id, map[string]string{"column_id": "column", "assignee_user_id": "assignee", "due_date": "due_date"}[field], before, after); err != nil {
					return err
				}
			}
			changes[field] = value
		}
		if len(changes) == 0 {
			return nil
		}
		_, check := changes["assignee_user_id"]
		if err := r.validateTarget(ctx, s, t, check); err != nil {
			return err
		}
		table, err := r.table(ctx, s, "matter_tasks")
		if err != nil {
			return err
		}
		t.UpdatedAt = time.Now().UTC()
		changes["updated_at"] = t.UpdatedAt
		if err = table.Where("tenant_id=? AND id=?", s.Tenant, id).Updates(changes).Error; err != nil {
			return err
		}
		if priorColumn != t.ColumnID {
			return r.enterColumn(ctx, s, &t)
		}
		return nil
	})
	return t, err
}

type Event struct {
	ID          int64           `json:"id"`
	Field       string          `json:"field"`
	ActorUserID string          `json:"actor_user_id"`
	ActorName   string          `gorm:"->" json:"actor_name,omitempty"`
	OccurredAt  time.Time       `json:"occurred_at"`
	OldValue    json.RawMessage `json:"old_value"`
	NewValue    json.RawMessage `json:"new_value"`
}

func (r *Repository) History(ctx context.Context, s Scope, id string) ([]Event, error) {
	// Determine existence and load history against the same visibility snapshot.
	rows := []Event{}
	err := database.InTransaction(ctx, r.db, func(ctx context.Context) error {
		if _, err := r.Get(ctx, s, id, ""); err != nil {
			return err
		}
		t, err := r.table(ctx, s, "matter_task_events")
		if err != nil {
			return err
		}
		return t.Select("matter_task_events.*,u.name AS actor_name").Joins("LEFT JOIN public.users u ON u.id=matter_task_events.actor_user_id").Where("matter_task_events.tenant_id=? AND matter_task_events.task_id=?", s.Tenant, id).Order("matter_task_events.id").Find(&rows).Error
	}, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	return rows, err
}

// SetPin changes only the current actor's preference on a visible task.
func (r *Repository) SetPin(ctx context.Context, s Scope, id string, pinned bool) error {
	return database.InTransaction(ctx, r.db, func(ctx context.Context) error {
		if _, err := r.Get(ctx, s, id, ""); err != nil {
			return err
		}
		table, err := r.table(ctx, s, "task_pins")
		if err != nil {
			return err
		}
		key := map[string]any{"tenant_id": s.Tenant, "user_id": s.Actor, "task_id": id}
		if pinned {
			return table.Clauses(clause.OnConflict{DoNothing: true}).Create(key).Error
		}
		return table.Where(key).Delete(&struct{}{}).Error
	})
}
