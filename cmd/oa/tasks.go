package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"path"
	"strings"

	"github.com/google/uuid"
)

// Each command takes the same JSON body and query parameters as the tenant API.
var taskCommands = map[string]struct{ method, route string }{
	"list": {"GET", "tasks"}, "matter-list": {"GET", "matters/{matter}/tasks"},
	"review": {"GET", "tasks/{task}/review"}, "submit-draft": {"POST", "tasks/{task}/drafts"},
	"decide": {"POST", "tasks/{task}/review"},
	"get":    {"GET", "tasks/{task}"}, "create": {"POST", "matters/{matter}/tasks"},
	"update": {"PATCH", "tasks/{task}"}, "history": {"GET", "tasks/{task}/history"},
	"deadlines": {"GET", "deadlines"}, "boards": {"GET", "task-boards"},
	"create-board": {"POST", "task-boards"}, "update-board": {"PUT", "task-boards/{board}"},
	"columns": {"GET", "task-boards/{board}/columns"}, "create-column": {"POST", "task-boards/{board}/columns"},
	"update-column": {"PUT", "task-boards/{board}/columns/{column}"}, "delete-column": {"DELETE", "task-boards/{board}/columns/{column}"},
	"templates": {"GET", "task-boards/{board}/templates"}, "create-template": {"POST", "task-boards/{board}/templates"},
	"update-template": {"PUT", "task-boards/{board}/templates/{template}"},
	"apply-template":  {"POST", "matters/{matter}/task-templates/{template}/apply"},
	"starters":        {"GET", "starter-templates"}, "install-starter": {"POST", "starter-templates/{key}/install"},
}

func (a *cliApp) runTasks(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("tasks subcommand required")
	}
	op, ok := taskCommands[args[0]]
	if !ok {
		return fmt.Errorf("unknown tasks subcommand %q", args[0])
	}
	return a.runWorkflowRequest(ctx, args, op.method, op.route)
}

func (a *cliApp) runWorkflowRequest(ctx context.Context, args []string, method, route string) error {
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	ids := map[string]*string{}
	for _, id := range []string{"task", "matter", "board", "column", "template", "agent", "credential"} {
		if strings.Contains(route, "{"+id+"}") {
			ids[id] = fs.String(id+"-id", "", id+" UUID")
		}
	}
	var body, query string
	if method == "GET" {
		fs.StringVar(&query, "query", "", "URL query parameters")
	}
	key := ""
	if strings.Contains(route, "{key}") {
		fs.StringVar(&key, "key", "", "starter key, from oa tasks starters")
	}
	needsBody := method != "GET" && method != "DELETE" && args[0] != "apply-template" && args[0] != "issue-credential" && args[0] != "install-starter"
	if needsBody {
		fs.StringVar(&body, "body", "", "JSON request object")
	}
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	for key, val := range ids {
		id, err := uuid.Parse(*val)
		if err != nil {
			return fmt.Errorf("valid --%s-id required", key)
		}
		route = strings.ReplaceAll(route, "{"+key+"}", id.String())
	}
	if strings.Contains(route, "{key}") {
		if strings.TrimSpace(key) == "" {
			return errors.New("--key required")
		}
		route = strings.ReplaceAll(route, "{key}", url.PathEscape(strings.TrimSpace(key)))
	}
	var data any
	if needsBody {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal([]byte(body), &obj); err != nil || obj == nil {
			return errors.New("--body requires a JSON object")
		}
		data = obj
	}
	cfg, client, err := a.loadAuthenticatedClient()
	if err != nil {
		return err
	}
	route = path.Join("/api/v1/tenants", cfg.TenantID, route)
	if query != "" {
		values, err := url.ParseQuery(query)
		if err != nil {
			return err
		}
		route += "?" + values.Encode()
	}
	if method == "DELETE" || args[0] == "set-metadata" {
		return client.request(ctx, method, route, data, client.apiToken, nil)
	}
	var result json.RawMessage
	if err := client.request(ctx, method, route, data, client.apiToken, &result); err != nil {
		return err
	}
	return printJSON(a.stdout, result)
}
