//go:build ee

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/google/uuid"
)

func (a *cliApp) runHST(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("hst requires list, prepare, get or approve")
	}
	action := args[0]
	fs := flag.NewFlagSet("hst "+action, flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	var id, input, note, output string
	var csv bool
	switch action {
	case "list":
	case "prepare":
		fs.StringVar(&input, "input", "", "Workpaper request JSON file")
	case "get", "approve":
		fs.StringVar(&id, "id", "", "Workpaper UUID")
		if action == "get" {
			fs.BoolVar(&csv, "csv", false, "Export workpaper and supporting detail to CSV")
			fs.StringVar(&output, "output", "", "CSV file path (default stdout)")
		} else {
			fs.StringVar(&note, "note", "", "Reviewer note")
		}
	default:
		return fmt.Errorf("unknown hst subcommand %q", action)
	}
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	cfg, client, err := a.loadAuthenticatedClient()
	if err != nil {
		return err
	}
	route := "/api/v1/tenants/" + cfg.TenantID + "/modules/finance/tax/hst/workpapers"
	method := http.MethodGet
	var body any
	if action == "get" || action == "approve" {
		key, err := uuid.Parse(id)
		if err != nil {
			return errors.New("valid workpaper --id is required")
		}
		route += "/" + key.String()
	}
	switch action {
	case "prepare":
		data, _, err := readFileInput(input, "workpaper.json")
		if err != nil {
			return fmt.Errorf("read --input: %w", err)
		}
		body = json.RawMessage(data)
		method = http.MethodPost
	case "approve":
		if strings.TrimSpace(note) == "" {
			return errors.New("review --note is required")
		}
		method, route, body = http.MethodPost, route+"/approve", map[string]string{"note": strings.TrimSpace(note)}
	case "get":
		if output != "" && !csv {
			return errors.New("--output requires --csv")
		}
		if csv {
			route += "/export"
		}
	}
	data, err := client.requestRaw(ctx, method, route, body, client.apiToken)
	if err != nil {
		return err
	}
	if csv {
		if output == "" || output == "-" {
			_, err := a.stdout.Write(data)
			return err
		}
		if err := os.WriteFile(output, data, 0o600); err != nil { // #nosec G703 -- operator-specified export destination
			return fmt.Errorf("write GST/HST workpaper CSV: %w", err)
		}
		_, err := fmt.Fprintf(a.stdout, "Wrote GST/HST workpaper CSV to %s\n", output)
		return err
	}
	_, err = fmt.Fprintln(a.stdout, string(data))
	return err
}

func (a *cliApp) runTax(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] != "hst" {
		return errors.New("tax requires the hst subcommand")
	}
	return a.runHST(ctx, args[1:])
}

func init() {
	editionCLICommands = append(editionCLICommands, editionCLICommand{
		names: []string{"hst"}, run: (*cliApp).runHST, help: []string{
			"  hst list    List GST/HST workpapers (also tax hst list)",
			"  hst prepare    Prepare a workpaper from a JSON request",
			"  hst get    Read a workpaper or export CSV",
			"  hst approve    Record approval of a workpaper",
		},
	}, editionCLICommand{names: []string{"tax"}, run: (*cliApp).runTax})
}
