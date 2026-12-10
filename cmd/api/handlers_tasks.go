package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/contacts"
	"github.com/lawyerlabs/linchpin/internal/tasks"
	"gorm.io/gorm"
)

func registerTaskRoutes(r chi.Router, h *Handlers) {
	r.Get("/tasks", h.taskEndpoint(h.listTasks))
	r.Get("/matter-activity", h.taskEndpoint(h.matterActivity))
	r.Get("/deadlines", h.taskEndpoint(h.listTasks))
	r.Get("/matters/{matterID}/tasks", h.taskEndpoint(h.listTasks))
	r.Post("/matters/{matterID}/tasks", h.taskEndpoint(h.createTask))
	for _, base := range []string{"/tasks/{taskID}", "/matters/{matterID}/tasks/{taskID}"} {
		r.Get(base, h.taskEndpoint(h.getTask))
		r.Patch(base, h.taskEndpoint(h.patchTask))
	}
	r.Get("/tasks/{taskID}/review", h.taskEndpoint(h.getReview))
	r.Post("/tasks/{taskID}/drafts", h.taskEndpoint(h.submitDraft))
	r.Post("/tasks/{taskID}/review", h.taskEndpoint(h.decideReview))
	r.Put("/tasks/{taskID}/pin", h.taskEndpoint(h.taskPin))
	r.Delete("/tasks/{taskID}/pin", h.taskEndpoint(h.taskPin))
	r.Get("/tasks/{taskID}/history", h.taskEndpoint(h.taskHistory))
	r.Get("/task-boards", h.taskEndpoint(h.listBoards))
	r.Post("/task-boards", h.taskEndpoint(h.boards))
	r.Put("/task-boards/{boardID}", h.taskEndpoint(h.boards))
	r.Get("/task-boards/{boardID}/columns", h.taskEndpoint(h.listColumns))
	r.Post("/task-boards/{boardID}/columns", h.taskEndpoint(h.columns))
	r.Put("/task-boards/{boardID}/columns/{columnID}", h.taskEndpoint(h.columns))
	r.Delete("/task-boards/{boardID}/columns/{columnID}", h.taskEndpoint(h.deleteColumn))
	r.Get("/task-boards/{boardID}/templates", h.taskEndpoint(h.listTemplates))
	r.Post("/task-boards/{boardID}/templates", h.taskEndpoint(h.templates))
	r.Put("/task-boards/{boardID}/templates/{templateID}", h.taskEndpoint(h.templates))
	r.Post("/matters/{matterID}/task-templates/{templateID}/apply", h.taskEndpoint(h.applyTemplate))
	r.Get("/starter-templates", h.taskEndpoint(h.listStarters))
	r.Post("/starter-templates/{key}/install", h.taskEndpoint(h.installStarter))
	r.Post("/sample-matter", h.taskEndpoint(h.createSampleMatter))
}

var errPinSession = errors.New("sign in with a personal session to pin tasks")

var errReviewSession = errors.New("sign in with a personal session to review drafts")

type taskHandler func(context.Context, tasks.Scope, *http.Request) (any, error)

func (h *Handlers) taskEndpoint(fn taskHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, ok := auth.GetClaims(r.Context())
		if !ok {
			respondError(w, 401, "Authentication required")
			return
		}
		t := h.tenantContextFromRequest(r)
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/drafts") {
			// Allow escaped JSON for the draft and its source references.
			r.Body = http.MaxBytesReader(w, r.Body, 13<<20)
		}
		result, err := fn(r.Context(), tasks.Scope{Schema: t.schemaName, Tenant: t.tenantID, Actor: c.UserID}, r)
		if err != nil {
			var p *pgconn.PgError
			switch {
			case errors.Is(err, errPinSession):
				respondError(w, 403, "Sign in with a personal session to pin tasks")
			case errors.Is(err, errReviewSession):
				respondError(w, 403, "Sign in with a personal session to review drafts")
			case errors.Is(err, tasks.ErrForbidden):
				respondError(w, 403, "Insufficient permissions")
			case errors.Is(err, contacts.ErrMatterNotFound), errors.Is(err, gorm.ErrRecordNotFound):
				respondError(w, 404, "Record not found")
			case errors.Is(err, tasks.ErrStepTaskRequired):
				respondError(w, 409, "Draft review requires an individual step task")
			case errors.Is(err, tasks.ErrReviewConflict):
				respondError(w, 409, "Draft version or task transition is no longer available")
			case errors.Is(err, tasks.ErrStarterInstalled):
				respondError(w, 409, "A board with this starter's name already exists")
			case errors.Is(err, contacts.ErrSampleExists):
				respondError(w, 409, "This firm already has a sample matter")
			case errors.Is(err, tasks.ErrInvalid):
				respondError(w, 400, "Invalid task request")
			case errors.As(err, &p):
				switch p.Code {
				case "23505":
					if p.ConstraintName == "matter_tasks_whole_matter_unique" {
						respondError(w, 409, "This matter already has a whole-matter task on this board")
					} else {
						respondError(w, 409, "Record already exists")
					}
				case "23503":
					respondError(w, 409, "Record is unavailable or in use")
				case "23514", "22007", "22008", "22P02", "23502":
					respondError(w, 400, "Invalid task request")
				default:
					respondError(w, 500, "Task operation failed")
				}
			default:
				respondError(w, 500, "Task operation failed")
			}
			return
		}
		if r.Method == http.MethodDelete {
			w.WriteHeader(204)
			return
		}
		status := 200
		if r.Method == http.MethodPost && !strings.HasSuffix(r.URL.Path, "/review") {
			status = 201
		}
		if state, ok := result.(tasks.Review); ok && c.TokenKind != auth.TokenKindAccessToken {
			state.CanReview = false
			result = state
		}
		respondJSON(w, status, result)
	}
}
func taskBody(r *http.Request, out any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil {
		return tasks.ErrInvalid
	}
	if d.Decode(new(any)) != io.EOF {
		return tasks.ErrInvalid
	}
	return nil
}

// @Summary List task activity for visible matters, newest first
// @Tags Tasks
// @Security BearerAuth
// @Produce json
// @Param tenantID path string true "Tenant ID"
// @Param matter_id query string false "Restrict to one matter"
// @Param before query int false "Return up to 200 events with IDs below this cursor"
// @Success 200 {array} tasks.Activity
// @Router /tenants/{tenantID}/matter-activity [get]
func (h *Handlers) matterActivity(ctx context.Context, s tasks.Scope, r *http.Request) (any, error) {
	q := r.URL.Query()
	var before int64
	if q.Has("before") {
		var err error
		before, err = strconv.ParseInt(q.Get("before"), 10, 64)
		if err != nil || before <= 0 {
			return nil, tasks.ErrInvalid
		}
	}
	return h.taskRepo.Activity(ctx, s, q.Get("matter_id"), before)
}

// @Summary List accessible tasks and personal deadlines
// @Tags Tasks
// @Security BearerAuth
// @Produce json
// @Param tenantID path string true "Tenant ID"
// @Param matterID path string true "matterID"
// @Param board_id query string false "board_id"
// @Param column_id query string false "column_id"
// @Param matter_id query string false "matter_id"
// @Param assignee query string false "assignee"
// @Param due_before query string false "due_before"
// @Param due_after query string false "due_after"
// @Param whole_matter query bool false "Only tasks representing the whole matter"
// @Param pending_review query bool false "Only tasks with an undecided current draft"
// @Param incomplete query bool false "Only tasks outside completed columns"
// @Param needs_my_review query bool false "Only pending reviews this user may decide"
// @Param period query string false "period"
// @Param limit query int false "limit"
// @Param offset query int false "offset"
// @Success 200 {object} tasks.Page
// @Failure 400,403,404,409 {object} object{error=string}
// @Router /tenants/{tenantID}/tasks [get]
// @Router /tenants/{tenantID}/matters/{matterID}/tasks [get]
// @Router /tenants/{tenantID}/deadlines [get]
func (h *Handlers) listTasks(ctx context.Context, s tasks.Scope, r *http.Request) (any, error) {
	q := r.URL.Query()
	f := tasks.Filter{MatterID: q.Get("matter_id"), BoardID: q.Get("board_id"), ColumnID: q.Get("column_id"), Assignee: q.Get("assignee"), DueBefore: q.Get("due_before"), DueAfter: q.Get("due_after")}
	if matter := chi.URLParam(r, "matterID"); matter != "" {
		if f.MatterID != "" && f.MatterID != matter {
			return nil, gorm.ErrRecordNotFound
		}
		f.MatterID = matter
	}
	for _, v := range []string{f.DueBefore, f.DueAfter} {
		if v != "" {
			if _, err := time.Parse(time.DateOnly, v); err != nil {
				return nil, tasks.ErrInvalid
			}
		}
	}
	for key, target := range map[string]*bool{"whole_matter": &f.WholeMatter, "incomplete": &f.Incomplete, "pending_review": &f.PendingReview, "needs_my_review": &f.NeedsMyReview} {
		if q.Has(key) {
			value, err := strconv.ParseBool(q.Get(key))
			if err != nil {
				return nil, tasks.ErrInvalid
			}
			*target = value
		}
	}
	if f.NeedsMyReview && !personalReviewSession(ctx) {
		return nil, errReviewSession
	}
	for key, target := range map[string]*int{"limit": &f.Limit, "offset": &f.Offset} {
		if q.Has(key) {
			v, err := strconv.Atoi(q.Get(key))
			if err != nil {
				return nil, tasks.ErrInvalid
			}
			*target = v
		}
	}
	if strings.HasSuffix(r.URL.Path, "/deadlines") {
		tenantRecord, err := h.tenantService.GetTenant(ctx, s.Tenant)
		if err != nil {
			return nil, err
		}
		zone, err := time.LoadLocation(tenantRecord.Settings.Timezone)
		if err != nil {
			return nil, err
		}
		today := time.Now().In(zone)
		f.Assignee = s.Actor
		f.Incomplete = true
		switch q.Get("period") {
		case "overdue":
			cutoff := today.AddDate(0, 0, -1).Format(time.DateOnly)
			if f.DueBefore == "" || f.DueBefore > cutoff {
				f.DueBefore = cutoff
			}
		case "", "upcoming":
			start := today.Format(time.DateOnly)
			if f.DueAfter < start {
				f.DueAfter = start
			}
		default:
			return nil, tasks.ErrInvalid
		}
	}
	return h.taskRepo.List(ctx, s, f)
}

// @Summary Set or remove the signed-in user's task pin
// @Tags Tasks
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param taskID path string true "Task ID"
// @Success 200 {object} object{pinned=boolean}
// @Success 204
// @Router /tenants/{tenantID}/tasks/{taskID}/pin [put]
// @Router /tenants/{tenantID}/tasks/{taskID}/pin [delete]
func (h *Handlers) taskPin(ctx context.Context, s tasks.Scope, r *http.Request) (any, error) {
	if !personalReviewSession(ctx) {
		return nil, errPinSession
	}
	pinned := r.Method == http.MethodPut
	return map[string]bool{"pinned": pinned}, h.taskRepo.SetPin(ctx, s, chi.URLParam(r, "taskID"), pinned)
}

// @Summary Read a task
// @Tags Tasks
// @Security BearerAuth
// @Produce json
// @Param tenantID path string true "Tenant ID"
// @Param matterID path string true "matterID"
// @Param taskID path string true "taskID"
// @Success 200 {object} tasks.Task
// @Failure 400,403,404,409 {object} object{error=string}
// @Router /tenants/{tenantID}/tasks/{taskID} [get]
// @Router /tenants/{tenantID}/matters/{matterID}/tasks/{taskID} [get]
func (h *Handlers) getTask(ctx context.Context, s tasks.Scope, r *http.Request) (any, error) {
	return h.taskRepo.Get(ctx, s, chi.URLParam(r, "taskID"), chi.URLParam(r, "matterID"))
}

// @Summary Update task fields
// @Tags Tasks
// @Security BearerAuth
// @Produce json
// @Param tenantID path string true "Tenant ID"
// @Param matterID path string true "matterID"
// @Param taskID path string true "taskID"
// @Accept json
// @Param request body object true "Fields documented in docs/API.md"
// @Success 200 {object} tasks.Task
// @Failure 400,403,404,409 {object} object{error=string}
// @Router /tenants/{tenantID}/tasks/{taskID} [patch]
// @Router /tenants/{tenantID}/matters/{matterID}/tasks/{taskID} [patch]
func (h *Handlers) patchTask(ctx context.Context, s tasks.Scope, r *http.Request) (any, error) {
	var fields map[string]json.RawMessage
	if err := taskBody(r, &fields); err != nil || len(fields) == 0 {
		return nil, tasks.ErrInvalid
	}
	return h.taskRepo.Patch(ctx, s, chi.URLParam(r, "taskID"), chi.URLParam(r, "matterID"), fields)
}

// @Summary Create a task for a matter
// @Tags Tasks
// @Security BearerAuth
// @Produce json
// @Param tenantID path string true "Tenant ID"
// @Param matterID path string true "matterID"
// @Accept json
// @Param request body object true "Fields documented in docs/API.md"
// @Success 201 {object} tasks.Task
// @Failure 400,403,404,409 {object} object{error=string}
// @Router /tenants/{tenantID}/matters/{matterID}/tasks [post]
func (h *Handlers) createTask(ctx context.Context, s tasks.Scope, r *http.Request) (any, error) {
	var input struct {
		WholeMatter bool    `json:"whole_matter"`
		BoardID     string  `json:"board_id"`
		ColumnID    string  `json:"column_id"`
		Title       string  `json:"title"`
		Description string  `json:"description"`
		Assignee    *string `json:"assignee_user_id"`
		Due         *string `json:"due_date"`
	}
	if err := taskBody(r, &input); err != nil {
		return nil, err
	}
	return h.taskRepo.Create(ctx, s, tasks.Task{WholeMatter: input.WholeMatter, MatterID: chi.URLParam(r, "matterID"), BoardID: input.BoardID, ColumnID: input.ColumnID, Title: input.Title, Description: input.Description, AssigneeUserID: input.Assignee, DueDate: input.Due})
}

// @Summary Save a workflow board
// @Tags Tasks
// @Security BearerAuth
// @Produce json
// @Param tenantID path string true "Tenant ID"
// @Param boardID path string true "boardID"
// @Accept json
// @Param request body object true "Fields documented in docs/API.md"
// @Success 201 {object} tasks.Board
// @Success 200 {object} tasks.Board
// @Failure 400,403,404,409 {object} object{error=string}
// @Router /tenants/{tenantID}/task-boards [post]
// @Router /tenants/{tenantID}/task-boards/{boardID} [put]
func (h *Handlers) boards(ctx context.Context, s tasks.Scope, r *http.Request) (any, error) {

	var body struct {
		Name string `json:"name"`
	}
	if err := taskBody(r, &body); err != nil {
		return nil, err
	}
	return h.taskRepo.SaveBoard(ctx, s, chi.URLParam(r, "boardID"), body.Name)
}

// @Summary Save a workflow column
// @Tags Tasks
// @Security BearerAuth
// @Produce json
// @Param tenantID path string true "Tenant ID"
// @Param boardID path string true "boardID"
// @Param columnID path string true "columnID"
// @Accept json
// @Param request body object true "Fields documented in docs/API.md"
// @Success 201 {object} tasks.Column
// @Success 200 {object} tasks.Column
// @Failure 400,403,404,409 {object} object{error=string}
// @Router /tenants/{tenantID}/task-boards/{boardID}/columns [post]
// @Router /tenants/{tenantID}/task-boards/{boardID}/columns/{columnID} [put]
func (h *Handlers) columns(ctx context.Context, s tasks.Scope, r *http.Request) (any, error) {
	board, id := chi.URLParam(r, "boardID"), chi.URLParam(r, "columnID")

	var c tasks.Column
	if err := taskBody(r, &c); err != nil {
		return nil, err
	}
	if c.ID != "" || c.BoardID != "" || c.TenantID != "" {
		return nil, tasks.ErrInvalid
	}
	c.BoardID, c.ID = board, id
	return h.taskRepo.SaveColumn(ctx, s, c)
}

// @Summary Save a reusable task template
// @Tags Tasks
// @Security BearerAuth
// @Produce json
// @Param tenantID path string true "Tenant ID"
// @Param boardID path string true "boardID"
// @Param templateID path string true "templateID"
// @Accept json
// @Param request body object true "Fields documented in docs/API.md"
// @Success 201 {object} tasks.Template
// @Success 200 {object} tasks.Template
// @Failure 400,403,404,409 {object} object{error=string}
// @Router /tenants/{tenantID}/task-boards/{boardID}/templates [post]
// @Router /tenants/{tenantID}/task-boards/{boardID}/templates/{templateID} [put]
func (h *Handlers) templates(ctx context.Context, s tasks.Scope, r *http.Request) (any, error) {
	board := chi.URLParam(r, "boardID")

	var v tasks.Template
	if err := taskBody(r, &v); err != nil {
		return nil, err
	}
	if v.ID != "" || v.BoardID != "" || v.TenantID != "" {
		return nil, tasks.ErrInvalid
	}
	v.ID, v.BoardID = chi.URLParam(r, "templateID"), board
	return h.taskRepo.SaveTemplate(ctx, s, v)
}

// @Summary Create tasks from a template
// @Tags Tasks
// @Security BearerAuth
// @Produce json
// @Param tenantID path string true "Tenant ID"
// @Param matterID path string true "matterID"
// @Param templateID path string true "templateID"
// @Success 201 {array} tasks.Task
// @Failure 400,403,404,409 {object} object{error=string}
// @Router /tenants/{tenantID}/matters/{matterID}/task-templates/{templateID}/apply [post]
func (h *Handlers) applyTemplate(ctx context.Context, s tasks.Scope, r *http.Request) (any, error) {
	return h.taskRepo.ApplyTemplate(ctx, s, chi.URLParam(r, "templateID"), chi.URLParam(r, "matterID"))
}

// @Summary List starter templates
// @Description Shipped boards with stages and tasks. Unreviewed starters have reviewed=false and should be shown as drafts.
// @Tags Tasks
// @Security BearerAuth
// @Produce json
// @Param tenantID path string true "Tenant ID"
// @Success 200 {array} tasks.Starter
// @Router /tenants/{tenantID}/starter-templates [get]
func (h *Handlers) listStarters(context.Context, tasks.Scope, *http.Request) (any, error) {
	return tasks.Starters(), nil
}

// @Summary Install a starter template
// @Description Creates the starter's board, stage columns and task template in one transaction. Owners and admins only.
// @Tags Tasks
// @Security BearerAuth
// @Produce json
// @Param tenantID path string true "Tenant ID"
// @Param key path string true "Starter key"
// @Success 201 {object} tasks.StarterInstall
// @Failure 403,404,409 {object} object{error=string}
// @Router /tenants/{tenantID}/starter-templates/{key}/install [post]
func (h *Handlers) installStarter(ctx context.Context, s tasks.Scope, r *http.Request) (any, error) {
	return h.taskRepo.InstallStarter(ctx, s, chi.URLParam(r, "key"))
}

// @Summary Create the sample matter
// @Description Creates a placeholder client and matter tagged "sample", optionally applying a task template to the matter, in one transaction. The matter takes the firm's primary practice area. One per firm; owners and admins only.
// @Tags Tasks
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param tenantID path string true "Tenant ID"
// @Param request body object{template_id=string} false "Task template to apply"
// @Success 201 {object} tasks.SampleMatter
// @Failure 400,403,404,409 {object} object{error=string}
// @Router /tenants/{tenantID}/sample-matter [post]
func (h *Handlers) createSampleMatter(ctx context.Context, s tasks.Scope, r *http.Request) (any, error) {
	var req struct {
		TemplateID string `json:"template_id"`
	}
	if r.ContentLength != 0 {
		if err := taskBody(r, &req); err != nil {
			return nil, err
		}
	}
	if req.TemplateID != "" {
		if _, err := uuid.Parse(req.TemplateID); err != nil {
			return nil, tasks.ErrInvalid
		}
	}
	return h.taskRepo.CreateSample(ctx, s, req.TemplateID)
}

// @Summary Read task change history
// @Tags Tasks
// @Security BearerAuth
// @Produce json
// @Param tenantID path string true "Tenant ID"
// @Param taskID path string true "taskID"
// @Success 200 {array} tasks.Event
// @Failure 400,403,404,409 {object} object{error=string}
// @Router /tenants/{tenantID}/tasks/{taskID}/history [get]
func (h *Handlers) taskHistory(ctx context.Context, s tasks.Scope, r *http.Request) (any, error) {
	return h.taskRepo.History(ctx, s, chi.URLParam(r, "taskID"))
}

// @Summary List workflow boards
// @Tags Tasks
// @Security BearerAuth
// @Produce json
// @Param tenantID path string true "Tenant ID"
// @Success 200 {array} tasks.Board
// @Failure 400,403,404,409 {object} object{error=string}
// @Router /tenants/{tenantID}/task-boards [get]
func (h *Handlers) listBoards(ctx context.Context, s tasks.Scope, r *http.Request) (any, error) {
	return h.taskRepo.Boards(ctx, s)
}

// @Summary List workflow columns
// @Tags Tasks
// @Security BearerAuth
// @Produce json
// @Param tenantID path string true "Tenant ID"
// @Param boardID path string true "boardID"
// @Success 200 {array} tasks.Column
// @Failure 400,403,404,409 {object} object{error=string}
// @Router /tenants/{tenantID}/task-boards/{boardID}/columns [get]
func (h *Handlers) listColumns(ctx context.Context, s tasks.Scope, r *http.Request) (any, error) {
	return h.taskRepo.Columns(ctx, s, chi.URLParam(r, "boardID"))
}

// @Summary List workflow templates and their ordered items
// @Tags Tasks
// @Security BearerAuth
// @Produce json
// @Param tenantID path string true "Tenant ID"
// @Param boardID path string true "boardID"
// @Success 200 {array} tasks.Template
// @Failure 400,403,404,409 {object} object{error=string}
// @Router /tenants/{tenantID}/task-boards/{boardID}/templates [get]
func (h *Handlers) listTemplates(ctx context.Context, s tasks.Scope, r *http.Request) (any, error) {
	return h.taskRepo.Templates(ctx, s, chi.URLParam(r, "boardID"))
}

// @Summary Delete an unused column
// @Tags Tasks
// @Security BearerAuth
// @Produce json
// @Param tenantID path string true "Tenant ID"
// @Param boardID path string true "boardID"
// @Param columnID path string true "columnID"
// @Success 204
// @Failure 400,403,404,409 {object} object{error=string}
// @Router /tenants/{tenantID}/task-boards/{boardID}/columns/{columnID} [delete]
func (h *Handlers) deleteColumn(ctx context.Context, s tasks.Scope, r *http.Request) (any, error) {
	return nil, h.taskRepo.DeleteColumn(ctx, s, chi.URLParam(r, "boardID"), chi.URLParam(r, "columnID"))
}

// @Summary Read exact task draft versions and review history
// @Tags Tasks
// @Security BearerAuth
// @Produce json
// @Param tenantID path string true "Tenant ID"
// @Param taskID path string true "Task ID"
// @Success 200 {object} tasks.Review
// @Failure 400,403,404,409 {object} object{error=string}
// @Router /tenants/{tenantID}/tasks/{taskID}/review [get]
func (h *Handlers) getReview(ctx context.Context, s tasks.Scope, r *http.Request) (any, error) {
	return h.taskRepo.Review(ctx, s, chi.URLParam(r, "taskID"))
}

// @Summary Submit a version for review
// @Tags Tasks
// @Security BearerAuth
// @Produce json
// @Param tenantID path string true "Tenant ID"
// @Param taskID path string true "Task ID"
// @Accept json
// @Param request body tasks.DraftSubmission true "Request"
// @Success 201 {object} tasks.Review
// @Failure 400,403,404,409 {object} object{error=string}
// @Router /tenants/{tenantID}/tasks/{taskID}/drafts [post]
func (h *Handlers) submitDraft(ctx context.Context, s tasks.Scope, r *http.Request) (any, error) {
	var input tasks.DraftSubmission
	if err := taskBody(r, &input); err != nil {
		return nil, err
	}
	return h.taskRepo.SubmitDraft(ctx, s, chi.URLParam(r, "taskID"), input)
}

// @Summary Decide the displayed draft version
// @Tags Tasks
// @Security BearerAuth
// @Produce json
// @Param tenantID path string true "Tenant ID"
// @Param taskID path string true "Task ID"
// @Accept json
// @Param request body tasks.ReviewInput true "Request"
// @Success 200 {object} tasks.Review
// @Failure 400,403,404,409 {object} object{error=string}
// @Router /tenants/{tenantID}/tasks/{taskID}/review [post]
func (h *Handlers) decideReview(ctx context.Context, s tasks.Scope, r *http.Request) (any, error) {
	if !personalReviewSession(ctx) {
		return nil, errReviewSession
	}
	var input tasks.ReviewInput
	if err := taskBody(r, &input); err != nil {
		return nil, err
	}
	return h.taskRepo.DecideReview(ctx, s, chi.URLParam(r, "taskID"), input)
}

func personalReviewSession(ctx context.Context) bool {
	claims, ok := auth.GetClaims(ctx)
	return ok && claims.TokenKind == auth.TokenKindAccessToken
}
