//go:build ee && integration

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/lawyerlabs/linchpin/ee/finance"
	"github.com/lawyerlabs/linchpin/internal/database"
	"github.com/lawyerlabs/linchpin/internal/modules"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/lawyerlabs/linchpin/internal/testutil"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"github.com/stretchr/testify/require"
)

func TestFinanceScheduledJobs(t *testing.T) {
	env := financeFixture(t, "owner")
	mod := finance.Module()
	require.Len(t, mod.Jobs, 1)
	job := mod.Jobs[0]
	original := job.Run
	job.Run = func(ctx context.Context, s moduleapi.Services, run moduleapi.JobRun) error {
		err := original(ctx, s, run)
		if err != nil {
			t.Logf("job fixture error: %v", err)
		}
		return err
	}

	installed := map[string]moduleapi.Module{finance.ID: mod}
	migrate := func(ctx context.Context, tx pgx.Tx, schema string) error {
		return database.MigrateTenantSchema(ctx, tx, schema, installed)
	}
	require.NoError(t, pgx.BeginFunc(t.Context(), env.pool, func(tx pgx.Tx) error {
		return migrate(t.Context(), tx, env.tenant.SchemaName)
	}))

	addFirm := func() *financeEnv {
		t.Helper()
		copied := *env
		copied.tenant = testutil.CreateTestTenant(t, env.pool, migrate)
		t.Cleanup(func() {
			_, err := env.pool.Exec(context.Background(), "DELETE FROM public.tenant_modules WHERE tenant_id=$1", copied.tenant.ID)
			if err != nil {
				t.Error(err)
			}
		})
		return &copied
	}
	failed, inactive, disabled, expired, unlicensed, invalid := addFirm(), addFirm(), addFirm(), addFirm(), addFirm(), addFirm()
	for _, firm := range []*financeEnv{env, failed, inactive, disabled} {
		firm.setReceipt(t, firm != disabled, firm.receipt(t, firm.grant(time.Now().Unix()+300, true)))
	}
	expired.setReceipt(t, true, expired.receipt(t, expired.grant(time.Now().Unix()-1, true)))
	invalid.setReceipt(t, true, "invalid receipt")
	require.NoError(t, env.db.Exec("UPDATE public.tenants SET is_active = false WHERE id = ?", inactive.tenant.ID).Error)
	require.NoError(t, env.db.Exec(`UPDATE public.tenants SET settings = '{"timezone":"America/Toronto"}' WHERE id = ?`, env.tenant.ID).Error)

	template := make(map[*financeEnv]string)
	for _, firm := range []*financeEnv{env, failed, inactive, disabled, expired, unlicensed, invalid} {
		id, contact := uuid.NewString(), uuid.NewString()
		template[firm] = id
		schema := firm.tenant.SchemaName
		require.NoError(t, env.db.Exec(fmt.Sprintf("INSERT INTO %s.contacts (id, tenant_id, name, contact_type) VALUES (?,?,'Client','CUSTOMER')", schema), contact, firm.tenant.ID).Error)
		require.NoError(t, env.db.Exec(fmt.Sprintf(`INSERT INTO %s.recurring_invoices
   (id, tenant_id, name, contact_id, frequency, start_date, next_generation_date, created_by)
   VALUES (?,?,'Monthly',?,'MONTHLY','2025-01-01','2025-01-01',?)`, schema), id, firm.tenant.ID, contact, env.user).Error)
		require.NoError(t, env.db.Exec(fmt.Sprintf(`INSERT INTO %s.recurring_invoice_lines
   (recurring_invoice_id, line_number, description, quantity, unit_price, tax_code_id)
   SELECT ?,1,'Services',1,100,id FROM %[1]s.tax_codes WHERE code = 'HST13'`, schema), id).Error)
	}

	schema := env.tenant.SchemaName
	var contact string
	require.NoError(t, env.db.Raw("SELECT contact_id FROM "+schema+".recurring_invoices WHERE id = ?", template[env]).Scan(&contact).Error)
	matter := uuid.NewString()
	require.NoError(t, env.db.Exec("INSERT INTO "+schema+".matters (id, tenant_id, contact_id, name, restricted) VALUES (?,?,?,'Private',TRUE)", matter, env.tenant.ID, contact).Error)
	viewer := testutil.CreateTestUser(t, env.pool, uuid.NewString()+"@example.invalid")
	testutil.AddUserToTenant(t, env.pool, env.tenant.ID, viewer, "accountant")
	viewerClaims := createTestClaims(viewer, "", env.tenant.ID, "accountant")
	viewerCtx := contextWithClaims(t.Context(), viewerClaims)
	router := chi.NewRouter()
	for _, route := range mod.Routes {
		router.Method(route.Method, route.Path, route.Handler(env.host))
	}
	request := func(ctx *http.Request) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, ctx)
		return recorder
	}
	createTemplate := func(hidden bool, label string) string {
		t.Helper()
		payload := fmt.Sprintf(`{"name":%q,"matter_id":%q,"contact_id":%q,"frequency":"MONTHLY","start_date":"2025-01-01","lines":[{"description":"Services","unit_price":"100","tax_code":"HST13"}]}`, label, matter, contact)
		ctx := env.ctx(t)
		if hidden {
			ctx = viewerCtx
		}
		rec := request(httptest.NewRequestWithContext(ctx, "POST", "/recurring-invoices", strings.NewReader(payload)))
		if hidden {
			require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
			return ""
		}
		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
		var doc struct{ ID string }
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &doc))
		return doc.ID
	}
	createTemplate(true, "Forbidden")
	approved := createTemplate(false, "Approved")
	old := createTemplate(false, "Imported")
	held := createTemplate(false, "Held")
	paused := createTemplate(false, "Paused")
	require.NoError(t, env.db.Exec("UPDATE "+schema+".recurring_invoices SET matter_schedule_approved_by = NULL WHERE id = ?", old).Error)
	require.NoError(t, env.db.Exec("UPDATE "+schema+".recurring_invoices SET source_state = 'held' WHERE id = ?", held).Error)
	require.Equal(t, http.StatusNoContent, request(httptest.NewRequestWithContext(env.ctx(t), "POST", "/recurring-invoices/"+paused+"/pause", nil)).Code)
	require.Equal(t, http.StatusNotFound, request(httptest.NewRequestWithContext(viewerCtx, "POST", "/recurring-invoices/"+old+"/resume", nil)).Code)

	require.NoError(t, env.db.Exec("INSERT INTO "+schema+".matter_access(tenant_id,matter_id,user_id) VALUES (?,?,?)",
		env.tenant.ID, matter, viewer).Error)
	updatePath := "/recurring-invoices/" + approved
	updated := request(httptest.NewRequestWithContext(viewerCtx, "PUT", updatePath,
		strings.NewReader(`{"name":"Authorized change"}`)))
	require.Equal(t, http.StatusOK, updated.Code, updated.Body.String())
	require.Contains(t, updated.Body.String(), `"contact_name":"Client"`)
	require.NoError(t, env.db.Exec("DELETE FROM "+schema+".matter_access WHERE tenant_id=? AND matter_id=? AND user_id=?",
		env.tenant.ID, matter, viewer).Error)
	require.Equal(t, http.StatusNotFound, request(httptest.NewRequestWithContext(viewerCtx, "PUT", updatePath,
		strings.NewReader(`{"name":"Unauthorized change"}`))).Code)
	require.Equal(t, http.StatusNotFound, request(httptest.NewRequestWithContext(viewerCtx, "DELETE", updatePath, nil)).Code)

	// A failure after draft creation, when writing its template link, must roll back the entire run.
	constraint := "ALTER TABLE " + failed.tenant.SchemaName + ".invoices"
	require.NoError(t, env.db.Exec(constraint+" ADD CONSTRAINT refuse_template_link CHECK (recurring_invoice_id IS NULL)").Error)
	// 04:55 UTC is Friday 23:55 in Toronto. Two workers plus a restart on
	// the same firm day must still advance each eligible schedule only once.
	first := time.Date(2026, time.January, 17, 4, 55, 0, 0, time.UTC)
	var workers sync.WaitGroup
	for range 2 {
		workers.Go(func() { runModuleJob(t.Context(), env.host.h, finance.ID, job, first) })
	}
	workers.Wait()
	runModuleJob(t.Context(), env.host.h, finance.ID, job, first.Add(time.Minute))

	count := func(firm *financeEnv) int {
		t.Helper()
		var n int
		require.NoError(t, env.db.Raw("SELECT count(*) FROM "+firm.tenant.SchemaName+".invoices").Scan(&n).Error)
		return n
	}
	require.Equal(t, 2, count(env))
	for _, firm := range []*financeEnv{failed, inactive, disabled, expired, unlicensed, invalid} {
		require.Zero(t, count(firm))
	}
	var failedState struct {
		GeneratedCount    int
		LastScheduledDate *time.Time
	}
	require.NoError(t, env.db.Table(failed.tenant.SchemaName+".recurring_invoices").Where("id = ?", template[failed]).Take(&failedState).Error)
	require.Zero(t, failedState.GeneratedCount)
	require.Nil(t, failedState.LastScheduledDate)
	require.NoError(t, env.db.Exec(constraint+" DROP CONSTRAINT refuse_template_link").Error)

	var draft struct {
		ID, Status, CreatedBy, MatterID string
		IssueDay                        string
	}
	require.NoError(t, env.db.Raw("SELECT id,status,created_by,matter_id,issue_date::text AS issue_day FROM "+schema+".invoices WHERE recurring_invoice_id = ?", approved).Scan(&draft).Error)
	require.Equal(t, "DRAFT", draft.Status)
	require.Equal(t, "2026-01-16", draft.IssueDay)
	require.Equal(t, matter, draft.MatterID)
	require.Equal(t, http.StatusNotFound, request(httptest.NewRequestWithContext(viewerCtx, "GET", "/invoices/"+draft.ID, nil)).Code)
	listed := request(httptest.NewRequestWithContext(viewerCtx, "GET", "/invoices", nil))
	require.Equal(t, http.StatusOK, listed.Code)
	require.NotContains(t, listed.Body.String(), draft.ID)
	fromHidden := request(httptest.NewRequestWithContext(viewerCtx, "POST", "/recurring-invoices/from-invoice/"+draft.ID, strings.NewReader(`{"name":"Hidden","frequency":"MONTHLY","start_date":"2025-01-01"}`)))
	require.Equal(t, http.StatusNotFound, fromHidden.Code, fromHidden.Body.String())
	require.Equal(t, http.StatusOK, request(httptest.NewRequestWithContext(env.ctx(t), "GET", "/invoices/"+draft.ID, nil)).Code)
	var actor struct {
		Email              string
		IsActive           bool
		Name, PasswordHash string
	}
	require.NoError(t, env.db.Table("public.users").Where("id = ?", draft.CreatedBy).Take(&actor).Error)
	require.False(t, actor.IsActive)
	require.Equal(t, "Scheduled automation (finance)", actor.Name)
	require.False(t, strings.HasPrefix(actor.PasswordHash, "$2"))
	login := httptest.NewRecorder()
	h := &Handlers{tenantService: tenant.NewServiceWithRepository(tenant.NewGORMRepository(env.db))}
	h.Login(login, httptest.NewRequestWithContext(t.Context(), "POST", "/auth/login",
		strings.NewReader(fmt.Sprintf(`{"email":%q,"password":%q}`, actor.Email, actor.PasswordHash))))
	require.Equal(t, http.StatusUnauthorized, login.Code, login.Body.String())
	var audit, memberships, posted int64
	require.NoError(t, env.db.Table("public.tenant_users").Where("user_id = ?", draft.CreatedBy).Count(&memberships).Error)
	require.Zero(t, memberships)
	automationClaims := createTestClaims(draft.CreatedBy, "", env.tenant.ID, "owner")
	require.Error(t, env.noopWrite(contextWithClaims(t.Context(), automationClaims), env.host))
	require.NoError(t, env.db.Table("public.tenant_audit_events").Where("tenant_id = ? AND actor_user_id = ? AND action = 'finance.recurring-invoices.scheduled'", env.tenant.ID, draft.CreatedBy).Count(&audit).Error)
	require.EqualValues(t, 1, audit)
	require.NoError(t, env.db.Table(schema+".journal_entries").Where("tenant_id = ?", env.tenant.ID).Count(&posted).Error)
	require.Zero(t, posted)

	// Resume approves an older matter-linked schedule. A second eligible day
	// starts on Saturday local time and still advances only one overdue period.
	require.Equal(t, http.StatusNoContent, request(httptest.NewRequestWithContext(env.ctx(t), "POST", "/recurring-invoices/"+old+"/resume", nil)).Code)
	require.NoError(t, env.db.Exec("UPDATE public.tenant_users SET is_active = FALSE WHERE tenant_id = ? AND user_id = ?", env.tenant.ID, env.user).Error)
	runModuleJob(t.Context(), env.host.h, finance.ID, job, first.Add(10*time.Minute))
	require.Equal(t, 5, count(env))
	require.Equal(t, 1, count(failed))
	var otherActor, approvedBy string
	require.NoError(t, env.db.Table(failed.tenant.SchemaName+".invoices").Select("created_by").Take(&otherActor).Error)
	require.NotEqual(t, draft.CreatedBy, otherActor)
	require.NoError(t, env.db.Table(schema+".recurring_invoices").Select("matter_schedule_approved_by").Where("id = ?", old).Take(&approvedBy).Error)
	require.Equal(t, env.user, approvedBy)

	started := make(chan struct{})
	exited := make(chan struct{})
	job.Run = func(ctx context.Context, _ moduleapi.Services, _ moduleapi.JobRun) error {
		close(started)
		defer close(exited)
		<-ctx.Done()
		return ctx.Err()
	}
	mod.Jobs = []moduleapi.Job{job}
	modules.Installed[finance.ID] = mod
	stop := startModuleJobs(t.Context(), env.host.h)
	defer stop()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("scheduled worker did not start")
	}
	stop()
	select {
	case <-exited:
	default:
		t.Fatal("scheduled worker was not joined on shutdown")
	}
}
