package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"path"
	"strings"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/contacts"
)

func (a *cliApp) runMatters(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("matters subcommand required")
	}
	command, flags := args[0], args[1:]
	var fs *flag.FlagSet
	var id, name, mode, users string
	switch command {
	case "workspace":
		return a.runWorkflowRequest(ctx, args, http.MethodGet, "matters")
	case "set-metadata":
		return a.runWorkflowRequest(ctx, args, http.MethodPut, "matters/{matter}/metadata")
	case "create-sample":
		return a.runCreateSampleMatter(ctx, flags)
	case "list":
		fs = flag.NewFlagSet("matters list", flag.ContinueOnError)
		fs.StringVar(&id, "contact-id", "", "Client contact ID")
	case "create":
		fs = flag.NewFlagSet("matters create", flag.ContinueOnError)
		fs.StringVar(&id, "contact-id", "", "Client contact ID")
		fs.StringVar(&name, "name", "", "Matter name")
	case "get", "access", "set-access":
		fs = flag.NewFlagSet("matters "+command, flag.ContinueOnError)
		fs.StringVar(&id, "id", "", "Matter ID")
		if command == "set-access" {
			fs.StringVar(&mode, "mode", "", "shared or restricted")
			fs.StringVar(&users, "user-ids", "", "Comma-separated named user IDs")
		}
	default:
		return fmt.Errorf("unknown matters subcommand %q", command)
	}
	fs.SetOutput(a.stderr)
	asJSON := fs.Bool("json", false, "Output JSON")
	if err := fs.Parse(flags); err != nil {
		return err
	}
	identifier, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return errors.New("a valid client or matter ID is required")
	}
	cfg, client, err := a.loadAuthenticatedClient()
	if err != nil {
		return err
	}
	base := path.Join("/api/v1/tenants", cfg.TenantID)
	clientMatters := path.Join(base, "contacts", identifier.String(), "matters")
	var records []contacts.Matter
	switch command {
	case "access", "set-access":
		route := path.Join(base, "matters", identifier.String(), "access")
		var access contacts.MatterAccess
		if command == "access" {
			if err := client.request(ctx, http.MethodGet, route, nil, client.apiToken, &access); err != nil {
				return err
			}
			return printJSON(a.stdout, access)
		}
		if mode != "shared" && mode != "restricted" {
			return errors.New("mode must be shared or restricted")
		}
		access.Restricted = mode == "restricted"
		if users != "" {
			access.UserIDs = strings.Split(users, ",")
		}
		return client.request(ctx, http.MethodPut, route, access, client.apiToken, nil)
	case "list":
		if err := client.request(ctx, http.MethodGet, clientMatters, nil, client.apiToken, &records); err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, records)
		}
	case "create", "get":
		var matter contacts.Matter
		if command == "create" {
			name = strings.TrimSpace(name)
			if name == "" {
				return errors.New("name is required")
			}
			err = client.request(ctx, http.MethodPost, clientMatters, contacts.CreateMatterRequest{Name: name}, client.apiToken, &matter)
		} else {
			err = client.request(ctx, http.MethodGet, path.Join(base, "matters", identifier.String()), nil, client.apiToken, &matter)
		}
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, matter)
		}
		records = []contacts.Matter{matter}
	}
	for _, matter := range records {
		if _, err := fmt.Fprintf(a.stdout, "%s\t%s\n", matter.ID, matter.Name); err != nil {
			return err
		}
	}
	return nil
}

func (a *cliApp) runCreateSampleMatter(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("matters create-sample", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	templateID := fs.String("template-id", "", "Task template to apply (default: the primary practice area's template)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	var body any
	if *templateID != "" {
		id, err := uuid.Parse(*templateID)
		if err != nil {
			return errors.New("valid --template-id required")
		}
		body = map[string]string{"template_id": id.String()}
	}
	cfg, client, err := a.loadAuthenticatedClient()
	if err != nil {
		return err
	}
	var result json.RawMessage
	if err := client.request(ctx, http.MethodPost, path.Join("/api/v1/tenants", cfg.TenantID, "sample-matter"), body, client.apiToken, &result); err != nil {
		return err
	}
	return printJSON(a.stdout, result)
}
