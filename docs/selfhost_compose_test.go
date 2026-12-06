package docs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A firm's own server must open the app, not the public landing page, which links to the hosted service.
func TestSelfhostComposeTurnsOffThePublicLandingPage(t *testing.T) {
	compose, err := os.ReadFile(filepath.Join(selfhostDir, "docker-compose.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(compose), "- PUBLIC_LANDING_PAGE=false") {
		t.Fatal("deploy/selfhost/docker-compose.yml must set PUBLIC_LANDING_PAGE=false for the frontend")
	}
}
