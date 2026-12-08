//go:build ee

package main

import (
	"context"
	"encoding/json"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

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

	err := app.run(context.Background(), []string{"taxcodes", "list", "--include-inactive"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "HST13")

	stdout.Reset()
	err = app.run(context.Background(), []string{"taxcodes", "list", "--include-inactive", "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"kind": "TAXABLE"`)

	stdout.Reset()
	err = app.run(context.Background(), []string{"taxcodes", "defaults"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "33333333-3333-3333-3333-333333333333")
	assert.Contains(t, stdout.String(), "HST13")
	assert.Less(t, strings.Index(stdout.String(), "44444444-4444-4444-4444-444444444444"), strings.Index(stdout.String(), "99999999-9999-9999-9999-999999999999"), "owners are listed in id order")
	assert.Contains(t, stdout.String(), "tc-unknown", "a code that cannot be named is shown by id")

	stdout.Reset()
	err = app.run(context.Background(), []string{"taxcodes", "defaults", "--json"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), `"33333333-3333-3333-3333-333333333333": "11111111-1111-1111-1111-111111111111"`)

	stdout.Reset()
	err = app.run(context.Background(), []string{"taxcodes", "create", "--code", "HST13", "--name", "HST 13%", "--kind", "taxable", "--rate", "13", "--applies-to", "purchase", "--itc-percent", "50"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Created tax code HST13 (11111111-1111-1111-1111-111111111111)")

	stdout.Reset()
	err = app.run(context.Background(), []string{"taxcodes", "update", "--id", "11111111-1111-1111-1111-111111111111", "--name", "HST", "--rate", "13.5", "--rate-effective-from", "2027-01-01", "--applies-to", "sales", "--itc-percent", "100", "--active", "false"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Updated tax code HST13 (11111111-1111-1111-1111-111111111111)")

	stdout.Reset()
	err = app.run(context.Background(), []string{"taxcodes", "set-account-default", "--account-id", "33333333-3333-3333-3333-333333333333", "--tax-code-id", taxCodeID})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Default tax code set")

	stdout.Reset()
	err = app.run(context.Background(), []string{"taxcodes", "set-contact-default", "--contact-id", "44444444-4444-4444-4444-444444444444", "--clear"})
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Default tax code cleared")

	for _, tt := range []struct {
		name     string
		args     []string
		wantText string
	}{
		{name: "list invalid flag", args: []string{"taxcodes", "list", "--unknown"}, wantText: "flag provided but not defined"},
		{name: "defaults invalid flag", args: []string{"taxcodes", "defaults", "--unknown"}, wantText: "flag provided but not defined"},
		{name: "create invalid flag", args: []string{"taxcodes", "create", "--unknown"}, wantText: "flag provided but not defined"},
		{name: "update invalid flag", args: []string{"taxcodes", "update", "--unknown"}, wantText: "flag provided but not defined"},
		{name: "set-account-default invalid flag", args: []string{"taxcodes", "set-account-default", "--unknown"}, wantText: "flag provided but not defined"},
		{name: "missing subcommand", args: []string{"taxcodes"}, wantText: "taxcodes subcommand required"},
		{name: "unknown subcommand", args: []string{"taxcodes", "archive"}, wantText: `unknown taxcodes subcommand "archive"`},
		{name: "create bad rate", args: []string{"taxcodes", "create", "--rate", "abc"}, wantText: "rate must be a number"},
		{name: "create bad itc", args: []string{"taxcodes", "create", "--itc-percent", "abc"}, wantText: "itc-percent must be a number"},
		{name: "update missing id", args: []string{"taxcodes", "update"}, wantText: "id is required"},
		{name: "update bad rate", args: []string{"taxcodes", "update", "--id", "11111111-1111-1111-1111-111111111111", "--rate", "abc"}, wantText: "rate must be a number"},
		{name: "update bad itc", args: []string{"taxcodes", "update", "--id", "11111111-1111-1111-1111-111111111111", "--itc-percent", "abc"}, wantText: "itc-percent must be a number"},
		{name: "update bad active", args: []string{"taxcodes", "update", "--id", "11111111-1111-1111-1111-111111111111", "--active", "maybe"}, wantText: "active must be true or false"},
		{name: "account default missing id", args: []string{"taxcodes", "set-account-default", "--clear"}, wantText: "account-id is required"},
		{name: "contact default needs one of code or clear", args: []string{"taxcodes", "set-contact-default", "--contact-id", "44444444-4444-4444-4444-444444444444"}, wantText: "give either --tax-code-id or --clear"},
		{name: "default rejects both", args: []string{"taxcodes", "set-contact-default", "--contact-id", "44444444-4444-4444-4444-444444444444", "--clear", "--tax-code-id", taxCodeID}, wantText: "give either --tax-code-id or --clear"},
		{name: "default rejects bad code id", args: []string{"taxcodes", "set-account-default", "--account-id", "33333333-3333-3333-3333-333333333333", "--tax-code-id", "nope"}, wantText: "tax-code-id"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := app.run(context.Background(), tt.args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantText)
		})
	}
	stdout.Reset()
	require.NoError(t, app.run(context.Background(), []string{"tax-codes", "list"}))
	require.NoError(t, app.run(context.Background(), []string{"taxcodes", "create", "--code", "HST13", "--name", "HST 13%", "--kind", "taxable", "--applies-to", "purchase", "--itc-percent", "50", "--json"}))
	require.NoError(t, app.run(context.Background(), []string{"taxcodes", "update", "--id", "11111111-1111-1111-1111-111111111111", "--name", "HST", "--rate", "13.5", "--rate-effective-from", "2027-01-01", "--itc-percent", "100", "--applies-to", "sales", "--active", "false", "--json"}))
	// Cover reactivation while keeping the assertions for the full update request.
	require.NoError(t, app.run(context.Background(), []string{"taxcodes", "update", "--id", "11111111-1111-1111-1111-111111111111", "--name", "HST", "--rate", "13.5", "--rate-effective-from", "2027-01-01", "--itc-percent", "100", "--applies-to", "sales", "--active", "true"}))
	t.Setenv("OA_API_TOKEN", "denied")
	for _, args := range [][]string{
		{"taxcodes", "list"},
		{"taxcodes", "defaults"},
		{"taxcodes", "create"},
		{"taxcodes", "update", "--id", "11111111-1111-1111-1111-111111111111"},
		{"taxcodes", "set-account-default", "--account-id", "33333333-3333-3333-3333-333333333333", "--clear"},
	} {
		require.Error(t, app.run(context.Background(), args))
	}
	t.Setenv("OA_API_TOKEN", "")
	require.NoError(t, saveConfig(&cliConfig{BaseURL: server.URL}))
	require.ErrorContains(t, app.run(context.Background(), []string{"taxcodes", "list"}), "no API token")

}
