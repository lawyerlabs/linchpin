package tasks

import (
	"context"

	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/database"
)

type Activity struct {
	Event
	TaskID        string `json:"task_id"`
	TaskTitle     string `json:"task_title"`
	BoardID       string `json:"board_id"`
	MatterID      string `json:"matter_id"`
	MatterName    string `json:"matter_name"`
	ActorName     string `json:"actor_name"`
	AssigneeKnown bool   `json:"assignee_known"`
	AssigneeID    string `json:"assignee_id"`
	AssigneeName  string `json:"assignee_name"`
	Mine          bool   `json:"mine"`
	Status        string `json:"status"`
	Completed     bool   `json:"completed"`
}

// Read the latest recorded assignment and column at or before each event.
// Missing historical snapshots remain unknown, even when the task has a current value.
func (r *Repository) Activity(ctx context.Context, s Scope, matter string, before int64) ([]Activity, error) {
	db := database.Session(ctx, r.db)
	visible, err := contacts.NewGORMRepository(db).VisibleMatterIDs(ctx, s.Schema, s.Tenant, s.Actor)
	if err != nil {
		return nil, err
	}
	events, err := database.QualifiedTable(s.Schema, "matter_task_events")
	if err != nil {
		return nil, err
	}
	tasks, err := database.QualifiedTable(s.Schema, "matter_tasks")
	if err != nil {
		return nil, err
	}
	matters, err := database.QualifiedTable(s.Schema, "matters")
	if err != nil {
		return nil, err
	}
	q := db.Table(events+" AS e").Select(`e.*,t.title AS task_title,t.board_id,t.matter_id,m.name AS matter_name,actor.name AS actor_name,
	a.value IS NOT NULL AS assignee_known, a.value #>> '{}' AS assignee_id, member.name AS assignee_name,
	(a.value #>> '{}') = ? AS mine, c.value->>'name' AS status, (c.value->>'completed')::boolean AS completed`, s.Actor).
		Joins("JOIN "+tasks+" t ON t.tenant_id=e.tenant_id AND t.id=e.task_id").
		Joins("JOIN "+matters+" m ON m.tenant_id=t.tenant_id AND m.id=t.matter_id").
		Joins("LEFT JOIN public.users actor ON actor.id=e.actor_user_id").
		Joins("LEFT JOIN LATERAL (SELECT CASE WHEN field='creation' THEN new_value->'assignee_user_id' ELSE new_value END AS value FROM "+events+" WHERE tenant_id=e.tenant_id AND task_id=e.task_id AND id<=e.id AND field IN ('creation','assignee') ORDER BY id DESC LIMIT 1) a ON true").
		Joins("LEFT JOIN public.users member ON member.id::text=(a.value #>> '{}')").
		Joins("LEFT JOIN LATERAL (SELECT CASE WHEN field='creation' THEN new_value->'column' ELSE new_value END AS value FROM "+events+" WHERE tenant_id=e.tenant_id AND task_id=e.task_id AND id<=e.id AND field IN ('creation','column') ORDER BY id DESC LIMIT 1) c ON true").
		Where("e.tenant_id=? AND t.matter_id IN (?)", s.Tenant, visible)
	if matter != "" {
		q = q.Where("t.matter_id=?", matter)
	}
	if before > 0 {
		q = q.Where("e.id < ?", before)
	}
	rows := []Activity{}
	err = q.Order("e.id DESC").Limit(200).Scan(&rows).Error
	return rows, err
}
