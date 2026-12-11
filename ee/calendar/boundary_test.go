package calendar

import (
	"os/exec"
	"strings"
	"testing"
)

func TestCalendarImportBoundary(t *testing.T) {
	const root = "github.com/lawyerlabs/linchpin/"
	allowed := map[string]bool{
		"internal/auth":     true,
		"internal/database": true,
		"internal/tenant":   true,
	}
	for _, tag := range []string{"-tags=", "-tags=ee"} {
		out, err := exec.Command("go", "list", tag, "-f", "{{join .Imports \"\\n\"}}", "./...").CombinedOutput()
		if err != nil {
			t.Fatalf("list calendar dependencies (%s): %v: %s", tag, err, out)
		}
		for _, dependency := range strings.Fields(string(out)) {
			path := strings.TrimPrefix(dependency, root)
			if path == dependency {
				continue
			}
			if strings.HasPrefix(path, "ee/") && !strings.HasPrefix(path, "ee/calendar/") && path != "ee/calendar" {
				t.Errorf("calendar imports another module: %s", dependency)
			}
			if strings.HasPrefix(path, "internal/") {
				if !allowed[path] {
					t.Errorf("unreviewed core import: %s", dependency)
				}
			}
		}
	}
}
