//go:build ee

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/google/uuid"
	"io"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/shopspring/decimal"
)

// Finance tax code response fields used by the CLI.
type financeTaxCode struct {
	ID          string          `json:"id"`
	TenantID    string          `json:"tenant_id"`
	Code        string          `json:"code"`
	Name        string          `json:"name"`
	Kind        string          `json:"kind"`
	Rate        decimal.Decimal `json:"rate"`
	RateHistory json.RawMessage `json:"rate_history,omitempty"`
	AppliesTo   string          `json:"applies_to"`
	ITCPercent  decimal.Decimal `json:"itc_percent"`
	IsActive    bool            `json:"is_active"`
	IsSystem    bool            `json:"is_system"`
	CreatedAt   time.Time       `json:"created_at"`
}
type financeTaxCodeDefaults struct {
	Accounts map[string]string `json:"accounts"`
	Contacts map[string]string `json:"contacts"`
}
type financeTaxCodeCreate struct {
	Code       string           `json:"code"`
	Name       string           `json:"name"`
	Kind       string           `json:"kind"`
	Rate       decimal.Decimal  `json:"rate"`
	AppliesTo  string           `json:"applies_to"`
	ITCPercent *decimal.Decimal `json:"itc_percent,omitempty"`
}
type financeTaxCodeUpdate struct {
	Name              *string          `json:"name,omitempty"`
	Rate              *decimal.Decimal `json:"rate,omitempty"`
	RateEffectiveFrom *string          `json:"rate_effective_from,omitempty"`
	AppliesTo         *string          `json:"applies_to,omitempty"`
	ITCPercent        *decimal.Decimal `json:"itc_percent,omitempty"`
	IsActive          *bool            `json:"is_active,omitempty"`
}

func (c *apiClient) listTaxCodes(ctx context.Context, tenantID string, includeInactive bool) ([]financeTaxCode, error) {
	values := url.Values{}
	if includeInactive {
		values.Set("include_inactive", "true")
	}
	var resp []financeTaxCode
	if err := c.request(ctx, http.MethodGet, withQuery(path.Join("/api/v1/tenants", tenantID, "modules", "finance", "tax-codes"), values), nil, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return resp, nil
}

func (c *apiClient) createTaxCode(ctx context.Context, tenantID string, req *financeTaxCodeCreate) (*financeTaxCode, error) {
	var resp financeTaxCode
	if err := c.request(ctx, http.MethodPost, path.Join("/api/v1/tenants", tenantID, "modules", "finance", "tax-codes"), req, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) updateTaxCode(ctx context.Context, tenantID, id string, req *financeTaxCodeUpdate) (*financeTaxCode, error) {
	var resp financeTaxCode
	if err := c.request(ctx, http.MethodPut, path.Join("/api/v1/tenants", tenantID, "modules", "finance", "tax-codes", id), req, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) getTaxCodeDefaults(ctx context.Context, tenantID string) (*financeTaxCodeDefaults, error) {
	var resp financeTaxCodeDefaults
	if err := c.request(ctx, http.MethodGet, path.Join("/api/v1/tenants", tenantID, "modules", "finance", "tax-codes", "defaults"), nil, c.apiToken, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *apiClient) setDefaultTaxCode(ctx context.Context, tenantID, collection, id string, taxCodeID *string) error {
	return c.request(ctx, http.MethodPut, path.Join("/api/v1/tenants", tenantID, "modules", "finance", collection, id, "tax-code"), map[string]*string{"tax_code_id": taxCodeID}, c.apiToken, nil)
}

func (a *cliApp) runTaxCodes(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("taxcodes subcommand required")
	}
	cfg, client, err := a.loadAuthenticatedClient()
	if err != nil {
		return err
	}

	switch args[0] {
	case "list":
		fs := flag.NewFlagSet("taxcodes list", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		includeInactive := fs.Bool("include-inactive", false, "Include inactive tax codes")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		codes, err := client.listTaxCodes(ctx, cfg.TenantID, *includeInactive)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, codes)
		}
		printTaxCodesTable(a.stdout, codes)
		return nil

	case "defaults":
		fs := flag.NewFlagSet("taxcodes defaults", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		defaults, err := client.getTaxCodeDefaults(ctx, cfg.TenantID)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, defaults)
		}
		// Name the codes when they can be listed; the table still works with ids alone.
		codes, _ := client.listTaxCodes(ctx, cfg.TenantID, true)
		printTaxCodeDefaultsTable(a.stdout, defaults, codes)
		return nil

	case "create":
		fs := flag.NewFlagSet("taxcodes create", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		code := fs.String("code", "", "Short code, for example HST13")
		name := fs.String("name", "", "Display name")
		kind := fs.String("kind", "", "TAXABLE, ZERO_RATED, EXEMPT or OUT_OF_SCOPE")
		rate := fs.String("rate", "0", "Tax rate in percent (TAXABLE only)")
		appliesTo := fs.String("applies-to", "BOTH", "SALES, PURCHASE or BOTH")
		itcPercent := fs.String("itc-percent", "", "Share of input tax recoverable (default 100)")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		parsedRate, err := decimal.NewFromString(strings.TrimSpace(*rate))
		if err != nil {
			return errors.New("rate must be a number")
		}
		req := &financeTaxCodeCreate{
			Code: strings.TrimSpace(*code), Name: strings.TrimSpace(*name),
			Kind: strings.ToUpper(strings.TrimSpace(*kind)), Rate: parsedRate,
			AppliesTo: strings.ToUpper(strings.TrimSpace(*appliesTo)),
		}
		if strings.TrimSpace(*itcPercent) != "" {
			itc, err := decimal.NewFromString(strings.TrimSpace(*itcPercent))
			if err != nil {
				return errors.New("itc-percent must be a number")
			}
			req.ITCPercent = &itc
		}
		created, err := client.createTaxCode(ctx, cfg.TenantID, req)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, created)
		}
		_, _ = fmt.Fprintf(a.stdout, "Created tax code %s (%s)\n", created.Code, created.ID)
		return nil

	case "update":
		fs := flag.NewFlagSet("taxcodes update", flag.ContinueOnError)
		fs.SetOutput(a.stderr)
		id := fs.String("id", "", "Tax code id")
		name := fs.String("name", "", "New display name")
		rate := fs.String("rate", "", "New rate in percent")
		rateFrom := fs.String("rate-effective-from", "", "First day (YYYY-MM-DD) the new rate applies; required with --rate")
		appliesTo := fs.String("applies-to", "", "SALES, PURCHASE or BOTH")
		itcPercent := fs.String("itc-percent", "", "Share of input tax recoverable")
		active := fs.String("active", "", "true or false")
		asJSON := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		parsedID, err := uuid.Parse(strings.TrimSpace(*id))
		if err != nil {
			return errors.New("valid UUID --id is required")
		}
		req := &financeTaxCodeUpdate{}
		if v := strings.TrimSpace(*name); v != "" {
			req.Name = &v
		}
		if v := strings.TrimSpace(*rate); v != "" {
			d, err := decimal.NewFromString(v)
			if err != nil {
				return errors.New("rate must be a number")
			}
			req.Rate = &d
		}
		if v := strings.TrimSpace(*rateFrom); v != "" {
			req.RateEffectiveFrom = &v
		}
		if v := strings.ToUpper(strings.TrimSpace(*appliesTo)); v != "" {
			req.AppliesTo = &v
		}
		if v := strings.TrimSpace(*itcPercent); v != "" {
			d, err := decimal.NewFromString(v)
			if err != nil {
				return errors.New("itc-percent must be a number")
			}
			req.ITCPercent = &d
		}
		switch strings.ToLower(strings.TrimSpace(*active)) {
		case "":
		case "true":
			v := true
			req.IsActive = &v
		case "false":
			v := false
			req.IsActive = &v
		default:
			return errors.New("active must be true or false")
		}
		updated, err := client.updateTaxCode(ctx, cfg.TenantID, parsedID.String(), req)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(a.stdout, updated)
		}
		_, _ = fmt.Fprintf(a.stdout, "Updated tax code %s (%s)\n", updated.Code, updated.ID)
		return nil

	case "set-account-default":
		return a.runSetDefaultTaxCode(ctx, cfg, client, "taxcodes set-account-default", "accounts", "account-id", args[1:])
	case "set-contact-default":
		return a.runSetDefaultTaxCode(ctx, cfg, client, "taxcodes set-contact-default", "contacts", "contact-id", args[1:])
	default:
		return fmt.Errorf("unknown taxcodes subcommand %q", args[0])
	}
}

func (a *cliApp) runSetDefaultTaxCode(ctx context.Context, cfg *cliConfig, client *apiClient, name, collection, idFlag string, args []string) error {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	ownerID := fs.String(idFlag, "", "Id of the "+strings.TrimSuffix(collection, "s"))
	taxCodeID := fs.String("tax-code-id", "", "Tax code id to use as the default")
	clear := fs.Bool("clear", false, "Remove the default instead")
	if err := fs.Parse(args); err != nil {
		return err
	}
	parsedOwner, err := uuid.Parse(strings.TrimSpace(*ownerID))
	if err != nil {
		return fmt.Errorf("valid UUID --%s is required", idFlag)
	}
	if *clear == (strings.TrimSpace(*taxCodeID) != "") {
		return errors.New("give either --tax-code-id or --clear")
	}
	var codeID *string
	if !*clear {
		parsed, err := uuid.Parse(strings.TrimSpace(*taxCodeID))
		if err != nil {
			return errors.New("tax-code-id must be a UUID")
		}
		value := parsed.String()
		codeID = &value
	}
	if err := client.setDefaultTaxCode(ctx, cfg.TenantID, collection, parsedOwner.String(), codeID); err != nil {
		return err
	}
	if codeID == nil {
		_, _ = fmt.Fprintln(a.stdout, "Default tax code cleared")
	} else {
		_, _ = fmt.Fprintln(a.stdout, "Default tax code set")
	}
	return nil
}

func printTaxCodeDefaultsTable(w io.Writer, defaults *financeTaxCodeDefaults, codes []financeTaxCode) {
	names := make(map[string]string, len(codes))
	for _, c := range codes {
		names[c.ID] = c.Code
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "OWNER\tOWNER ID\tTAX CODE\tTAX CODE ID")
	rows := func(owner string, byOwner map[string]string) {
		ids := make([]string, 0, len(byOwner))
		for id := range byOwner {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			codeID := byOwner[id]
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", owner, id, names[codeID], codeID)
		}
	}
	rows("account", defaults.Accounts)
	rows("contact", defaults.Contacts)
	_ = tw.Flush()
}

func printTaxCodesTable(w io.Writer, codes []financeTaxCode) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tCODE\tNAME\tKIND\tRATE\tAPPLIES TO\tITC %\tACTIVE")
	for _, c := range codes {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%t\n", c.ID, c.Code, c.Name, c.Kind, c.Rate.String(), c.AppliesTo, c.ITCPercent.String(), c.IsActive)
	}
	_ = tw.Flush()
}

func init() {
	editionCLICommands = append(editionCLICommands, editionCLICommand{
		names: []string{"taxcodes", "tax-codes"}, run: (*cliApp).runTaxCodes, help: []string{
			"  taxcodes list    List tax codes",
			"  taxcodes defaults    List account and contact defaults",
			"  taxcodes create    Create a tax code",
			"  taxcodes update    Update a tax code",
			"  taxcodes set-account-default    Set or clear an account default",
			"  taxcodes set-contact-default    Set or clear a contact default",
		},
	})
}
