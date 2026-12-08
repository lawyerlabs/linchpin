//go:build ee

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCLIFinanceLedger(t *testing.T) {
	configureCLIEnv(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer denied" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		assert.Equal(t, "Bearer saved", r.Header.Get("Authorization"))
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/modules/finance/ledger-checks":
			_, _ = io.WriteString(w, `{"consistent":false,"receivables":{"ledger":10,"sub_ledger":"12","difference":-2},"findings":[{"code":"UNPOSTED_DOCUMENTS","count":1,"amount":2,"description":"Missing entry","examples":["1001"]}]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/modules/finance/ledger/backfill":
			var body map[string]bool
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			assert.Contains(t, body, "apply")
			_, _ = fmt.Fprintf(w, `{"invoices":{"apply":%t,"would_post":1},"payments":{"apply":%t}}`, body["apply"], body["apply"])
		default:
			assert.Failf(t, "unexpected request", "%s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	t.Setenv("OA_BASE_URL", server.URL)
	t.Setenv("OA_TENANT_ID", "tenant-1")
	t.Setenv("OA_API_TOKEN", "saved")
	app, stdout, _ := newTestCLIApp()
	ctx := context.Background()
	require.NoError(t, app.run(ctx, []string{"ledger", "check"}))
	require.Contains(t, stdout.String(), "UNPOSTED_DOCUMENTS")
	require.Contains(t, stdout.String(), "1001")
	stdout.Reset()
	require.NoError(t, app.run(ctx, []string{"ledger", "check", "--json"}))
	require.Contains(t, stdout.String(), `"difference": -2`)
	stdout.Reset()
	require.NoError(t, app.run(ctx, []string{"ledger", "backfill"}))
	require.Contains(t, stdout.String(), "Dry run")
	stdout.Reset()
	require.NoError(t, app.run(ctx, []string{"ledger", "backfill", "--apply"}))
	require.Contains(t, stdout.String(), "Applied")
	stdout.Reset()
	require.NoError(t, app.run(ctx, []string{"ledger", "backfill", "--apply", "--json"}))
	require.Contains(t, stdout.String(), `"apply": true`)
	stdout.Reset()
	printLedgerCheck(stdout, &ledgerReport{Consistent: true})
	require.Contains(t, stdout.String(), "Consistent")

	require.ErrorContains(t, app.run(ctx, []string{"ledger"}), "subcommand required")
	require.ErrorContains(t, app.run(ctx, []string{"ledger", "export"}), "unknown ledger")
	for _, action := range []string{"check", "backfill"} {
		require.ErrorContains(t, app.run(ctx, []string{"ledger", action, "--bad"}), "flag provided but not defined")
		require.ErrorContains(t, app.run(ctx, []string{"ledger", action, "stray"}), "unexpected argument")
	}
	t.Setenv("OA_API_TOKEN", "denied")
	require.Error(t, app.run(ctx, []string{"ledger", "check"}))
	require.Error(t, app.run(ctx, []string{"ledger", "backfill"}))
	t.Setenv("OA_API_TOKEN", "")
	require.ErrorContains(t, app.run(ctx, []string{"ledger", "check"}), "no API token")
}

type closedCLIWriter struct{}

func (closedCLIWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestCLIStatementImport(t *testing.T) {
	configureCLIEnv(t)
	const account = "11111111-1111-1111-1111-111111111111"
	const statement = "date,amount\n2026-12-01,12.30\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if auth == "Bearer denied" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if auth == "Bearer invalid-result" {
			_, _ = io.WriteString(w, `{"committed":"unexpected"}`)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/modules/finance/bank-accounts/"+account+"/import" {
			query := r.URL.Query()
			assert.Equal(t, "generic", query.Get("format"))
			assert.Equal(t, "true", query.Get("skip_duplicates"))
			assert.Equal(t, "true", query.Get("all_or_nothing"))
			file, header, err := r.FormFile("file")
			if !assert.NoError(t, err) {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			defer file.Close()
			assert.Contains(t, []string{"statement.csv", "stdin.statement"}, header.Filename)
			content, err := io.ReadAll(file)
			assert.NoError(t, err)
			assert.Equal(t, statement, string(content))
			if query.Get("dry_run") == "true" {
				_, _ = io.WriteString(w, `{"dry_run":true,"committed":false,"transactions_imported":1,"errors":["example rejected row"],"preview":[{"row":1}]}`)
				return
			}
			_, _ = io.WriteString(w, `{"import_id":"batch-1","committed":false,"errors":["example rejected row"]}`)
			return
		}
		assert.Failf(t, "unexpected request", "%s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	t.Setenv("OA_BASE_URL", server.URL)
	t.Setenv("OA_TENANT_ID", "tenant-1")
	t.Setenv("OA_API_TOKEN", "saved")
	app, stdout, _ := newTestCLIApp()
	ctx := context.Background()
	input := writeTempCSV(t, "statement.csv", statement)
	require.NoError(t, app.run(ctx, []string{"banking", "transactions", "import", "--account-id", account, "--file", input, "--format", "GENERIC", "--dry-run"}))
	require.Contains(t, stdout.String(), "Dry run")
	require.Contains(t, stdout.String(), "example rejected row")
	stdout.Reset()
	args := []string{"banking", "transactions", "import", "--account-id", account, "--file", input, "--format", "generic", "--dry-run", "--json"}
	require.NoError(t, app.run(ctx, args))
	require.Contains(t, stdout.String(), `"preview"`)
	app.stdout = closedCLIWriter{}
	require.ErrorIs(t, app.run(ctx, args), io.ErrClosedPipe)
	app.stdout = stdout

	stdin, err := os.Open(input)
	require.NoError(t, err)
	saved := os.Stdin
	os.Stdin = stdin
	t.Cleanup(func() { os.Stdin = saved; _ = stdin.Close() })
	require.NoError(t, app.run(ctx, []string{"banking", "transactions", "import", "--account-id", account, "--file", "-", "--format", "generic", "--dry-run"}))
	require.ErrorContains(t, app.run(ctx, []string{"banking", "transactions", "import", "--account-id", account, "--file", input, "--format", "generic"}), "import refused")
	require.ErrorContains(t, app.run(ctx, []string{"banking"}), "requires transactions import")
	require.ErrorContains(t, app.run(ctx, []string{"banking", "transactions", "import", "--nope"}), "flag provided")
	require.ErrorContains(t, app.run(ctx, []string{"banking", "transactions", "import", "stray"}), "unexpected argument")
	require.ErrorContains(t, app.run(ctx, []string{"banking", "transactions", "import", "--account-id", "nope"}), "valid --account-id")
	require.ErrorContains(t, app.run(ctx, []string{"banking", "transactions", "import", "--account-id", account}), "--file is required")
	require.Error(t, app.run(ctx, []string{"banking", "transactions", "import", "--account-id", account, "--file", filepath.Join(t.TempDir(), "missing")}))
	require.Error(t, app.run(ctx, []string{"banking", "transactions", "import", "--account-id", account, "--file", t.TempDir()}))
	require.ErrorContains(t, app.run(ctx, []string{"banking", "transactions", "import", "--account-id", account, "--file", writeTempCSV(t, "empty.csv", "")}), "statement size")
	t.Setenv("OA_API_TOKEN", "denied")
	require.Error(t, app.run(ctx, args))
	t.Setenv("OA_API_TOKEN", "invalid-result")
	require.ErrorContains(t, app.run(ctx, args), "read import result")
	t.Setenv("OA_API_TOKEN", "")
	require.ErrorContains(t, app.run(ctx, args), "no API token")
}

func TestCLIFinanceCSVImports(t *testing.T) {
	configureCLIEnv(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/modules/finance/assets/import" {
			serveFinanceCSVImport(t, w, r)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/modules/finance/expenses/import" {
			serveFinanceCSVImport(t, w, r)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/modules/finance/recurring-invoices/import" {
			serveFinanceCSVImport(t, w, r)
			return
		}
		assert.Failf(t, "unexpected route", "%s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	t.Setenv("OA_BASE_URL", server.URL)
	t.Setenv("OA_TENANT_ID", "tenant-1")
	t.Setenv("OA_API_TOKEN", "saved")
	input := writeTempCSV(t, "import.csv", "import_key\nkey-1\n")
	app, _, _ := newTestCLIApp()
	require.NoError(t, app.run(context.Background(), []string{"assets", "import", "--file", input, "--preview"}))
	require.NoError(t, app.run(context.Background(), []string{"expenses", "import", "--file", input, "--preview"}))
	require.NoError(t, app.run(context.Background(), []string{"recurring-invoices", "import", "--file", input, "--preview"}))
}

func serveFinanceCSVImport(t *testing.T, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	if r.URL.Query().Get("preview") != "true" {
		assert.Failf(t, "unexpected preview", "%s", r.URL.String())
		w.WriteHeader(http.StatusNotFound)
		return
	}
	file, _, err := r.FormFile("file")
	require.NoError(t, err)
	defer file.Close()
	got, err := io.ReadAll(file)
	require.NoError(t, err)
	require.Equal(t, "import_key\nkey-1\n", string(got))
	_, _ = io.WriteString(w, `{"preview":true,"imported":1}`)
}
