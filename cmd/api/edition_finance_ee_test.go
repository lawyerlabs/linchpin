//go:build ee

package main

import (
	"os/exec"
	"strings"
	"testing"
)

// The ee API binary must link Finance; core exclusion is covered by ee/finance/boundary_test.go.
func TestEEAPIDependsOnFinance(t *testing.T) {
	out, err := exec.Command("go", "list", "-tags", "ee", "-deps", ".").CombinedOutput()
	if err != nil {
		t.Fatalf("go list -tags ee -deps: %v: %s", err, out)
	}
	if !strings.Contains(string(out), "github.com/lawyerlabs/linchpin/ee/finance\n") {
		t.Fatal("ee api does not link ee/finance")
	}
}
