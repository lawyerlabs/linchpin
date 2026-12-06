package tasks

import (
	"context"
	"errors"

	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/database"
	"gorm.io/gorm"
)

type AgentDraftContext struct {
	Instructions, PreviousDraft, ReviewFeedback string
}

var ErrDraftAttempts = errors.New("generation attempts exhausted for this run")

// Reserve a provider call after loading the files. Recheck the grant, version
// and file placements before any workspace data is released to the provider.
func (r *Repository) ReserveAgentDraft(ctx context.Context, s Scope, work AgentWork) (AgentDraftContext, error) {
	var input AgentDraftContext
	c, ok := auth.GetClaims(ctx)
	if !ok || c.TokenKind != auth.TokenKindAgentRun || c.ID == "" {
		return input, ErrForbidden
	}
	err := database.InTransaction(ctx, r.db, func(ctx context.Context) error {
		t, err := r.lockAgentTask(ctx, s, work.Task.ID, true)
		if err != nil {
			return err
		}
		if t.Title != work.Task.Title || t.Description != work.Task.Description || t.MatterID != work.Matter.ID {
			return ErrReviewConflict
		}
		version, err := r.draftVersion(ctx, s, t.ID)
		if err != nil {
			return err
		}
		if version != work.DraftVersion {
			return ErrReviewConflict
		}
		if version > 0 {
			drafts, err := r.table(ctx, s, "task_drafts")
			if err != nil {
				return err
			}
			if err = drafts.Select("body").Where("tenant_id=? AND task_id=? AND version=?", s.Tenant, t.ID, version).Take(&input.PreviousDraft).Error; err != nil {
				return err
			}
			decisions, err := r.table(ctx, s, "task_review_decisions")
			if err != nil {
				return err
			}
			if err = decisions.Select("decision").Where("tenant_id=? AND task_id=? AND version=?", s.Tenant, t.ID, version).Scan(&input.ReviewFeedback).Error; err != nil {
				return err
			}
		}
		if len(work.Documents) > 0 {
			ids := make([]string, 0, len(work.Documents))
			for _, doc := range work.Documents {
				ids = append(ids, doc.ID)
			}
			q, err := r.agentDocuments(ctx, s, t)
			if err != nil {
				return err
			}
			var n int64
			if err = q.Where("id IN ?", ids).Count(&n).Error; err != nil {
				return err
			}
			if n != int64(len(ids)) {
				return ErrForbidden
			}
		}
		run := r.runDB(ctx).Table("public.agent_runs").Where("id=? AND tenant_id=? AND agent_id=? AND task_id=? AND status='claimed'", c.ID, s.Tenant, s.Actor, t.ID)
		if err = run.Session(&gorm.Session{}).Select("instructions").Take(&input.Instructions).Error; err != nil {
			return err
		}
		res := run.Where("draft_attempts<2").UpdateColumn("draft_attempts", gorm.Expr("draft_attempts+1"))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrDraftAttempts
		}
		return nil
	})
	return input, err
}
