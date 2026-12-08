//go:build ee

package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime/multipart"
	"net/url"
	"os"
	"path"
	"path/filepath"
)

const maxFinanceCSVBytes = 10 << 20

func (a *cliApp) runFinanceCSVImport(ctx context.Context, entity string, args []string) error {
	if len(args) == 0 || args[0] != "import" {
		return fmt.Errorf("%s requires import", entity)
	}
	fs := flag.NewFlagSet(entity+" import", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	filePath := fs.String("file", "", "CSV path, or - for stdin")
	preview := fs.Bool("preview", false, "Validate without writing")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	if *filePath == "" {
		return errors.New("--file is required")
	}
	cfg, client, err := a.loadAuthenticatedClient()
	if err != nil {
		return err
	}
	file, filename := os.Stdin, "stdin.csv"
	if *filePath != "-" {
		file, err = os.Open(*filePath)
		if err != nil {
			return err
		}
		defer func() { _ = file.Close() }()
		filename = filepath.Base(*filePath)
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", filename)
	if err != nil {
		return err
	}
	size, err := io.Copy(part, io.LimitReader(file, maxFinanceCSVBytes+1))
	if err != nil {
		return err
	}
	if size == 0 || size > maxFinanceCSVBytes {
		return fmt.Errorf("CSV size must be between 1 and %d bytes", maxFinanceCSVBytes)
	}
	if err := form.Close(); err != nil {
		return err
	}
	route := path.Join("/api/v1/tenants", cfg.TenantID, "modules", "finance", entity, "import")
	route = withQuery(route, url.Values{"preview": {fmt.Sprint(*preview)}})
	var result any
	if err := client.sendMultipart(ctx, route, form.FormDataContentType(), &body, &result); err != nil {
		return err
	}
	return printJSON(a.stdout, result)
}

func (a *cliApp) runAssets(ctx context.Context, args []string) error {
	return a.runFinanceCSVImport(ctx, "assets", args)
}

func (a *cliApp) runExpenses(ctx context.Context, args []string) error {
	return a.runFinanceCSVImport(ctx, "expenses", args)
}

func (a *cliApp) runRecurringInvoices(ctx context.Context, args []string) error {
	return a.runFinanceCSVImport(ctx, "recurring-invoices", args)
}

func init() {
	editionCLICommands = append(editionCLICommands,
		editionCLICommand{names: []string{"assets"}, run: (*cliApp).runAssets, help: []string{"  assets import              Upload fixed assets CSV"}},
		editionCLICommand{names: []string{"expenses"}, run: (*cliApp).runExpenses, help: []string{"  expenses import            Upload expenses CSV"}},
		editionCLICommand{names: []string{"recurring-invoices"}, run: (*cliApp).runRecurringInvoices, help: []string{"  recurring-invoices import  Upload recurring invoices CSV"}},
	)
}
