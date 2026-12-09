package finance

import (
	"io/fs"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
)

// The descriptor must register and expose exactly the ledger SQL to the tenant migrator.
func TestModuleDescriptorMigrations(t *testing.T) {
	m := Module()
	if m.ID != ID || m.Version != Version {
		t.Fatalf("descriptor ID/version = %q/%q", m.ID, m.Version)
	}
	if m.Migrations == nil {
		t.Fatal("Migrations is nil; host registry rejects it")
	}
	// Shared (public) SQL holds only group-level tables (ADR-014); ledger data stays per firm.
	shared, err := fs.Glob(m.Migrations, "*.sql")
	if want := []string{"001_reporting_groups.sql", "002_group_consolidation.sql"}; err != nil || !slices.Equal(shared, want) {
		t.Fatalf("shared SQL = %v, %v; want %v", shared, err, want)
	}
	tenant, err := fs.Glob(m.TenantMigrations, "*.sql")
	want := []string{"001_ledger.sql", "002_tax_codes.sql", "003_invoices.sql", "004_payments.sql", "005_banking.sql", "006_hst.sql", "007_quotes.sql", "008_expenses.sql", "009_assets.sql", "010_recurring.sql", "011_recurring_scheduler.sql", "012_recurring_amounts.sql", "013_finance_import_records.sql", "014_expense_receipts.sql"}
	if err != nil || !slices.Equal(tenant, want) {
		t.Fatalf("tenant SQL = %v, %v; want %v", tenant, err, want)
	}
}

func TestModuleRoutesUsePermittedValues(t *testing.T) {
	for _, r := range Module().Routes {
		switch r.Permission {
		case moduleapi.PermViewReports, moduleapi.PermCreateEntries, moduleapi.PermApproveEntries, moduleapi.PermManageSettings:
		default:
			t.Errorf("route %s %s has permission %q", r.Method, r.Path, r.Permission)
		}
		if r.Handler == nil {
			t.Errorf("route %s %s has no handler", r.Method, r.Path)
		}
	}
}

// The host enforces route permissions; every finance write must demand more than report access.
func TestWriteRoutesNeedWritePermission(t *testing.T) {
	for _, r := range Module().Routes {
		if r.Method != http.MethodGet && r.Permission == moduleapi.PermViewReports {
			t.Errorf("%s %s is a write guarded only by %s", r.Method, r.Path, r.Permission)
		}
	}
}

// Every navigation path must have a page in ee/finance/frontend, which the ee build links at /finance.
func TestNavigationHasPages(t *testing.T) {
	var groups bool
	for _, n := range Module().Navigation {
		page := "frontend" + strings.TrimPrefix(n.Path, "/finance") + "/+page.svelte"
		if _, err := os.Stat(page); err != nil {
			t.Errorf("navigation %q has no page %s: %v", n.Label, page, err)
		}
		groups = groups || n.Path == "/finance/groups"
	}
	if !groups {
		t.Error("navigation has no reporting groups entry")
	}
}
