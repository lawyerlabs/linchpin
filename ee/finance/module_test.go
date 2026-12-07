package finance

import (
	"io/fs"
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
	shared, err := fs.Glob(m.Migrations, "*.sql")
	if err != nil || len(shared) != 0 {
		t.Fatalf("shared SQL = %v, %v; want none", shared, err)
	}
	tenant, err := fs.Glob(m.TenantMigrations, "*.sql")
	if err != nil || len(tenant) != 3 || tenant[0] != "001_ledger.sql" || tenant[1] != "002_tax_codes.sql" || tenant[2] != "003_invoices.sql" {
		t.Fatalf("tenant SQL = %v, %v; want [001_ledger.sql 002_tax_codes.sql 003_invoices.sql]", tenant, err)
	}
}

func TestModuleRoutesUsePermittedValues(t *testing.T) {
	for _, r := range Module().Routes {
		switch r.Permission {
		case moduleapi.PermViewReports, moduleapi.PermCreateEntries, moduleapi.PermManageSettings:
		default:
			t.Errorf("route %s %s has permission %q", r.Method, r.Path, r.Permission)
		}
		if r.Handler == nil {
			t.Errorf("route %s %s has no handler", r.Method, r.Path)
		}
	}
}
