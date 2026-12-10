package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/tasks"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
)

// calendarModuleID is the only module given DeadlineTasks (ADR-015). Widen deliberately.
const calendarModuleID = "calendar"

// calendarHost is a separate type so other modules cannot assert moduleHost to DeadlineTasks.
type calendarHost struct{ moduleHost }

var _ moduleapi.DeadlineTasks = calendarHost{}

// deadlineScope binds a call to userID. A job may act as any member of its workspace;
// a route only as the signed-in user. Matter visibility then limits what userID can reach.
func (c calendarHost) deadlineScope(ctx context.Context, userID string) (*tasks.Repository, tasks.Scope, error) {
	if uuid.Validate(userID) != nil {
		return nil, tasks.Scope{}, moduleapi.ErrInvalid
	}
	if job := c.jobTransaction(ctx); job != nil {
		// The job's handlers are bound to its transaction, so writes commit or roll back with it.
		return tasks.New(job.h.moduleDB), tasks.Scope{Schema: job.schema, Tenant: job.workspace, Actor: userID}, nil
	}
	claims, ok := auth.GetClaims(ctx)
	if !ok || claims.TenantID == "" || claims.UserID == "" {
		return nil, tasks.Scope{}, moduleapi.ErrWorkspaceRequired
	}
	if claims.UserID != userID {
		return nil, tasks.Scope{}, moduleapi.ErrForbidden
	}
	if c.h.taskRepo == nil {
		return nil, tasks.Scope{}, errors.New("tasks unavailable")
	}
	return c.h.taskRepo, tasks.Scope{Schema: c.h.getSchemaName(ctx, claims.TenantID), Tenant: claims.TenantID, Actor: userID}, nil
}

func validDate(value string) bool {
	_, err := time.Parse(time.DateOnly, value)
	return err == nil
}

func (c calendarHost) UserDeadlines(ctx context.Context, userID, from, to string, limit, offset int) (moduleapi.TaskPage, error) {
	if !validDate(from) || !validDate(to) || from > to {
		return moduleapi.TaskPage{}, moduleapi.ErrInvalid
	}
	repo, s, err := c.deadlineScope(ctx, userID)
	if err != nil {
		return moduleapi.TaskPage{}, err
	}
	page, err := repo.List(ctx, s, tasks.Filter{Assignee: userID, Incomplete: true, DueAfter: from, DueBefore: to, Limit: limit, Offset: offset})
	if err != nil {
		return moduleapi.TaskPage{}, hostErr(err)
	}
	out := moduleapi.TaskPage{Items: make([]moduleapi.Task, 0, len(page.Items)), Total: page.Total}
	for _, task := range page.Items {
		out.Items = append(out.Items, toModuleTask(task))
	}
	return out, nil
}

func (c calendarHost) SetDueDate(ctx context.Context, userID, taskID, due string) (*moduleapi.Task, error) {
	if uuid.Validate(taskID) != nil || !validDate(due) {
		return nil, moduleapi.ErrInvalid
	}
	repo, s, err := c.deadlineScope(ctx, userID)
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(due)
	task, err := repo.Patch(ctx, s, taskID, "", map[string]json.RawMessage{"due_date": raw})
	if errors.Is(err, tasks.ErrForbidden) {
		return nil, fmt.Errorf("%w: %w", moduleapi.ErrForbidden, err)
	}
	if err != nil {
		return nil, hostErr(err)
	}
	out := toModuleTask(task)
	return &out, nil
}
