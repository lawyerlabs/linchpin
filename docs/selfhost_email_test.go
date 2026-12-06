package docs

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSelfhostInstallSetsUpCloudflareEmailWithoutPrintingTheToken(t *testing.T) {
	server, _ := fakeRelease(t, "")
	dir := filepath.Join(t.TempDir(), "linchpin")
	token := "cf-synthetic$TOKEN-123" // a $ must survive Docker Compose
	env := installEnv(dir, "LINCHPIN_EMAIL=cloudflare", "SMTP_PASSWORD="+token,
		"SMTP_FROM_EMAIL=billing@firm.example", "SMTP_FROM_NAME=Smith Law LLP")

	output, _, err := pipeInstall(t, server.URL, env)
	if err != nil {
		t.Fatalf("install failed: %v\n%s", err, output)
	}
	if strings.Contains(output, token) {
		t.Fatal("install printed the Cloudflare token")
	}
	if strings.Contains(output, "Email is not set up") {
		t.Error("install warned that email is missing after setting it up")
	}
	got := readEnv(t, dir)
	for key, want := range map[string]string{
		// Single-quoted so Docker Compose reads them literally.
		"SMTP_HOST": "'smtp.mx.cloudflare.net'", "SMTP_PORT": "465", "SMTP_USERNAME": "'api_token'",
		"SMTP_PASSWORD": "'" + token + "'", "SMTP_FROM_EMAIL": "'billing@firm.example'", "SMTP_FROM_NAME": "'Smith Law LLP'",
	} {
		if got[key] != want {
			t.Errorf("%s = %q, want %q", key, got[key], want)
		}
	}

	// A second run without email settings keeps the existing ones.
	if output, _, err = pipeInstall(t, server.URL, installEnv(dir)); err != nil {
		t.Fatalf("second install failed: %v\n%s", err, output)
	}
	if readEnv(t, dir)["SMTP_PASSWORD"] != "'"+token+"'" {
		t.Error("a second install replaced the email settings")
	}
}

func TestSelfhostInstallWithoutEmailWarnsAndRejectsBadSettings(t *testing.T) {
	server, _ := fakeRelease(t, "")
	dir := filepath.Join(t.TempDir(), "linchpin")
	output, _, err := pipeInstall(t, server.URL, installEnv(dir))
	if err != nil {
		t.Fatalf("install failed: %v\n%s", err, output)
	}
	if !strings.Contains(output, "Email is not set up") {
		t.Error("install without email did not say so")
	}
	if readEnv(t, dir)["SMTP_HOST"] != "" {
		t.Error("install without email wrote an SMTP host")
	}

	dir = filepath.Join(t.TempDir(), "linchpin")
	output, _, err = pipeInstall(t, server.URL, installEnv(dir, "LINCHPIN_EMAIL=cloudflare",
		"SMTP_PASSWORD=tok", "SMTP_FROM_EMAIL=not-an-address"))
	if err == nil || !strings.Contains(output, "is not an email address") {
		t.Fatalf("install accepted a bad sender address: %v\n%s", err, output)
	}

	// A line break in the sender name would add a line to .env.
	dir = filepath.Join(t.TempDir(), "linchpin")
	output, _, err = pipeInstall(t, server.URL, installEnv(dir, "LINCHPIN_EMAIL=cloudflare",
		"SMTP_PASSWORD=tok", "SMTP_FROM_EMAIL=a@firm.example", "SMTP_FROM_NAME=Firm\nJWT_SECRET=x"))
	if err == nil || !strings.Contains(output, "line breaks") {
		t.Fatalf("install accepted a sender name with a line break: %v\n%s", err, output)
	}
}
