//go:build ee

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"path"
	"text/tabwriter"
)

// Ledger response fields shown in human output.
type ledgerSide struct {
	Ledger     json.Number `json:"ledger"`
	SubLedger  json.Number `json:"sub_ledger"`
	Difference json.Number `json:"difference"`
}

type ledgerReport struct {
	TenantID    string     `json:"tenant_id"`
	Receivables ledgerSide `json:"receivables"`
	Payables    ledgerSide `json:"payables"`
	Findings    []struct {
		Code        string      `json:"code"`
		Description string      `json:"description"`
		Count       int         `json:"count"`
		Amount      json.Number `json:"amount"`
		Examples    []string    `json:"examples,omitempty"`
	} `json:"findings"`
	Consistent bool `json:"consistent"`
}

type ledgerBackfillCounts struct {
	Apply     bool `json:"apply"`
	WouldPost int  `json:"would_post"`
	Posted    int  `json:"posted"`
	Skipped   int  `json:"skipped"`
}

type ledgerBackfillResult struct {
	Invoices ledgerBackfillCounts `json:"invoices"`
	Payments ledgerBackfillCounts `json:"payments"`
}

func (c *apiClient) checkLedger(ctx context.Context, tenantID string) (*ledgerReport, error) {
	var resp ledgerReport
	if err := c.request(ctx, http.MethodGet, path.Join("/api/v1/tenants", tenantID, "modules", "finance", "ledger-checks"), nil, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) backfillLedger(ctx context.Context, tenantID string, apply bool) (*ledgerBackfillResult, error) {
	var resp ledgerBackfillResult
	body := map[string]bool{"apply": apply}
	if err := c.request(ctx, http.MethodPost, path.Join("/api/v1/tenants", tenantID, "modules", "finance", "ledger", "backfill"), body, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (a *cliApp) runLedger(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("ledger subcommand required")
	}
	cfg, client, err := a.loadAuthenticatedClient()
	if err != nil {
		return err
	}

	switch args[0] {
	case "check":
		fs := flag.NewFlagSet("ledger check", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 0 {
			return fmt.Errorf("unexpected argument %q", fs.Arg(0))
		}
		report, err := client.checkLedger(ctx, cfg.TenantID)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, report)
		}
		printLedgerCheck(a.stdout, report)
		return nil

	case "backfill":
		fs := flag.NewFlagSet("ledger backfill", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		apply := fs.Bool("apply", false, "Post the entries (owner or admin token: needs approve_entries). Omit to preview the backfill.")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 0 {
			return fmt.Errorf("unexpected argument %q", fs.Arg(0))
		}
		result, err := client.backfillLedger(ctx, cfg.TenantID, *apply)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, result)
		}
		printLedgerBackfill(a.stdout, result)
		return nil

	default:
		return fmt.Errorf("unknown ledger subcommand %q", args[0])
	}
}

func printLedgerCheck(w io.Writer, r *ledgerReport) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ACCOUNT\tLEDGER\tSUB-LEDGER\tDIFFERENCE")
	_, _ = fmt.Fprintf(tw, "receivables\t%s\t%s\t%s\n", r.Receivables.Ledger, r.Receivables.SubLedger, r.Receivables.Difference)
	_, _ = fmt.Fprintf(tw, "payables\t%s\t%s\t%s\n", r.Payables.Ledger, r.Payables.SubLedger, r.Payables.Difference)
	_ = tw.Flush()
	if r.Consistent {
		_, _ = fmt.Fprintln(w, "\nConsistent: the ledger and the sub-ledgers agree and nothing needs attention.")
		return
	}
	for _, f := range r.Findings {
		_, _ = fmt.Fprintf(w, "\n%s: %d, %s\n  %s\n", f.Code, f.Count, f.Amount, f.Description)
		if len(f.Examples) > 0 {
			_, _ = fmt.Fprintf(w, "  e.g. %v\n", f.Examples)
		}
	}
}

func printLedgerBackfill(w io.Writer, r *ledgerBackfillResult) {
	if r.Invoices.Apply {
		_, _ = fmt.Fprintln(w, "Applied.")
	} else {
		_, _ = fmt.Fprintln(w, "Dry run. Use --apply to post.")
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "RECORDS\tWOULD POST\tPOSTED\tSKIPPED")
	_, _ = fmt.Fprintf(tw, "invoices and credit notes\t%d\t%d\t%d\n", r.Invoices.WouldPost, r.Invoices.Posted, r.Invoices.Skipped)
	_, _ = fmt.Fprintf(tw, "payments\t%d\t%d\t%d\n", r.Payments.WouldPost, r.Payments.Posted, r.Payments.Skipped)
	_ = tw.Flush()
}

func init() {
	editionCLICommands = append(editionCLICommands, editionCLICommand{
		names: []string{"ledger"}, run: (*cliApp).runLedger, help: []string{
			"  ledger check    Check ledger consistency",
			"  ledger backfill    Preview or post missing ledger entries",
		},
	})
}
