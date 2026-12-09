//go:build ee

package main

import (
	"context"
	"encoding/json"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCLIHSTCommands(t *testing.T) {
	configureCLIEnv(t)
	const workpaperID = "11111111-1111-1111-1111-111111111111"
	const csv = "line,amount\n105,130.00\n"
	const request = `{"period_start":"2026-10-01","period_end":"2026-12-31","method":"regular"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer denied" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		assert.Equal(t, "Bearer oa_saved_token", r.Header.Get("Authorization"))
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/modules/finance/tax/hst/workpapers":
			_, _ = io.WriteString(w, `[{"id":"`+workpaperID+`"}]`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/modules/finance/tax/hst/workpapers":
			body, err := io.ReadAll(r.Body)
			assert.NoError(t, err)
			assert.JSONEq(t, request, string(body))
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"`+workpaperID+`"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/modules/finance/tax/hst/workpapers/"+workpaperID:
			_, _ = io.WriteString(w, `{"id":"`+workpaperID+`"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tenants/tenant-1/modules/finance/tax/hst/workpapers/"+workpaperID+"/export":
			w.Header().Set("Content-Type", "text/csv")
			_, _ = io.WriteString(w, csv)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tenants/tenant-1/modules/finance/tax/hst/workpapers/"+workpaperID+"/approve":
			var body map[string]string
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			assert.Equal(t, "Reviewed", body["note"])
			_, _ = io.WriteString(w, `{"id":"`+workpaperID+`","status":"approved"}`)
		default:
			assert.Failf(t, "unexpected request", "%s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	t.Setenv("OA_BASE_URL", server.URL)
	t.Setenv("OA_API_TOKEN", "oa_saved_token")
	t.Setenv("OA_TENANT_ID", "tenant-1")

	app, stdout, _ := newTestCLIApp()
	ctx := context.Background()
	input := writeTempCSV(t, "request.json", request)
	output := filepath.Join(t.TempDir(), "workpaper.csv")
	require.NoError(t, app.run(ctx, []string{"hst", "list"}))
	require.JSONEq(t, `[{"id":"`+workpaperID+`"}]`, stdout.String())
	stdout.Reset()
	require.NoError(t, app.run(ctx, []string{"tax", "hst", "list"}))
	require.JSONEq(t, `[{"id":"`+workpaperID+`"}]`, stdout.String())
	stdout.Reset()
	require.NoError(t, app.run(ctx, []string{"hst", "prepare", "--input", input}))
	require.JSONEq(t, `{"id":"`+workpaperID+`"}`, stdout.String())
	stdout.Reset()
	require.NoError(t, app.run(ctx, []string{"hst", "get", "--id", workpaperID}))
	require.JSONEq(t, `{"id":"`+workpaperID+`"}`, stdout.String())
	stdout.Reset()
	require.NoError(t, app.run(ctx, []string{"hst", "get", "--id", workpaperID, "--csv"}))
	require.Equal(t, csv, stdout.String())
	require.NoError(t, app.run(ctx, []string{"hst", "get", "--id", workpaperID, "--csv", "--output", output}))
	contents, err := os.ReadFile(output)
	require.NoError(t, err)
	require.Equal(t, csv, string(contents))
	stdout.Reset()
	require.NoError(t, app.run(ctx, []string{"hst", "approve", "--id", workpaperID, "--note", " Reviewed "}))
	require.Contains(t, stdout.String(), `"status":"approved"`)

	require.ErrorContains(t, app.run(ctx, []string{"tax"}), "requires the hst subcommand")
	require.ErrorContains(t, app.run(ctx, []string{"hst"}), "requires list")
	require.ErrorContains(t, app.run(ctx, []string{"hst", "delete"}), "unknown")
	require.ErrorContains(t, app.run(ctx, []string{"hst", "list", "--unknown"}), "flag provided")
	require.ErrorContains(t, app.run(ctx, []string{"hst", "list", "stray"}), "unexpected argument")
	require.ErrorContains(t, app.run(ctx, []string{"hst", "get", "--id", "nope"}), "valid workpaper")
	require.ErrorContains(t, app.run(ctx, []string{"hst", "get", "--id", workpaperID, "--output", output}), "requires --csv")
	require.ErrorContains(t, app.run(ctx, []string{"hst", "get", "--id", workpaperID, "--csv", "--output", t.TempDir()}), "write GST/HST")
	require.ErrorContains(t, app.run(ctx, []string{"hst", "approve", "--id", workpaperID}), "review --note")
	require.ErrorContains(t, app.run(ctx, []string{"hst", "prepare", "--input", filepath.Join(t.TempDir(), "missing")}), "read --input")
	t.Setenv("OA_API_TOKEN", "denied")
	require.Error(t, app.run(ctx, []string{"hst", "list"}))
	t.Setenv("OA_API_TOKEN", "")
	require.ErrorContains(t, app.run(ctx, []string{"hst", "list"}), "no API token")
}
