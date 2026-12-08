package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/internal/apitoken"

	"github.com/lawyerlabs/linchpin/internal/auth"

	"github.com/lawyerlabs/linchpin/internal/contacts"

	"github.com/lawyerlabs/linchpin/internal/email"

	"github.com/lawyerlabs/linchpin/internal/plugin"

	"github.com/lawyerlabs/linchpin/internal/tenant"
)

func newTestCLIApp() (*cliApp, *strings.Builder, *strings.Builder) {
	stdout := &strings.Builder{}
	stderr := &strings.Builder{}
	return &cliApp{stdout: stdout, stderr: stderr}, stdout, stderr
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, fmt.Errorf("write failed")
}

func configureCLIEnv(t *testing.T) {
	t.Helper()

	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("XDG_CONFIG_HOME", tempHome)
	t.Setenv("OA_BASE_URL", "")
	t.Setenv("OA_API_TOKEN", "")
	t.Setenv("OA_TENANT_ID", "")
}

func writeTempCSV(t *testing.T, name, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func tenantPluginPayload(tenantPluginID, tenantID, pluginID, name, displayName string, enabled bool, settings map[string]any) map[string]any {
	if settings == nil {
		settings = map[string]any{}
	}
	return map[string]any{
		"id":         tenantPluginID,
		"tenant_id":  tenantID,
		"plugin_id":  pluginID,
		"is_enabled": enabled,
		"settings":   settings,
		"created_at": "2026-03-12T00:00:00Z",
		"updated_at": "2026-03-12T00:00:00Z",
		"plugin": map[string]any{
			"id":                  pluginID,
			"name":                name,
			"display_name":        displayName,
			"version":             "1.0.0",
			"repository_url":      "https://github.com/example/" + name,
			"repository_type":     "github",
			"state":               "enabled",
			"granted_permissions": []string{"email:send"},
			"manifest":            map[string]any{},
			"installed_at":        "2026-03-12T00:00:00Z",
			"updated_at":          "2026-03-12T00:00:00Z",
		},
	}
}

func cliInvitationPayload(id, email, role string) map[string]any {
	return map[string]any{
		"id":          id,
		"tenant_id":   "tenant-1",
		"tenant_name": "Alpha",
		"email":       email,
		"role":        role,
		"invited_by":  "user-1",
		"expires_at":  "2026-03-19T00:00:00Z",
		"created_at":  "2026-03-12T00:00:00Z",
	}
}

func writeTempOperatorScript(t *testing.T, dir, name string) {
	t.Helper()

	path := filepath.Join(dir, name)
	content := "#!/usr/bin/env bash\nprintf '%s %s\\n' \"$(basename \"$0\")\" \"$*\"\n"
	require.NoError(t, os.WriteFile(path, []byte(content), 0o700))
}

func TestCLIAppRunHelpAndUnknownCommand(t *testing.T) {
	t.Parallel()

	app, stdout, _ := newTestCLIApp()

	require.NoError(t, app.run(context.Background(), nil))
	assert.Contains(t, stdout.String(), "Linchpin CLI")

	stdout.Reset()
	require.NoError(t, app.run(context.Background(), []string{"help"}))
	assert.Contains(t, stdout.String(), "Commands:")

	err := app.run(context.Background(), []string{"nope"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `unknown command "nope"`)

	for _, tc := range []struct {
		args []string
		want string
	}{
		{args: []string{"ops"}, want: "ops subcommand required"},
		{args: []string{"ops", "backup"}, want: "ops backup subcommand required"},
		{args: []string{"tenant"}, want: "tenant subcommand required"},
		{args: []string{"plugins"}, want: "plugins subcommand required"},
		{args: []string{"admin"}, want: "admin subcommand required"},
		{args: []string{"tokens"}, want: "tokens subcommand required"},
		{args: []string{"contacts"}, want: "contacts subcommand required"},
		{args: []string{"email"}, want: "email subcommand required"},
		{args: []string{"matters"}, want: "matters subcommand required"},
		{args: []string{"tasks"}, want: "tasks subcommand required"},
	} {
		require.ErrorContains(t, app.run(context.Background(), tc.args), tc.want)
	}
}

func TestCLIOperationalCommands(t *testing.T) {
	configureCLIEnv(t)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/health":
			_, _ = w.Write([]byte("OK"))
		case r.Method == http.MethodGet && r.URL.Path == "/api/demo/status":
			w.Header().Set("Content-Type", "application/json")
			require.Equal(t, "demo-secret", r.Header.Get("X-Demo-Secret"))
			assert.Equal(t, "1", r.URL.Query().Get("user"))
			_ = json.NewEncoder(w).Encode(map[string]any{
				"user":     1,
				"accounts": map[string]any{"count": 3, "keys": []string{"Cash"}},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/demo/reset":
			w.Header().Set("Content-Type", "application/json")
			require.Equal(t, "demo-secret", r.Header.Get("X-Demo-Secret"))
			assert.Equal(t, "2", r.URL.Query().Get("user"))
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "message": "reset"})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	app, stdout, _ := newTestCLIApp()

	err := app.run(context.Background(), []string{"health", "--base-url", server.URL})
	require.NoError(t, err)
	assert.Equal(t, "OK\n", stdout.String())

	stdout.Reset()
	err = app.run(context.Background(), []string{"demo", "status", "--base-url", server.URL, "--secret", "demo-secret", "--user", "1"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "\"user\": 1")

	stdout.Reset()
	err = app.run(context.Background(), []string{"demo", "reset", "--base-url", server.URL, "--secret", "demo-secret", "--user", "2"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "\"message\": \"reset\"")
}

func TestCLIHealthBranches(t *testing.T) {
	configureCLIEnv(t)

	app, _, _ := newTestCLIApp()
	err := app.run(context.Background(), []string{"health", "--bogus"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "flag provided but not defined")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		require.Equal(t, "/health", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":"health check unavailable"}`))
	}))
	defer server.Close()

	err = app.run(context.Background(), []string{"health", "--base-url", server.URL})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "health check unavailable")
}

func TestCLIDemoBranches(t *testing.T) {
	configureCLIEnv(t)

	requests := make([]string, 0)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.RequestURI()+" secret="+r.Header.Get("X-Demo-Secret"))
		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/demo/status":
			switch r.URL.Query().Get("user") {
			case "7":
				require.Equal(t, "trimmed-secret", r.Header.Get("X-Demo-Secret"))
				_ = json.NewEncoder(w).Encode(map[string]any{
					"user":     7,
					"accounts": map[string]any{"count": 33, "keys": []string{"Cash"}},
				})
			case "8":
				w.WriteHeader(http.StatusServiceUnavailable)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "demo status unavailable"})
			default:
				t.Fatalf("unexpected status user: %s", r.URL.RawQuery)
			}
		case r.Method == http.MethodPost && r.URL.Path == "/api/demo/reset":
			switch r.URL.Query().Get("user") {
			case "":
				require.Empty(t, r.Header.Get("X-Demo-Secret"))
				_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "message": "reset all"})
			case "4":
				require.Equal(t, "reset-secret", r.Header.Get("X-Demo-Secret"))
				_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "message": "reset one"})
			case "9":
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid demo secret"})
			default:
				t.Fatalf("unexpected reset user: %s", r.URL.RawQuery)
			}
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.RequestURI())
		}
	}))
	defer server.Close()

	app, stdout, _ := newTestCLIApp()

	err := app.run(context.Background(), []string{"demo"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "demo subcommand required")

	err = app.run(context.Background(), []string{"demo", "nope"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `unknown demo subcommand "nope"`)

	err = app.run(context.Background(), []string{"demo", "status", "--base-url", server.URL})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "user is required")

	err = app.run(context.Background(), []string{"demo", "status", "--not-a-flag"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "flag provided but not defined")

	err = app.run(context.Background(), []string{"demo", "reset", "--not-a-flag"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "flag provided but not defined")

	stdout.Reset()
	err = app.run(context.Background(), []string{
		"demo", "status",
		"--base-url", server.URL,
		"--secret", " trimmed-secret ",
		"--user", "7",
	})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "\"user\": 7")
	assert.Contains(t, stdout.String(), "\"count\": 33")

	stdout.Reset()
	err = app.run(context.Background(), []string{"demo", "status", "--base-url", server.URL, "--secret", "trimmed-secret", "--user", "8"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "demo status unavailable")

	stdout.Reset()
	err = app.run(context.Background(), []string{"demo", "reset", "--base-url", server.URL})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "\"message\": \"reset all\"")

	stdout.Reset()
	err = app.run(context.Background(), []string{"demo", "reset", "--base-url", server.URL, "--secret", "reset-secret", "--user", "4"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "\"message\": \"reset one\"")

	stdout.Reset()
	err = app.run(context.Background(), []string{"demo", "reset", "--base-url", server.URL, "--secret", "bad-secret", "--user", "9"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid demo secret")

	assert.Equal(t, []string{
		"GET /api/demo/status?user=7 secret=trimmed-secret",
		"GET /api/demo/status?user=8 secret=trimmed-secret",
		"POST /api/demo/reset secret=",
		"POST /api/demo/reset?user=4 secret=reset-secret",
		"POST /api/demo/reset?user=9 secret=bad-secret",
	}, requests)
}

func TestCLIOpsBackupCommands(t *testing.T) {
	scriptDir := t.TempDir()
	for _, scriptName := range []string{
		"db-backup.sh",
		"db-backup-health.sh",
		"db-backup-offsite-sync.sh",
		"db-restore-drill.sh",
		"db-backup-systemd-schedule.sh",
	} {
		writeTempOperatorScript(t, scriptDir, scriptName)
	}
	t.Setenv("OA_SCRIPT_DIR", scriptDir)

	app, stdout, _ := newTestCLIApp()

	err := app.run(context.Background(), []string{
		"ops", "backup", "create",
		"--database-url", "postgres://prod",
		"--backup-dir", "/backups",
		"--output", "/backups/linchpin.dump",
		"--retention-days", "7",
		"--dry-run",
	})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "db-backup.sh --database-url postgres://prod --backup-dir /backups --output /backups/linchpin.dump --retention-days 7 --dry-run")

	stdout.Reset()
	err = app.run(context.Background(), []string{
		"ops", "backup", "health",
		"--backup", "/backups/linchpin.dump",
		"--max-age-hours", "30",
		"--min-size-bytes", "1024",
		"--status-file", "/tmp/linchpin_backup.prom",
		"--allow-missing-checksum",
		"--dry-run",
	})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "db-backup-health.sh --backup /backups/linchpin.dump --max-age-hours 30 --min-size-bytes 1024 --status-file /tmp/linchpin_backup.prom --allow-missing-checksum --dry-run")

	stdout.Reset()
	err = app.run(context.Background(), []string{
		"ops", "backup", "offsite-sync",
		"--backup", "/backups/a.dump",
		"--backup", "/backups/b.dump",
		"--s3-uri", "s3://bucket/linchpin",
		"--preflight",
		"--dry-run",
	})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "db-backup-offsite-sync.sh --backup /backups/a.dump --backup /backups/b.dump --s3-uri s3://bucket/linchpin --preflight --dry-run")

	stdout.Reset()
	err = app.run(context.Background(), []string{
		"ops", "backup", "restore-drill",
		"--backup", "/backups/linchpin.dump",
		"--restore-url", "postgres://drill",
		"--source-url", "postgres://prod",
		"--status-file", "/tmp/linchpin_restore_drill.prom",
		"--allow-non-empty",
		"--skip-checksum",
		"--preflight",
		"--dry-run",
	})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "db-restore-drill.sh --backup /backups/linchpin.dump --restore-url postgres://drill --source-url postgres://prod --status-file /tmp/linchpin_restore_drill.prom --allow-non-empty --skip-checksum --preflight --dry-run")

	stdout.Reset()
	err = app.run(context.Background(), []string{
		"ops", "backup", "schedule-systemd",
		"--output-dir", "/tmp/linchpin-systemd",
		"--scripts-dir", "/opt/linchpin/scripts",
		"--backup-dir", "/backups",
		"--status-dir", "/var/lib/node_exporter/textfile_collector",
		"--env-file", "/etc/linchpin/backup.env",
		"--systemd-unit-dir", "/usr/local/lib/systemd/system",
		"--offsite-provider", "rclone",
		"--retention-days", "14",
		"--max-age-hours", "30",
		"--backup-calendar", "*-*-* 01:00:00",
		"--offsite-calendar", "*-*-* 01:20:00",
		"--health-calendar", "*-*-* 01:30:00",
		"--restore-calendar", "Sun *-*-* 03:00:00",
		"--dry-run",
	})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "db-backup-systemd-schedule.sh --output-dir /tmp/linchpin-systemd --scripts-dir /opt/linchpin/scripts --backup-dir /backups --status-dir /var/lib/node_exporter/textfile_collector --env-file /etc/linchpin/backup.env --systemd-unit-dir /usr/local/lib/systemd/system --offsite-provider rclone --retention-days 14 --max-age-hours 30 --backup-calendar *-*-* 01:00:00 --offsite-calendar *-*-* 01:20:00 --health-calendar *-*-* 01:30:00 --restore-calendar Sun *-*-* 03:00:00 --dry-run")
}

func TestCLIOpsBackupBranches(t *testing.T) {
	app, stdout, _ := newTestCLIApp()
	ctx := context.Background()

	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{name: "unknown ops subcommand", args: []string{"ops", "archive"}, want: `unknown ops subcommand "archive"`},
		{name: "unknown backup subcommand", args: []string{"ops", "backup", "archive"}, want: `unknown ops backup subcommand "archive"`},
		{name: "create invalid flag", args: []string{"ops", "backup", "create", "--bogus"}, want: "flag provided but not defined"},
		{name: "health invalid flag", args: []string{"ops", "backup", "health", "--bogus"}, want: "flag provided but not defined"},
		{name: "offsite sync invalid flag", args: []string{"ops", "backup", "offsite-sync", "--bogus"}, want: "flag provided but not defined"},
		{name: "restore drill invalid flag", args: []string{"ops", "backup", "restore-drill", "--bogus"}, want: "flag provided but not defined"},
		{name: "schedule systemd invalid flag", args: []string{"ops", "backup", "schedule-systemd", "--bogus"}, want: "flag provided but not defined"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout.Reset()
			err := app.run(ctx, tc.args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
			assert.Empty(t, stdout.String())
		})
	}

	t.Run("missing script", func(t *testing.T) {
		stdout.Reset()
		t.Setenv("OA_SCRIPT_DIR", t.TempDir())
		err := app.run(ctx, []string{"ops", "backup", "create", "--dry-run"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "operator script not found")
		assert.Empty(t, stdout.String())
	})

	t.Run("script path directory", func(t *testing.T) {
		stdout.Reset()
		scriptDir := t.TempDir()
		require.NoError(t, os.Mkdir(filepath.Join(scriptDir, "db-backup.sh"), 0o700))
		t.Setenv("OA_SCRIPT_DIR", scriptDir)
		err := app.run(ctx, []string{"ops", "backup", "create", "--dry-run"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "operator script path is a directory")
		assert.Empty(t, stdout.String())
	})

	t.Run("script failure", func(t *testing.T) {
		stdout.Reset()
		scriptDir := t.TempDir()
		path := filepath.Join(scriptDir, "db-backup.sh")
		require.NoError(t, os.WriteFile(path, []byte("#!/usr/bin/env bash\nexit 7\n"), 0o700))
		t.Setenv("OA_SCRIPT_DIR", scriptDir)
		err := app.run(ctx, []string{"ops", "backup", "create", "--dry-run"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "db-backup.sh failed")
		assert.Empty(t, stdout.String())
	})
}

func TestCLIOpsBackupResolvesScriptsFromWorkingTree(t *testing.T) {
	root := t.TempDir()
	scriptDir := filepath.Join(root, "scripts")
	require.NoError(t, os.Mkdir(scriptDir, 0o700))
	writeTempOperatorScript(t, scriptDir, "db-backup.sh")

	nested := filepath.Join(root, "nested", "deeper")
	require.NoError(t, os.MkdirAll(nested, 0o700))
	previousWD, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(nested))
	t.Cleanup(func() {
		require.NoError(t, os.Chdir(previousWD))
	})
	t.Setenv("OA_SCRIPT_DIR", "")

	app, stdout, _ := newTestCLIApp()
	err = app.run(context.Background(), []string{"ops", "backup", "create", "--backup-dir", " ./backups ", "--dry-run"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "db-backup.sh --backup-dir ./backups --dry-run")
}

func TestCLIAuthInitStatusAndLogoutFlow(t *testing.T) {
	configureCLIEnv(t)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/login":
			require.Equal(t, "application/json", r.Header.Get("Content-Type"))
			_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "jwt-123"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/me/tenants":
			assert.Contains(t, []string{"Bearer jwt-123", "Bearer oa_raw_token_123456789"}, r.Header.Get("Authorization"))
			_ = json.NewEncoder(w).Encode([]tenant.TenantMembership{
				{
					Tenant: tenant.Tenant{ID: "tenant-1", Name: "Alpha", Slug: "alpha"},
					Role:   tenant.RoleAdmin,
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/api-tokens":
			require.Equal(t, "Bearer jwt-123", r.Header.Get("Authorization"))
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token": "oa_raw_token_123456789",
				"api_token": map[string]any{
					"id":           "token-1",
					"tenant_id":    "tenant-1",
					"user_id":      "user-1",
					"name":         "CLI Token",
					"token_prefix": "oa_raw_token_",
					"created_at":   "2026-03-12T00:00:00Z",
				},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/me":
			require.Equal(t, "Bearer oa_raw_token_123456789", r.Header.Get("Authorization"))
			var req map[string]string
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, map[string]string{"jurisdiction": "ON", "license_type": "lawyer", "license_number": "12345A"}, req)
			_ = json.NewEncoder(w).Encode(map[string]string{"id": "user-1", "license_type": "lawyer", "license_number": "12345A"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/me":
			require.Equal(t, "Bearer oa_raw_token_123456789", r.Header.Get("Authorization"))
			_ = json.NewEncoder(w).Encode(map[string]string{
				"id":    "user-1",
				"name":  "CLI User",
				"email": "cli@example.com",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/auth/sessions":
			require.Equal(t, "Bearer oa_raw_token_123456789", r.Header.Get("Authorization"))
			assert.Equal(t, "true", r.URL.Query().Get("include_inactive"))
			_ = json.NewEncoder(w).Encode([]map[string]string{
				{
					"id":         "session-1",
					"user_id":    "user-1",
					"created_at": "2026-05-28T12:00:00Z",
					"expires_at": "2027-06-04T12:00:00Z",
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/auth/security-events":
			require.Equal(t, "Bearer oa_raw_token_123456789", r.Header.Get("Authorization"))
			assert.Equal(t, "5", r.URL.Query().Get("limit"))
			_ = json.NewEncoder(w).Encode([]auth.SecurityAuditEvent{
				{
					ID:           "event-1",
					ActorUserID:  "user-1",
					ActorEmail:   "cli@example.com",
					Action:       auth.SecurityAuditActionPasswordChanged,
					TargetUserID: "user-1",
					TargetEmail:  "cli@example.com",
					RequestIP:    "192.0.2.10",
					Metadata:     map[string]string{"source": "cli"},
					CreatedAt:    time.Date(2026, 5, 30, 12, 0, 0, 0, time.UTC),
				},
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/auth/sessions/session-1":
			require.Equal(t, "Bearer oa_raw_token_123456789", r.Header.Get("Authorization"))
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "revoked"})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/auth/sessions":
			require.Equal(t, "Bearer oa_raw_token_123456789", r.Header.Get("Authorization"))
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "revoked"})
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/auth/password":
			require.Equal(t, "Bearer oa_raw_token_123456789", r.Header.Get("Authorization"))
			var req map[string]string
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "oldpassword123", req["current_password"])
			assert.Equal(t, "newpassword123", req["new_password"])
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "password_changed"})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	app, stdout, _ := newTestCLIApp()

	err := app.run(context.Background(), []string{
		"auth",
		"init",
		"--base-url", server.URL,
		"--email", "cli@example.com",
		"--password", "secret",
		"--tenant", "alpha",
		"--token-name", "CLI Token",
		"--expires-in-days", "30",
	})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Stored API token for tenant Alpha (tenant-1)")
	assert.Contains(t, stdout.String(), "Token preview")

	cfg, err := loadStoredConfig()
	require.NoError(t, err)
	assert.Equal(t, server.URL, cfg.BaseURL)
	assert.Equal(t, "tenant-1", cfg.TenantID)
	assert.Equal(t, "oa_raw_token_123456789", cfg.APIToken)

	stdout.Reset()
	err = app.run(context.Background(), []string{"auth", "tenants"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Alpha")
	assert.Contains(t, stdout.String(), "admin")

	stdout.Reset()
	err = app.run(context.Background(), []string{"auth", "status"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "CLI User <cli@example.com>")
	assert.Contains(t, stdout.String(), "Tenant: Alpha (tenant-1)")

	stdout.Reset()
	require.NoError(t, app.run(context.Background(), []string{"auth", "update-profile", "--jurisdiction", "ON", "--license-type", "lawyer", "--license-number", "12345A"}))
	assert.Contains(t, stdout.String(), `"license_number": "12345A"`)
	assert.ErrorContains(t, app.run(context.Background(), []string{"auth", "update-profile"}), "at least one profile flag")

	stdout.Reset()
	err = app.run(context.Background(), []string{"auth", "sessions", "--include-inactive"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "session-1")
	assert.Contains(t, stdout.String(), "active")

	stdout.Reset()
	err = app.run(context.Background(), []string{"auth", "security-events", "--limit", "5"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), auth.SecurityAuditActionPasswordChanged)
	assert.Contains(t, stdout.String(), "cli@example.com")

	stdout.Reset()
	err = app.run(context.Background(), []string{"auth", "revoke-session", "--id", "session-1"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Revoked refresh session")

	stdout.Reset()
	err = app.run(context.Background(), []string{"auth", "revoke-all-sessions"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Revoked all refresh sessions")

	stdout.Reset()
	err = app.run(context.Background(), []string{"auth", "change-password", "--current-password", "oldpassword123", "--new-password", "newpassword123"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Changed password")

	stdout.Reset()
	err = app.run(context.Background(), []string{"auth", "logout"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Removed local CLI config")

	_, err = loadStoredConfig()
	require.Error(t, err)
	assert.True(t, os.IsNotExist(err))
}

func TestCLIAuthPublicCommands(t *testing.T) {
	configureCLIEnv(t)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/register":
			var req map[string]string
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "new@example.com", req["email"])
			assert.Equal(t, "New User", req["name"])
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"id":    "user-2",
				"email": "new@example.com",
				"name":  "New User",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/login":
			var req map[string]string
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "new@example.com", req["email"])
			assert.Equal(t, "secret123", req["password"])
			assert.Equal(t, "tenant-1", req["tenant_id"])
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "jwt-login",
				"refresh_token": "refresh-login",
				"token_type":    "Bearer",
				"expires_in":    900,
				"user": map[string]string{
					"id":    "user-2",
					"email": "new@example.com",
					"name":  "New User",
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/refresh":
			var req map[string]string
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "refresh-123", req["refresh_token"])
			assert.Equal(t, "tenant-1", req["tenant_id"])
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "jwt-refreshed",
				"token_type":   "Bearer",
				"expires_in":   900,
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/password-reset/request":
			var req map[string]string
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "new@example.com", req["email"])
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"status":      "accepted",
				"message":     "If the email belongs to an active account, reset instructions have been prepared.",
				"reset_token": "reset-token-123",
				"expires_at":  "2026-05-30T12:00:00Z",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/password-reset/confirm":
			var req map[string]string
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "reset-token-123", req["token"])
			assert.Equal(t, "newpassword123", req["new_password"])
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "password_reset"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/logout":
			var req map[string]string
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "refresh-123", req["refresh_token"])
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "revoked"})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	app, stdout, _ := newTestCLIApp()

	err := app.run(context.Background(), []string{"auth", "register", "--base-url", server.URL, "--email", "new@example.com", "--password", "secret123", "--name", "New User"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Registered New User")

	stdout.Reset()
	err = app.run(context.Background(), []string{"auth", "login", "--base-url", server.URL, "--email", "new@example.com", "--password", "secret123", "--tenant-id", "tenant-1"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Access token: jwt-login")
	assert.Contains(t, stdout.String(), "Refresh token: refresh-login")
	assert.Contains(t, stdout.String(), "User: New User <new@example.com> (user-2)")

	stdout.Reset()
	err = app.run(context.Background(), []string{"auth", "refresh", "--base-url", server.URL, "--refresh-token", "refresh-123", "--tenant-id", "tenant-1"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "jwt-refreshed")
	assert.Contains(t, stdout.String(), "900 seconds")

	stdout.Reset()
	err = app.run(context.Background(), []string{"auth", "request-password-reset", "--base-url", server.URL, "--email", "new@example.com"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Password reset requested")
	assert.Contains(t, stdout.String(), "reset-token-123")

	stdout.Reset()
	err = app.run(context.Background(), []string{"auth", "reset-password", "--base-url", server.URL, "--token", "reset-token-123", "--new-password", "newpassword123"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Reset password")

	stdout.Reset()
	err = app.run(context.Background(), []string{"auth", "logout", "--base-url", server.URL, "--refresh-token", "refresh-123"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Revoked refresh session")
	assert.Contains(t, stdout.String(), "Removed local CLI config")
}

func TestCLIAuthValidationBranches(t *testing.T) {
	configureCLIEnv(t)
	app, stdout, stderr := newTestCLIApp()

	runWithStdin := func(args []string, input string) error {
		stdinReader, stdinWriter, err := os.Pipe()
		require.NoError(t, err)
		_, err = stdinWriter.WriteString(input)
		require.NoError(t, err)
		require.NoError(t, stdinWriter.Close())
		originalStdin := os.Stdin
		os.Stdin = stdinReader
		defer func() {
			os.Stdin = originalStdin
			_ = stdinReader.Close()
		}()
		return app.run(context.Background(), args)
	}

	publicErrorCases := []struct {
		name string
		args []string
		want string
	}{
		{name: "missing subcommand", args: []string{"auth"}, want: "auth subcommand required"},
		{name: "unknown subcommand", args: []string{"auth", "archive"}, want: `unknown auth subcommand "archive"`},
		{name: "register invalid flag", args: []string{"auth", "register", "--bogus"}, want: "flag provided but not defined"},
		{name: "register missing email", args: []string{"auth", "register", "--name", "User", "--password", "secret123"}, want: "email and name are required"},
		{name: "register missing password", args: []string{"auth", "register", "--email", "new@example.com", "--name", "User"}, want: "password is required"},
		{name: "login invalid flag", args: []string{"auth", "login", "--bogus"}, want: "flag provided but not defined"},
		{name: "login missing email", args: []string{"auth", "login", "--password", "secret123"}, want: "email is required"},
		{name: "login missing password", args: []string{"auth", "login", "--email", "new@example.com"}, want: "password is required"},
		{name: "init invalid flag", args: []string{"auth", "init", "--bogus"}, want: "flag provided but not defined"},
		{name: "init missing email", args: []string{"auth", "init", "--password", "secret123"}, want: "email is required"},
		{name: "init missing password", args: []string{"auth", "init", "--email", "new@example.com"}, want: "password is required"},
		{name: "refresh invalid flag", args: []string{"auth", "refresh", "--bogus"}, want: "flag provided but not defined"},
		{name: "refresh missing token", args: []string{"auth", "refresh"}, want: "refresh-token is required"},
		{name: "request reset invalid flag", args: []string{"auth", "request-password-reset", "--bogus"}, want: "flag provided but not defined"},
		{name: "request reset missing email", args: []string{"auth", "request-password-reset"}, want: "email is required"},
		{name: "reset password invalid flag", args: []string{"auth", "reset-password", "--bogus"}, want: "flag provided but not defined"},
		{name: "reset password missing token", args: []string{"auth", "reset-password", "--new-password", "newpassword123"}, want: "token is required"},
		{name: "reset password missing password", args: []string{"auth", "reset-password", "--token", "reset-token"}, want: "password is required"},
		{name: "logout invalid flag", args: []string{"auth", "logout", "--bogus"}, want: "flag provided but not defined"},
	}
	for _, tc := range publicErrorCases {
		t.Run(tc.name, func(t *testing.T) {
			stdout.Reset()
			stderr.Reset()
			err := app.run(context.Background(), tc.args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
			assert.Empty(t, stdout.String())
		})
	}

	t.Run("register empty stdin password", func(t *testing.T) {
		stdout.Reset()
		stderr.Reset()
		err := runWithStdin([]string{"auth", "register", "--email", "new@example.com", "--name", "User", "--password-stdin"}, "\n")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "password from stdin is empty")
		assert.Empty(t, stdout.String())
	})

	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    "https://placeholder.example.com",
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_saved_token",
	}))
	tokenErrorCases := []struct {
		name string
		args []string
		want string
	}{
		{name: "tenants invalid flag", args: []string{"auth", "tenants", "--bogus"}, want: "flag provided but not defined"},
		{name: "sessions invalid flag", args: []string{"auth", "sessions", "--bogus"}, want: "flag provided but not defined"},
		{name: "security events invalid flag", args: []string{"auth", "security-events", "--limit", "many"}, want: "invalid value"},
		{name: "revoke session invalid flag", args: []string{"auth", "revoke-session", "--bogus"}, want: "flag provided but not defined"},
		{name: "revoke session missing id", args: []string{"auth", "revoke-session"}, want: "id is required"},
		{name: "change password invalid flag", args: []string{"auth", "change-password", "--bogus"}, want: "flag provided but not defined"},
		{name: "change password missing values", args: []string{"auth", "change-password"}, want: "current-password and new-password are required"},
	}
	for _, tc := range tokenErrorCases {
		t.Run(tc.name, func(t *testing.T) {
			stdout.Reset()
			stderr.Reset()
			err := app.run(context.Background(), tc.args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
			assert.Empty(t, stdout.String())
		})
	}

	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    "https://placeholder.example.com",
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "",
	}))
	stdout.Reset()
	err := app.run(context.Background(), []string{"auth", "status"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no API token configured")
	assert.Empty(t, stdout.String())
}

func TestCLIAuthBranches(t *testing.T) {
	configureCLIEnv(t)

	loginRequests := map[string]map[string]string{}
	requestCounts := map[string]int{}
	now := "2026-06-01T12:00:00Z"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/register":
			requestCounts["register"]++
			var req map[string]string
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "stdin@example.com", req["email"])
			assert.Equal(t, "stdin-password", req["password"])
			assert.Equal(t, "Stdin User", req["name"])
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"id":    "user-stdin",
				"email": "stdin@example.com",
				"name":  "Stdin User",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/login":
			var req map[string]string
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			loginRequests[req["email"]] = req
			switch req["email"] {
			case "json@example.com":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token":  "jwt-json",
					"refresh_token": "refresh-json",
					"token_type":    "Bearer",
					"expires_in":    900,
					"user": map[string]string{
						"id":    "user-json",
						"email": "json@example.com",
						"name":  "JSON User",
					},
				})
			case "init@example.com":
				_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "jwt-init"})
			default:
				t.Fatalf("unexpected login email: %q", req["email"])
			}
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/me/tenants":
			requestCounts["tenants"]++
			require.Contains(t, []string{"Bearer jwt-init", "Bearer oa_branch_token_123456789"}, r.Header.Get("Authorization"))
			_ = json.NewEncoder(w).Encode([]tenant.TenantMembership{
				{
					Tenant:    tenant.Tenant{ID: "tenant-1", Name: "Alpha", Slug: "alpha"},
					Role:      tenant.RoleAdmin,
					IsDefault: false,
				},
				{
					Tenant:    tenant.Tenant{ID: "tenant-2", Name: "Beta", Slug: "beta"},
					Role:      tenant.RoleAccountant,
					IsDefault: true,
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-2/api-tokens":
			requestCounts["api-token"]++
			require.Equal(t, "Bearer jwt-init", r.Header.Get("Authorization"))
			var req apitoken.CreateRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "Trimmed Token", req.Name)
			assert.Nil(t, req.ExpiresAt)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token": "oa_branch_token_123456789",
				"api_token": map[string]any{
					"id":           "token-branch",
					"tenant_id":    "tenant-2",
					"user_id":      "user-json",
					"name":         "Trimmed Token",
					"token_prefix": "oa_branch_",
					"created_at":   now,
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/refresh":
			requestCounts["refresh"]++
			var req map[string]string
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "refresh-json", req["refresh_token"])
			assert.Equal(t, "tenant-2", req["tenant_id"])
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "jwt-refreshed-json",
				"refresh_token": "refresh-replacement",
				"token_type":    "Bearer",
				"expires_in":    1200,
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/password-reset/request":
			requestCounts["request-reset"]++
			var req map[string]string
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "reset@example.com", req["email"])
			_ = json.NewEncoder(w).Encode(map[string]string{
				"status":      "accepted",
				"message":     "prepared",
				"reset_token": "reset-json",
				"expires_at":  "2026-06-01T13:00:00Z",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/password-reset/confirm":
			requestCounts["reset-password"]++
			var req map[string]string
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "reset-json", req["token"])
			assert.Equal(t, "stdin-new-password", req["new_password"])
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "password_reset"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/auth/sessions":
			requestCounts["sessions"]++
			require.Equal(t, "Bearer oa_branch_token_123456789", r.Header.Get("Authorization"))
			assert.Empty(t, r.URL.Query().Get("include_inactive"))
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"id":           "session-json",
				"user_id":      "user-json",
				"created_at":   now,
				"last_used_at": now,
				"expires_at":   "2027-06-01T12:00:00Z",
			}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/auth/security-events":
			requestCounts["security-events"]++
			require.Equal(t, "Bearer oa_branch_token_123456789", r.Header.Get("Authorization"))
			assert.Equal(t, "7", r.URL.Query().Get("limit"))
			_ = json.NewEncoder(w).Encode([]auth.SecurityAuditEvent{{
				ID:         "event-json",
				ActorEmail: "json@example.com",
				Action:     auth.SecurityAuditActionLogin,
				RequestIP:  "192.0.2.20",
				Metadata:   map[string]string{"source": "cli"},
				CreatedAt:  time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
			}})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/auth/sessions/session-json":
			requestCounts["revoke-session"]++
			require.Equal(t, "Bearer oa_branch_token_123456789", r.Header.Get("Authorization"))
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/auth/sessions":
			requestCounts["revoke-all"]++
			require.Equal(t, "Bearer oa_branch_token_123456789", r.Header.Get("Authorization"))
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/auth/password":
			requestCounts["change-password"]++
			require.Equal(t, "Bearer oa_branch_token_123456789", r.Header.Get("Authorization"))
			var req map[string]string
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "current-stdin", req["current_password"])
			assert.Equal(t, "new-stdin", req["new_password"])
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "password_changed"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/me":
			requestCounts["status"]++
			require.Equal(t, "Bearer oa_branch_token_123456789", r.Header.Get("Authorization"))
			_ = json.NewEncoder(w).Encode(map[string]string{
				"id":    "user-json",
				"name":  "JSON User",
				"email": "json@example.com",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/logout":
			requestCounts["logout"]++
			var req map[string]string
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "refresh-json", req["refresh_token"])
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "revoked"})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer server.Close()

	app, stdout, _ := newTestCLIApp()
	runWithStdin := func(args []string, input string) error {
		stdinReader, stdinWriter, err := os.Pipe()
		require.NoError(t, err)
		_, err = stdinWriter.WriteString(input)
		require.NoError(t, err)
		require.NoError(t, stdinWriter.Close())
		originalStdin := os.Stdin
		os.Stdin = stdinReader
		defer func() {
			os.Stdin = originalStdin
			_ = stdinReader.Close()
		}()
		return app.run(context.Background(), args)
	}

	err := runWithStdin([]string{
		"auth", "register",
		"--base-url", server.URL,
		"--email", " stdin@example.com ",
		"--name", " Stdin User ",
		"--password-stdin",
		"--json",
	}, "stdin-password\n")
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"email": "stdin@example.com"`)

	stdout.Reset()
	err = runWithStdin([]string{
		"auth", "login",
		"--base-url", server.URL,
		"--email", " json@example.com ",
		"--tenant-id", " tenant-2 ",
		"--password-stdin",
		"--json",
	}, "json-password\n")
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"access_token": "jwt-json"`)
	assert.Equal(t, "json-password", loginRequests["json@example.com"]["password"])
	assert.Equal(t, "tenant-2", loginRequests["json@example.com"]["tenant_id"])

	stdout.Reset()
	err = runWithStdin([]string{
		"auth", "init",
		"--base-url", server.URL,
		"--email", " init@example.com ",
		"--tenant", " beta ",
		"--token-name", " Trimmed Token ",
		"--expires-in-days", "0",
		"--password-stdin",
	}, "init-password\n")
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Stored API token for tenant Beta (tenant-2)")
	assert.Equal(t, "init-password", loginRequests["init@example.com"]["password"])
	cfg, err := loadStoredConfig()
	require.NoError(t, err)
	assert.Equal(t, server.URL, cfg.BaseURL)
	assert.Equal(t, "tenant-2", cfg.TenantID)
	assert.Equal(t, "oa_branch_token_123456789", cfg.APIToken)

	stdout.Reset()
	err = app.run(context.Background(), []string{"auth", "tenants", "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"slug": "beta"`)

	stdout.Reset()
	err = app.run(context.Background(), []string{"auth", "refresh", "--base-url", server.URL, "--refresh-token", " refresh-json ", "--tenant-id", " tenant-2 ", "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"access_token": "jwt-refreshed-json"`)

	stdout.Reset()
	err = app.run(context.Background(), []string{"auth", "request-password-reset", "--base-url", server.URL, "--email", " reset@example.com ", "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"reset_token": "reset-json"`)

	stdout.Reset()
	err = runWithStdin([]string{"auth", "reset-password", "--base-url", server.URL, "--token", " reset-json ", "--password-stdin"}, "stdin-new-password\n")
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Reset password")

	stdout.Reset()
	err = app.run(context.Background(), []string{"auth", "sessions", "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"id": "session-json"`)

	stdout.Reset()
	err = app.run(context.Background(), []string{"auth", "security-events", "--limit", "7", "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"id": "event-json"`)
	assert.Contains(t, stdout.String(), string(auth.SecurityAuditActionLogin))

	stdout.Reset()
	err = app.run(context.Background(), []string{"auth", "revoke-session", "--id", " session-json "})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Revoked refresh session")

	stdout.Reset()
	err = app.run(context.Background(), []string{"auth", "revoke-all-sessions"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Revoked all refresh sessions")

	stdout.Reset()
	err = runWithStdin([]string{"auth", "change-password", "--passwords-stdin"}, "current-stdin\nnew-stdin\n")
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Changed password")

	stdout.Reset()
	err = app.run(context.Background(), []string{"auth", "status"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "JSON User <json@example.com>")

	stdout.Reset()
	err = app.run(context.Background(), []string{"auth", "logout", "--base-url", server.URL, "--refresh-token", " refresh-json "})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Revoked refresh session")
	assert.Contains(t, stdout.String(), "Removed local CLI config")

	assert.Equal(t, map[string]int{
		"register":        1,
		"tenants":         2,
		"api-token":       1,
		"refresh":         1,
		"request-reset":   1,
		"reset-password":  1,
		"sessions":        1,
		"security-events": 1,
		"revoke-session":  1,
		"revoke-all":      1,
		"change-password": 1,
		"status":          1,
		"logout":          1,
	}, requestCounts)
}

func TestCLIAuthConfigErrorBranches(t *testing.T) {
	configureCLIEnv(t)
	app, stdout, _ := newTestCLIApp()

	tokenCommands := []struct {
		name string
		args []string
	}{
		{name: "tenants", args: []string{"auth", "tenants"}},
		{name: "sessions", args: []string{"auth", "sessions"}},
		{name: "security events", args: []string{"auth", "security-events"}},
		{name: "revoke session", args: []string{"auth", "revoke-session", "--id", "session-1"}},
		{name: "revoke all sessions", args: []string{"auth", "revoke-all-sessions"}},
		{name: "change password", args: []string{"auth", "change-password", "--current-password", "oldpassword", "--new-password", "newpassword"}},
		{name: "update profile", args: []string{"auth", "update-profile", "--phone", "1"}},
	}
	for _, tc := range tokenCommands {
		t.Run(tc.name+" requires token config", func(t *testing.T) {
			stdout.Reset()
			err := app.run(context.Background(), tc.args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "no API token configured")
			assert.Empty(t, stdout.String())
		})
	}

	t.Run("status config dir error", func(t *testing.T) {
		t.Setenv("HOME", "")
		t.Setenv("XDG_CONFIG_HOME", "")

		stdout.Reset()
		err := app.run(context.Background(), []string{"auth", "status"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "resolve user config dir")
		assert.Empty(t, stdout.String())
	})

	t.Run("logout config dir error", func(t *testing.T) {
		t.Setenv("HOME", "")
		t.Setenv("XDG_CONFIG_HOME", "")

		stdout.Reset()
		err := app.run(context.Background(), []string{"auth", "logout"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "resolve user config dir")
		assert.Empty(t, stdout.String())
	})
}

func TestCLIAuthAPIErrorBranches(t *testing.T) {
	configureCLIEnv(t)

	writeAPIError := func(w http.ResponseWriter, status int, message string) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/register":
			writeAPIError(w, http.StatusBadGateway, "register service unavailable")
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/login":
			var req map[string]string
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			switch req["email"] {
			case "login-error@example.com", "init-login-error@example.com":
				writeAPIError(w, http.StatusBadGateway, "login service unavailable")
			case "init-tenants-error@example.com":
				_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "jwt-tenants-error"})
			case "init-missing-tenant@example.com":
				_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "jwt-missing-tenant"})
			case "init-token-error@example.com":
				_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "jwt-token-error"})
			case "init-save-error@example.com":
				_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "jwt-save-error"})
			default:
				t.Fatalf("unexpected login email: %q", req["email"])
			}
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/me/tenants":
			switch r.Header.Get("Authorization") {
			case "Bearer jwt-tenants-error":
				writeAPIError(w, http.StatusServiceUnavailable, "tenant list unavailable")
			case "Bearer jwt-missing-tenant", "Bearer jwt-token-error", "Bearer jwt-save-error":
				_ = json.NewEncoder(w).Encode([]tenant.TenantMembership{{
					Tenant: tenant.Tenant{ID: "tenant-1", Name: "Alpha", Slug: "alpha"},
					Role:   tenant.RoleAdmin,
				}})
			case "Bearer oa_auth_error_token":
				writeAPIError(w, http.StatusBadGateway, "tenant list failed")
			default:
				t.Fatalf("unexpected tenant authorization: %q", r.Header.Get("Authorization"))
			}
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/api-tokens":
			switch r.Header.Get("Authorization") {
			case "Bearer jwt-token-error":
				writeAPIError(w, http.StatusBadGateway, "api token create failed")
			case "Bearer jwt-save-error":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"token": "oa_init_save_token_123456789",
					"api_token": map[string]any{
						"id":           "token-save",
						"tenant_id":    "tenant-1",
						"user_id":      "user-1",
						"name":         "CLI Token",
						"token_prefix": "oa_init_",
						"created_at":   "2026-06-01T12:00:00Z",
					},
				})
			default:
				t.Fatalf("unexpected token authorization: %q", r.Header.Get("Authorization"))
			}
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/refresh":
			writeAPIError(w, http.StatusBadGateway, "refresh failed")
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/password-reset/request":
			writeAPIError(w, http.StatusBadGateway, "password reset request failed")
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/password-reset/confirm":
			writeAPIError(w, http.StatusBadGateway, "password reset confirm failed")
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/auth/sessions":
			require.Equal(t, "Bearer oa_auth_error_token", r.Header.Get("Authorization"))
			writeAPIError(w, http.StatusBadGateway, "session list failed")
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/auth/security-events":
			require.Equal(t, "Bearer oa_auth_error_token", r.Header.Get("Authorization"))
			writeAPIError(w, http.StatusBadGateway, "security event list failed")
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/auth/sessions/session-error":
			require.Equal(t, "Bearer oa_auth_error_token", r.Header.Get("Authorization"))
			writeAPIError(w, http.StatusBadGateway, "session revoke failed")
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/auth/sessions":
			require.Equal(t, "Bearer oa_auth_error_token", r.Header.Get("Authorization"))
			writeAPIError(w, http.StatusBadGateway, "all session revoke failed")
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/auth/password":
			require.Equal(t, "Bearer oa_auth_error_token", r.Header.Get("Authorization"))
			writeAPIError(w, http.StatusBadGateway, "password change failed")
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/me":
			require.Equal(t, "Bearer oa_auth_error_token", r.Header.Get("Authorization"))
			writeAPIError(w, http.StatusBadGateway, "current user failed")
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/me":
			writeAPIError(w, http.StatusBadGateway, "profile update failed")
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/logout":
			writeAPIError(w, http.StatusBadGateway, "logout failed")
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer server.Close()

	app, stdout, _ := newTestCLIApp()
	publicCases := []struct {
		name string
		args []string
		want string
	}{
		{name: "register API error", args: []string{"auth", "register", "--base-url", server.URL, "--email", "register-error@example.com", "--password", "secret123", "--name", "Register Error"}, want: "register service unavailable"},
		{name: "login API error", args: []string{"auth", "login", "--base-url", server.URL, "--email", "login-error@example.com", "--password", "secret123"}, want: "login service unavailable"},
		{name: "init login API error", args: []string{"auth", "init", "--base-url", server.URL, "--email", "init-login-error@example.com", "--password", "secret123"}, want: "login service unavailable"},
		{name: "init tenant list API error", args: []string{"auth", "init", "--base-url", server.URL, "--email", "init-tenants-error@example.com", "--password", "secret123"}, want: "tenant list unavailable"},
		{name: "init missing tenant", args: []string{"auth", "init", "--base-url", server.URL, "--email", "init-missing-tenant@example.com", "--password", "secret123", "--tenant", "missing"}, want: `tenant "missing" not found`},
		{name: "init API token API error", args: []string{"auth", "init", "--base-url", server.URL, "--email", "init-token-error@example.com", "--password", "secret123"}, want: "api token create failed"},
		{name: "refresh API error", args: []string{"auth", "refresh", "--base-url", server.URL, "--refresh-token", "refresh-error"}, want: "refresh failed"},
		{name: "request password reset API error", args: []string{"auth", "request-password-reset", "--base-url", server.URL, "--email", "reset@example.com"}, want: "password reset request failed"},
		{name: "reset password API error", args: []string{"auth", "reset-password", "--base-url", server.URL, "--token", "reset-error", "--new-password", "newpassword123"}, want: "password reset confirm failed"},
		{name: "logout API error", args: []string{"auth", "logout", "--base-url", server.URL, "--refresh-token", "refresh-error"}, want: "logout failed"},
	}
	for _, tc := range publicCases {
		t.Run(tc.name, func(t *testing.T) {
			stdout.Reset()
			err := app.run(context.Background(), tc.args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
			assert.Empty(t, stdout.String())
		})
	}

	t.Run("init save config error", func(t *testing.T) {
		t.Setenv("HOME", "")
		t.Setenv("XDG_CONFIG_HOME", "")

		stdout.Reset()
		err := app.run(context.Background(), []string{"auth", "init", "--base-url", server.URL, "--email", "init-save-error@example.com", "--password", "secret123"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "resolve user config dir")
		assert.Empty(t, stdout.String())
	})

	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    server.URL,
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_auth_error_token",
	}))

	tokenCases := []struct {
		name string
		args []string
		want string
	}{
		{name: "tenants API error", args: []string{"auth", "tenants"}, want: "tenant list failed"},
		{name: "sessions API error", args: []string{"auth", "sessions"}, want: "session list failed"},
		{name: "security events API error", args: []string{"auth", "security-events"}, want: "security event list failed"},
		{name: "revoke session API error", args: []string{"auth", "revoke-session", "--id", "session-error"}, want: "session revoke failed"},
		{name: "revoke all sessions API error", args: []string{"auth", "revoke-all-sessions"}, want: "all session revoke failed"},
		{name: "change password API error", args: []string{"auth", "change-password", "--current-password", "oldpassword", "--new-password", "newpassword"}, want: "password change failed"},
		{name: "status API error", args: []string{"auth", "status"}, want: "current user failed"},
		{name: "update profile API error", args: []string{"auth", "update-profile", "--phone", "1"}, want: "profile update failed"},
		{name: "update profile flag error", args: []string{"auth", "update-profile", "--bogus"}, want: "flag provided but not defined"},
	}
	for _, tc := range tokenCases {
		t.Run(tc.name, func(t *testing.T) {
			stdout.Reset()
			err := app.run(context.Background(), tc.args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
			assert.Empty(t, stdout.String())
		})
	}
}

func TestCLITokenCommands(t *testing.T) {
	configureCLIEnv(t)
	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    "https://placeholder.example.com",
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_saved_token",
	}))

	createCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/api-tokens":
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"id":           "token-1",
				"name":         "CLI",
				"token_prefix": "oa_token_123",
				"created_at":   "2026-03-12T00:00:00Z",
			}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/api-tokens":
			createCount++
			var req apitoken.CreateRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			if createCount == 1 {
				assert.Equal(t, "Nightly", req.Name)
				require.NotNil(t, req.ExpiresAt)
				assert.True(t, req.ExpiresAt.After(time.Now().Add(364*24*time.Hour)))
			} else {
				assert.Equal(t, "Permanent", req.Name)
				assert.Nil(t, req.ExpiresAt)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token": "oa_created_token",
				"api_token": map[string]any{
					"id":           "token-2",
					"name":         req.Name,
					"token_prefix": "oa_created_to",
					"created_at":   "2026-03-12T00:00:00Z",
				},
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/tenants/tenant-1/api-tokens/token-1":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	t.Setenv("OA_BASE_URL", server.URL)

	app, stdout, _ := newTestCLIApp()

	err := app.run(context.Background(), []string{"tokens", "list", "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"name": "CLI"`)

	stdout.Reset()
	err = app.run(context.Background(), []string{"tokens", "list"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "PREFIX")
	assert.Contains(t, stdout.String(), "oa_token_123")

	stdout.Reset()
	err = app.run(context.Background(), []string{"tokens", "create", "--name", "Nightly"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Created token Nightly (token-2)")

	stdout.Reset()
	err = app.run(context.Background(), []string{"tokens", "create", "--name", "Permanent", "--expires-in-days", "0", "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"name": "Permanent"`)
	assert.Contains(t, stdout.String(), `"token": "oa_created_token"`)

	stdout.Reset()
	err = app.run(context.Background(), []string{"tokens", "revoke", "--id", "token-1"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Revoked token token-1")
}

func TestCLITokenValidationBranches(t *testing.T) {
	configureCLIEnv(t)
	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    "https://placeholder.example.com",
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_saved_token",
	}))

	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "unknown subcommand", args: []string{"rotate"}, want: `unknown tokens subcommand "rotate"`},
		{name: "create missing name", args: []string{"create"}, want: "name is required"},
		{name: "create invalid expires in days", args: []string{"create", "--name", "Nightly", "--expires-in-days", "never"}, want: "invalid value"},
		{name: "revoke missing id", args: []string{"revoke"}, want: "id is required"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app, _, _ := newTestCLIApp()
			err := app.run(context.Background(), append([]string{"tokens"}, tc.args...))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestCLITokenAuthFlagsAndAPIErrorBranches(t *testing.T) {
	configureCLIEnv(t)

	app, stdout, _ := newTestCLIApp()
	err := app.run(context.Background(), []string{"tokens", "list"})
	require.Error(t, err)
	assert.ErrorContains(t, err, "no API token configured")
	assert.Empty(t, stdout.String())

	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:  "https://placeholder.example.com",
		APIToken: "oa_saved_token",
	}))
	err = app.run(context.Background(), []string{"tokens", "list"})
	require.Error(t, err)
	assert.ErrorContains(t, err, "no tenant configured")
	assert.Empty(t, stdout.String())

	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    "https://placeholder.example.com",
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_saved_token",
	}))

	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "list bad flag", args: []string{"tokens", "list", "--bad"}},
		{name: "create bad flag", args: []string{"tokens", "create", "--bad"}},
		{name: "revoke bad flag", args: []string{"tokens", "revoke", "--bad"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout.Reset()
			err := app.run(context.Background(), tc.args)
			require.Error(t, err)
			assert.ErrorContains(t, err, "flag provided but not defined")
			assert.Empty(t, stdout.String())
		})
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/api-tokens":
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/api-tokens":
			var req apitoken.CreateRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "Nightly", req.Name)
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/tenants/tenant-1/api-tokens/token-1":
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}

		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "tokens API unavailable"})
	}))
	defer server.Close()
	t.Setenv("OA_BASE_URL", server.URL)

	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "list API error", args: []string{"tokens", "list"}},
		{name: "create API error", args: []string{"tokens", "create", "--name", "Nightly"}},
		{name: "revoke API error", args: []string{"tokens", "revoke", "--id", "token-1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout.Reset()
			err := app.run(context.Background(), tc.args)
			require.Error(t, err)
			assert.ErrorContains(t, err, "tokens API unavailable")
			assert.Empty(t, stdout.String())
		})
	}
}

func TestCLITenantCommands(t *testing.T) {
	configureCLIEnv(t)
	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    "https://placeholder.example.com",
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_saved_token",
	}))

	tenantResponse := func(id, name, slug, email string, onboardingComplete bool) map[string]any {
		return map[string]any{
			"id":                   id,
			"name":                 name,
			"slug":                 slug,
			"schema_name":          "tenant_" + id,
			"is_active":            true,
			"onboarding_completed": onboardingComplete,
			"settings": map[string]any{
				"country_code": "EE",
				"timezone":     "America/Toronto",
				"email":        email,
			},
			"created_at": "2026-03-12T00:00:00Z",
			"updated_at": "2026-03-12T00:00:00Z",
		}
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1":
			_ = json.NewEncoder(w).Encode(tenantResponse("tenant-1", "Alpha", "alpha", "finance@example.com", false))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants":
			var req tenant.CreateTenantRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "Beta", req.Name)
			assert.Equal(t, "beta", req.Slug)
			require.NotNil(t, req.Settings)
			assert.Equal(t, "EE", req.Settings.CountryCode)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(tenantResponse("tenant-2", "Beta", "beta", "", false))
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/tenants/tenant-1":
			var req tenant.UpdateTenantRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			require.NotNil(t, req.Name)
			assert.Equal(t, "Alpha Finance", *req.Name)
			require.NotNil(t, req.Settings)
			assert.Equal(t, "finance@example.com", req.Settings.Email)
			_ = json.NewEncoder(w).Encode(tenantResponse("tenant-1", "Alpha Finance", "alpha", "finance@example.com", false))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/complete-onboarding":
			_ = json.NewEncoder(w).Encode(map[string]bool{"success": true})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/audit-events":
			assert.Equal(t, "2", r.URL.Query().Get("limit"))
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"id":            "audit-1",
				"tenant_id":     "tenant-1",
				"actor_user_id": "user-1",
				"action":        tenant.AuditActionUserRoleUpdated,
				"target_type":   tenant.AuditTargetUser,
				"target_id":     "user-2",
				"target_email":  "target@example.com",
				"metadata": map[string]string{
					"previous_role": tenant.RoleViewer,
					"new_role":      tenant.RoleAccountant,
				},
				"created_at": "2026-03-12T00:00:00Z",
			}})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	t.Setenv("OA_BASE_URL", server.URL)

	app, stdout, _ := newTestCLIApp()

	err := app.run(context.Background(), []string{"tenant", "get"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Tenant Alpha")

	stdout.Reset()
	err = app.run(context.Background(), []string{"tenant", "create", "--name", "Beta", "--slug", "beta", "--settings-json", `{"country_code":"EE","timezone":"America/Toronto"}`})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Tenant Beta")

	stdout.Reset()
	err = app.run(context.Background(), []string{"tenant", "update", "--name", "Alpha Finance", "--settings-json", `{"email":"finance@example.com","timezone":"America/Toronto"}`})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Tenant Alpha Finance")
	assert.Contains(t, stdout.String(), "finance@example.com")

	stdout.Reset()
	err = app.run(context.Background(), []string{"tenant", "complete-onboarding"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Marked tenant tenant-1 onboarding complete")

	stdout.Reset()
	err = app.run(context.Background(), []string{"tenant", "audit-events", "--limit", "2"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), tenant.AuditActionUserRoleUpdated)
	assert.Contains(t, stdout.String(), "user:user-2")
}

func TestCLITenantValidationBranches(t *testing.T) {
	configureCLIEnv(t)
	app, stdout, _ := newTestCLIApp()
	ctx := context.Background()

	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{name: "create without token", args: []string{"tenant", "create"}, want: "no API token configured"},
		{name: "get without token", args: []string{"tenant", "get"}, want: "no API token configured"},
		{name: "update without token", args: []string{"tenant", "update"}, want: "no API token configured"},
		{name: "complete without token", args: []string{"tenant", "complete-onboarding"}, want: "no API token configured"},
		{name: "audit events without token", args: []string{"tenant", "audit-events"}, want: "no API token configured"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout.Reset()
			err := app.run(ctx, tc.args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
			assert.Empty(t, stdout.String())
		})
	}

	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    "https://placeholder.example.com",
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_saved_token",
	}))
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{name: "unknown subcommand", args: []string{"tenant", "archive"}, want: `unknown tenant subcommand "archive"`},
		{name: "create invalid flag", args: []string{"tenant", "create", "--bogus"}, want: "flag provided but not defined"},
		{name: "create missing name", args: []string{"tenant", "create", "--slug", "alpha"}, want: "name and slug are required"},
		{name: "create bad settings", args: []string{"tenant", "create", "--name", "Alpha", "--slug", "alpha", "--settings-json", "{"}, want: "unexpected end of JSON input"},
		{name: "get invalid flag", args: []string{"tenant", "get", "--bogus"}, want: "flag provided but not defined"},
		{name: "update invalid flag", args: []string{"tenant", "update", "--bogus"}, want: "flag provided but not defined"},
		{name: "update bad settings", args: []string{"tenant", "update", "--settings-json", "{"}, want: "unexpected end of JSON input"},
		{name: "update missing values", args: []string{"tenant", "update"}, want: "name, settings-json, or settings-file is required"},
		{name: "complete invalid flag", args: []string{"tenant", "complete-onboarding", "--bogus"}, want: "flag provided but not defined"},
		{name: "audit invalid flag", args: []string{"tenant", "audit-events", "--bogus"}, want: "flag provided but not defined"},
		{name: "audit invalid limit", args: []string{"tenant", "audit-events", "--limit", "0"}, want: "limit must be between 1 and 200"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout.Reset()
			err := app.run(ctx, tc.args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
			assert.Empty(t, stdout.String())
		})
	}
}

func TestCLITenantBranches(t *testing.T) {
	configureCLIEnv(t)
	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    "https://placeholder.example.com",
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_saved_token",
	}))

	settingsFile := writeTempCSV(t, "tenant-settings.json", `{"country_code":"EE","timezone":"America/Toronto","email":"ops@example.com"}`)
	requestCounts := map[string]int{}
	tenantResponse := func(id, name, slug string) map[string]any {
		return map[string]any{
			"id":                   id,
			"name":                 name,
			"slug":                 slug,
			"schema_name":          "tenant_" + id,
			"is_active":            true,
			"onboarding_completed": true,
			"settings": map[string]any{
				"country_code": "EE",
				"timezone":     "America/Toronto",
				"email":        "ops@example.com",
			},
			"created_at": "2026-03-12T00:00:00Z",
			"updated_at": "2026-03-12T00:00:00Z",
		}
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))

		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants":
			requestCounts["create"]++
			var req tenant.CreateTenantRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "Beta", req.Name)
			assert.Equal(t, "beta", req.Slug)
			require.NotNil(t, req.Settings)
			assert.Equal(t, "ops@example.com", req.Settings.Email)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(tenantResponse("tenant-2", "Beta", "beta"))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-2":
			requestCounts["get"]++
			_ = json.NewEncoder(w).Encode(tenantResponse("tenant-2", "Beta", "beta"))
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/tenants/tenant-2":
			requestCounts["update"]++
			var req tenant.UpdateTenantRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Nil(t, req.Name)
			require.NotNil(t, req.Settings)
			assert.Equal(t, "ops@example.com", req.Settings.Email)
			_ = json.NewEncoder(w).Encode(tenantResponse("tenant-2", "Beta", "beta"))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-2/complete-onboarding":
			requestCounts["complete"]++
			_ = json.NewEncoder(w).Encode(map[string]bool{"success": true})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-2/audit-events":
			requestCounts["audit"]++
			assert.Equal(t, "3", r.URL.Query().Get("limit"))
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"id":           "audit-json",
				"tenant_id":    "tenant-2",
				"action":       tenant.AuditActionTenantUpdated,
				"target_type":  tenant.AuditTargetTenant,
				"target_id":    "tenant-2",
				"target_email": "",
				"created_at":   "2026-03-12T00:00:00Z",
			}})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()
	t.Setenv("OA_BASE_URL", server.URL)

	app, stdout, _ := newTestCLIApp()
	ctx := context.Background()

	err := app.run(ctx, []string{"tenant", "create", "--name", " Beta ", "--slug", " beta ", "--settings-file", settingsFile, "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"id": "tenant-2"`)

	stdout.Reset()
	err = app.run(ctx, []string{"tenant", "get", "--id", " tenant-2 ", "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"name": "Beta"`)

	stdout.Reset()
	err = app.run(ctx, []string{"tenant", "update", "--id", " tenant-2 ", "--settings-file", settingsFile, "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"email": "ops@example.com"`)

	stdout.Reset()
	err = app.run(ctx, []string{"tenant", "complete-onboarding", "--id", " tenant-2 ", "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"success": true`)
	assert.Contains(t, stdout.String(), `"tenant_id": "tenant-2"`)

	stdout.Reset()
	err = app.run(ctx, []string{"tenant", "audit-events", "--id", " tenant-2 ", "--limit", "3", "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"id": "audit-json"`)

	assert.Equal(t, map[string]int{
		"create":   1,
		"get":      1,
		"update":   1,
		"complete": 1,
		"audit":    1,
	}, requestCounts)
}

func TestCLITenantAPIErrors(t *testing.T) {
	configureCLIEnv(t)
	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    "https://placeholder.example.com",
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_saved_token",
	}))

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))

		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants":
			var req tenant.CreateTenantRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "Error Tenant", req.Name)
			assert.Equal(t, "error-tenant", req.Slug)
			require.NotNil(t, req.Settings)
			assert.Equal(t, "ops@example.com", req.Settings.Email)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-error":
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/tenants/tenant-error":
			var req tenant.UpdateTenantRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			require.NotNil(t, req.Name)
			assert.Equal(t, "Updated Error Tenant", *req.Name)
			require.NotNil(t, req.Settings)
			assert.Equal(t, "ops@example.com", req.Settings.Email)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-error/complete-onboarding":
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-error/audit-events":
			assert.Equal(t, "2", r.URL.Query().Get("limit"))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}

		w.WriteHeader(http.StatusBadGateway)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "tenant backend unavailable"})
	}))
	defer server.Close()
	t.Setenv("OA_BASE_URL", server.URL)

	app, stdout, _ := newTestCLIApp()
	ctx := context.Background()
	settingsJSON := `{"email":"ops@example.com","timezone":"America/Toronto"}`
	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "create api error", args: []string{"tenant", "create", "--name", "Error Tenant", "--slug", "error-tenant", "--settings-json", settingsJSON}},
		{name: "get api error", args: []string{"tenant", "get", "--id", "tenant-error"}},
		{name: "update api error", args: []string{"tenant", "update", "--id", "tenant-error", "--name", "Updated Error Tenant", "--settings-json", settingsJSON}},
		{name: "complete api error", args: []string{"tenant", "complete-onboarding", "--id", "tenant-error"}},
		{name: "audit api error", args: []string{"tenant", "audit-events", "--id", "tenant-error", "--limit", "2"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout.Reset()
			err := app.run(ctx, tc.args)
			require.Error(t, err)
			assert.ErrorContains(t, err, "tenant backend unavailable")
			assert.Empty(t, stdout.String())
		})
	}
}

func TestCLIUsersCommands(t *testing.T) {
	configureCLIEnv(t)
	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    "https://placeholder.example.com",
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_saved_token",
	}))

	now := time.Now().UTC()
	activeSessionCreatedAt := now.Add(-7 * 24 * time.Hour).Format(time.RFC3339)
	activeSessionExpiresAt := now.Add(7 * 24 * time.Hour).Format(time.RFC3339)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/users":
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"tenant_id":  "tenant-1",
				"user_id":    "user-2",
				"role":       "viewer",
				"is_default": false,
				"is_active":  true,
				"created_at": "2026-03-12T00:00:00Z",
			}})
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/tenants/tenant-1/users/user-2/role":
			var req map[string]string
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "accountant", req["role"])
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "updated"})
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/tenants/tenant-1/users/user-2/status":
			var req map[string]bool
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.False(t, req["is_active"])
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "updated", "is_active": false})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/users/user-2/sessions":
			assert.Equal(t, "true", r.URL.Query().Get("include_inactive"))
			_ = json.NewEncoder(w).Encode([]map[string]string{
				{
					"id":         "session-1",
					"user_id":    "user-2",
					"created_at": activeSessionCreatedAt,
					"expires_at": activeSessionExpiresAt,
				},
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/tenants/tenant-1/users/user-2/sessions/session-1":
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "revoked"})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/tenants/tenant-1/users/user-2/sessions":
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "revoked"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/users/user-2/security-events":
			assert.Equal(t, "3", r.URL.Query().Get("limit"))
			_ = json.NewEncoder(w).Encode([]auth.SecurityAuditEvent{
				{
					ID:           "event-1",
					ActorUserID:  "user-2",
					ActorEmail:   "target@example.com",
					Action:       auth.SecurityAuditActionLogin,
					TargetUserID: "user-2",
					TargetEmail:  "target@example.com",
					CreatedAt:    time.Date(2026, 5, 30, 12, 0, 0, 0, time.UTC),
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/users/user-2/api-tokens":
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"id":           "token-1",
				"name":         "CLI",
				"token_prefix": "oa_token_123",
				"created_at":   "2026-03-12T00:00:00Z",
			}})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/tenants/tenant-1/users/user-2/api-tokens/token-1":
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "revoked"})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/tenants/tenant-1/users/user-2":
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "removed"})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	t.Setenv("OA_BASE_URL", server.URL)

	app, stdout, _ := newTestCLIApp()

	err := app.run(context.Background(), []string{"users", "list"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "user-2")
	assert.Contains(t, stdout.String(), "viewer")

	stdout.Reset()
	err = app.run(context.Background(), []string{"users", "update-role", "--id", "user-2", "--role", "accountant"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Updated user user-2 role to accountant")

	stdout.Reset()
	err = app.run(context.Background(), []string{"users", "update-role", "--id", "user-2", "--role", "owner"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "role must be one of")

	stdout.Reset()
	err = app.run(context.Background(), []string{"users", "set-status", "--id", "user-2", "--active", "false"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Updated user user-2 active status to false")

	stdout.Reset()
	err = app.run(context.Background(), []string{"users", "sessions", "--id", "user-2", "--include-inactive"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "session-1")
	assert.Contains(t, stdout.String(), "active")

	stdout.Reset()
	err = app.run(context.Background(), []string{"users", "security-events", "--id", "user-2", "--limit", "3"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), auth.SecurityAuditActionLogin)
	assert.Contains(t, stdout.String(), "target@example.com")

	stdout.Reset()
	err = app.run(context.Background(), []string{"users", "api-tokens", "--id", "user-2"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "token-1")
	assert.Contains(t, stdout.String(), "CLI")

	stdout.Reset()
	err = app.run(context.Background(), []string{"users", "revoke-api-token", "--id", "user-2", "--token-id", "token-1"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Revoked API token token-1 for user user-2")

	stdout.Reset()
	err = app.run(context.Background(), []string{"users", "revoke-session", "--id", "user-2", "--session-id", "session-1"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Revoked refresh session session-1 for user user-2")

	stdout.Reset()
	err = app.run(context.Background(), []string{"users", "revoke-all-sessions", "--id", "user-2"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Revoked all refresh sessions for user user-2")

	stdout.Reset()
	err = app.run(context.Background(), []string{"users", "remove", "--id", "user-2"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Removed user user-2")
}

func TestCLIUsersBranches(t *testing.T) {
	configureCLIEnv(t)
	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    "https://placeholder.example.com",
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_saved_token",
	}))

	app, stdout, _ := newTestCLIApp()
	validationCases := []struct {
		name string
		args []string
		want string
	}{
		{name: "missing subcommand", args: []string{"users"}, want: "users subcommand required"},
		{name: "unknown subcommand", args: []string{"users", "unknown"}, want: `unknown users subcommand "unknown"`},
		{name: "list bad flag", args: []string{"users", "list", "--unknown"}, want: "flag provided but not defined"},
		{name: "update role bad flag", args: []string{"users", "update-role", "--unknown"}, want: "flag provided but not defined"},
		{name: "update role missing id", args: []string{"users", "update-role", "--role", "viewer"}, want: "id and role are required"},
		{name: "update role missing role", args: []string{"users", "update-role", "--id", "user-branch"}, want: "id and role are required"},
		{name: "update role invalid role", args: []string{"users", "update-role", "--id", "user-branch", "--role", "owner"}, want: "role must be one of"},
		{name: "set status bad flag", args: []string{"users", "set-status", "--unknown"}, want: "flag provided but not defined"},
		{name: "set status missing id", args: []string{"users", "set-status", "--active", "true"}, want: "id and active are required"},
		{name: "set status missing active", args: []string{"users", "set-status", "--id", "user-branch"}, want: "id and active are required"},
		{name: "set status invalid active", args: []string{"users", "set-status", "--id", "user-branch", "--active", "sometimes"}, want: "parse active"},
		{name: "sessions bad flag", args: []string{"users", "sessions", "--unknown"}, want: "flag provided but not defined"},
		{name: "sessions missing id", args: []string{"users", "sessions", "--id", " "}, want: "id is required"},
		{name: "security events bad flag", args: []string{"users", "security-events", "--unknown"}, want: "flag provided but not defined"},
		{name: "security events missing id", args: []string{"users", "security-events", "--limit", "2"}, want: "id is required"},
		{name: "security events invalid lower limit", args: []string{"users", "security-events", "--id", "user-branch", "--limit", "0"}, want: "limit must be between 1 and 200"},
		{name: "security events invalid upper limit", args: []string{"users", "security-events", "--id", "user-branch", "--limit", "201"}, want: "limit must be between 1 and 200"},
		{name: "api tokens bad flag", args: []string{"users", "api-tokens", "--unknown"}, want: "flag provided but not defined"},
		{name: "api tokens missing id", args: []string{"users", "api-tokens", "--id", " "}, want: "id is required"},
		{name: "revoke api token bad flag", args: []string{"users", "revoke-api-token", "--unknown"}, want: "flag provided but not defined"},
		{name: "revoke api token missing token", args: []string{"users", "revoke-api-token", "--id", "user-branch"}, want: "id and token-id are required"},
		{name: "revoke session bad flag", args: []string{"users", "revoke-session", "--unknown"}, want: "flag provided but not defined"},
		{name: "revoke session missing session", args: []string{"users", "revoke-session", "--id", "user-branch"}, want: "id and session-id are required"},
		{name: "revoke all sessions bad flag", args: []string{"users", "revoke-all-sessions", "--unknown"}, want: "flag provided but not defined"},
		{name: "revoke all sessions missing id", args: []string{"users", "revoke-all-sessions", "--id", " "}, want: "id is required"},
		{name: "remove bad flag", args: []string{"users", "remove", "--unknown"}, want: "flag provided but not defined"},
		{name: "remove missing id", args: []string{"users", "remove", "--id", " "}, want: "id is required"},
	}
	for _, tc := range validationCases {
		t.Run(tc.name, func(t *testing.T) {
			stdout.Reset()
			err := app.run(context.Background(), tc.args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}

	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	expiresAt := now.Add(24 * time.Hour)
	lastUsedAt := now.Add(-time.Hour)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/users":
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"tenant_id":  "tenant-1",
				"user_id":    "user-branch",
				"role":       "admin",
				"is_default": true,
				"is_active":  false,
				"created_at": "2026-06-01T12:00:00Z",
			}})
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/tenants/tenant-1/users/user-branch/role":
			var req map[string]string
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "viewer", req["role"])
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "updated"})
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/tenants/tenant-1/users/user-branch/status":
			var req map[string]bool
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.True(t, req["is_active"])
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "updated", "is_active": true})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/users/user-branch/sessions":
			assert.Empty(t, r.URL.Query().Get("include_inactive"))
			_ = json.NewEncoder(w).Encode([]refreshSession{{
				ID:         "session-branch",
				UserID:     "user-branch",
				CreatedAt:  now,
				LastUsedAt: &lastUsedAt,
				ExpiresAt:  expiresAt,
			}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/users/user-branch/security-events":
			switch r.URL.Query().Get("limit") {
			case "2":
				_ = json.NewEncoder(w).Encode([]auth.SecurityAuditEvent{{
					ID:           "event-branch",
					ActorUserID:  "user-branch",
					ActorEmail:   "branch@example.com",
					Action:       auth.SecurityAuditActionLogin,
					TargetUserID: "user-branch",
					RequestIP:    "203.0.113.10",
					Metadata:     map[string]string{"source": "cli"},
					CreatedAt:    now,
				}})
			case "4":
				_ = json.NewEncoder(w).Encode([]auth.SecurityAuditEvent{})
			default:
				t.Fatalf("unexpected security-events limit: %s", r.URL.Query().Get("limit"))
			}
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/users/user-branch/api-tokens":
			_ = json.NewEncoder(w).Encode([]apitoken.APIToken{{
				ID:          "token-branch",
				TenantID:    "tenant-1",
				UserID:      "user-branch",
				Name:        "Branch token",
				TokenPrefix: "oa_branch",
				LastUsedAt:  &lastUsedAt,
				ExpiresAt:   &expiresAt,
				CreatedAt:   now,
			}})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/tenants/tenant-1/users/user-branch/api-tokens/token-branch":
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "revoked"})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/tenants/tenant-1/users/user-branch/sessions/session-branch":
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "revoked"})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/tenants/tenant-1/users/user-branch/sessions":
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "revoked"})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/tenants/tenant-1/users/user-branch":
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "removed"})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	t.Setenv("OA_BASE_URL", server.URL)

	stdout.Reset()
	err := app.run(context.Background(), []string{"users", "list", "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"user_id": "user-branch"`)
	assert.Contains(t, stdout.String(), `"is_default": true`)

	stdout.Reset()
	err = app.run(context.Background(), []string{"users", "update-role", "--id", " user-branch ", "--role", " viewer "})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Updated user user-branch role to viewer")

	stdout.Reset()
	err = app.run(context.Background(), []string{"users", "set-status", "--id", " user-branch ", "--active", " true "})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Updated user user-branch active status to true")

	stdout.Reset()
	err = app.run(context.Background(), []string{"users", "sessions", "--id", " user-branch ", "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"id": "session-branch"`)
	assert.Contains(t, stdout.String(), `"last_used_at": "2026-06-01T11:00:00Z"`)

	stdout.Reset()
	err = app.run(context.Background(), []string{"users", "security-events", "--id", " user-branch ", "--limit", "2", "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"id": "event-branch"`)
	assert.Contains(t, stdout.String(), `"request_ip": "203.0.113.10"`)

	stdout.Reset()
	err = app.run(context.Background(), []string{"users", "security-events", "--id", "user-branch", "--limit", "4"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "No security audit events found")

	stdout.Reset()
	err = app.run(context.Background(), []string{"users", "api-tokens", "--id", " user-branch ", "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"id": "token-branch"`)
	assert.Contains(t, stdout.String(), `"token_prefix": "oa_branch"`)

	stdout.Reset()
	err = app.run(context.Background(), []string{"users", "revoke-api-token", "--id", " user-branch ", "--token-id", " token-branch "})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Revoked API token token-branch for user user-branch")

	stdout.Reset()
	err = app.run(context.Background(), []string{"users", "revoke-session", "--id", " user-branch ", "--session-id", " session-branch "})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Revoked refresh session session-branch for user user-branch")

	stdout.Reset()
	err = app.run(context.Background(), []string{"users", "revoke-all-sessions", "--id", " user-branch "})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Revoked all refresh sessions for user user-branch")

	stdout.Reset()
	err = app.run(context.Background(), []string{"users", "remove", "--id", " user-branch "})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Removed user user-branch")
}

func TestCLIUsersAuthAndAPIErrorBranches(t *testing.T) {
	configureCLIEnv(t)

	app, stdout, _ := newTestCLIApp()
	err := app.run(context.Background(), []string{"users", "list"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no API token configured")
	assert.Empty(t, stdout.String())

	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:  "https://placeholder.example.com",
		APIToken: "oa_saved_token",
	}))
	err = app.run(context.Background(), []string{"users", "list"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no tenant configured")
	assert.Empty(t, stdout.String())

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "tenant user API unavailable"})
	}))
	defer server.Close()

	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    server.URL,
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_saved_token",
	}))

	errorCases := []struct {
		name string
		args []string
	}{
		{name: "list", args: []string{"users", "list"}},
		{name: "update role", args: []string{"users", "update-role", "--id", "user-branch", "--role", "viewer"}},
		{name: "set status", args: []string{"users", "set-status", "--id", "user-branch", "--active", "true"}},
		{name: "sessions", args: []string{"users", "sessions", "--id", "user-branch"}},
		{name: "security events", args: []string{"users", "security-events", "--id", "user-branch"}},
		{name: "api tokens", args: []string{"users", "api-tokens", "--id", "user-branch"}},
		{name: "revoke api token", args: []string{"users", "revoke-api-token", "--id", "user-branch", "--token-id", "token-branch"}},
		{name: "revoke session", args: []string{"users", "revoke-session", "--id", "user-branch", "--session-id", "session-branch"}},
		{name: "revoke all sessions", args: []string{"users", "revoke-all-sessions", "--id", "user-branch"}},
		{name: "remove", args: []string{"users", "remove", "--id", "user-branch"}},
	}
	for _, tc := range errorCases {
		t.Run(tc.name, func(t *testing.T) {
			stdout.Reset()
			err := app.run(context.Background(), tc.args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "tenant user API unavailable")
			assert.Empty(t, stdout.String())
		})
	}
}

func TestCLIInvitationCommands(t *testing.T) {
	configureCLIEnv(t)
	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    "https://placeholder.example.com",
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_saved_token",
	}))

	invitationResponse := cliInvitationPayload("inv-1", "new@example.com", tenant.RoleAccountant)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasPrefix(r.URL.Path, "/api/v1/tenants/") {
			require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))
		} else {
			assert.Empty(t, r.Header.Get("Authorization"))
		}

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/invitations":
			_ = json.NewEncoder(w).Encode([]map[string]any{invitationResponse})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/invitations":
			var req tenant.CreateInvitationRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "new@example.com", req.Email)
			assert.Equal(t, tenant.RoleAccountant, req.Role)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(invitationResponse)
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/tenants/tenant-1/invitations/inv-1":
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "revoked"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/invitations/public-token":
			_ = json.NewEncoder(w).Encode(invitationResponse)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/invitations/accept":
			var req tenant.AcceptInvitationRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "public-token", req.Token)
			assert.Equal(t, "secret", req.Password)
			assert.Equal(t, "New User", req.Name)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tenant": map[string]any{
					"id":   "tenant-1",
					"name": "Alpha",
					"slug": "alpha",
					"settings": map[string]any{
						"country_code": "EE",
						"timezone":     "America/Toronto",
					},
					"is_active":  true,
					"created_at": "2026-03-12T00:00:00Z",
					"updated_at": "2026-03-12T00:00:00Z",
				},
				"role":       "accountant",
				"is_default": false,
			})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	t.Setenv("OA_BASE_URL", server.URL)

	app, stdout, _ := newTestCLIApp()

	err := app.run(context.Background(), []string{"invitations", "list"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "new@example.com")

	stdout.Reset()
	err = app.run(context.Background(), []string{"invitations", "create", "--email", "new@example.com", "--role", "accountant"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Invited new@example.com as accountant")

	stdout.Reset()
	err = app.run(context.Background(), []string{"invitations", "revoke", "--id", "inv-1"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Revoked invitation inv-1")

	stdout.Reset()
	err = app.run(context.Background(), []string{"invitations", "get", "--token", "public-token", "--base-url", server.URL})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "new@example.com")

	stdout.Reset()
	err = app.run(context.Background(), []string{"invitations", "accept", "--token", "public-token", "--name", "New User", "--password", "secret", "--base-url", server.URL})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Joined tenant Alpha")
}

func TestCLIInvitationBranches(t *testing.T) {
	configureCLIEnv(t)
	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    "https://placeholder.example.com",
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_saved_token",
	}))

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasPrefix(r.URL.Path, "/api/v1/tenants/") {
			require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))
		} else {
			assert.Empty(t, r.Header.Get("Authorization"))
		}

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/invitations":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				cliInvitationPayload("inv-branch", "branch@example.com", tenant.RoleViewer),
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/invitations":
			var req tenant.CreateInvitationRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "branch@example.com", req.Email)
			assert.Equal(t, tenant.RoleAdmin, req.Role)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(cliInvitationPayload("inv-branch", req.Email, req.Role))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/tenants/tenant-1/invitations/inv-branch":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/invitations/public-branch":
			_ = json.NewEncoder(w).Encode(cliInvitationPayload("inv-branch", "branch@example.com", tenant.RoleAdmin))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/invitations/accept":
			var req tenant.AcceptInvitationRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "public-branch", req.Token)
			assert.Equal(t, "stdin-secret", req.Password)
			assert.Equal(t, "Branch User", req.Name)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tenant": map[string]any{
					"id":   "tenant-1",
					"name": "Alpha",
					"slug": "alpha",
					"settings": map[string]any{
						"country_code": "EE",
						"timezone":     "America/Toronto",
					},
					"is_active":  true,
					"created_at": "2026-03-12T00:00:00Z",
					"updated_at": "2026-03-12T00:00:00Z",
				},
				"role":       tenant.RoleAdmin,
				"is_default": true,
			})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()
	t.Setenv("OA_BASE_URL", server.URL)

	app, stdout, _ := newTestCLIApp()

	validationCases := []struct {
		name string
		args []string
		want string
	}{
		{name: "missing subcommand", args: []string{"invitations"}, want: "invitations subcommand required"},
		{name: "unknown subcommand", args: []string{"invitations", "unknown"}, want: `unknown invitations subcommand "unknown"`},
		{name: "list bad flag", args: []string{"invitations", "list", "--unknown"}, want: "flag provided but not defined"},
		{name: "create missing email", args: []string{"invitations", "create", "--role", tenant.RoleViewer}, want: "email and role are required"},
		{name: "create missing role", args: []string{"invitations", "create", "--email", "branch@example.com", "--role", " "}, want: "email and role are required"},
		{name: "create bad flag", args: []string{"invitations", "create", "--unknown"}, want: "flag provided but not defined"},
		{name: "revoke missing id", args: []string{"invitations", "revoke"}, want: "id is required"},
		{name: "revoke bad flag", args: []string{"invitations", "revoke", "--unknown"}, want: "flag provided but not defined"},
		{name: "get missing token", args: []string{"invitations", "get"}, want: "token is required"},
		{name: "get bad flag", args: []string{"invitations", "get", "--unknown"}, want: "flag provided but not defined"},
		{name: "accept missing token", args: []string{"invitations", "accept", "--name", "Branch User"}, want: "token is required"},
		{name: "accept bad flag", args: []string{"invitations", "accept", "--unknown"}, want: "flag provided but not defined"},
	}
	for _, tc := range validationCases {
		t.Run(tc.name, func(t *testing.T) {
			stdout.Reset()
			err := app.run(context.Background(), tc.args)
			require.Error(t, err)
			assert.ErrorContains(t, err, tc.want)
		})
	}

	originalStdin := os.Stdin
	t.Cleanup(func() {
		os.Stdin = originalStdin
	})
	emptyReader, emptyWriter, err := os.Pipe()
	require.NoError(t, err)
	require.NoError(t, emptyWriter.Close())
	os.Stdin = emptyReader
	err = app.run(context.Background(), []string{"invitations", "accept", "--token", "public-branch", "--password-stdin"})
	require.Error(t, err)
	assert.ErrorContains(t, err, "password from stdin is empty")
	os.Stdin = originalStdin

	stdout.Reset()
	err = app.run(context.Background(), []string{"invitations", "list", "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"email": "branch@example.com"`)

	stdout.Reset()
	err = app.run(context.Background(), []string{"invitations", "create", "--email", " branch@example.com ", "--role", " admin ", "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"role": "admin"`)

	stdout.Reset()
	err = app.run(context.Background(), []string{"invitations", "revoke", "--id", " inv-branch "})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Revoked invitation inv-branch")

	stdout.Reset()
	err = app.run(context.Background(), []string{"invitations", "get", "--token", " public-branch ", "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"email": "branch@example.com"`)

	stdinReader, stdinWriter, err := os.Pipe()
	require.NoError(t, err)
	_, err = stdinWriter.WriteString("stdin-secret\n")
	require.NoError(t, err)
	require.NoError(t, stdinWriter.Close())
	os.Stdin = stdinReader

	stdout.Reset()
	err = app.run(context.Background(), []string{"invitations", "accept", "--token", " public-branch ", "--name", " Branch User ", "--password-stdin", "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"role": "admin"`)
	assert.Contains(t, stdout.String(), `"is_default": true`)
}

func TestCLIInvitationAuthAndPublicClientBranches(t *testing.T) {
	configureCLIEnv(t)
	app, stdout, _ := newTestCLIApp()
	ctx := context.Background()

	for _, tt := range []struct {
		name string
		args []string
	}{
		{name: "list auth error", args: []string{"invitations", "list"}},
		{name: "create auth error", args: []string{"invitations", "create", "--email", "branch@example.com", "--role", tenant.RoleViewer}},
		{name: "revoke auth error", args: []string{"invitations", "revoke", "--id", "inv-branch"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			stdout.Reset()
			err := app.run(ctx, tt.args)
			require.Error(t, err)
			assert.ErrorContains(t, err, "no API token configured")
			assert.Empty(t, stdout.String())
		})
	}

	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	for _, tt := range []struct {
		name string
		args []string
	}{
		{name: "get public config error", args: []string{"invitations", "get", "--token", "public-branch"}},
		{name: "accept public config error", args: []string{"invitations", "accept", "--token", "public-branch"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			stdout.Reset()
			err := app.run(ctx, tt.args)
			require.Error(t, err)
			assert.ErrorContains(t, err, "resolve user config dir")
			assert.Empty(t, stdout.String())
		})
	}
}

func TestCLIInvitationAPIErrorBranches(t *testing.T) {
	configureCLIEnv(t)
	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    "https://placeholder.example.com",
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_saved_token",
	}))

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasPrefix(r.URL.Path, "/api/v1/tenants/") {
			require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))
		} else {
			assert.Empty(t, r.Header.Get("Authorization"))
		}

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/invitations":
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/invitations":
			var req tenant.CreateInvitationRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "error@example.com", req.Email)
			assert.Equal(t, tenant.RoleAccountant, req.Role)
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/tenants/tenant-1/invitations/inv-error":
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/invitations/public-error":
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/invitations/accept":
			var req tenant.AcceptInvitationRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "public-error", req.Token)
			assert.Equal(t, "Accepted User", req.Name)
			assert.Equal(t, "invite-secret", req.Password)
		default:
			t.Fatalf("unexpected invitation error request: %s %s", r.Method, r.URL.String())
		}

		w.WriteHeader(http.StatusBadGateway)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "invitation service unavailable"})
	}))
	defer server.Close()
	t.Setenv("OA_BASE_URL", server.URL)

	app, stdout, _ := newTestCLIApp()
	ctx := context.Background()
	for _, tt := range []struct {
		name string
		args []string
	}{
		{name: "list API error", args: []string{"invitations", "list"}},
		{name: "create API error", args: []string{"invitations", "create", "--email", "error@example.com", "--role", tenant.RoleAccountant}},
		{name: "revoke API error", args: []string{"invitations", "revoke", "--id", "inv-error"}},
		{name: "get API error", args: []string{"invitations", "get", "--token", "public-error", "--base-url", server.URL}},
		{name: "accept API error", args: []string{"invitations", "accept", "--token", "public-error", "--name", "Accepted User", "--password", "invite-secret", "--base-url", server.URL}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			stdout.Reset()
			err := app.run(ctx, tt.args)
			require.Error(t, err)
			assert.ErrorContains(t, err, "invitation service unavailable")
			assert.Empty(t, stdout.String())
		})
	}
}

func TestCLIPluginCommands(t *testing.T) {
	configureCLIEnv(t)
	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    "https://placeholder.example.com",
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_saved_token",
	}))

	const pluginID = "11111111-1111-1111-1111-111111111111"
	const tenantUUID = "22222222-2222-2222-2222-222222222222"
	const tenantPluginID = "33333333-3333-3333-3333-333333333333"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/plugins":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				tenantPluginPayload(tenantPluginID, tenantUUID, pluginID, "vat-tools", "VAT Tools", true, map[string]any{"threshold": 5}),
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/plugins/"+pluginID+"/enable":
			var req plugin.TenantPluginSettingsRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.JSONEq(t, `{"threshold":5}`, string(req.Settings))
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "enabled"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/plugins/"+pluginID+"/disable":
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "disabled"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/plugins/"+pluginID+"/settings":
			_, _ = w.Write([]byte(`{"threshold":5}`))
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/tenants/tenant-1/plugins/"+pluginID+"/settings":
			var settings map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&settings))
			assert.Equal(t, float64(8), settings["threshold"])
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "updated"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/plugins/"+pluginID+"/runtime/status":
			assert.Equal(t, "dry_run=true", r.URL.RawQuery)
			var req map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, true, req["ok"])
			_ = json.NewEncoder(w).Encode(map[string]any{"handled": true})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	t.Setenv("OA_BASE_URL", server.URL)

	app, stdout, _ := newTestCLIApp()

	err := app.run(context.Background(), []string{"plugins", "list"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "VAT Tools")

	stdout.Reset()
	err = app.run(context.Background(), []string{"plugins", "enable", "--id", pluginID, "--settings-json", `{"threshold":5}`})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Enabled tenant plugin")

	stdout.Reset()
	err = app.run(context.Background(), []string{"plugins", "settings", "get", "--id", pluginID})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"threshold": 5`)

	stdout.Reset()
	err = app.run(context.Background(), []string{"plugins", "settings", "update", "--id", pluginID, "--settings-json", `{"threshold":8}`})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Updated tenant plugin")

	stdout.Reset()
	err = app.run(context.Background(), []string{"plugins", "runtime", "invoke", "--id", pluginID, "--method", "post", "--path", "/status", "--query", "dry_run=true", "--body-json", `{"ok":true}`})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"handled":true`)

	stdout.Reset()
	err = app.run(context.Background(), []string{"plugins", "disable", "--id", pluginID})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Disabled tenant plugin")
}

func TestCLIPluginRuntimeInvokeMethodVariants(t *testing.T) {
	configureCLIEnv(t)
	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    "https://placeholder.example.com",
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_saved_token",
	}))

	const pluginID = "11111111-1111-1111-1111-111111111111"
	seen := map[string]bool{
		http.MethodPost:   false,
		http.MethodPut:    false,
		http.MethodPatch:  false,
		http.MethodDelete: false,
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))
		require.Equal(t, "*/*", r.Header.Get("Accept"))

		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/plugins/"+pluginID+"/runtime/import/payments":
			seen[http.MethodPost] = true
			require.Equal(t, "source=file", r.URL.RawQuery)
			require.Equal(t, "application/json", r.Header.Get("Content-Type"))
			var req map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "file", req["mode"])
			_ = json.NewEncoder(w).Encode(map[string]string{"method": http.MethodPost, "source": "body-file"})
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/tenants/tenant-1/plugins/"+pluginID+"/runtime/settings/update":
			seen[http.MethodPut] = true
			require.Equal(t, "force=true&source=cli", r.URL.RawQuery)
			require.Equal(t, "application/json", r.Header.Get("Content-Type"))
			var req map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "strict", req["mode"])
			_ = json.NewEncoder(w).Encode(map[string]string{"method": http.MethodPut})
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/tenants/tenant-1/plugins/"+pluginID+"/runtime/settings/partial":
			seen[http.MethodPatch] = true
			require.Equal(t, "dry_run=false", r.URL.RawQuery)
			require.Equal(t, "application/json", r.Header.Get("Content-Type"))
			var req map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "enabled", req["status"])
			_ = json.NewEncoder(w).Encode(map[string]string{"method": http.MethodPatch})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/tenants/tenant-1/plugins/"+pluginID+"/runtime/cache/item-1":
			seen[http.MethodDelete] = true
			require.Equal(t, "hard=true", r.URL.RawQuery)
			require.Equal(t, "application/json", r.Header.Get("Content-Type"))
			var req map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "expired", req["reason"])
			_ = json.NewEncoder(w).Encode(map[string]string{"method": http.MethodDelete})
		default:
			t.Fatalf("unexpected runtime request: %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
		}
	}))
	defer server.Close()

	t.Setenv("OA_BASE_URL", server.URL)

	app, stdout, _ := newTestCLIApp()
	bodyFile := filepath.Join(t.TempDir(), "runtime-body.json")
	require.NoError(t, os.WriteFile(bodyFile, []byte(`{"mode":"file"}`), 0o600))
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{
			name: "POST with body file",
			args: []string{"plugins", "runtime", "invoke", "--id", pluginID, "--method", "post", "--path", "/import/payments", "--query", "source=file", "--body-file", bodyFile},
			want: `"source":"body-file"`,
		},
		{
			name: "PUT with leading query marker",
			args: []string{"plugins", "runtime", "invoke", "--id", pluginID, "--method", "put", "--path", "/settings/update", "--query", "?force=true&source=cli", "--body-json", `{"mode":"strict"}`},
			want: `"method":"PUT"`,
		},
		{
			name: "PATCH with nested path",
			args: []string{"plugins", "runtime", "invoke", "--id", pluginID, "--method", "patch", "--path", "settings/partial", "--query", "dry_run=false", "--body-json", `{"status":"enabled"}`},
			want: `"method":"PATCH"`,
		},
		{
			name: "DELETE with body",
			args: []string{"plugins", "runtime", "invoke", "--id", pluginID, "--method", "delete", "--path", "cache/item-1", "--query", "?hard=true", "--body-json", `{"reason":"expired"}`},
			want: `"method":"DELETE"`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout.Reset()
			err := app.run(context.Background(), tc.args)
			require.NoError(t, err)
			assert.Contains(t, stdout.String(), tc.want)
		})
	}

	for method, wasSeen := range seen {
		assert.Truef(t, wasSeen, "expected runtime invocation for %s", method)
	}
}

func TestCLIPluginBranches(t *testing.T) {
	configureCLIEnv(t)
	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    "https://placeholder.example.com",
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_saved_token",
	}))

	const pluginID = "11111111-1111-1111-1111-111111111111"
	const tenantUUID = "22222222-2222-2222-2222-222222222222"
	const tenantPluginID = "33333333-3333-3333-3333-333333333333"

	app, stdout, _ := newTestCLIApp()
	validationCases := []struct {
		name string
		args []string
		want string
	}{
		{name: "unknown subcommand", args: []string{"plugins", "archive"}, want: `unknown plugins subcommand "archive"`},
		{name: "enable missing id", args: []string{"plugins", "enable"}, want: "id is required"},
		{name: "enable invalid settings json", args: []string{"plugins", "enable", "--id", pluginID, "--settings-json", "{"}, want: "parse JSON"},
		{name: "enable conflicting settings sources", args: []string{"plugins", "enable", "--id", pluginID, "--settings-json", `{}`, "--settings-file", "settings.json"}, want: "use either settings-json or settings-file"},
		{name: "disable missing id", args: []string{"plugins", "disable", "--id", " "}, want: "id is required"},
		{name: "runtime missing subcommand", args: []string{"plugins", "runtime"}, want: "plugins runtime subcommand required"},
		{name: "runtime unknown subcommand", args: []string{"plugins", "runtime", "archive"}, want: `unknown plugins runtime subcommand "archive"`},
		{name: "runtime invoke missing id", args: []string{"plugins", "runtime", "invoke", "--path", "/status"}, want: "id is required"},
		{name: "runtime invoke missing path", args: []string{"plugins", "runtime", "invoke", "--id", pluginID}, want: "path is required"},
		{name: "runtime invoke unsupported method", args: []string{"plugins", "runtime", "invoke", "--id", pluginID, "--path", "/status", "--method", "trace"}, want: "unsupported method"},
		{name: "runtime invoke invalid body json", args: []string{"plugins", "runtime", "invoke", "--id", pluginID, "--path", "/status", "--body-json", "{"}, want: "parse JSON"},
	}
	for _, tc := range validationCases {
		t.Run(tc.name, func(t *testing.T) {
			stdout.Reset()
			err := app.run(context.Background(), tc.args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}

	settingsFile := writeTempCSV(t, "tenant-plugin-settings.json", `{"threshold":9,"mode":"strict"}`)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/plugins":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				tenantPluginPayload(tenantPluginID, tenantUUID, pluginID, "branch-plugin", "Branch Plugin", false, map[string]any{"threshold": 7}),
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/plugins/"+pluginID+"/enable":
			var req plugin.TenantPluginSettingsRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.JSONEq(t, `{"threshold":9,"mode":"strict"}`, string(req.Settings))
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "enabled"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/plugins/"+pluginID+"/disable":
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "disabled"})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()
	t.Setenv("OA_BASE_URL", server.URL)

	stdout.Reset()
	err := app.run(context.Background(), []string{"plugins", "list", "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"display_name": "Branch Plugin"`)
	assert.Contains(t, stdout.String(), `"is_enabled": false`)

	stdout.Reset()
	err = app.run(context.Background(), []string{"plugins", "enable", "--id", " " + pluginID + " ", "--settings-file", settingsFile})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Enabled tenant plugin "+pluginID)

	stdout.Reset()
	err = app.run(context.Background(), []string{"plugins", "disable", "--id", " " + pluginID + " "})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Disabled tenant plugin "+pluginID)
}

func TestCLIPluginRoutingAndAPIErrorBranches(t *testing.T) {
	configureCLIEnv(t)
	app, stdout, _ := newTestCLIApp()
	ctx := context.Background()

	err := app.run(ctx, []string{"plugins", "list"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no API token configured")
	assert.Empty(t, stdout.String())

	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    "https://placeholder.example.com",
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_saved_token",
	}))

	for _, tt := range []struct {
		name string
		args []string
	}{
		{name: "list bad flag", args: []string{"plugins", "list", "--bogus"}},
		{name: "enable bad flag", args: []string{"plugins", "enable", "--bogus"}},
		{name: "disable bad flag", args: []string{"plugins", "disable", "--bogus"}},
		{name: "runtime invoke bad flag", args: []string{"plugins", "runtime", "invoke", "--bogus"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			stdout.Reset()
			err := app.run(ctx, tt.args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "flag provided but not defined")
			assert.Empty(t, stdout.String())
		})
	}

	const pluginID = "11111111-1111-1111-1111-111111111111"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/plugins",
			r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/plugins/"+pluginID+"/enable",
			r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/plugins/"+pluginID+"/disable",
			r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/plugins/"+pluginID+"/runtime/error":
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "plugin service unavailable"})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()
	t.Setenv("OA_BASE_URL", server.URL)

	for _, tt := range []struct {
		name string
		args []string
	}{
		{name: "list API error", args: []string{"plugins", "list"}},
		{name: "enable API error", args: []string{"plugins", "enable", "--id", pluginID}},
		{name: "disable API error", args: []string{"plugins", "disable", "--id", pluginID}},
		{name: "runtime invoke API error", args: []string{"plugins", "runtime", "invoke", "--id", pluginID, "--path", "/error"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			stdout.Reset()
			err := app.run(ctx, tt.args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "plugin service unavailable")
			assert.Empty(t, stdout.String())
		})
	}
}

func TestCLIPluginRuntimeOutputBranches(t *testing.T) {
	configureCLIEnv(t)
	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    "https://placeholder.example.com",
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_saved_token",
	}))

	const pluginID = "11111111-1111-1111-1111-111111111111"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/plugins/"+pluginID+"/runtime/empty":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/plugins/"+pluginID+"/runtime/text":
			_, _ = w.Write([]byte("runtime text"))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/plugins/"+pluginID+"/runtime/write-error":
			_, _ = w.Write([]byte("runtime write error"))
		default:
			t.Fatalf("unexpected runtime request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()
	t.Setenv("OA_BASE_URL", server.URL)

	app, stdout, _ := newTestCLIApp()
	err := app.run(context.Background(), []string{"plugins", "runtime", "invoke", "--id", pluginID, "--path", "/empty"})
	require.NoError(t, err)
	assert.Empty(t, stdout.String())

	stdout.Reset()
	err = app.run(context.Background(), []string{"plugins", "runtime", "invoke", "--id", pluginID, "--path", "/text"})
	require.NoError(t, err)
	assert.Equal(t, "runtime text\n", stdout.String())

	stderr := &strings.Builder{}
	failingApp := &cliApp{stdout: failingWriter{}, stderr: stderr}
	err = failingApp.run(context.Background(), []string{"plugins", "runtime", "invoke", "--id", pluginID, "--path", "/write-error"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "write failed")
	assert.Empty(t, stderr.String())
}

func TestCLIPluginSettingsBranches(t *testing.T) {
	configureCLIEnv(t)
	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    "https://placeholder.example.com",
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_saved_token",
	}))

	const pluginID = "11111111-1111-1111-1111-111111111111"
	app, stdout, _ := newTestCLIApp()
	cfg := &cliConfig{TenantID: "tenant-1"}

	for _, tt := range []struct {
		name     string
		args     []string
		wantText string
	}{
		{name: "missing subcommand", args: nil, wantText: "plugins settings subcommand required"},
		{name: "get bad flag", args: []string{"get", "--bogus"}, wantText: "flag provided but not defined"},
		{name: "get missing id", args: []string{"get"}, wantText: "id is required"},
		{name: "update bad flag", args: []string{"update", "--bogus"}, wantText: "flag provided but not defined"},
		{name: "update missing id", args: []string{"update"}, wantText: "id is required"},
		{name: "update missing settings", args: []string{"update", "--id", pluginID}, wantText: "settings-json or settings-file is required"},
		{name: "update conflicting settings sources", args: []string{"update", "--id", pluginID, "--settings-json", `{"a":1}`, "--settings-file", "settings.json"}, wantText: "use either settings-json or settings-file"},
		{name: "unknown subcommand", args: []string{"reset"}, wantText: `unknown plugins settings subcommand "reset"`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := app.runPluginSettings(context.Background(), cfg, nil, tt.args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantText)
		})
	}

	settingsFile := writeTempCSV(t, "plugin-settings.json", `{"threshold":9,"mode":"strict"}`)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/plugins/"+pluginID+"/settings":
			_, _ = w.Write([]byte(`raw-non-json-settings`))
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/tenants/tenant-1/plugins/"+pluginID+"/settings":
			var settings map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&settings))
			assert.Equal(t, float64(9), settings["threshold"])
			assert.Equal(t, "strict", settings["mode"])
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "updated"})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()
	t.Setenv("OA_BASE_URL", server.URL)

	err := app.run(context.Background(), []string{"plugins", "settings", "get", "--id", pluginID})
	require.NoError(t, err)
	assert.Equal(t, "raw-non-json-settings\n", stdout.String())

	stdout.Reset()
	err = app.run(context.Background(), []string{"plugins", "settings", "update", "--id", pluginID, "--settings-file", settingsFile})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Updated tenant plugin")
}

func TestCLIPluginSettingsAPIErrorBranches(t *testing.T) {
	configureCLIEnv(t)
	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    "https://placeholder.example.com",
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_saved_token",
	}))

	const pluginID = "11111111-1111-1111-1111-111111111111"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/plugins/"+pluginID+"/settings",
			r.Method == http.MethodPut && r.URL.Path == "/api/v1/tenants/tenant-1/plugins/"+pluginID+"/settings":
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "plugin settings service unavailable"})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()
	t.Setenv("OA_BASE_URL", server.URL)

	app, stdout, _ := newTestCLIApp()
	for _, tt := range []struct {
		name string
		args []string
	}{
		{name: "get API error", args: []string{"plugins", "settings", "get", "--id", pluginID}},
		{name: "update API error", args: []string{"plugins", "settings", "update", "--id", pluginID, "--settings-json", `{"threshold":8}`}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			stdout.Reset()
			err := app.run(context.Background(), tt.args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "plugin settings service unavailable")
			assert.Empty(t, stdout.String())
		})
	}
}

func TestCLIAdminPluginRegistryBranches(t *testing.T) {
	configureCLIEnv(t)
	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:  "https://placeholder.example.com",
		APIToken: "oa_saved_token",
	}))

	app, stdout, _ := newTestCLIApp()
	ctx := context.Background()

	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{
			name: "missing registry command",
			args: nil,
			want: "admin registries subcommand required",
		},
		{
			name: "unknown registry command",
			args: []string{"archive"},
			want: `unknown admin registries subcommand "archive"`,
		},
		{
			name: "list invalid flag",
			args: []string{"list", "--bogus"},
			want: "flag provided but not defined",
		},
		{
			name: "create invalid flag",
			args: []string{"create", "--bogus"},
			want: "flag provided but not defined",
		},
		{
			name: "create missing name",
			args: []string{"create", "--url", "https://plugins.example.com"},
			want: "name and url are required",
		},
		{
			name: "create missing url",
			args: []string{"create", "--name", "Official"},
			want: "name and url are required",
		},
		{
			name: "delete missing id",
			args: []string{"delete"},
			want: "id is required",
		},
		{
			name: "delete invalid flag",
			args: []string{"delete", "--bogus"},
			want: "flag provided but not defined",
		},
		{
			name: "remove missing id alias",
			args: []string{"remove"},
			want: "id is required",
		},
		{
			name: "sync missing id",
			args: []string{"sync"},
			want: "id is required",
		},
		{
			name: "sync invalid flag",
			args: []string{"sync", "--bogus"},
			want: "flag provided but not defined",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := app.runAdminPluginRegistries(ctx, nil, tc.args)
			require.Error(t, err)
			assert.ErrorContains(t, err, tc.want)
		})
	}

	const registryID = "44444444-4444-4444-4444-444444444444"
	registryResponse := map[string]any{
		"id":             registryID,
		"name":           "Official",
		"url":            "https://plugins.example.com",
		"description":    "Official plugins",
		"is_official":    false,
		"is_active":      true,
		"last_synced_at": "2026-03-12T13:00:00Z",
		"created_at":     "2026-03-12T00:00:00Z",
		"updated_at":     "2026-03-12T00:00:00Z",
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/admin/plugin-registries":
			_ = json.NewEncoder(w).Encode([]map[string]any{registryResponse})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/admin/plugin-registries":
			var req plugin.CreateRegistryRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "Official", req.Name)
			assert.Equal(t, "https://plugins.example.com", req.URL)
			assert.Equal(t, "Official plugins", req.Description)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(registryResponse)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/admin/plugin-registries/"+registryID+"/sync":
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "synced"})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/admin/plugin-registries/"+registryID:
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()
	t.Setenv("OA_BASE_URL", server.URL)

	err := app.run(context.Background(), []string{"admin", "plugin-registries", "list", "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"name": "Official"`)
	assert.Contains(t, stdout.String(), `"last_synced_at": "2026-03-12T13:00:00Z"`)

	stdout.Reset()
	err = app.run(context.Background(), []string{
		"admin", "registries", "create",
		"--name", " Official ",
		"--url", " https://plugins.example.com ",
		"--description", " Official plugins ",
		"--json",
	})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"description": "Official plugins"`)

	stdout.Reset()
	err = app.run(context.Background(), []string{"admin", "plugin-registries", "sync", "--id", " " + registryID + " "})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Synced plugin registry "+registryID)

	stdout.Reset()
	err = app.run(context.Background(), []string{"admin", "plugin-registries", "remove", "--id", " " + registryID + " "})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Removed plugin registry "+registryID)
}

func TestCLIAdminPluginRegistryAPIErrors(t *testing.T) {
	app, stdout, _ := newTestCLIApp()
	ctx := context.Background()
	const registryID = "55555555-5555-4555-8555-555555555555"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/admin/plugin-registries":
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/admin/plugin-registries":
			var req plugin.CreateRegistryRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "Broken Registry", req.Name)
			assert.Equal(t, "https://plugins.example.com/broken", req.URL)
			assert.Equal(t, "Fails on purpose", req.Description)
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/admin/plugin-registries/"+registryID:
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/admin/plugin-registries/"+registryID+"/sync":
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}

		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "plugin registry backend unavailable"})
	}))
	defer server.Close()
	client := newAPIClient(server.URL, "oa_saved_token")

	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "list api error", args: []string{"list"}},
		{name: "create api error", args: []string{"create", "--name", "Broken Registry", "--url", "https://plugins.example.com/broken", "--description", "Fails on purpose"}},
		{name: "delete api error", args: []string{"delete", "--id", registryID}},
		{name: "sync api error", args: []string{"sync", "--id", registryID}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout.Reset()
			err := app.runAdminPluginRegistries(ctx, client, tc.args)
			require.Error(t, err)
			assert.ErrorContains(t, err, "plugin registry backend unavailable")
			assert.Empty(t, stdout.String())
		})
	}
}

func TestCLIAdminTopLevelBranches(t *testing.T) {
	configureCLIEnv(t)
	app, stdout, _ := newTestCLIApp()
	ctx := context.Background()

	err := app.run(ctx, []string{"admin", "plugins", "list"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no API token configured")
	assert.Empty(t, stdout.String())

	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:  "https://placeholder.example.com",
		APIToken: "oa_saved_token",
	}))
	err = app.run(ctx, []string{"admin", "archive"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `unknown admin subcommand "archive"`)
	assert.Empty(t, stdout.String())
}

func TestCLIAdminPluginCommands(t *testing.T) {
	configureCLIEnv(t)
	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:  "https://placeholder.example.com",
		APIToken: "oa_saved_token",
	}))

	const pluginID = "11111111-1111-1111-1111-111111111111"
	const registryID = "44444444-4444-4444-4444-444444444444"

	pluginResponse := map[string]any{
		"id":                  pluginID,
		"name":                "vat-tools",
		"display_name":        "VAT Tools",
		"version":             "1.0.0",
		"repository_url":      "https://github.com/example/vat-tools",
		"repository_type":     "github",
		"state":               "enabled",
		"granted_permissions": []string{"email:send"},
		"manifest":            map[string]any{},
		"installed_at":        "2026-03-12T00:00:00Z",
		"updated_at":          "2026-03-12T00:00:00Z",
	}
	registryResponse := map[string]any{
		"id":          registryID,
		"name":        "Official",
		"url":         "https://plugins.example.com",
		"description": "Official plugins",
		"is_official": false,
		"is_active":   true,
		"created_at":  "2026-03-12T00:00:00Z",
		"updated_at":  "2026-03-12T00:00:00Z",
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/admin/plugin-registries":
			_ = json.NewEncoder(w).Encode([]map[string]any{registryResponse})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/admin/plugin-registries":
			var req plugin.CreateRegistryRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "Official", req.Name)
			assert.Equal(t, "https://plugins.example.com", req.URL)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(registryResponse)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/admin/plugin-registries/"+registryID+"/sync":
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "synced"})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/admin/plugin-registries/"+registryID:
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/admin/plugins":
			_ = json.NewEncoder(w).Encode([]map[string]any{pluginResponse})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/admin/plugins/search":
			assert.Equal(t, "vat", r.URL.Query().Get("q"))
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"plugin": map[string]any{
					"name":         "vat-tools",
					"display_name": "VAT Tools",
					"repository":   "https://github.com/example/vat-tools",
					"version":      "1.0.0",
				},
				"registry": "Official",
			}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/admin/plugins/permissions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"email:send": map[string]any{
					"name":        "email:send",
					"category":    "data",
					"risk":        "low",
					"description": "Read invoices",
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/admin/plugins/install":
			var req plugin.InstallPluginRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "https://github.com/example/vat-tools", req.RepositoryURL)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(pluginResponse)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/admin/plugins/"+pluginID:
			_ = json.NewEncoder(w).Encode(pluginResponse)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/admin/plugins/"+pluginID+"/enable":
			var req plugin.EnablePluginRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, []string{"email:send"}, req.GrantedPermissions)
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "enabled"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/admin/plugins/"+pluginID+"/disable":
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "disabled"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/admin/plugins/"+pluginID+"/runtime":
			_ = json.NewEncoder(w).Encode(plugin.PluginRuntimeStatus{
				PluginID:     uuid.MustParse(pluginID),
				PluginName:   "vat-tools",
				DisplayName:  "VAT Tools",
				Runtime:      plugin.BackendRuntimePackage,
				State:        plugin.RuntimeStateRunning,
				Health:       plugin.RuntimeHealthHealthy,
				Message:      "runtime healthy",
				RestartCount: 1,
				CrashCount:   0,
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/admin/plugins/"+pluginID+"/runtime/restart":
			_ = json.NewEncoder(w).Encode(plugin.PluginRuntimeStatus{
				PluginID:     uuid.MustParse(pluginID),
				PluginName:   "vat-tools",
				DisplayName:  "VAT Tools",
				Runtime:      plugin.BackendRuntimePackage,
				State:        plugin.RuntimeStateRunning,
				Health:       plugin.RuntimeHealthHealthy,
				Message:      "runtime healthy",
				RestartCount: 2,
				CrashCount:   0,
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/admin/plugins/"+pluginID:
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	t.Setenv("OA_BASE_URL", server.URL)

	app, stdout, _ := newTestCLIApp()

	err := app.run(context.Background(), []string{"admin", "registries", "list"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Official")

	stdout.Reset()
	err = app.run(context.Background(), []string{"admin", "registries", "create", "--name", "Official", "--url", "https://plugins.example.com"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Official")

	stdout.Reset()
	err = app.run(context.Background(), []string{"admin", "registries", "sync", "--id", registryID})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Synced plugin registry")

	stdout.Reset()
	err = app.run(context.Background(), []string{"admin", "registries", "delete", "--id", registryID})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Removed plugin registry")

	stdout.Reset()
	err = app.run(context.Background(), []string{"admin", "plugins", "list"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "VAT Tools")

	stdout.Reset()
	err = app.run(context.Background(), []string{"admin", "plugins", "search", "--q", "vat"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "VAT Tools")

	stdout.Reset()
	err = app.run(context.Background(), []string{"admin", "plugins", "permissions"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "email:send")

	stdout.Reset()
	err = app.run(context.Background(), []string{"admin", "plugins", "install", "--repository-url", "https://github.com/example/vat-tools"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "VAT Tools")

	stdout.Reset()
	err = app.run(context.Background(), []string{"admin", "plugins", "get", "--id", pluginID})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "VAT Tools")

	stdout.Reset()
	err = app.run(context.Background(), []string{"admin", "plugins", "enable", "--id", pluginID, "--permission", "email:send"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Enabled plugin")

	stdout.Reset()
	err = app.run(context.Background(), []string{"admin", "plugins", "disable", "--id", pluginID})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Disabled plugin")

	stdout.Reset()
	err = app.run(context.Background(), []string{"admin", "plugins", "runtime", "status", "--id", pluginID})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "runtime healthy")
	assert.Contains(t, stdout.String(), "VAT Tools")

	stdout.Reset()
	err = app.run(context.Background(), []string{"admin", "plugins", "runtime", "restart", "--id", pluginID})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "running")
	assert.Contains(t, stdout.String(), "2")

	stdout.Reset()
	err = app.run(context.Background(), []string{"admin", "plugins", "uninstall", "--id", pluginID})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Uninstalled plugin")
}

func TestCLIAdminPluginBranches(t *testing.T) {
	configureCLIEnv(t)
	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:  "https://placeholder.example.com",
		APIToken: "oa_saved_token",
	}))

	app, stdout, _ := newTestCLIApp()
	ctx := context.Background()
	for _, tt := range []struct {
		name string
		args []string
		want string
	}{
		{name: "missing subcommand", args: nil, want: "admin plugins subcommand required"},
		{name: "unknown subcommand", args: []string{"archive"}, want: `unknown admin plugins subcommand "archive"`},
		{name: "list invalid flag", args: []string{"list", "--bogus"}, want: "flag provided but not defined"},
		{name: "search invalid flag", args: []string{"search", "--bogus"}, want: "flag provided but not defined"},
		{name: "search missing query", args: []string{"search"}, want: "q is required"},
		{name: "get invalid flag", args: []string{"get", "--bogus"}, want: "flag provided but not defined"},
		{name: "get missing id", args: []string{"get"}, want: "id is required"},
		{name: "install invalid flag", args: []string{"install", "--bogus"}, want: "flag provided but not defined"},
		{name: "install missing repository", args: []string{"install"}, want: "repository-url is required"},
		{name: "permissions invalid flag", args: []string{"permissions", "--bogus"}, want: "flag provided but not defined"},
		{name: "enable invalid flag", args: []string{"enable", "--bogus"}, want: "flag provided but not defined"},
		{name: "enable missing id", args: []string{"enable"}, want: "id is required"},
		{name: "enable blank permission", args: []string{"enable", "--id", "plugin-1", "--permission", " "}, want: "value cannot be empty"},
		{name: "disable invalid flag", args: []string{"disable", "--bogus"}, want: "flag provided but not defined"},
		{name: "disable missing id", args: []string{"disable"}, want: "id is required"},
		{name: "runtime missing subcommand", args: []string{"runtime"}, want: "admin plugins runtime subcommand required"},
		{name: "runtime unknown subcommand", args: []string{"runtime", "archive"}, want: `unknown admin plugins runtime subcommand "archive"`},
		{name: "runtime status invalid flag", args: []string{"runtime", "status", "--bogus"}, want: "flag provided but not defined"},
		{name: "runtime status missing id", args: []string{"runtime", "status"}, want: "id is required"},
		{name: "runtime restart invalid flag", args: []string{"runtime", "restart", "--bogus"}, want: "flag provided but not defined"},
		{name: "runtime restart missing id", args: []string{"runtime", "restart"}, want: "id is required"},
		{name: "uninstall invalid flag", args: []string{"uninstall", "--bogus"}, want: "flag provided but not defined"},
		{name: "uninstall missing id", args: []string{"uninstall"}, want: "id is required"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := app.runAdminPlugins(ctx, nil, tt.args)
			require.Error(t, err)
			assert.ErrorContains(t, err, tt.want)
		})
	}

	const pluginID = "22222222-2222-4222-8222-222222222222"
	pluginResponse := map[string]any{
		"id":                  pluginID,
		"name":                "json-tools",
		"display_name":        "JSON Tools",
		"description":         "JSON import helpers",
		"version":             "2.0.0",
		"repository_url":      "https://github.com/example/json-tools",
		"repository_type":     "github",
		"state":               "installed",
		"granted_permissions": []string{"contacts:read", "storage:write"},
		"manifest":            map[string]any{"name": "json-tools"},
		"installed_at":        "2026-03-12T00:00:00Z",
		"updated_at":          "2026-03-12T00:00:00Z",
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/admin/plugins":
			_ = json.NewEncoder(w).Encode([]map[string]any{pluginResponse})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/admin/plugins/search":
			assert.Equal(t, "json tools", r.URL.Query().Get("q"))
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"plugin": map[string]any{
					"name":         "json-tools",
					"display_name": "JSON Tools",
					"repository":   "https://github.com/example/json-tools",
					"version":      "2.0.0",
					"tags":         []string{"import", "json"},
					"downloads":    42,
					"stars":        7,
				},
				"registry": "Official",
			}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/admin/plugins/permissions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"contacts:read": map[string]any{
					"name":        "contacts:read",
					"category":    "data",
					"risk":        "low",
					"description": "Read contacts",
				},
				"storage:write": map[string]any{
					"name":        "storage:write",
					"category":    "data",
					"risk":        "high",
					"description": "Write invoices",
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/admin/plugins/install":
			var req plugin.InstallPluginRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "https://github.com/example/json-tools", req.RepositoryURL)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(pluginResponse)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/admin/plugins/"+pluginID:
			_ = json.NewEncoder(w).Encode(pluginResponse)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/admin/plugins/"+pluginID+"/enable":
			var req plugin.EnablePluginRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, []string{"contacts:read", "storage:write"}, req.GrantedPermissions)
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "enabled"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/admin/plugins/"+pluginID+"/runtime":
			_ = json.NewEncoder(w).Encode(plugin.PluginRuntimeStatus{
				PluginID:    uuid.MustParse(pluginID),
				PluginName:  "json-tools",
				DisplayName: "JSON Tools",
				Runtime:     plugin.BackendRuntimePackage,
				State:       plugin.RuntimeStateBackoff,
				Health:      plugin.RuntimeHealthUnhealthy,
				Message:     "crashed; restart backoff active",
				LastError:   "exit status 1",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/admin/plugins/"+pluginID+"/runtime/restart":
			_ = json.NewEncoder(w).Encode(plugin.PluginRuntimeStatus{
				PluginID:     uuid.MustParse(pluginID),
				PluginName:   "json-tools",
				DisplayName:  "JSON Tools",
				Runtime:      plugin.BackendRuntimePackage,
				State:        plugin.RuntimeStateRunning,
				Health:       plugin.RuntimeHealthHealthy,
				Message:      "runtime healthy",
				RestartCount: 3,
			})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()
	t.Setenv("OA_BASE_URL", server.URL)

	for _, tt := range []struct {
		name string
		args []string
		want string
	}{
		{name: "list json", args: []string{"admin", "plugins", "list", "--json"}, want: `"display_name": "JSON Tools"`},
		{name: "search json", args: []string{"admin", "plugins", "search", "--q", " json tools ", "--json"}, want: `"registry": "Official"`},
		{name: "permissions json", args: []string{"admin", "plugins", "permissions", "--json"}, want: `"storage:write"`},
		{name: "install json", args: []string{"admin", "plugins", "install", "--repository-url", " https://github.com/example/json-tools ", "--json"}, want: `"name": "json-tools"`},
		{name: "get json", args: []string{"admin", "plugins", "get", "--id", " " + pluginID + " ", "--json"}, want: `"id": "` + pluginID + `"`},
		{name: "enable repeated permissions", args: []string{"admin", "plugins", "enable", "--id", " " + pluginID + " ", "--permission", "contacts:read", "--permission", "storage:write"}, want: "Enabled plugin " + pluginID},
		{name: "runtime status json", args: []string{"admin", "plugins", "runtime", "status", "--id", " " + pluginID + " ", "--json"}, want: `"last_error": "exit status 1"`},
		{name: "runtime restart json", args: []string{"admin", "plugins", "runtime", "restart", "--id", " " + pluginID + " ", "--json"}, want: `"restart_count": 3`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			stdout.Reset()
			require.NoError(t, app.run(ctx, tt.args))
			assert.Contains(t, stdout.String(), tt.want)
		})
	}
}

func TestCLIAdminPluginAPIErrors(t *testing.T) {
	app, stdout, _ := newTestCLIApp()
	ctx := context.Background()
	const pluginID = "33333333-3333-4333-8333-333333333333"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/admin/plugins":
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/admin/plugins/search":
			assert.Equal(t, "audit", r.URL.Query().Get("q"))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/admin/plugins/permissions":
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/admin/plugins/install":
			var req plugin.InstallPluginRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "https://github.com/example/audit-tools", req.RepositoryURL)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/admin/plugins/"+pluginID:
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/admin/plugins/"+pluginID+"/enable":
			var req plugin.EnablePluginRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, []string{"audit:read"}, req.GrantedPermissions)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/admin/plugins/"+pluginID+"/disable":
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/admin/plugins/"+pluginID+"/runtime":
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/admin/plugins/"+pluginID+"/runtime/restart":
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/admin/plugins/"+pluginID:
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}

		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "admin plugin backend unavailable"})
	}))
	defer server.Close()
	client := newAPIClient(server.URL, "oa_saved_token")

	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "list api error", args: []string{"list"}},
		{name: "search api error", args: []string{"search", "--q", "audit"}},
		{name: "permissions api error", args: []string{"permissions"}},
		{name: "install api error", args: []string{"install", "--repository-url", "https://github.com/example/audit-tools"}},
		{name: "get api error", args: []string{"get", "--id", pluginID}},
		{name: "enable api error", args: []string{"enable", "--id", pluginID, "--permission", "audit:read"}},
		{name: "disable api error", args: []string{"disable", "--id", pluginID}},
		{name: "runtime status api error", args: []string{"runtime", "status", "--id", pluginID}},
		{name: "runtime restart api error", args: []string{"runtime", "restart", "--id", pluginID}},
		{name: "uninstall api error", args: []string{"uninstall", "--id", pluginID}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout.Reset()
			err := app.runAdminPlugins(ctx, client, tc.args)
			require.Error(t, err)
			assert.ErrorContains(t, err, "admin plugin backend unavailable")
			assert.Empty(t, stdout.String())
		})
	}
}

func TestCLIContactsBranches(t *testing.T) {
	configureCLIEnv(t)
	app, stdout, _ := newTestCLIApp()
	ctx := context.Background()

	err := app.run(ctx, []string{"contacts", "list"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no API token configured")
	assert.Empty(t, stdout.String())

	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    "https://placeholder.example.com",
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_saved_token",
	}))

	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{name: "unknown subcommand", args: []string{"contacts", "archive"}, want: `unknown contacts subcommand "archive"`},
		{name: "list invalid flag", args: []string{"contacts", "list", "--bogus"}, want: "flag provided but not defined"},
		{name: "create invalid flag", args: []string{"contacts", "create", "--bogus"}, want: "flag provided but not defined"},
		{name: "create missing name", args: []string{"contacts", "create"}, want: "name is required"},
		{name: "get invalid flag", args: []string{"contacts", "get", "--bogus"}, want: "flag provided but not defined"},
		{name: "get missing id", args: []string{"contacts", "get"}, want: "id is required"},
		{name: "update invalid flag", args: []string{"contacts", "update", "--bogus"}, want: "flag provided but not defined"},
		{name: "update missing id", args: []string{"contacts", "update", "--name", "Acme"}, want: "id is required"},
		{name: "update invalid active", args: []string{"contacts", "update", "--id", "contact-2", "--active", "maybe"}, want: "parse active"},
		{name: "delete invalid flag", args: []string{"contacts", "delete", "--bogus"}, want: "flag provided but not defined"},
		{name: "delete missing id", args: []string{"contacts", "delete"}, want: "id is required"},
		{name: "import invalid flag", args: []string{"contacts", "import", "--bogus"}, want: "flag provided but not defined"},
		{name: "import missing file", args: []string{"contacts", "import"}, want: "file is required"},
		{name: "import unreadable file", args: []string{"contacts", "import", "--file", filepath.Join(t.TempDir(), "missing.csv")}, want: "read file"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout.Reset()
			err := app.run(ctx, tc.args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
			assert.Empty(t, stdout.String())
		})
	}

	importFile := writeTempCSV(t, "contacts-branch.csv", "name,email\nBranch Co,branch@example.com\n")
	requestCounts := map[string]int{}
	contactPayload := func(id, name string, contactType contacts.ContactType, active bool) map[string]any {
		return map[string]any{
			"id":            id,
			"tenant_id":     "tenant-1",
			"code":          "SUP-9",
			"name":          name,
			"contact_type":  contactType,
			"reg_code":      "99887766",
			"email":         "branch@example.com",
			"phone":         "+372 555 0909",
			"address_line1": "Main 1",
			"address_line2": "Suite 2",
			"city":          "Tartu",
			"postal_code":   "50090",
			"country_code":  "EE",
			"is_active":     active,
			"notes":         "Branch fixture",
			"created_at":    "2026-03-12T00:00:00Z",
			"updated_at":    "2026-03-12T00:00:00Z",
		}
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/contacts":
			requestCounts["list"]++
			assert.Empty(t, r.URL.Query().Get("type"))
			assert.Empty(t, r.URL.Query().Get("search"))
			assert.Empty(t, r.URL.Query().Get("active_only"))
			_ = json.NewEncoder(w).Encode([]map[string]any{contactPayload("contact-2", "Branch Supplier", contacts.ContactTypeSupplier, true)})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/contacts":
			requestCounts["create"]++
			var req contacts.CreateContactRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "SUP-9", req.Code)
			assert.Equal(t, "Branch Supplier", req.Name)
			assert.Equal(t, contacts.ContactTypeSupplier, req.ContactType)
			assert.Equal(t, "99887766", req.RegCode)

			assert.Equal(t, "branch@example.com", req.Email)
			assert.Equal(t, "+372 555 0909", req.Phone)
			assert.Equal(t, "Main 1", req.AddressLine1)
			assert.Equal(t, "Suite 2", req.AddressLine2)
			assert.Equal(t, "Tartu", req.City)
			assert.Equal(t, "50090", req.PostalCode)
			assert.Equal(t, "EE", req.CountryCode)

			assert.Equal(t, "Branch fixture", req.Notes)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(contactPayload("contact-2", req.Name, req.ContactType, true))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/contacts/contact-2":
			requestCounts["get"]++
			_ = json.NewEncoder(w).Encode(contactPayload("contact-2", "Branch Supplier", contacts.ContactTypeSupplier, true))
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/tenants/tenant-1/contacts/contact-2":
			requestCounts["update"]++
			var req contacts.UpdateContactRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			require.NotNil(t, req.Name)
			assert.Equal(t, "Branch Updated", *req.Name)
			require.NotNil(t, req.RegCode)
			assert.Equal(t, "11223344", *req.RegCode)

			require.NotNil(t, req.Email)
			assert.Equal(t, "updated@example.com", *req.Email)
			require.NotNil(t, req.Phone)
			assert.Equal(t, "+372 555 1111", *req.Phone)
			require.NotNil(t, req.AddressLine1)
			assert.Equal(t, "Second 2", *req.AddressLine1)
			require.NotNil(t, req.AddressLine2)
			assert.Equal(t, "Floor 3", *req.AddressLine2)
			require.NotNil(t, req.City)
			assert.Equal(t, "Parnu", *req.City)
			require.NotNil(t, req.PostalCode)
			assert.Equal(t, "80010", *req.PostalCode)
			require.NotNil(t, req.CountryCode)
			assert.Equal(t, "EE", *req.CountryCode)

			require.NotNil(t, req.Notes)
			assert.Equal(t, "Updated branch", *req.Notes)
			require.NotNil(t, req.IsActive)
			assert.True(t, *req.IsActive)
			_ = json.NewEncoder(w).Encode(contactPayload("contact-2", "Branch Updated", contacts.ContactTypeSupplier, true))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/tenants/tenant-1/contacts/contact-2":
			requestCounts["delete"]++
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "deleted"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/contacts/import":
			requestCounts["import"]++
			var req contacts.ImportContactsRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "contacts-branch.csv", req.FileName)
			assert.Contains(t, req.CSVContent, "Branch Co")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"file_name":        req.FileName,
				"rows_processed":   2,
				"contacts_created": 1,
				"rows_skipped":     1,
				"errors": []map[string]any{{
					"row":     2,
					"name":    "Bad Contact",
					"message": "missing email",
				}},
			})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer server.Close()
	t.Setenv("OA_BASE_URL", server.URL)

	stdout.Reset()
	err = app.run(ctx, []string{"contacts", "list"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Branch Supplier")

	stdout.Reset()
	err = app.run(ctx, []string{
		"contacts", "create",
		"--code", " SUP-9 ",
		"--name", " Branch Supplier ",
		"--type", " supplier ",
		"--reg-code", " 99887766 ",
		"--email", " branch@example.com ",
		"--phone", " +372 555 0909 ",
		"--address-line1", " Main 1 ",
		"--address-line2", " Suite 2 ",
		"--city", " Tartu ",
		"--postal-code", " 50090 ",
		"--country-code", " ee ",
		"--notes", " Branch fixture ",
		"--json",
	})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"name": "Branch Supplier"`)
	assert.Contains(t, stdout.String(), `"contact_type": "SUPPLIER"`)

	stdout.Reset()
	err = app.run(ctx, []string{"contacts", "get", "--id", " contact-2 ", "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"id": "contact-2"`)

	stdout.Reset()
	err = app.run(ctx, []string{
		"contacts", "update",
		"--id", " contact-2 ",
		"--name", " Branch Updated ",
		"--reg-code", " 11223344 ",
		"--email", " updated@example.com ",
		"--phone", " +372 555 1111 ",
		"--address-line1", " Second 2 ",
		"--address-line2", " Floor 3 ",
		"--city", " Parnu ",
		"--postal-code", " 80010 ",
		"--country-code", " ee ",
		"--notes", " Updated branch ",
		"--active", " true ",
		"--json",
	})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"name": "Branch Updated"`)

	stdout.Reset()
	err = app.run(ctx, []string{"contacts", "delete", "--id", " contact-2 ", "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"status": "deleted"`)

	stdout.Reset()
	err = app.run(ctx, []string{"contacts", "import", "--file", importFile, "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"rows_skipped": 1`)
	assert.Contains(t, stdout.String(), `"message": "missing email"`)

	assert.Equal(t, map[string]int{
		"list":   1,
		"create": 1,
		"get":    1,
		"update": 1,
		"delete": 1,
		"import": 1,
	}, requestCounts)
}

func TestCLIContactsAPIErrors(t *testing.T) {
	configureCLIEnv(t)
	app, stdout, _ := newTestCLIApp()
	ctx := context.Background()

	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    "https://placeholder.example.com",
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_saved_token",
	}))

	importFile := writeTempCSV(t, "contacts-error.csv", "name,email\nError Co,error@example.com\n")
	requestCounts := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/contacts":
			requestCounts["list"]++
			assert.Equal(t, "SUPPLIER", r.URL.Query().Get("type"))
			assert.Equal(t, "Error", r.URL.Query().Get("search"))
			assert.Equal(t, "true", r.URL.Query().Get("active_only"))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/contacts":
			requestCounts["create"]++
			var req contacts.CreateContactRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "ERR-1", req.Code)
			assert.Equal(t, "Error Supplier", req.Name)
			assert.Equal(t, contacts.ContactTypeSupplier, req.ContactType)
			assert.Equal(t, "error@example.com", req.Email)
			assert.Equal(t, "EE", req.CountryCode)

		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/contacts/contact-error":
			requestCounts["get"]++
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/tenants/tenant-1/contacts/contact-error":
			requestCounts["update"]++
			var req contacts.UpdateContactRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			require.NotNil(t, req.Name)
			assert.Equal(t, "Updated Error Supplier", *req.Name)
			require.NotNil(t, req.Email)
			assert.Equal(t, "updated-error@example.com", *req.Email)

			require.NotNil(t, req.IsActive)
			assert.False(t, *req.IsActive)
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/tenants/tenant-1/contacts/contact-error":
			requestCounts["delete"]++
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/contacts/import":
			requestCounts["import"]++
			var req contacts.ImportContactsRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "contacts-error.csv", req.FileName)
			assert.Contains(t, req.CSVContent, "Error Co")
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}

		w.WriteHeader(http.StatusBadGateway)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "contacts backend unavailable"})
	}))
	defer server.Close()
	t.Setenv("OA_BASE_URL", server.URL)

	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "list", args: []string{"contacts", "list", "--type", "supplier", "--search", "Error", "--active-only"}},
		{name: "create", args: []string{"contacts", "create", "--code", "ERR-1", "--name", "Error Supplier", "--type", "supplier", "--email", "error@example.com", "--country-code", "ee"}},
		{name: "get", args: []string{"contacts", "get", "--id", "contact-error"}},
		{name: "update", args: []string{"contacts", "update", "--id", "contact-error", "--name", "Updated Error Supplier", "--email", "updated-error@example.com", "--active", "false"}},
		{name: "delete", args: []string{"contacts", "delete", "--id", "contact-error"}},
		{name: "import", args: []string{"contacts", "import", "--file", importFile}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout.Reset()
			err := app.run(ctx, tc.args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "contacts backend unavailable")
			assert.Empty(t, stdout.String())
		})
	}

	assert.Equal(t, map[string]int{
		"list":   1,
		"create": 1,
		"get":    1,
		"update": 1,
		"delete": 1,
		"import": 1,
	}, requestCounts)
}

func TestCLIEmailCommands(t *testing.T) {
	configureCLIEnv(t)
	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    "https://placeholder.example.com",
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_saved_token",
	}))

	now := "2026-03-15T12:00:00Z"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/settings/smtp":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"smtp_host":       "smtp.example.com",
				"smtp_port":       587,
				"smtp_username":   "robot",
				"smtp_from_email": "billing@example.com",
				"smtp_from_name":  "Billing",
				"smtp_use_tls":    true,
			})
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/tenants/tenant-1/settings/smtp":
			var req email.UpdateSMTPConfigRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "smtp2.example.com", req.Host)
			assert.Equal(t, 2525, req.Port)
			assert.Equal(t, "robot", req.Username)
			assert.Equal(t, "secret", req.Password)
			assert.Equal(t, "billing@example.com", req.FromEmail)
			assert.Equal(t, "Billing", req.FromName)
			assert.False(t, req.UseTLS)
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "updated"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/settings/smtp/test":
			var req email.TestSMTPRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "test@example.com", req.RecipientEmail)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "message": "Test email sent successfully"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/email-log":
			require.Equal(t, "25", r.URL.Query().Get("limit"))
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"id":              "email-1",
				"tenant_id":       "tenant-1",
				"email_type":      "invitation",
				"recipient_email": "billing@example.com",
				"recipient_name":  "Acme",
				"subject":         "Invitation",
				"status":          "SENT",
				"sent_at":         now,
				"created_at":      now,
			}})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	t.Setenv("OA_BASE_URL", server.URL)

	app, stdout, _ := newTestCLIApp()

	err := app.run(context.Background(), []string{"email", "smtp", "get", "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"smtp_host": "smtp.example.com"`)

	stdout.Reset()
	err = app.run(context.Background(), []string{"email", "smtp", "update", "--host", "smtp2.example.com", "--port", "2525", "--username", "robot", "--password", "secret", "--from-email", "billing@example.com", "--from-name", "Billing", "--use-tls=false"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Updated SMTP configuration")

	stdout.Reset()
	err = app.run(context.Background(), []string{"email", "smtp", "test", "--recipient-email", "test@example.com"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Success: true")

	stdout.Reset()
	err = app.run(context.Background(), []string{"email", "log", "--limit", "25"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "email-1")

}

func TestCLIEmailBranches(t *testing.T) {
	configureCLIEnv(t)
	app, stdout, stderr := newTestCLIApp()

	err := app.run(context.Background(), []string{"email", "log"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no API token configured")
	assert.Empty(t, stdout.String())

	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    "https://placeholder.example.com",
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_saved_token",
	}))

	now := "2026-04-01T10:00:00Z"
	requestCounts := map[string]int{}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/email-log":
			requestCounts["log"]++
			switch r.URL.Query().Get("limit") {
			case "13":
				_ = json.NewEncoder(w).Encode([]map[string]any{{
					"id":              "email-json",
					"tenant_id":       "tenant-1",
					"email_type":      "invitation",
					"recipient_email": "receipt@example.com",
					"recipient_name":  "Receipt Customer",
					"subject":         "Receipt",
					"status":          "FAILED",
					"error":           "Mailbox unavailable",
					"created_at":      now,
				}})
			case "99":
				w.WriteHeader(http.StatusBadGateway)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "email log unavailable"})
			default:
				t.Fatalf("unexpected email log limit: %q", r.URL.Query().Get("limit"))
			}
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer server.Close()

	t.Setenv("OA_BASE_URL", server.URL)

	errorCases := []struct {
		name string
		args []string
		want string
	}{
		{name: "unknown subcommand", args: []string{"email", "archive"}, want: `unknown email subcommand "archive"`},
		{name: "log invalid flag", args: []string{"email", "log", "--bogus"}, want: "flag provided but not defined"},
		{name: "log invalid limit", args: []string{"email", "log", "--limit", "0"}, want: "limit must be positive"},
		{name: "log bad limit", args: []string{"email", "log", "--limit", "many"}, want: "parse limit"},
		{name: "log api error", args: []string{"email", "log", "--limit", "99"}, want: "email log unavailable"},
	}
	for _, tc := range errorCases {
		t.Run(tc.name, func(t *testing.T) {
			stdout.Reset()
			stderr.Reset()
			err := app.run(context.Background(), tc.args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
			assert.Empty(t, stdout.String())
		})
	}

	stdout.Reset()
	err = app.run(context.Background(), []string{"email", "log", "--limit", "13", "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"id": "email-json"`)
	assert.Contains(t, stdout.String(), `"status": "FAILED"`)

	assert.Equal(t, map[string]int{"log": 2}, requestCounts)
}

func TestCLIEmailSMTPBranches(t *testing.T) {
	configureCLIEnv(t)
	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    "https://placeholder.example.com",
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_saved_token",
	}))

	requestCounts := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/settings/smtp":
			requestCounts["get"]++
			_ = json.NewEncoder(w).Encode(map[string]any{
				"smtp_host":       "smtp.branch.example.com",
				"smtp_port":       465,
				"smtp_username":   "smtp-user",
				"smtp_from_email": "branch@example.com",
				"smtp_from_name":  "Branch Billing",
				"smtp_use_tls":    true,
			})
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/tenants/tenant-1/settings/smtp":
			requestCounts["update"]++
			var req email.UpdateSMTPConfigRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "smtp.trimmed.example.com", req.Host)
			assert.Equal(t, 2526, req.Port)
			assert.Equal(t, "smtp-user", req.Username)
			assert.Equal(t, " secret ", req.Password)
			assert.Equal(t, "branch@example.com", req.FromEmail)
			assert.Equal(t, "Branch Billing", req.FromName)
			assert.True(t, req.UseTLS)
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "updated"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/settings/smtp/test":
			requestCounts["test"]++
			var req email.TestSMTPRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "qa@example.com", req.RecipientEmail)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "message": "Mailbox rejected test"})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	t.Setenv("OA_BASE_URL", server.URL)
	app, stdout, stderr := newTestCLIApp()

	errorCases := []struct {
		name string
		args []string
		want string
	}{
		{name: "missing subcommand", args: []string{"email", "smtp"}, want: "email smtp subcommand required"},
		{name: "unknown subcommand", args: []string{"email", "smtp", "archive"}, want: `unknown email smtp subcommand "archive"`},
		{name: "get invalid flag", args: []string{"email", "smtp", "get", "--bogus"}, want: "flag provided but not defined"},
		{name: "update invalid flag", args: []string{"email", "smtp", "update", "--bogus"}, want: "flag provided but not defined"},
		{name: "update missing host", args: []string{"email", "smtp", "update", "--from-email", "branch@example.com"}, want: "host is required"},
		{name: "update missing from email", args: []string{"email", "smtp", "update", "--host", "smtp.example.com"}, want: "from-email is required"},
		{name: "update invalid port", args: []string{"email", "smtp", "update", "--host", "smtp.example.com", "--from-email", "branch@example.com", "--port", "0"}, want: "port must be positive"},
		{name: "test invalid flag", args: []string{"email", "smtp", "test", "--bogus"}, want: "flag provided but not defined"},
		{name: "test missing recipient", args: []string{"email", "smtp", "test"}, want: "recipient-email is required"},
	}
	for _, tc := range errorCases {
		t.Run(tc.name, func(t *testing.T) {
			stdout.Reset()
			stderr.Reset()
			err := app.run(context.Background(), tc.args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
			assert.Empty(t, stdout.String())
		})
	}

	stdout.Reset()
	stderr.Reset()
	err := app.run(context.Background(), []string{"email", "smtp", "get"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "SMTP configuration")
	assert.Contains(t, stdout.String(), "Host: smtp.branch.example.com")
	assert.Contains(t, stdout.String(), "Configured: true")

	stdout.Reset()
	err = app.run(context.Background(), []string{
		"email", "smtp", "update",
		"--host", " smtp.trimmed.example.com ",
		"--port", " 2526 ",
		"--username", " smtp-user ",
		"--password", " secret ",
		"--from-email", " branch@example.com ",
		"--from-name", " Branch Billing ",
		"--json",
	})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"status": "updated"`)

	stdout.Reset()
	err = app.run(context.Background(), []string{"email", "smtp", "test", "--recipient-email", " qa@example.com ", "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"success": false`)
	assert.Contains(t, stdout.String(), `"message": "Mailbox rejected test"`)

	assert.Equal(t, map[string]int{
		"get":    1,
		"update": 1,
		"test":   1,
	}, requestCounts)
}

func TestCLIEmailSMTPAPIErrors(t *testing.T) {
	configureCLIEnv(t)
	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    "https://placeholder.example.com",
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_saved_token",
	}))

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/settings/smtp":
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/tenants/tenant-1/settings/smtp":
			var req email.UpdateSMTPConfigRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "smtp.error.example.com", req.Host)
			assert.Equal(t, 2525, req.Port)
			assert.Equal(t, "error-user", req.Username)
			assert.Equal(t, "error-secret", req.Password)
			assert.Equal(t, "billing-error@example.com", req.FromEmail)
			assert.Equal(t, "Error Billing", req.FromName)
			assert.False(t, req.UseTLS)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/settings/smtp/test":
			var req email.TestSMTPRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "qa-error@example.com", req.RecipientEmail)
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}

		w.WriteHeader(http.StatusBadGateway)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "smtp backend unavailable"})
	}))
	defer server.Close()
	t.Setenv("OA_BASE_URL", server.URL)

	app, stdout, _ := newTestCLIApp()
	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "get api error", args: []string{"email", "smtp", "get"}},
		{name: "update api error", args: []string{"email", "smtp", "update", "--host", " smtp.error.example.com ", "--port", "2525", "--username", " error-user ", "--password", "error-secret", "--from-email", " billing-error@example.com ", "--from-name", " Error Billing ", "--use-tls=false"}},
		{name: "test api error", args: []string{"email", "smtp", "test", "--recipient-email", " qa-error@example.com "}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout.Reset()
			err := app.run(context.Background(), tc.args)
			require.Error(t, err)
			assert.ErrorContains(t, err, "smtp backend unavailable")
			assert.Empty(t, stdout.String())
		})
	}
}

func TestCLIHelperEdgeCases(t *testing.T) {
	_, err := resolveTenantMembership(nil, "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no tenant memberships found")

	memberships := []tenant.TenantMembership{
		{Tenant: tenant.Tenant{ID: "tenant-1", Name: "Alpha", Slug: "alpha"}},
	}
	_, err = resolveTenantMembership(memberships, "missing")
	require.Error(t, err)
	assert.Contains(t, err.Error(), `tenant "missing" not found`)

	tempDir := t.TempDir()
	badPath := filepath.Join(tempDir, "missing.csv")
	_, _, err = readCSVInput(badPath)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "read file")

	t.Setenv("HOME", tempDir)
	t.Setenv("XDG_CONFIG_HOME", tempDir)
	require.NoError(t, saveConfig(&cliConfig{
		BaseURL: "https://api.example.com",
	}))
	require.NoError(t, deleteConfig())
	require.NoError(t, deleteConfig())
}

func TestLoadStoredConfigRejectsInvalidJSON(t *testing.T) {
	tempDir := t.TempDir()
	t.Setenv("HOME", tempDir)
	t.Setenv("XDG_CONFIG_HOME", tempDir)

	path, err := configPath()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte("{bad json"), 0o600))

	_, err = loadStoredConfig()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "decode config")
}

func TestCLISearch(t *testing.T) {
	configureCLIEnv(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/search":
			assert.Equal(t, "lease & co", r.URL.Query().Get("q"))
			fmt.Fprint(w, `{"matters":[{"id":"m-1","name":"Commercial lease"}]}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	require.NoError(t, saveConfig(&cliConfig{BaseURL: server.URL, TenantID: "tenant-1", APIToken: "test"}))
	app, out, _ := newTestCLIApp()
	ctx := context.Background()
	require.NoError(t, app.run(ctx, []string{"search", "--query", " lease & co "}))
	require.Contains(t, out.String(), "Commercial lease")
	for _, args := range [][]string{{"search"}, {"search", "--query", "  "}, {"search", "lease"}} {
		require.Error(t, app.run(ctx, args))
	}
}

func TestCLIContactsCommands(t *testing.T) {
	configureCLIEnv(t)
	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    "https://placeholder.example.com",
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_saved_token",
	}))

	contactsFile := writeTempCSV(t, "contacts.csv", "name,email\nAcme,hello@example.com\n")
	contactPayload := func(name string, active bool) map[string]any {
		return map[string]any{
			"id":            "contact-1",
			"tenant_id":     "tenant-1",
			"code":          "CUST-1",
			"name":          name,
			"contact_type":  "CUSTOMER",
			"reg_code":      "12345678",
			"email":         "hello@example.com",
			"phone":         "+372 555 1234",
			"address_line1": "123 Main St",
			"city":          "Toronto",
			"postal_code":   "10111",
			"country_code":  "EE",
			"is_active":     active,
			"notes":         "Key customer",
			"created_at":    "2026-03-12T00:00:00Z",
			"updated_at":    "2026-03-12T00:00:00Z",
		}
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/contacts":
			require.Equal(t, "CUSTOMER", r.URL.Query().Get("type"))
			require.Equal(t, "acme", r.URL.Query().Get("search"))
			require.Equal(t, "true", r.URL.Query().Get("active_only"))
			_ = json.NewEncoder(w).Encode([]map[string]any{contactPayload("Acme", true)})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/contacts":
			var req contacts.CreateContactRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "Acme", req.Name)

			_ = json.NewEncoder(w).Encode(contactPayload(req.Name, true))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/contacts/contact-1":
			_ = json.NewEncoder(w).Encode(contactPayload("Acme", true))
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/tenants/tenant-1/contacts/contact-1":
			var req contacts.UpdateContactRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			require.NotNil(t, req.Name)
			assert.Equal(t, "Acme Updated", *req.Name)

			require.NotNil(t, req.IsActive)
			assert.False(t, *req.IsActive)
			_ = json.NewEncoder(w).Encode(contactPayload("Acme Updated", false))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/tenants/tenant-1/contacts/contact-1":
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "deleted"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/contacts/import":
			var req contacts.ImportContactsRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "contacts.csv", req.FileName)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"rows_processed":   1,
				"contacts_created": 1,
				"rows_skipped":     0,
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/invoices/import":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"rows_processed":   1,
				"invoices_created": 1,
				"lines_imported":   1,
				"rows_skipped":     0,
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/journal-entries/import-opening-balances":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"journal_entry": map[string]any{
					"id":           "je-1",
					"entry_number": "JE-2026-001",
				},
				"lines_imported": 1,
				"total_debit":    "500.00",
				"total_credit":   "500.00",
			})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	t.Setenv("OA_BASE_URL", server.URL)

	app, stdout, _ := newTestCLIApp()

	err := app.run(context.Background(), []string{
		"contacts",
		"list",
		"--type", "customer",
		"--search", "acme",
		"--active-only",
		"--json",
	})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"name": "Acme"`)

	stdout.Reset()
	err = app.run(context.Background(), []string{
		"contacts",
		"create",
		"--name", "Acme",
		"--email", "hello@example.com",
	})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Created contact Acme (contact-1)")

	stdout.Reset()
	err = app.run(context.Background(), []string{"contacts", "get", "--id", "contact-1"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Contact Acme")

	stdout.Reset()
	err = app.run(context.Background(), []string{
		"contacts",
		"update",
		"--id", "contact-1",
		"--name", "Acme Updated",
		"--active", "false",
	})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Contact Acme Updated")
	assert.Contains(t, stdout.String(), "Active: false")

	stdout.Reset()
	err = app.run(context.Background(), []string{"contacts", "delete", "--id", "contact-1"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Deleted contact contact-1")

	stdout.Reset()
	err = app.run(context.Background(), []string{"contacts", "import", "--file", contactsFile})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Processed 1 rows, created 1 contacts, skipped 0 rows")
}

func TestTaskCLI(t *testing.T) {
	configureCLIEnv(t)
	id := "19b41139-c34e-4415-a5b8-58bc53e42ba6"
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		require.Equal(t, "Bearer test", r.Header.Get("Authorization"))
		switch calls {
		case 1:
			require.Equal(t, "GET", r.Method)
			require.Equal(t, "overdue", r.URL.Query().Get("period"))
			require.Equal(t, "/api/v1/tenants/tenant-1/deadlines", r.URL.Path)
		case 2:
			require.Equal(t, "PATCH", r.Method)
			require.Equal(t, "/api/v1/tenants/tenant-1/tasks/"+id, r.URL.Path)
		case 3:
			require.Equal(t, "GET", r.Method)
			require.Equal(t, "/api/v1/tenants/tenant-1/tasks/"+id+"/review", r.URL.Path)
		case 4:
			require.Equal(t, "POST", r.Method)
			require.Equal(t, "/api/v1/tenants/tenant-1/tasks/"+id+"/drafts", r.URL.Path)
		case 5:
			require.Equal(t, "POST", r.Method)
			require.Equal(t, "/api/v1/tenants/tenant-1/tasks/"+id+"/review", r.URL.Path)
			var body struct {
				Version  int
				Decision string
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			require.Equal(t, 2, body.Version)
			require.Equal(t, "approve", body.Decision)
		}
		_, _ = w.Write([]byte("{}"))
	}))
	defer server.Close()
	require.NoError(t, saveConfig(&cliConfig{BaseURL: server.URL, TenantID: "tenant-1", APIToken: "test"}))
	app, _, _ := newTestCLIApp()
	require.NoError(t, app.run(context.Background(), []string{"tasks", "deadlines", "--query", "period=overdue"}))
	require.NoError(t, app.run(context.Background(), []string{"tasks", "update", "--task-id", id, "--body", `{"due_date":null}`}))
	require.NoError(t, app.run(context.Background(), []string{"tasks", "review", "--task-id", id}))
	require.NoError(t, app.run(context.Background(), []string{"tasks", "submit-draft", "--task-id", id, "--body", `{"expected_version":1,"body":"Revision"}`}))
	require.NoError(t, app.run(context.Background(), []string{"tasks", "decide", "--task-id", id, "--body", `{"version":2,"decision":"approve"}`}))
	require.Equal(t, 5, calls)
}

func TestCLITaskStarters(t *testing.T) {
	configureCLIEnv(t)
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		_, _ = w.Write([]byte("{}"))
	}))
	defer server.Close()
	require.NoError(t, saveConfig(&cliConfig{BaseURL: server.URL, TenantID: "tenant-1", APIToken: "test"}))
	app, _, _ := newTestCLIApp()
	require.NoError(t, app.run(context.Background(), []string{"tasks", "starters"}))
	require.NoError(t, app.run(context.Background(), []string{"tasks", "install-starter", "--key", "wills"}))
	require.ErrorContains(t, app.run(context.Background(), []string{"tasks", "install-starter"}), "--key required")
	assert.Equal(t, []string{"GET /api/v1/tenants/tenant-1/starter-templates", "POST /api/v1/tenants/tenant-1/starter-templates/wills/install"}, paths)
}

func TestCLICreateSampleMatter(t *testing.T) {
	configureCLIEnv(t)
	var bodies []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "POST /api/v1/tenants/tenant-1/sample-matter", r.Method+" "+r.URL.Path)
		raw, _ := io.ReadAll(r.Body)
		bodies = append(bodies, strings.TrimSpace(string(raw)))
		_, _ = w.Write([]byte("{}"))
	}))
	defer server.Close()
	require.NoError(t, saveConfig(&cliConfig{BaseURL: server.URL, TenantID: "tenant-1", APIToken: "test"}))
	app, _, _ := newTestCLIApp()
	id := uuid.NewString()
	require.NoError(t, app.run(context.Background(), []string{"matters", "create-sample"}))
	require.NoError(t, app.run(context.Background(), []string{"matters", "create-sample", "--template-id", id}))
	require.ErrorContains(t, app.run(context.Background(), []string{"matters", "create-sample", "--template-id", "x"}), "--template-id")
	assert.Equal(t, []string{"", `{"template_id":"` + id + `"}`}, bodies)
}

func TestAuthRegistrationStatusCommand(t *testing.T) {
	configureCLIEnv(t)
	status := map[string]bool{"open": true, "first_user": true}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		require.Equal(t, "/api/v1/auth/registration", r.URL.Path)
		require.Empty(t, r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(status))
	}))
	defer server.Close()

	app, stdout, _ := newTestCLIApp()
	for _, tc := range []struct {
		open, firstUser bool
		want            string
	}{
		{open: true, firstUser: true, want: "Sign-up is open for the first (owner) account\n"},
		{open: true, want: "Sign-up is open\n"},
		{want: "Sign-up is closed\n"},
	} {
		status["open"], status["first_user"] = tc.open, tc.firstUser
		stdout.Reset()
		require.NoError(t, app.run(context.Background(), []string{"auth", "registration-status", "--base-url", server.URL}))
		assert.Equal(t, tc.want, stdout.String())
	}

	stdout.Reset()
	require.NoError(t, app.run(context.Background(), []string{"auth", "registration-status", "--base-url", server.URL, "--json"}))
	assert.JSONEq(t, `{"open": false, "first_user": false}`, stdout.String())

	err := app.run(context.Background(), []string{"auth", "registration-status", "--bogus"})
	require.ErrorContains(t, err, "flag provided but not defined")

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "GET /api/v1/auth/registration", r.Method+" "+r.URL.Path)
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "registration status unavailable"})
	}))
	defer failing.Close()
	err = app.run(context.Background(), []string{"auth", "registration-status", "--base-url", failing.URL})
	require.ErrorContains(t, err, "registration status unavailable")
}

func TestWorkspaceFileCommands(t *testing.T) {
	configureCLIEnv(t)
	const id = "243c49c0-283c-4ec7-90ce-4627473b57c3"
	const scopeID = "f3fa13ac-27da-45cb-ac2e-05d6b3437f13"
	file := filepath.Join(t.TempDir(), "lease.pdf")
	require.NoError(t, os.WriteFile(file, []byte("synthetic lease"), 0600))
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		require.Equal(t, "Bearer test", r.Header.Get("Authorization"))
		switch calls {
		case 1:
			require.Equal(t, "GET", r.Method)
			require.Equal(t, "/api/v1/tenants/tenant-1/files", r.URL.Path)
			require.Empty(t, r.URL.RawQuery)
		case 2:
			require.Equal(t, "GET", r.Method)
			require.Equal(t, "scope=matter&scope_id="+scopeID, r.URL.RawQuery)
		case 3:
			require.Equal(t, "POST", r.Method)
			require.Equal(t, "/api/v1/tenants/tenant-1/files", r.URL.Path)
			require.Equal(t, "matter", r.FormValue("scope"))
			require.Equal(t, scopeID, r.FormValue("scope_id"))
			f, h, err := r.FormFile("file")
			require.NoError(t, err)
			defer f.Close()
			require.Equal(t, "lease.pdf", h.Filename)
			content, err := io.ReadAll(f)
			require.NoError(t, err)
			require.Equal(t, "synthetic lease", string(content))
		case 4:
			require.Equal(t, "POST", r.Method)
			require.Equal(t, "/api/v1/tenants/tenant-1/files/"+id+"/shares", r.URL.Path)
			body, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			require.JSONEq(t, `{"scope":"task","scope_id":"`+scopeID+`","confirmed":true}`, string(body))
		case 5:
			require.Equal(t, "GET", r.Method)
			require.Equal(t, "/api/v1/tenants/tenant-1/files/"+id+"/download", r.URL.Path)
			_, _ = io.WriteString(w, "synthetic lease")
			return
		case 6:
			require.Equal(t, "DELETE", r.Method)
			require.Equal(t, "/api/v1/tenants/tenant-1/files/"+id+"/shares/"+"task"+"/"+scopeID, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
			return
		default:
			t.Fatalf("unexpected request %s", r.URL)
		}
		_, _ = io.WriteString(w, `{}`)
	}))
	defer server.Close()
	require.NoError(t, saveConfig(&cliConfig{BaseURL: server.URL, TenantID: "tenant-1", APIToken: "test"}))
	app, out, _ := newTestCLIApp()
	ctx := context.Background()
	require.NoError(t, app.run(ctx, []string{"files", "list"}))
	require.NoError(t, app.run(ctx, []string{"files", "list", "--scope", "matter", "--scope-id", scopeID}))
	require.NoError(t, app.run(ctx, []string{"files", "upload", "--scope", "matter", "--scope-id", scopeID, "--file", file}))
	require.Error(t, app.run(ctx, []string{"files", "share", "--scope", "task", "--scope-id", scopeID, "--file-id", id}))
	require.NoError(t, app.run(ctx, []string{"files", "share", "--scope", "task", "--scope-id", scopeID, "--file-id", id, "--confirm"}))
	out.Reset()
	require.NoError(t, app.run(ctx, []string{"files", "download", "--file-id", id}))
	require.Equal(t, "synthetic lease", out.String())
	require.NoError(t, app.run(ctx, []string{"files", "unshare", "--scope", "task", "--scope-id", scopeID, "--file-id", id}))
	require.Equal(t, 6, calls)
}

func TestWorkspaceFilesRejectedRequests(t *testing.T) {
	configureCLIEnv(t)
	app, _, _ := newTestCLIApp()
	ctx := context.Background()
	const id = "243c49c0-283c-4ec7-90ce-4627473b57c3"
	for _, args := range [][]string{
		{"files"}, {"files", "invalid"}, {"files", "list", "--invalid"}, {"files", "download", "--file-id", "bad"},
		{"files", "upload", "--scope", "workspace", "--scope-id", id}, {"files", "list", "--scope", "task"},
		{"files", "list"},
	} {
		require.Error(t, app.run(ctx, args), args)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "unavailable", http.StatusForbidden) }))
	defer server.Close()
	require.NoError(t, saveConfig(&cliConfig{BaseURL: server.URL, TenantID: "tenant-1", APIToken: "test"}))
	dir := t.TempDir()
	filename := filepath.Join(dir, "file.pdf")
	upload := func(name string) error {
		return app.run(ctx, []string{"files", "upload", "--scope", "matter", "--scope-id", id, "--file", name})
	}
	require.Error(t, upload(filename)) // missing
	require.Error(t, upload(dir))      // unreadable as a regular file
	require.NoError(t, os.WriteFile(filename, nil, 0600))
	require.Error(t, upload(filename)) // empty
	require.NoError(t, os.WriteFile(filename, []byte("synthetic"), 0600))
	require.Error(t, upload(filename)) // service denied
	require.Error(t, app.run(ctx, []string{"files", "list"}))
	require.Error(t, app.run(ctx, []string{"files", "download", "--file-id", id}))
}

func TestAgentMemberCLI(t *testing.T) {
	configureCLIEnv(t)
	const id = "19b41139-c34e-4415-a5b8-58bc53e42ba6"
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		require.Equal(t, "Bearer test", r.Header.Get("Authorization"))
		switch calls {
		case 1:
			require.Equal(t, "GET", r.Method)
			require.Equal(t, "/api/v1/tenants/tenant-1/agent-members", r.URL.Path)
		case 2:
			require.Equal(t, "POST", r.Method)
			require.Equal(t, "/api/v1/tenants/tenant-1/agent-members", r.URL.Path)
		case 3:
			require.Equal(t, "PATCH", r.Method)
			require.Equal(t, "/api/v1/tenants/tenant-1/agent-members/"+id, r.URL.Path)
		case 4:
			require.Equal(t, "PUT", r.Method)
			require.Equal(t, "/api/v1/tenants/tenant-1/agent-members/pause", r.URL.Path)
		case 5:
			require.Equal(t, "DELETE", r.Method)
			require.Equal(t, "/api/v1/tenants/tenant-1/agent-members/"+id, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
			return
		case 6:
			require.Equal(t, "GET", r.Method)
			require.Equal(t, "/api/v1/tenants/tenant-1/agent-members/"+id+"/runner-credentials", r.URL.Path)
		case 7:
			require.Equal(t, "POST", r.Method)
			require.Equal(t, "/api/v1/tenants/tenant-1/agent-members/"+id+"/runner-credentials", r.URL.Path)
			_, _ = w.Write([]byte(`{"id":"issued","token":"one-time-test-token"}`))
			return
		case 8:
			require.Equal(t, "DELETE", r.Method)
			require.Equal(t, "/api/v1/tenants/tenant-1/agent-members/"+id+"/runner-credentials/"+id, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
			return
		case 9:
			require.Equal(t, "GET", r.Method)
			require.Equal(t, "/api/v1/tenants/tenant-1/agent-members/"+id+"/runs", r.URL.Path)
		}
		_, _ = w.Write([]byte("{}"))
	}))
	defer server.Close()
	require.NoError(t, saveConfig(&cliConfig{BaseURL: server.URL, TenantID: "tenant-1", APIToken: "test"}))
	app, stdout, _ := newTestCLIApp()
	ctx := context.Background()
	require.Error(t, app.run(ctx, []string{"agent"}))
	require.Error(t, app.run(ctx, []string{"agent", "unknown"}))
	require.NoError(t, app.run(ctx, []string{"agent", "list"}))
	require.NoError(t, app.run(ctx, []string{"agent", "create", "--body", `{"name":"Drafting"}`}))
	require.NoError(t, app.run(ctx, []string{"agent", "rename", "--agent-id", id, "--body", `{"name":"Intake"}`}))
	require.NoError(t, app.run(ctx, []string{"agent", "pause", "--body", `{"paused":true}`}))
	require.NoError(t, app.run(ctx, []string{"agent", "revoke", "--agent-id", id}))
	require.NoError(t, app.run(ctx, []string{"agent", "credentials", "--agent-id", id}))
	require.NoError(t, app.run(ctx, []string{"agent", "issue-credential", "--agent-id", id}))
	require.Contains(t, stdout.String(), "one-time-test-token")
	require.NoError(t, app.run(ctx, []string{"agent", "revoke-credential", "--agent-id", id, "--credential-id", id}))
	require.NoError(t, app.run(ctx, []string{"agent", "runs", "--agent-id", id}))
	require.Equal(t, 9, calls)
}

func TestCLIAdminBackupStatus(t *testing.T) {
	configureCLIEnv(t)
	require.NoError(t, saveConfig(&cliConfig{BaseURL: "https://placeholder.example.com", APIToken: "oa_saved_token"}))
	app, stdout, _ := newTestCLIApp()
	ctx := context.Background()

	body := `{"state":"failing","last_success_at":"2026-12-03T03:00:41Z","last_attempt_at":"2026-12-04T03:00:00Z","offsite_configured":true,"repositories":[` +
		`{"name":"local","configured":true,"result":"ok","last_success_at":"2026-12-04T03:00:41Z","last_attempt_at":"2026-12-04T03:00:00Z","error_code":""},` +
		`{"name":"offsite","configured":true,"result":"failed","last_success_at":"2026-12-03T03:00:41Z","last_attempt_at":"2026-12-04T03:00:00Z","error_code":"repo_unreachable"}]}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/admin/backup-status":
			_, _ = w.Write([]byte(body))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()
	t.Setenv("OA_BASE_URL", server.URL)

	require.NoError(t, app.run(ctx, []string{"admin", "backup", "status"}))
	out := stdout.String()
	for _, want := range []string{
		"Backups: failing",
		"Last full backup: 2026-12-03T03:00:41Z",
		"Last attempt: 2026-12-04T03:00:00Z",
		"Off-site backup: set up",
		"REPOSITORY", "offsite", "repo_unreachable",
	} {
		assert.Contains(t, out, want)
	}

	stdout.Reset()
	require.NoError(t, app.run(ctx, []string{"admin", "backups", "status", "--json"}))
	assert.Contains(t, stdout.String(), `"state": "failing"`)
	assert.Contains(t, stdout.String(), `"error_code": "repo_unreachable"`)

	body = `{"state":"not_configured","last_success_at":null,"last_attempt_at":null,"offsite_configured":false,"repositories":[]}`
	stdout.Reset()
	require.NoError(t, app.run(ctx, []string{"admin", "backup", "status"}))
	assert.Equal(t, "Backups: not reported on this installation\n", stdout.String())

	body = `{"state":"ok","last_success_at":"2026-12-04T03:00:41Z","last_attempt_at":"2026-12-04T03:00:00Z","offsite_configured":false,"repositories":[]}`
	stdout.Reset()
	require.NoError(t, app.run(ctx, []string{"admin", "backup", "status"}))
	assert.Contains(t, stdout.String(), "Off-site backup: not set up")
	assert.NotContains(t, stdout.String(), "REPOSITORY")
}

func TestCLIAdminBackupStatusErrors(t *testing.T) {
	app, _, _ := newTestCLIApp()
	ctx := context.Background()
	for _, tt := range []struct {
		name string
		args []string
		want string
	}{
		{"missing subcommand", nil, "admin backup subcommand required"},
		{"unknown subcommand", []string{"run"}, `unknown admin backup subcommand "run"`},
		{"invalid flag", []string{"status", "--bogus"}, "flag provided but not defined"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assert.ErrorContains(t, app.runAdminBackup(ctx, nil, tt.args), tt.want)
		})
	}

	configureCLIEnv(t)
	require.NoError(t, saveConfig(&cliConfig{BaseURL: "https://placeholder.example.com", APIToken: "oa_saved_token"}))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"Insufficient permissions"}`))
	}))
	defer server.Close()
	t.Setenv("OA_BASE_URL", server.URL)
	assert.ErrorContains(t, app.run(ctx, []string{"admin", "backup", "status"}), "Insufficient permissions")
}

func TestCLIMatters(t *testing.T) {
	configureCLIEnv(t)
	const id = "19b41139-c34e-4415-a5b8-58bc53e42ba6"
	const contact = "221cc338-a352-4b1c-8a11-4f46ff75e962"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		result := contacts.Matter{ID: id, ContactID: contact, Name: "Lease", TenantID: "tenant-1"}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/matters":
			fmt.Fprint(w, "[]")
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/tenants/tenant-1/matters/19b41139-c34e-4415-a5b8-58bc53e42ba6/metadata":
			var metadata contacts.MatterMetadata
			require.NoError(t, json.NewDecoder(r.Body).Decode(&metadata))
			require.Equal(t, "LEASE", metadata.Reference)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/matters/19b41139-c34e-4415-a5b8-58bc53e42ba6/access":
			fmt.Fprint(w, "{}")
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/tenants/tenant-1/matters/19b41139-c34e-4415-a5b8-58bc53e42ba6/access":
			var access contacts.MatterAccess
			require.NoError(t, json.NewDecoder(r.Body).Decode(&access))
			require.True(t, access.Restricted)
			require.Equal(t, []string{contact}, access.UserIDs)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/contacts/221cc338-a352-4b1c-8a11-4f46ff75e962/matters":
			assert.NoError(t, json.NewEncoder(w).Encode([]contacts.Matter{result}))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/contacts/221cc338-a352-4b1c-8a11-4f46ff75e962/matters":
			var body contacts.CreateMatterRequest
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			assert.Equal(t, "Lease", body.Name)
			assert.NoError(t, json.NewEncoder(w).Encode(result))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/matters/19b41139-c34e-4415-a5b8-58bc53e42ba6":
			assert.NoError(t, json.NewEncoder(w).Encode(result))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	require.NoError(t, saveConfig(&cliConfig{BaseURL: server.URL, TenantID: "tenant-1", APIToken: "test"}))
	app, out, _ := newTestCLIApp()
	ctx := context.Background()
	require.NoError(t, app.run(ctx, []string{"matters", "workspace"}))
	require.NoError(t, app.run(ctx, []string{"matters", "set-metadata", "--matter-id", id, "--body", `{"reference":"LEASE"}`}))
	require.NoError(t, app.run(ctx, []string{"matters", "access", "--id", id}))
	require.NoError(t, app.run(ctx, []string{"matters", "set-access", "--id", id, "--mode", "restricted", "--user-ids", contact}))
	require.Error(t, app.run(ctx, []string{"matters", "set-access", "--id", id}))
	require.NoError(t, app.run(ctx, []string{"matters", "create", "--contact-id", contact, "--name", "Lease"}))
	require.Contains(t, out.String(), id)
	out.Reset()
	require.NoError(t, app.run(ctx, []string{"matters", "list", "--contact-id", contact}))
	require.Contains(t, out.String(), "Lease")
	out.Reset()
	require.NoError(t, app.run(ctx, []string{"matters", "get", "--id", id, "--json"}))
	require.Contains(t, out.String(), contact)
}

func TestCLIPracticeCommandBranches(t *testing.T) {
	configureCLIEnv(t)
	const id = "19b41139-c34e-4415-a5b8-58bc53e42ba6"
	const contact = "221cc338-a352-4b1c-8a11-4f46ff75e962"
	ctx := context.Background()
	app, stdout, _ := newTestCLIApp()

	for _, args := range [][]string{
		{"matters", "get", "--id", id},
		{"matters", "create-sample"},
		{"search", "--query", "lease"},
		{"tasks", "list"},
	} {
		require.ErrorContains(t, app.run(ctx, args), "no API token configured")
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/contacts/"+contact+"/matters":
			assert.NoError(t, json.NewEncoder(w).Encode([]contacts.Matter{{ID: id, ContactID: contact, Name: "Lease", TenantID: "tenant-1"}}))
		default:
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "practice request failed"})
		}
	}))
	defer server.Close()
	require.NoError(t, saveConfig(&cliConfig{BaseURL: server.URL, TenantID: "tenant-1", APIToken: "test"}))

	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{name: "matters unknown", args: []string{"matters", "archive"}, want: `unknown matters subcommand "archive"`},
		{name: "matters flag", args: []string{"matters", "list", "--bogus"}, want: "flag provided but not defined"},
		{name: "matters invalid id", args: []string{"matters", "get", "--id", "nope"}, want: "a valid client or matter ID is required"},
		{name: "matters access API error", args: []string{"matters", "access", "--id", id}, want: "practice request failed"},
		{name: "matters list API error", args: []string{"matters", "list", "--contact-id", id}, want: "practice request failed"},
		{name: "matters create without name", args: []string{"matters", "create", "--contact-id", contact, "--name", " "}, want: "name is required"},
		{name: "matters get API error", args: []string{"matters", "get", "--id", id}, want: "practice request failed"},
		{name: "sample matter flag", args: []string{"matters", "create-sample", "--bogus"}, want: "flag provided but not defined"},
		{name: "sample matter API error", args: []string{"matters", "create-sample"}, want: "practice request failed"},
		{name: "search flag", args: []string{"search", "--bogus"}, want: "flag provided but not defined"},
		{name: "search API error", args: []string{"search", "--query", "lease"}, want: "practice request failed"},
		{name: "tasks unknown", args: []string{"tasks", "archive"}, want: `unknown tasks subcommand "archive"`},
		{name: "tasks flag", args: []string{"tasks", "get", "--bogus"}, want: "flag provided but not defined"},
		{name: "tasks invalid id", args: []string{"tasks", "get", "--task-id", "nope"}, want: "valid --task-id required"},
		{name: "tasks body not object", args: []string{"tasks", "update", "--task-id", id, "--body", "[]"}, want: "--body requires a JSON object"},
		{name: "tasks bad query", args: []string{"tasks", "list", "--query", "%zz"}, want: "invalid URL escape"},
		{name: "tasks API error", args: []string{"tasks", "get", "--task-id", id}, want: "practice request failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout.Reset()
			require.ErrorContains(t, app.run(ctx, tc.args), tc.want)
			assert.Empty(t, stdout.String())
		})
	}

	stdout.Reset()
	require.NoError(t, app.run(ctx, []string{"matters", "list", "--contact-id", contact, "--json"}))
	assert.Contains(t, stdout.String(), `"name": "Lease"`)

	broken := &cliApp{stdout: failingWriter{}, stderr: &strings.Builder{}}
	require.ErrorContains(t, broken.run(ctx, []string{"matters", "list", "--contact-id", contact}), "write failed")
}

func TestCLITaxCodesCommands(t *testing.T) {
	configureCLIEnv(t)
	require.NoError(t, saveConfig(&cliConfig{
		BaseURL:    "https://placeholder.example.com",
		TenantID:   "tenant-1",
		TenantName: "Alpha",
		TenantSlug: "alpha",
		APIToken:   "oa_saved_token",
	}))

	codePayload := func(active bool) map[string]any {
		return map[string]any{
			"id": "11111111-1111-1111-1111-111111111111", "tenant_id": "tenant-1", "code": "HST13", "name": "HST 13%", "kind": "TAXABLE",
			"rate": "13", "applies_to": "BOTH", "itc_percent": "100", "is_active": active, "is_system": true,
		}
	}
	taxCodeID := "22222222-2222-2222-2222-222222222222"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer denied" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		assert.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/modules/finance/tax-codes":
			assert.Contains(t, []string{"true", ""}, r.URL.Query().Get("include_inactive"))
			_ = json.NewEncoder(w).Encode([]map[string]any{codePayload(true)})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/modules/finance/tax-codes/defaults":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"accounts": map[string]string{"33333333-3333-3333-3333-333333333333": "11111111-1111-1111-1111-111111111111"},
				"contacts": map[string]string{"99999999-9999-9999-9999-999999999999": "11111111-1111-1111-1111-111111111111", "44444444-4444-4444-4444-444444444444": "tc-unknown"},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/modules/finance/tax-codes":
			var req map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "HST13", req["code"])
			assert.Equal(t, "TAXABLE", req["kind"])
			assert.Equal(t, "PURCHASE", req["applies_to"])
			assert.Equal(t, "50", req["itc_percent"])
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(codePayload(true))
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/tenants/tenant-1/modules/finance/tax-codes/11111111-1111-1111-1111-111111111111":
			var req map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.IsType(t, false, req["is_active"])
			assert.Equal(t, "HST", req["name"])
			assert.Equal(t, "13.5", req["rate"])
			assert.Equal(t, "2027-01-01", req["rate_effective_from"])
			assert.Equal(t, "SALES", req["applies_to"])
			assert.Equal(t, "100", req["itc_percent"])
			_ = json.NewEncoder(w).Encode(codePayload(false))
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/tenants/tenant-1/modules/finance/accounts/33333333-3333-3333-3333-333333333333/tax-code":
			var req map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, taxCodeID, req["tax_code_id"])
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "updated"})
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/tenants/tenant-1/modules/finance/contacts/44444444-4444-4444-4444-444444444444/tax-code":
			var req map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Nil(t, req["tax_code_id"])
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "updated"})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()
	t.Setenv("OA_BASE_URL", server.URL)

	app, stdout, _ := newTestCLIApp()

	err := app.run(context.Background(), []string{"tax-codes", "list", "--include-inactive"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "HST13")

	stdout.Reset()
	err = app.run(context.Background(), []string{"tax-codes", "list", "--include-inactive", "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"kind": "TAXABLE"`)

	stdout.Reset()
	err = app.run(context.Background(), []string{"tax-codes", "defaults"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "33333333-3333-3333-3333-333333333333")
	assert.Contains(t, stdout.String(), "HST13")
	assert.Less(t, strings.Index(stdout.String(), "44444444-4444-4444-4444-444444444444"), strings.Index(stdout.String(), "99999999-9999-9999-9999-999999999999"), "owners are listed in id order")
	assert.Contains(t, stdout.String(), "tc-unknown", "a code that cannot be named is shown by id")

	stdout.Reset()
	err = app.run(context.Background(), []string{"tax-codes", "defaults", "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"33333333-3333-3333-3333-333333333333": "11111111-1111-1111-1111-111111111111"`)

	stdout.Reset()
	err = app.run(context.Background(), []string{"tax-codes", "create", "--code", "HST13", "--name", "HST 13%", "--kind", "taxable", "--rate", "13", "--applies-to", "purchase", "--itc-percent", "50"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Created tax code HST13 (11111111-1111-1111-1111-111111111111)")

	stdout.Reset()
	err = app.run(context.Background(), []string{"tax-codes", "update", "--id", "11111111-1111-1111-1111-111111111111", "--name", "HST", "--rate", "13.5", "--rate-effective-from", "2027-01-01", "--applies-to", "sales", "--itc-percent", "100", "--active", "false"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Updated tax code HST13 (11111111-1111-1111-1111-111111111111)")

	stdout.Reset()
	err = app.run(context.Background(), []string{"tax-codes", "set-account-default", "--account-id", "33333333-3333-3333-3333-333333333333", "--tax-code-id", taxCodeID})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Default tax code set")

	stdout.Reset()
	err = app.run(context.Background(), []string{"tax-codes", "set-contact-default", "--contact-id", "44444444-4444-4444-4444-444444444444", "--clear"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Default tax code cleared")

	for _, tt := range []struct {
		name     string
		args     []string
		wantText string
	}{
		{name: "list invalid flag", args: []string{"tax-codes", "list", "--unknown"}, wantText: "flag provided but not defined"},
		{name: "defaults invalid flag", args: []string{"tax-codes", "defaults", "--unknown"}, wantText: "flag provided but not defined"},
		{name: "create invalid flag", args: []string{"tax-codes", "create", "--unknown"}, wantText: "flag provided but not defined"},
		{name: "update invalid flag", args: []string{"tax-codes", "update", "--unknown"}, wantText: "flag provided but not defined"},
		{name: "set-account-default invalid flag", args: []string{"tax-codes", "set-account-default", "--unknown"}, wantText: "flag provided but not defined"},
		{name: "missing subcommand", args: []string{"tax-codes"}, wantText: "tax-codes subcommand required"},
		{name: "unknown subcommand", args: []string{"tax-codes", "archive"}, wantText: `unknown tax-codes subcommand "archive"`},
		{name: "create bad rate", args: []string{"tax-codes", "create", "--rate", "abc"}, wantText: "rate must be a number"},
		{name: "create bad itc", args: []string{"tax-codes", "create", "--itc-percent", "abc"}, wantText: "itc-percent must be a number"},
		{name: "update missing id", args: []string{"tax-codes", "update"}, wantText: "id is required"},
		{name: "update bad rate", args: []string{"tax-codes", "update", "--id", "11111111-1111-1111-1111-111111111111", "--rate", "abc"}, wantText: "rate must be a number"},
		{name: "update bad itc", args: []string{"tax-codes", "update", "--id", "11111111-1111-1111-1111-111111111111", "--itc-percent", "abc"}, wantText: "itc-percent must be a number"},
		{name: "update bad active", args: []string{"tax-codes", "update", "--id", "11111111-1111-1111-1111-111111111111", "--active", "maybe"}, wantText: "active must be true or false"},
		{name: "account default missing id", args: []string{"tax-codes", "set-account-default", "--clear"}, wantText: "account-id is required"},
		{name: "contact default needs one of code or clear", args: []string{"tax-codes", "set-contact-default", "--contact-id", "44444444-4444-4444-4444-444444444444"}, wantText: "give either --tax-code-id or --clear"},
		{name: "default rejects both", args: []string{"tax-codes", "set-contact-default", "--contact-id", "44444444-4444-4444-4444-444444444444", "--clear", "--tax-code-id", taxCodeID}, wantText: "give either --tax-code-id or --clear"},
		{name: "default rejects bad code id", args: []string{"tax-codes", "set-account-default", "--account-id", "33333333-3333-3333-3333-333333333333", "--tax-code-id", "nope"}, wantText: "tax-code-id"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := app.run(context.Background(), tt.args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantText)
		})
	}
	stdout.Reset()
	require.NoError(t, app.run(context.Background(), []string{"tax-codes", "list"}))
	require.NoError(t, app.run(context.Background(), []string{"tax-codes", "create", "--code", "HST13", "--name", "HST 13%", "--kind", "taxable", "--applies-to", "purchase", "--itc-percent", "50", "--json"}))
	require.NoError(t, app.run(context.Background(), []string{"tax-codes", "update", "--id", "11111111-1111-1111-1111-111111111111", "--name", "HST", "--rate", "13.5", "--rate-effective-from", "2027-01-01", "--itc-percent", "100", "--applies-to", "sales", "--active", "false", "--json"}))
	// Cover reactivation while keeping the assertions for the full update request.
	require.NoError(t, app.run(context.Background(), []string{"tax-codes", "update", "--id", "11111111-1111-1111-1111-111111111111", "--name", "HST", "--rate", "13.5", "--rate-effective-from", "2027-01-01", "--itc-percent", "100", "--applies-to", "sales", "--active", "true"}))
	t.Setenv("OA_API_TOKEN", "denied")
	for _, args := range [][]string{
		{"tax-codes", "list"},
		{"tax-codes", "defaults"},
		{"tax-codes", "create"},
		{"tax-codes", "update", "--id", "11111111-1111-1111-1111-111111111111"},
		{"tax-codes", "set-account-default", "--account-id", "33333333-3333-3333-3333-333333333333", "--clear"},
	} {
		require.Error(t, app.run(context.Background(), args))
	}
	t.Setenv("OA_API_TOKEN", "")
	require.NoError(t, saveConfig(&cliConfig{BaseURL: server.URL}))
	require.ErrorContains(t, app.run(context.Background(), []string{"tax-codes", "list"}), "no API token")

}
