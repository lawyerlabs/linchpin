//go:build ee

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime/multipart"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

func (a *cliApp) runBanking(ctx context.Context, args []string) error {
	if len(args) < 2 || args[0] != "transactions" || args[1] != "import" {
		return errors.New("banking requires transactions import")
	}
	fs := flag.NewFlagSet("banking transactions import", flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	accountID := fs.String("account-id", "", "Bank account UUID")
	filePath := fs.String("file", "", "Statement path, or - for stdin")
	format := fs.String("format", "auto", "Statement format (auto, generic, camt053, ofx or qfx)")
	skipDuplicates := fs.Bool("skip-duplicates", true, "Skip duplicate transactions")
	dryRun := fs.Bool("dry-run", false, "Preview the import")
	allOrNothing := fs.Bool("all-or-nothing", true, "Reject the entire import if any row is invalid")
	asJSON := fs.Bool("json", false, "Output JSON")
	if err := fs.Parse(args[2:]); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	account, err := uuid.Parse(strings.TrimSpace(*accountID))
	if err != nil {
		return errors.New("valid --account-id is required")
	}
	if *filePath == "" {
		return errors.New("--file is required")
	}
	cfg, client, err := a.loadAuthenticatedClient()
	if err != nil {
		return err
	}
	file, filename := os.Stdin, "stdin.statement"
	if *filePath != "-" {
		file, err = os.Open(*filePath)
		if err != nil {
			return err
		}
		defer func() { _ = file.Close() }()
		filename = filepath.Base(*filePath)
	}
	const maxStatementBytes = 10 << 20
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	// The multipart writer writes to memory and has no fallible underlying writer.
	part, _ := form.CreateFormFile("file", filename)
	size, err := io.Copy(part, io.LimitReader(file, maxStatementBytes+1))
	if err != nil {
		return err
	}
	if size == 0 || size > maxStatementBytes {
		return fmt.Errorf("statement size must be between 1 and %d bytes", maxStatementBytes)
	}
	_ = form.Close()

	route := path.Join("/api/v1/tenants", cfg.TenantID, "modules", "finance", "bank-accounts", account.String(), "import")
	route = withQuery(route, url.Values{
		"format":          {strings.ToLower(strings.TrimSpace(*format))},
		"skip_duplicates": {strconv.FormatBool(*skipDuplicates)},
		"dry_run":         {strconv.FormatBool(*dryRun)},
		"all_or_nothing":  {strconv.FormatBool(*allOrNothing)},
	})
	var raw json.RawMessage
	if err := client.sendMultipart(ctx, route, form.FormDataContentType(), &body, &raw); err != nil {
		return err
	}
	var result struct {
		ImportID             string   `json:"import_id"`
		Committed            bool     `json:"committed"`
		TransactionsImported int      `json:"transactions_imported"`
		DuplicatesSkipped    int      `json:"duplicates_skipped"`
		Errors               []string `json:"errors"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return fmt.Errorf("read import result: %w", err)
	}
	if *asJSON {
		if err := printJSON(a.stdout, raw); err != nil {
			return err
		}
	} else {
		if *dryRun {
			_, _ = fmt.Fprintln(a.stdout, "Dry run")
		}
		_, _ = fmt.Fprintf(a.stdout, "Import %s\nTransactions: %d\nDuplicates skipped: %d\n", result.ImportID, result.TransactionsImported, result.DuplicatesSkipped)
		for _, problem := range result.Errors {
			_, _ = fmt.Fprintf(a.stdout, "Error: %s\n", problem)
		}
	}
	if *allOrNothing && !*dryRun && !result.Committed {
		return errors.New("import refused. Review the rejected rows")
	}
	return nil
}

func init() {
	editionCLICommands = append(editionCLICommands, editionCLICommand{
		names: []string{"banking"}, run: (*cliApp).runBanking, help: []string{
			"  banking transactions import    Upload a statement to a bank account",
		},
	})
}
