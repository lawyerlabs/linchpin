package docs

import (
	"os"
	"strings"
	"testing"
)

func TestCLIDocumentsOperatorAndPluginParity(t *testing.T) {
	requireDocSnippets(t, "CLI.md", []string{
		"--no-retention",
		"--min-size-bytes",
		"--allow-missing-checksum",
		"--allow-non-empty",
		"--skip-checksum",
		"--status-dir",
		"--backup-calendar",
		"--offsite-calendar",
		"--health-calendar",
		"--restore-calendar",
		"--query",
		"--body-file",
		"GET, POST, PUT, PATCH, and DELETE",
		"requires the token user to be an instance operator",
	})
}

func TestAPIDocumentsPluginRuntime(t *testing.T) {
	requireDocSnippets(t, "API.md", []string{
		"Tenant runtime routes support `GET`, `POST`, `PUT`, `PATCH`, and `DELETE`",
		"returns the plugin runtime status code, response headers, and raw response body",
		"they require an instance operator, not a firm role",
	})
}

func TestPluginGuideDocumentsRuntimeInvokeAndAdminMembership(t *testing.T) {
	requireDocSnippets(t, "PLUGINS.md", []string{
		"oli plugins runtime invoke --id <plugin-id> --method GET|POST|PUT|PATCH|DELETE --path <route>",
		"--query",
		"--body-file",
		"raw response body",
		"they require an instance operator, not a firm role",
		"GET    /api/v1/tenants/:id/plugins/:pid/runtime/*",
		"PATCH  /api/v1/tenants/:id/plugins/:pid/runtime/*",
		"DELETE /api/v1/tenants/:id/plugins/:pid/runtime/*",
	})
}

func TestCLIAndAPIDocumentBackupHealth(t *testing.T) {
	requireDocSnippets(t, "CLI.md", []string{
		"go run ./cmd/oa admin backup status",
		"go run ./cmd/oa admin backup status --json",
		"`ok`, `stale`, `failing` or `not_configured`",
		"report `not_configured`",
	})
	requireDocSnippets(t, "API.md", []string{
		"GET /admin/backup-status",
		"`BACKUP_STATUS_FILE`",
		"more than 26 hours ago",
		"never includes the status file's error text, file paths or repository locations",
	})
	requireDocSnippets(t, "DEPLOYMENT.md", []string{"`BACKUP_STATUS_FILE`"})
}

func requireDocSnippets(t *testing.T, path string, snippets []string) {
	t.Helper()

	payload, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	doc := string(payload)
	for _, snippet := range snippets {
		if !strings.Contains(doc, snippet) {
			t.Fatalf("%s missing snippet %q", path, snippet)
		}
	}
}
