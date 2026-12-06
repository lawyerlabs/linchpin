package tasks

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/database"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

var ErrStepTaskRequired = errors.New("draft review requires an individual step task")
var ErrReviewConflict = errors.New("draft version or workflow transition is no longer available")

type DraftSubmission struct {
	ExpectedVersion  int      `json:"expected_version"`
	Body             string   `json:"body"`
	SourceRefs       []string `json:"source_refs"`
	ReviewColumnID   string   `json:"review_column_id"`
	ApprovedColumnID string   `json:"approved_column_id"`
	ChangesColumnID  string   `json:"changes_column_id"`
}

type Draft struct {
	TenantID         string    `json:"-"`
	TaskID           string    `json:"-"`
	BoardID          string    `json:"-"`
	Version          int       `json:"version"`
	Body             string    `json:"body"`
	SourceRefs       []string  `json:"source_refs" gorm:"serializer:json"`
	ReviewColumnID   string    `json:"review_column_id"`
	ApprovedColumnID string    `json:"approved_column_id"`
	ChangesColumnID  string    `json:"changes_column_id"`
	CreatedBy        string    `json:"created_by"`
	CreatedAt        time.Time `json:"created_at"`
}

type ReviewInput struct {
	Version  int    `json:"version"`
	Decision string `json:"decision"`
}
type Decision struct {
	ReviewInput
	ReviewerID string    `json:"reviewer_id"`
	DecidedAt  time.Time `json:"decided_at"`
}
type Review struct {
	Drafts    []Draft    `json:"drafts"`
	Decisions []Decision `json:"decisions"`
	CanReview bool       `json:"can_review"`
}

// Reviewer privilege is applied in addition to task visibility.
func (r *Repository) reviewerMatters(ctx context.Context, s Scope) (*gorm.DB, error) {
	matters, err := r.table(ctx, s, "matters")
	if err != nil {
		return nil, err
	}
	return matters.Select("matters.id").
		Joins("JOIN public.tenant_users reviewer ON reviewer.tenant_id=matters.tenant_id AND reviewer.user_id=? AND reviewer.is_active", s.Actor).
		Where("matters.tenant_id=? AND (reviewer.role IN ('owner','admin') OR (reviewer.role='accountant' AND matters.responsible_lawyer_id=reviewer.user_id))", s.Tenant), nil
}

func (r *Repository) reviewSnapshot(ctx context.Context, s Scope, t Task) (Review, error) {
	result := Review{Drafts: []Draft{}, Decisions: []Decision{}}
	eligible, err := r.reviewerMatters(ctx, s)
	if err != nil {
		return result, err
	}
	var count int64
	if err = eligible.Where("matters.id=?", t.MatterID).Count(&count).Error; err != nil {
		return result, err
	}
	result.CanReview = count > 0 && !t.WholeMatter
	drafts, err := r.table(ctx, s, "task_drafts")
	if err != nil {
		return result, err
	}
	if err = drafts.Where("tenant_id=? AND task_id=?", s.Tenant, t.ID).Order("version DESC").Find(&result.Drafts).Error; err != nil {
		return result, err
	}
	decisions, err := r.table(ctx, s, "task_review_decisions")
	if err != nil {
		return result, err
	}
	err = decisions.Where("tenant_id=? AND task_id=?", s.Tenant, t.ID).Order("version DESC").Find(&result.Decisions).Error
	return result, err
}

func (r *Repository) Review(ctx context.Context, s Scope, id string) (Review, error) {
	var result Review
	err := database.InTransaction(ctx, r.db, func(ctx context.Context) error {
		t, err := r.Get(ctx, s, id, "")
		if err != nil {
			return err
		}
		result, err = r.reviewSnapshot(ctx, s, t)
		return err
	}, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	return result, err
}

func (r *Repository) lockTask(ctx context.Context, s Scope, id, matter string) (Task, error) {
	t, err := r.Get(ctx, s, id, matter)
	if err != nil {
		return t, err
	}
	if _, err = r.writable(ctx, s, t.MatterID); err != nil {
		return t, err
	}
	q, err := r.query(ctx, s)
	if err != nil {
		return t, err
	}
	err = q.Where("id=?", id).Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: "matter_tasks"}}).Take(&t).Error
	return t, err
}

func (r *Repository) reviewMove(ctx context.Context, s Scope, t Task, destination string) error {
	if t.ColumnID == destination {
		return nil
	}
	old, err := r.column(ctx, s, t.BoardID, t.ColumnID)
	if err != nil {
		return err
	}
	next, err := r.column(ctx, s, t.BoardID, destination)
	if err != nil {
		return err
	}
	table, err := r.table(ctx, s, "matter_tasks")
	if err != nil {
		return err
	}
	if err = table.Where("tenant_id=? AND id=?", s.Tenant, t.ID).Updates(map[string]any{"column_id": destination, "updated_at": time.Now().UTC()}).Error; err != nil {
		return err
	}
	if err = r.audit(ctx, s, t.ID, "column", old, next); err != nil {
		return err
	}
	t.ColumnID = destination
	return r.enterColumn(ctx, s, &t)
}

func (r *Repository) SubmitDraft(ctx context.Context, s Scope, id string, input DraftSubmission) (Review, error) {
	var result Review
	err := database.InTransaction(ctx, r.db, func(ctx context.Context) error {
		t, err := r.lockTask(ctx, s, id, "")
		if err != nil {
			return err
		}
		if t.WholeMatter {
			return ErrStepTaskRequired
		}
		if err = r.validateReviewRoute(ctx, s, t.BoardID, input.ReviewColumnID, input.ApprovedColumnID, input.ChangesColumnID); err != nil {
			return err
		}
		result, err = r.submitLockedDraft(ctx, s, t, input)
		return err
	})
	return result, err
}

func (r *Repository) validateReviewRoute(ctx context.Context, s Scope, board, review, approved, changes string) error {
	if review == approved || review == changes || approved == changes {
		return ErrInvalid
	}
	for _, id := range []string{review, approved, changes} {
		if uuid.Validate(id) != nil {
			return ErrInvalid
		}
		if _, err := r.column(ctx, s, board, id); err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) draftVersion(ctx context.Context, s Scope, id string) (int, error) {
	drafts, err := r.table(ctx, s, "task_drafts")
	if err != nil {
		return 0, err
	}
	var version int
	err = drafts.Select("COALESCE(MAX(version),0)").Where("tenant_id=? AND task_id=?", s.Tenant, id).Scan(&version).Error
	return version, err
}

func (r *Repository) submitLockedDraft(ctx context.Context, s Scope, t Task, input DraftSubmission) (Review, error) {
	var err error
	if t.WholeMatter {
		return Review{}, ErrStepTaskRequired
	}
	if strings.TrimSpace(input.Body) == "" || strings.ContainsRune(input.Body, 0) || len(input.Body) > 1<<20 || input.ExpectedVersion < 0 || len(input.SourceRefs) > 256 {
		return Review{}, ErrInvalid
	}
	for _, source := range input.SourceRefs {
		if strings.TrimSpace(source) == "" || strings.ContainsRune(source, 0) || len(source) > 4096 {
			return Review{}, ErrInvalid
		}
	}
	if input.SourceRefs == nil {
		input.SourceRefs = []string{}
	}
	drafts, err := r.table(ctx, s, "task_drafts")
	if err != nil {
		return Review{}, err
	}
	version, err := r.draftVersion(ctx, s, t.ID)
	if err != nil {
		return Review{}, err
	}
	if version != input.ExpectedVersion {
		return Review{}, ErrReviewConflict
	}
	row := Draft{
		TenantID: s.Tenant, TaskID: t.ID, BoardID: t.BoardID,
		Version: version + 1, Body: input.Body, SourceRefs: input.SourceRefs,
		ReviewColumnID: input.ReviewColumnID, ApprovedColumnID: input.ApprovedColumnID,
		ChangesColumnID: input.ChangesColumnID, CreatedBy: s.Actor, CreatedAt: time.Now().UTC(),
	}
	// The default slow-query/error logger renders bound values, including the legal draft.
	if err = drafts.Session(&gorm.Session{Logger: logger.Discard}).Create(&row).Error; err != nil {
		return Review{}, err
	}
	if err = r.reviewMove(ctx, s, t, input.ReviewColumnID); err != nil {
		return Review{}, err
	}
	return r.reviewSnapshot(ctx, s, t)
}

func (r *Repository) DecideReview(ctx context.Context, s Scope, id string, input ReviewInput) (Review, error) {
	var result Review
	err := database.InTransaction(ctx, r.db, func(ctx context.Context) error {
		t, err := r.lockTask(ctx, s, id, "")
		if err != nil {
			return err
		}
		result, err = r.reviewSnapshot(ctx, s, t)
		if err != nil {
			return err
		}
		if !result.CanReview {
			return ErrForbidden
		}
		if input.Version < 1 || (input.Decision != "approve" && input.Decision != "request_changes") {
			return ErrInvalid
		}
		if len(result.Drafts) == 0 || result.Drafts[0].Version != input.Version || (len(result.Decisions) > 0 && result.Decisions[0].Version == input.Version) {
			return ErrReviewConflict
		}
		draft := result.Drafts[0]
		destination := draft.ApprovedColumnID
		if input.Decision == "request_changes" {
			destination = draft.ChangesColumnID
		}
		decisions, err := r.table(ctx, s, "task_review_decisions")
		if err != nil {
			return err
		}
		if err = decisions.Create(map[string]any{"tenant_id": s.Tenant, "task_id": id, "version": input.Version, "decision": input.Decision, "reviewer_id": s.Actor}).Error; err != nil {
			return err
		}
		if err = r.reviewMove(ctx, s, t, destination); err != nil {
			return err
		}
		result, err = r.reviewSnapshot(ctx, s, t)
		return err
	})
	return result, err
}

// Ordinary moves cannot resolve a pending review, reopen review, or substitute for approval after changes were requested.
func (r *Repository) guardReviewMove(ctx context.Context, s Scope, id, next string) error {
	drafts, err := r.table(ctx, s, "task_drafts")
	if err != nil {
		return err
	}
	decisions, err := database.QualifiedTable(s.Schema, "task_review_decisions")
	if err != nil {
		return err
	}
	var blocked bool
	err = drafts.Select("x.version IS NULL OR task_drafts.review_column_id=? OR (x.decision='request_changes' AND task_drafts.approved_column_id=?)", next, next).
		Joins("LEFT JOIN "+decisions+" x ON (x.tenant_id,x.task_id,x.version)=(task_drafts.tenant_id,task_drafts.task_id,task_drafts.version)").
		Where("task_drafts.tenant_id=? AND task_drafts.task_id=?", s.Tenant, id).Order("task_drafts.version DESC").Limit(1).Scan(&blocked).Error
	if err == nil && blocked {
		return ErrReviewConflict
	}
	return err
}
