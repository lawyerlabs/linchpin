//go:build ee

package modules

import (
	"testing"

	"github.com/lawyerlabs/linchpin/ee/finance"
)

// Startup panics on an incomplete descriptor; this proves the generated finance registration is accepted.
func TestFinanceRegistersOnHostRegistry(t *testing.T) {
	if _, ok := Installed[finance.ID]; !ok {
		t.Fatal("finance not in Installed")
	}
	m := Installed[finance.ID]
	if m.TenantMigrations == nil {
		t.Fatal("finance TenantMigrations missing")
	}
}
