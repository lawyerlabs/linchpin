package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"net/http"
	"net/url"
	"path"
	"strings"
)

// runSearch prints the workspace search response as JSON; groups grow with the API.
func (a *cliApp) runSearch(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("search", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	query := fs.String("query", "", "Search text")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return errors.New("unexpected arguments; use --query")
	}
	q := strings.TrimSpace(*query)
	if q == "" {
		return errors.New("--query is required")
	}
	cfg, client, err := a.loadAuthenticatedClient()
	if err != nil {
		return err
	}
	var results json.RawMessage
	apiPath := path.Join("/api/v1/tenants", cfg.TenantID, "search") + "?q=" + url.QueryEscape(q)
	if err := client.request(ctx, http.MethodGet, apiPath, nil, client.apiToken, &results); err != nil {
		return err
	}
	return printJSON(a.stdout, results)
}
