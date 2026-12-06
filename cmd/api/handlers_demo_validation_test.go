//go:build integration

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/internal/demo"
	"github.com/lawyerlabs/linchpin/internal/testutil"
)

func TestDemoHandlersValidation(t *testing.T) {
	h := &Handlers{}

	req := httptest.NewRequest(http.MethodPost, "/api/demo/reset", nil)
	rr := httptest.NewRecorder()
	h.DemoReset(rr, req)
	require.Equal(t, http.StatusForbidden, rr.Code, rr.Body.String())
	assert.Contains(t, rr.Body.String(), "Demo mode is not enabled")

	t.Setenv("DEMO_MODE", "true")

	req = httptest.NewRequest(http.MethodPost, "/api/demo/reset", nil)
	rr = httptest.NewRecorder()
	h.DemoReset(rr, req)
	require.Equal(t, http.StatusForbidden, rr.Code, rr.Body.String())
	assert.Contains(t, rr.Body.String(), "Demo reset not configured")

	t.Setenv("DEMO_RESET_SECRET", "demo-secret")

	req = httptest.NewRequest(http.MethodPost, "/api/demo/reset", nil)
	req.Header.Set("X-Demo-Secret", "wrong-secret")
	rr = httptest.NewRecorder()
	h.DemoReset(rr, req)
	require.Equal(t, http.StatusUnauthorized, rr.Code, rr.Body.String())
	assert.Contains(t, rr.Body.String(), "Invalid or missing secret key")

	req = httptest.NewRequest(http.MethodPost, "/api/demo/reset?user=99", nil)
	req.Header.Set("X-Demo-Secret", "demo-secret")
	rr = httptest.NewRecorder()
	h.DemoReset(rr, req)
	require.Equal(t, http.StatusBadRequest, rr.Code, rr.Body.String())
	assert.Contains(t, rr.Body.String(), "Invalid user parameter")

	req = httptest.NewRequest(http.MethodGet, "/api/demo/status?user=1", nil)
	rr = httptest.NewRecorder()
	t.Setenv("DEMO_MODE", "false")
	h.DemoStatus(rr, req)
	require.Equal(t, http.StatusForbidden, rr.Code, rr.Body.String())
	assert.Contains(t, rr.Body.String(), "Demo mode is not enabled")

	t.Setenv("DEMO_MODE", "true")
	t.Setenv("DEMO_RESET_SECRET", "")
	req = httptest.NewRequest(http.MethodGet, "/api/demo/status?user=1", nil)
	rr = httptest.NewRecorder()
	h.DemoStatus(rr, req)
	require.Equal(t, http.StatusForbidden, rr.Code, rr.Body.String())
	assert.Contains(t, rr.Body.String(), "Demo status not configured")

	t.Setenv("DEMO_RESET_SECRET", "demo-secret")
	req = httptest.NewRequest(http.MethodGet, "/api/demo/status?user=1", nil)
	req.Header.Set("X-Demo-Secret", "wrong-secret")
	rr = httptest.NewRecorder()
	h.DemoStatus(rr, req)
	require.Equal(t, http.StatusUnauthorized, rr.Code, rr.Body.String())
	assert.Contains(t, rr.Body.String(), "Invalid or missing secret key")

	req = httptest.NewRequest(http.MethodGet, "/api/demo/status", nil)
	req.Header.Set("X-Demo-Secret", "demo-secret")
	rr = httptest.NewRecorder()
	h.DemoStatus(rr, req)
	require.Equal(t, http.StatusBadRequest, rr.Code, rr.Body.String())
	assert.Contains(t, rr.Body.String(), "User parameter is required")

	req = httptest.NewRequest(http.MethodGet, "/api/demo/status?user=99", nil)
	req.Header.Set("X-Demo-Secret", "demo-secret")
	rr = httptest.NewRecorder()
	h.DemoStatus(rr, req)
	require.Equal(t, http.StatusBadRequest, rr.Code, rr.Body.String())
	assert.Contains(t, rr.Body.String(), "Invalid user parameter")
}

func TestDemoHandlersResetAndStatus(t *testing.T) {
	pool := testutil.SetupTestDB(t)
	ctx := context.Background()
	resetService, err := demo.NewResetService(ctx, pool, demo.SeedSQLForUsers)
	require.NoError(t, err)
	statusReader, err := demo.NewStatusReader(pool)
	require.NoError(t, err)
	h := &Handlers{
		demoResetService: resetService,
		demoStatusReader: statusReader,
	}

	t.Setenv("DEMO_MODE", "true")
	t.Setenv("DEMO_RESET_SECRET", "demo-secret")

	cleanupDemoUsers := func(users ...int) {
		t.Helper()
		conn, err := pool.Acquire(ctx)
		require.NoError(t, err)
		defer conn.Release()

		_, err = conn.Exec(ctx, "SELECT pg_advisory_lock($1)", demo.ResetAdvisoryLockKey)
		require.NoError(t, err)
		defer func() {
			_, _ = conn.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", demo.ResetAdvisoryLockKey)
		}()

		for _, userNum := range users {
			schema := fmt.Sprintf("tenant_demo%d", userNum)
			_, _ = conn.Exec(ctx, fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", schema))
			_, _ = conn.Exec(ctx, "DELETE FROM tenant_users WHERE tenant_id IN (SELECT id FROM tenants WHERE slug = $1)", fmt.Sprintf("demo%d", userNum))
			_, _ = conn.Exec(ctx, "DELETE FROM tenants WHERE slug = $1", fmt.Sprintf("demo%d", userNum))
			_, _ = conn.Exec(ctx, "DELETE FROM users WHERE email = $1", fmt.Sprintf("demo%d@example.com", userNum))
		}
	}

	cleanupDemoUsers(1, 2, 3, 4)
	t.Cleanup(func() { cleanupDemoUsers(1, 2, 3, 4) })

	req := httptest.NewRequest(http.MethodPost, "/api/demo/reset", nil)
	req.Header.Set("X-Demo-Secret", "demo-secret")
	rr := httptest.NewRecorder()
	h.DemoReset(rr, req)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	assert.Contains(t, rr.Body.String(), "Demo database reset successfully")

	statusReq := httptest.NewRequest(http.MethodGet, "/api/demo/status?user=1", nil)
	statusReq.Header.Set("X-Demo-Secret", "demo-secret")
	statusRR := httptest.NewRecorder()
	h.DemoStatus(statusRR, statusReq)
	require.Equal(t, http.StatusOK, statusRR.Code, statusRR.Body.String())

	var status DemoStatusResponse
	require.NoError(t, json.NewDecoder(statusRR.Body).Decode(&status))
	assert.Equal(t, 1, status.User)
	assert.Equal(t, 7, status.Contacts.Count)
	assert.NotEmpty(t, status.Contacts.Keys)

	req = httptest.NewRequest(http.MethodPost, "/api/demo/reset?user=2", nil)
	req.Header.Set("X-Demo-Secret", "demo-secret")
	rr = httptest.NewRecorder()
	h.DemoReset(rr, req)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

	statusReq = httptest.NewRequest(http.MethodGet, "/api/demo/status?user=2", nil)
	statusReq.Header.Set("X-Demo-Secret", "demo-secret")
	statusRR = httptest.NewRecorder()
	h.DemoStatus(statusRR, statusReq)
	require.Equal(t, http.StatusOK, statusRR.Code, statusRR.Body.String())

	status = DemoStatusResponse{}
	require.NoError(t, json.NewDecoder(statusRR.Body).Decode(&status))
	assert.Equal(t, 2, status.User)
	assert.Equal(t, 7, status.Contacts.Count)

	statusReader, err = h.getDemoStatusReader()
	require.NoError(t, err)
	missingStatus, err := statusReader.ReadDemoStatus(ctx, "tenant_missing", 99)
	require.NoError(t, err)
	assert.Equal(t, 0, missingStatus.Contacts.Count)
	assert.Empty(t, missingStatus.Contacts.Keys)

	sql := demo.SeedSQLForUsers([]int{1, 3})
	assert.Contains(t, sql, "demo1@example.com")
	assert.Contains(t, sql, "demo3@example.com")
	assert.Contains(t, sql, "tenant_demo1")
	assert.Contains(t, sql, "tenant_demo3")
}
