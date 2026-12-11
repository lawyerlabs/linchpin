package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/internal/backupstatus"
	"github.com/lawyerlabs/linchpin/internal/tenant"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const backupStatusFixture = `{
  "version": 1,
  "last_attempt_at": "2026-12-04T03:00:00Z",
  "last_success_at": "2026-12-04T03:00:41Z",
  "repositories": [
    {"name": "local", "configured": true, "last_attempt_at": "2026-12-04T03:00:00Z",
     "last_success_at": "2026-12-04T03:00:41Z", "result": "ok", "error_code": "", "error": ""},
    {"name": "offsite", "configured": true, "last_attempt_at": "2026-12-04T03:00:00Z",
     "last_success_at": "2026-12-03T03:00:41Z", "result": "RESULT", "error_code": "CODE",
     "error": "s3://AKIAEXAMPLE:hunter2@bucket.example.com/linchpin unreachable from /opt/linchpin"}
  ]
}`

func backupStatusRouter(t *testing.T, statusFile string, now time.Time) (http.Handler, func(userID string) string) {
	t.Helper()
	t.Setenv("DATABASE_URL", "postgres://db")
	t.Setenv("BACKUP_STATUS_FILE", statusFile)
	tenants := newMockTenantRepository()
	tenants.addTestTenant("tenant-1", "Firm", "firm")
	tenants.tenantUsers["tenant-1"] = []tenant.TenantUser{
		{TenantID: "tenant-1", UserID: "owner", Role: tenant.RoleOwner, IsActive: true},
		{TenantID: "tenant-1", UserID: "admin", Role: tenant.RoleAdmin, IsActive: true},
		{TenantID: "tenant-1", UserID: "accountant", Role: tenant.RoleAccountant, IsActive: true},
		{TenantID: "tenant-1", UserID: "viewer", Role: tenant.RoleViewer, IsActive: true},
	}
	for _, id := range []string{"owner", "admin", "accountant", "viewer"} {
		tenants.addTestUser(id, id+"@example.test", id, "password", true)
	}
	tenants.addTestUser("operator", "operator@example.test", "Operator", "password", true).IsInstanceOperator = true
	cfg := loadConfig()
	require.Equal(t, strings.TrimSpace(statusFile), cfg.BackupStatusFile)
	tokens := auth.NewTokenService("testing", time.Minute, time.Hour)
	h := &Handlers{
		tenantService: newTestTenantService(tenants),
		backupStatus:  backupstatus.NewReader(cfg.BackupStatusFile).WithClock(func() time.Time { return now }),
	}
	token := func(userID string) string {
		signed, err := tokens.GenerateAccessToken(userID, userID+"@example.test", "tenant-1", tenant.RoleOwner)
		require.NoError(t, err)
		return signed
	}
	return setupRouter(cfg, h, tokens), token
}

func getBackupStatus(t *testing.T, router http.Handler, bearer string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/backup-status", nil)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func writeBackupStatus(t *testing.T, result, code string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "status.json")
	content := strings.NewReplacer("RESULT", result, "CODE", code).Replace(backupStatusFixture)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func TestGetBackupStatusStates(t *testing.T) {
	fresh := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name   string
		file   func(t *testing.T) string
		now    time.Time
		want   backupstatus.State
		offErr string
	}{
		{"ok", func(t *testing.T) string { return writeBackupStatus(t, "ok", "") }, fresh, backupstatus.StateOK, ""},
		{"stale after 26 hours", func(t *testing.T) string { return writeBackupStatus(t, "ok", "") }, time.Date(2026, 12, 5, 5, 0, 42, 0, time.UTC), backupstatus.StateStale, ""},
		{"offsite failing", func(t *testing.T) string { return writeBackupStatus(t, "failed", "repo_unreachable") }, fresh, backupstatus.StateFailing, "repo_unreachable"},
		{"no setting", func(t *testing.T) string { return "" }, fresh, backupstatus.StateNotConfigured, ""},
		{"missing file", func(t *testing.T) string { return filepath.Join(t.TempDir(), "status.json") }, fresh, backupstatus.StateNotConfigured, ""},
		{"unparsable file", func(t *testing.T) string {
			path := filepath.Join(t.TempDir(), "status.json")
			require.NoError(t, os.WriteFile(path, []byte("{\"version\": 1, "), 0o600))
			return path
		}, fresh, backupstatus.StateNotConfigured, ""},
		{"version mismatch", func(t *testing.T) string {
			path := writeBackupStatus(t, "ok", "")
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(path, []byte(strings.Replace(string(data), `"version": 1`, `"version": 2`, 1)), 0o600))
			return path
		}, fresh, backupstatus.StateNotConfigured, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router, token := backupStatusRouter(t, tt.file(t), tt.now)
			w := getBackupStatus(t, router, token("operator"))
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))

			var got backupstatus.Status
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
			assert.Equal(t, tt.want, got.State)
			if tt.want == backupstatus.StateNotConfigured {
				assert.Empty(t, got.Repositories)
				assert.Nil(t, got.LastSuccessAt)
				return
			}
			require.Len(t, got.Repositories, 2)
			assert.True(t, got.OffsiteConfigured)
			assert.Equal(t, tt.offErr, got.Repositories[1].ErrorCode)

			for _, leak := range []string{"hunter2", "AKIA", "s3://", "bucket", "/opt/", `"error"`} {
				assert.NotContains(t, w.Body.String(), leak)
			}
		})
	}
}

func TestGetBackupStatusAccessControl(t *testing.T) {
	router, token := backupStatusRouter(t, writeBackupStatus(t, "ok", ""), time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC))

	assert.Equal(t, http.StatusUnauthorized, getBackupStatus(t, router, "").Code)
	assert.Equal(t, http.StatusOK, getBackupStatus(t, router, token("operator")).Code)
	// Backups cover every firm, so firm owners and admins are not enough.
	for _, user := range []string{"owner", "admin", "accountant", "viewer", "stranger"} {
		w := getBackupStatus(t, router, token(user))
		assert.Equal(t, http.StatusForbidden, w.Code, user)
		assert.NotContains(t, w.Body.String(), "state", user)
	}
}

func TestGetBackupStatusWithoutReader(t *testing.T) {
	w := httptest.NewRecorder()
	(&Handlers{}).GetBackupStatus(w, httptest.NewRequest(http.MethodGet, "/admin/backup-status", nil))
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"state":"not_configured","last_success_at":null,"last_attempt_at":null,"offsite_configured":false,"repositories":[]}`, w.Body.String())
}
