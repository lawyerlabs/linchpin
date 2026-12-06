package tasks

import (
	"context"
	"crypto/rand"

	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const runCancelled = "cancelled" //nolint:misspell // The wire value is specified in issue 221.

const (
	expiredAgentRun      = "status='claimed' AND expires_at <= now()"
	agentRunStatusExpr   = "CASE WHEN " + expiredAgentRun + " THEN 'failed' ELSE status END"
	agentRunProgressExpr = "CASE WHEN " + expiredAgentRun + " THEN 'Run token expired' ELSE progress END"
)

type RunnerCredential struct {
	ID        string    `json:"id"`
	ExpiresAt time.Time `json:"expires_at"`
	Revoked   bool      `json:"revoked"`
	Token     string    `gorm:"-" json:"token,omitempty"`
}
type RunStatus struct {
	ID        string    `json:"id"`
	TaskID    string    `json:"task_id"`
	Status    string    `json:"status"`
	Progress  string    `json:"progress"`
	CreatedAt time.Time `json:"created_at"`
}
type RunClaim struct {
	ID           string    `json:"id"`
	TaskID       string    `json:"task_id"`
	Instructions string    `json:"instructions"`
	Token        string    `gorm:"-" json:"token"`
	ExpiresAt    time.Time `json:"expires_at"`
}

// Run records may contain matter instructions, progress and credential hashes.
func (r *Repository) runDB(ctx context.Context) *gorm.DB {
	return database.Session(ctx, r.db).Session(&gorm.Session{Logger: logger.Discard})
}

func (r *Repository) runAudit(ctx context.Context, s Scope, targetType, id, action string) error {
	return tenant.NewGORMRepository(database.Session(ctx, r.db)).CreateTenantAuditEvent(ctx, &tenant.TenantAuditEvent{
		ID: uuid.NewString(), TenantID: s.Tenant, ActorUserID: s.Actor, TargetType: targetType, TargetID: id, Action: action,
	})
}

func (r *Repository) lockAgentMember(ctx context.Context, s Scope, agent string, requireRunning bool) error {
	q := database.Session(ctx, r.db).Table("public.tenant_users AS m").Select("m.user_id").
		Joins("JOIN public.tenants t ON t.id=m.tenant_id").
		Joins("JOIN public.users u ON u.id=m.user_id").
		Where("m.tenant_id=? AND m.user_id=? AND m.role='agent' AND m.is_active AND t.is_active AND NOT u.is_active", s.Tenant, agent)
	if s.Schema != "" {
		q = q.Where("t.schema_name=?", s.Schema)
	}
	if requireRunning {
		q = q.Where("NOT t.agents_paused")
	}
	var id string
	return q.Clauses(clause.Locking{Strength: "SHARE"}).Take(&id).Error
}

func (r *Repository) IssueRunner(ctx context.Context, s Scope, agent string) (RunnerCredential, error) {
	c := RunnerCredential{ID: uuid.NewString(), Token: auth.RunnerTokenPrefix + rand.Text()}
	err := database.InTransaction(ctx, r.db, func(ctx context.Context) error {
		if err := r.lockAgentMember(ctx, s, agent, true); err != nil {
			return err
		}
		db := r.runDB(ctx)
		if err := db.Table("public.agent_runner_credentials").Create(map[string]any{"id": c.ID, "tenant_id": s.Tenant, "agent_id": agent, "secret_hash": auth.HashRefreshToken(c.Token)}).Error; err != nil {
			return err
		}
		if err := db.Table("public.agent_runner_credentials").Select("expires_at").Where("id=?", c.ID).Take(&c.ExpiresAt).Error; err != nil {
			return err
		}
		return r.runAudit(ctx, s, "runner_credential", c.ID, "runner_credential_created")
	})
	if err != nil {
		return RunnerCredential{}, err
	}
	return c, nil
}

func (r *Repository) RunnerCredentials(ctx context.Context, s Scope, agent string) ([]RunnerCredential, error) {
	items := []RunnerCredential{}
	err := database.Session(ctx, r.db).Table("public.agent_runner_credentials").Select("id,expires_at,revoked").Where("tenant_id=? AND agent_id=?", s.Tenant, agent).Order("created_at DESC,id").Find(&items).Error
	return items, err
}

func (r *Repository) RevokeRunner(ctx context.Context, s Scope, agent, id string) error {
	return database.InTransaction(ctx, r.db, func(ctx context.Context) error {
		db := r.runDB(ctx)
		result := db.Table("public.agent_runner_credentials").Where("tenant_id=? AND agent_id=? AND id=?", s.Tenant, agent, id).Update("revoked", true)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		if err := db.Table("public.agent_runs").Where("credential_id=? AND status='claimed'", id).Updates(map[string]any{"status": runCancelled, "secret_hash": nil}).Error; err != nil {
			return err
		}
		return r.runAudit(ctx, s, "runner_credential", id, "runner_credential_revoked")
	})
}

func (r *Repository) RecentAgentRuns(ctx context.Context, s Scope, agent string) ([]RunStatus, error) {
	items := []RunStatus{}
	visible, err := r.query(ctx, s)
	if err != nil {
		return nil, err
	}
	err = database.Session(ctx, r.db).Table("public.agent_runs").Select("id,task_id,"+agentRunStatusExpr+" AS status,"+agentRunProgressExpr+" AS progress,created_at").Where("tenant_id=? AND agent_id=? AND task_id IN (?)", s.Tenant, agent, visible.Select("matter_tasks.id")).Order("created_at DESC,id").Limit(50).Find(&items).Error
	return items, err
}

// EnqueueAgentRun snapshots the route inside the assignment transaction used by column handoffs.
func (r *Repository) EnqueueAgentRun(ctx context.Context, s Scope, taskID, agentID, instructions string, route auth.AgentReviewRoute) (bool, error) {
	queued := false
	err := database.InTransaction(ctx, r.db, func(ctx context.Context) error {
		agentScope := Scope{Schema: s.Schema, Tenant: s.Tenant, Actor: agentID}
		task, err := r.lockAgentAssignment(ctx, agentScope, taskID, false, false)
		if err != nil {
			return err
		}
		if err = r.validateAgentReviewRoute(ctx, agentScope, task, &route); err != nil {
			return err
		}
		db := r.runDB(ctx)
		if err = db.Table("public.agent_runs").Where("tenant_id=? AND task_id=? AND status IN ('queued','claimed') AND (agent_id<>? OR expires_at<=now())", s.Tenant, taskID, agentID).Updates(map[string]any{
			"status":   gorm.Expr("CASE WHEN "+expiredAgentRun+" THEN 'failed' ELSE ? END", runCancelled),
			"progress": gorm.Expr("CASE WHEN " + expiredAgentRun + " THEN 'Run token expired' ELSE '' END"), "secret_hash": nil,
		}).Error; err != nil {
			return err
		}
		id := uuid.NewString()
		insert := db.Table("public.agent_runs").Clauses(clause.OnConflict{DoNothing: true}).Create(map[string]any{
			"id": id, "tenant_id": s.Tenant, "task_id": taskID, "agent_id": agentID, "instructions": instructions,
			"review_column_id": route.ReviewColumnID, "approved_column_id": route.ApprovedColumnID, "changes_column_id": route.ChangesColumnID,
		})
		if insert.Error != nil {
			return insert.Error
		}
		queued = insert.RowsAffected == 1
		if !queued {
			return nil
		}
		return r.runAudit(ctx, s, "agent_run", id, "agent_run_queued")
	})
	return queued && err == nil, err
}

func (r *Repository) runnerGrant(ctx context.Context, s Scope, cred string) error {
	if err := r.lockAgentMember(ctx, s, s.Actor, true); err != nil {
		return err
	}
	var id string
	return database.Session(ctx, r.db).Table("public.agent_runner_credentials").Select("id").Where("tenant_id=? AND agent_id=? AND id=? AND NOT revoked AND expires_at>clock_timestamp()", s.Tenant, s.Actor, cred).Clauses(clause.Locking{Strength: "SHARE"}).Take(&id).Error
}

func (r *Repository) ClaimAgentRun(ctx context.Context, s Scope, cred string) (*RunClaim, error) {
	var claim RunClaim
	err := database.InTransaction(ctx, r.db, func(ctx context.Context) error {
		if err := r.runnerGrant(ctx, s, cred); err != nil {
			return err
		}
		taskTable, err := database.QualifiedTable(s.Schema, "matter_tasks")
		if err != nil {
			return err
		}
		db := r.runDB(ctx)
		// Lock the assignment with the queue row so a concurrent move cannot disclose stale instructions.
		err = db.Table("public.agent_runs AS job").Select("job.id,job.task_id,job.instructions").
			Joins("JOIN "+taskTable+" task ON task.id=job.task_id AND task.tenant_id=job.tenant_id AND task.assignee_user_id=job.agent_id").
			Where("job.tenant_id=? AND job.agent_id=? AND job.status='queued'", s.Tenant, s.Actor).
			Order("job.created_at,job.id").Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Take(&claim).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		claim.Token = auth.RunTokenPrefix + rand.Text()
		if err = db.Table("public.agent_runs").Where("id=?", claim.ID).Updates(map[string]any{"status": "claimed", "credential_id": cred, "secret_hash": auth.HashRefreshToken(claim.Token), "claimed_at": gorm.Expr("now()"), "heartbeat_at": gorm.Expr("now()"), "expires_at": gorm.Expr("LEAST(now()+interval '24 hours', (SELECT expires_at FROM public.agent_runner_credentials WHERE id=?))", cred)}).Error; err != nil {
			return err
		}
		if err = db.Table("public.agent_runs").Select("expires_at").Where("id=?", claim.ID).Take(&claim.ExpiresAt).Error; err != nil {
			return err
		}
		return r.runAudit(ctx, s, "agent_run", claim.ID, "agent_run_claimed")
	})
	if err != nil || claim.ID == "" {
		return nil, err
	}
	return &claim, nil
}

func (r *Repository) ReportAgentRun(ctx context.Context, s Scope, cred, id, status string, progress *string) error {
	if status == "" {
		status = "claimed"
	}
	switch status {
	case "claimed", "finished", "failed", runCancelled:
	default:
		return ErrInvalid
	}
	if progress != nil && (utf8.RuneCountInString(*progress) > 2000 || strings.ContainsRune(*progress, 0)) {
		return ErrInvalid
	}
	return database.InTransaction(ctx, r.db, func(ctx context.Context) error {
		if err := r.runnerGrant(ctx, s, cred); err != nil {
			return err
		}
		db := r.runDB(ctx)
		update := map[string]any{"status": status, "heartbeat_at": gorm.Expr("now()")}
		if progress != nil {
			update["progress"] = *progress
		} else if status == "failed" {
			update["progress"] = ""
		}
		if status != "claimed" {
			update["secret_hash"] = nil
		}
		run := func() *gorm.DB {
			return db.Table("public.agent_runs").Where("tenant_id=? AND agent_id=? AND credential_id=? AND id=?", s.Tenant, s.Actor, cred, id)
		}
		result := run().Where("status='claimed' AND expires_at>clock_timestamp()").Updates(update)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			var count int64
			if status != "claimed" {
				if err := run().Where("status=?", status).Count(&count).Error; err != nil {
					return err
				}
			}
			if count == 1 {
				return nil
			}
			return ErrForbidden
		}
		return r.runAudit(ctx, s, "agent_run", id, "agent_run_"+status)
	})
}

// ValidateAPIToken resolves opaque agent secrets against current grants on every request.
// Secrets only appear in the issuance and claim responses; audit events use IDs.
func (r *Repository) ValidateAPIToken(ctx context.Context, raw string) (*auth.Claims, error) {
	var c auth.Claims
	var route auth.AgentReviewRoute
	hash := auth.HashRefreshToken(raw)
	err := database.InTransaction(ctx, r.db, func(ctx context.Context) error {
		db := r.runDB(ctx)
		var row struct{ ID, TenantID, AgentID, TaskID, ReviewColumnID, ApprovedColumnID, ChangesColumnID string }
		kind := "runner_credential"
		switch {
		case strings.HasPrefix(raw, auth.RunnerTokenPrefix):
			if err := db.Table("public.agent_runner_credentials").Select("id,tenant_id,agent_id").Where("secret_hash=? AND NOT revoked AND expires_at>clock_timestamp()", hash).Take(&row).Error; err != nil {
				return err
			}
			c.TokenKind = auth.TokenKindAgentRunner
		case strings.HasPrefix(raw, auth.RunTokenPrefix):
			err := db.Table("public.agent_runs AS r").Select("r.id,r.tenant_id,r.agent_id,r.task_id,r.review_column_id,r.approved_column_id,r.changes_column_id").
				Joins("JOIN public.agent_runner_credentials c ON c.id=r.credential_id").
				Where("r.secret_hash=? AND r.status='claimed' AND r.expires_at>clock_timestamp() AND NOT c.revoked AND c.expires_at>clock_timestamp()", hash).Take(&row).Error
			if err != nil {
				return err
			}
			c.TokenKind = auth.TokenKindAgentRun
			c.TaskID = row.TaskID
			route = auth.AgentReviewRoute{ReviewColumnID: row.ReviewColumnID, ApprovedColumnID: row.ApprovedColumnID, ChangesColumnID: row.ChangesColumnID}
			c.AgentReview = &route
			kind = "agent_run"
		default:
			return ErrForbidden
		}
		s := Scope{Tenant: row.TenantID, Actor: row.AgentID}
		if err := r.lockAgentMember(ctx, s, s.Actor, true); err != nil {
			return err
		}
		c.Role, c.TenantID, c.UserID, c.ID = auth.RoleAgent, s.Tenant, s.Actor, row.ID
		return r.runAudit(ctx, s, kind, row.ID, "agent_token_used")
	})
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *Repository) lockCurrentRun(ctx context.Context, s Scope, taskID, runID string) error {
	var id string
	err := database.Session(ctx, r.db).Table("public.agent_runs AS r").Select("r.id").
		Joins("JOIN public.agent_runner_credentials c ON c.id=r.credential_id").
		Where("r.id=? AND r.tenant_id=? AND r.agent_id=? AND r.task_id=? AND r.status='claimed' AND r.expires_at>clock_timestamp() AND NOT c.revoked AND c.expires_at>clock_timestamp()", runID, s.Tenant, s.Actor, taskID).
		Clauses(clause.Locking{Strength: "SHARE"}).Take(&id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrForbidden
	}
	return err
}
