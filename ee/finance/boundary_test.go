package finance

import (
	"os/exec"
	"strings"
	"testing"
)

// Finance may depend on reviewed core packages, but never another module.
func TestFinanceImportBoundary(t *testing.T) {
	const root = "github.com/lawyerlabs/linchpin/"
	allowed := map[string]bool{
		"internal/auth":     true,
		"internal/contacts": true,
		"internal/database": true,
		"internal/tenant":   true,
	}
	for _, tag := range []string{"-tags=", "-tags=ee"} {
		out, err := exec.Command("go", "list", tag, "-f", "{{join .Imports \"\\n\"}}", "./...").CombinedOutput()
		if err != nil {
			t.Fatalf("list finance dependencies (%s): %v: %s", tag, err, out)
		}
		for _, dependency := range strings.Fields(string(out)) {
			path := strings.TrimPrefix(dependency, root)
			if path == dependency {
				continue
			}
			if strings.HasPrefix(path, "ee/") && !strings.HasPrefix(path, "ee/finance/") && path != "ee/finance" {
				t.Errorf("finance imports another module: %s", dependency)
			}
			if strings.HasPrefix(path, "internal/") {
				if !allowed[path] {
					t.Errorf("unreviewed core import: %s", dependency)
				}
			}
		}
	}
}

func TestCoreDoesNotDependOnEE(t *testing.T) {
	const root = "github.com/lawyerlabs/linchpin/ee/"
	for _, command := range []string{"api", "migrate", "oa"} {
		cmd := exec.Command("go", "list", "-tags=", "-deps", "./cmd/"+command)
		cmd.Dir = "../.."
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("list core %s dependencies: %v: %s", command, err, out)
		}
		for _, dependency := range strings.Fields(string(out)) {
			if strings.HasPrefix(dependency, root) {
				t.Errorf("core %s depends on %s", command, dependency)
			}
		}
	}
}
