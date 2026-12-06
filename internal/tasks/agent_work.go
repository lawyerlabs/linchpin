package tasks

import (
	"context"
	"errors"
	"io"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/documents"
)

// A work item exposes files placed on its bound task or matter.
type AgentWork struct {
	DraftVersion int             `json:"draft_version"`
	Task         Task            `json:"task"`
	Matter       contacts.Matter `json:"matter"`
	Client       struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"client"`
	Documents []AgentDocument `json:"documents"`
}
type AgentDocument struct {
	ID          string `json:"id"`
	FileName    string `json:"file_name"`
	ContentType string `json:"content_type"`
	FileSize    int64  `json:"file_size"`
}

// Keep the assignment, pause and revocation checks in the transaction that uses the grant.
func (r *Repository) lockAgentTask(ctx context.Context, s Scope, taskID string, write bool) (Task, error) {
	t, err := r.lockAgentAssignment(ctx, s, taskID, write, true)
	if err != nil {
		return t, err
	}
	if claims, ok := auth.GetClaims(ctx); ok && claims.TokenKind == auth.TokenKindAgentRun && claims.ID != "" {
		if err := r.lockCurrentRun(ctx, s, taskID, claims.ID); err != nil {
			return t, err
		}
	}
	return t, nil
}

func (r *Repository) lockAgentAssignment(ctx context.Context, s Scope, taskID string, write, requireRunning bool) (Task, error) {
	var t Task
	err := r.lockAgentMember(ctx, s, s.Actor, requireRunning)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return t, ErrForbidden
	}
	if err != nil {
		return t, err
	}
	q, err := r.table(ctx, s, "matter_tasks")
	if err != nil {
		return t, err
	}
	strength := "SHARE"
	if write {
		strength = "UPDATE"
	}
	err = q.Select(taskFields).Where("tenant_id=? AND assignee_user_id=? AND id=?", s.Tenant, s.Actor, taskID).Clauses(clause.Locking{Strength: strength}).Take(&t).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return t, ErrForbidden
	}
	return t, err
}

func (r *Repository) AgentWork(ctx context.Context, s Scope, id string) (AgentWork, error) {
	item := AgentWork{Documents: []AgentDocument{}}
	err := database.InTransaction(ctx, r.db, func(ctx context.Context) error {
		var err error
		item.Task, err = r.lockAgentTask(ctx, s, id, false)
		if err != nil {
			return err
		}
		item.DraftVersion, err = r.draftVersion(ctx, s, id)
		if err != nil {
			return err
		}
		matters, err := r.table(ctx, s, "matters")
		if err != nil {
			return err
		}
		if err = matters.Where("tenant_id=? AND id=?", s.Tenant, item.Task.MatterID).Take(&item.Matter).Error; err != nil {
			return err
		}
		clients, err := r.table(ctx, s, "contacts")
		if err != nil {
			return err
		}
		if err = clients.Select("id,name").Where("tenant_id=? AND id=?", s.Tenant, item.Matter.ContactID).Take(&item.Client).Error; err != nil {
			return err
		}
		docs, err := r.agentDocuments(ctx, s, item.Task)
		if err != nil {
			return err
		}
		return docs.Select("id,file_name,content_type,file_size").Order("id").Find(&item.Documents).Error
	})
	return item, err
}

func (r *Repository) validateAgentReviewRoute(ctx context.Context, s Scope, t Task, route *auth.AgentReviewRoute) error {
	if route == nil {
		return ErrForbidden
	}
	err := r.validateReviewRoute(ctx, s, t.BoardID, route.ReviewColumnID, route.ApprovedColumnID, route.ChangesColumnID)
	if errors.Is(err, ErrInvalid) || errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrForbidden
	}
	return err
}

func (r *Repository) AgentSubmitDraft(ctx context.Context, s Scope, id string, input DraftSubmission, route *auth.AgentReviewRoute) (Review, error) {
	var result Review
	err := database.InTransaction(ctx, r.db, func(ctx context.Context) error {
		t, err := r.lockAgentTask(ctx, s, id, true)
		if err != nil {
			return err
		}
		if err = r.validateAgentReviewRoute(ctx, s, t, route); err != nil {
			return err
		}
		input.ReviewColumnID, input.ApprovedColumnID, input.ChangesColumnID = route.ReviewColumnID, route.ApprovedColumnID, route.ChangesColumnID
		if c, ok := auth.GetClaims(ctx); ok && c.TokenKind == auth.TokenKindAgentRun && c.ID != "" {
			if err := database.Session(ctx, r.db).Table("public.agent_runs").Where("id=? AND tenant_id=? AND agent_id=? AND task_id=?", c.ID, s.Tenant, s.Actor, id).Updates(map[string]any{"status": "finished", "secret_hash": nil}).Error; err != nil {
				return err
			}
			if err := r.runAudit(ctx, s, "agent_run", c.ID, "agent_run_finished"); err != nil {
				return err
			}
		}
		result, err = r.submitLockedDraft(ctx, s, t, input)
		return err
	})
	return result, err
}

func (r *Repository) AgentMove(ctx context.Context, s Scope, id, destination string, route *auth.AgentReviewRoute) error {
	return database.InTransaction(ctx, r.db, func(ctx context.Context) error {
		t, err := r.lockAgentTask(ctx, s, id, true)
		if err != nil {
			return err
		}
		if err = r.validateAgentReviewRoute(ctx, s, t, route); err != nil {
			return err
		}
		if t.ColumnID == route.ReviewColumnID || destination == route.ReviewColumnID || destination == route.ApprovedColumnID {
			return ErrForbidden
		}
		if err = r.guardReviewMove(ctx, s, id, destination); err != nil {
			return err
		}
		drafts, err := r.table(ctx, s, "task_drafts")
		if err != nil {
			return err
		}
		var reviewColumns int64
		if err = drafts.Where("tenant_id=? AND board_id=? AND (review_column_id IN ? OR approved_column_id=?)", s.Tenant, t.BoardID, []string{t.ColumnID, destination}, destination).Count(&reviewColumns).Error; err != nil {
			return err
		}
		if reviewColumns != 0 {
			return ErrForbidden
		}
		return r.reviewMove(ctx, s, t, destination)
	})
}

func (r *Repository) agentDocuments(ctx context.Context, s Scope, task Task) (*gorm.DB, error) {
	docs, err := r.table(ctx, s, "documents")
	if err != nil {
		return nil, err
	}
	placements, err := r.table(ctx, s, "workspace_file_placements")
	if err != nil {
		return nil, err
	}
	available := placements.Select("document_id").Where("tenant_id=?", s.Tenant).
		Where("(scope_type='task' AND scope_id=?) OR (scope_type='matter' AND scope_id=?)", task.ID, task.MatterID)
	return docs.Where("tenant_id=? AND id IN (?) AND lifecycle_status=? AND entity_type IN ('matter','task')",
		s.Tenant, available, documents.LifecycleStatusActive), nil
}

// Open only the stored key selected under the same assignment lock; the caller owns the returned reader.
func (r *Repository) OpenAgentDocument(ctx context.Context, s Scope, id, docID string, store documents.Store) (AgentDocument, io.ReadCloser, error) {
	var row struct {
		AgentDocument `gorm:"embedded"`
		StorageKey    string
	}
	var reader io.ReadCloser
	err := database.InTransaction(ctx, r.db, func(ctx context.Context) error {
		task, err := r.lockAgentTask(ctx, s, id, false)
		if err != nil {
			return err
		}
		docs, err := r.agentDocuments(ctx, s, task)
		if err != nil {
			return err
		}
		err = docs.Select("id,file_name,content_type,file_size,storage_key").Where("id=?", docID).Clauses(clause.Locking{Strength: "SHARE"}).Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrForbidden
		}
		if err != nil {
			return err
		}
		reader, err = store.Open(ctx, row.StorageKey)
		return err
	})
	if err != nil && reader != nil {
		_ = reader.Close()
		reader = nil
	}
	return row.AgentDocument, reader, err
}
