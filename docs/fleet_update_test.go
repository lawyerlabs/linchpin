package docs

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const fleetUpdate = "../deploy/fleet/linchpin-fleet-update"

// fleetInstall makes a fake /opt/linchpin whose update.sh records its arguments and the pins file it was given.
func fleetInstall(t *testing.T, env string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(env), 0o600); err != nil {
		t.Fatal(err)
	}
	update := "#!/usr/bin/env bash\nprintf '%s\\n' \"$1\" > \"$(dirname \"$0\")/called\"\ncat \"$2\" > \"$(dirname \"$0\")/pins\"\n"
	if err := os.WriteFile(filepath.Join(dir, "update.sh"), []byte(update), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func runFleetUpdate(t *testing.T, dir, stdin string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("bash", append([]string{fleetUpdate}, args...)...)
	cmd.Env = append(os.Environ(), "LINCHPIN_DIR="+dir)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

const fleetPins = "LINCHPIN_API_IMAGE=ghcr.io/lawyerlabs/linchpin/api@sha256:aa\n"

func TestFleetUpdateRunsUpdateWithTheVersionAndPins(t *testing.T) {
	dir := fleetInstall(t, "RESTIC_PASSWORD=set\nLINCHPIN_VERSION=0.1.0\n")
	if out, err := runFleetUpdate(t, dir, fleetPins, "v0.2.0"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	called, _ := os.ReadFile(filepath.Join(dir, "called"))
	pins, _ := os.ReadFile(filepath.Join(dir, "pins"))
	if string(called) != "0.2.0\n" || string(pins) != fleetPins {
		t.Fatalf("update.sh got version %q and pins %q", called, pins)
	}
}

func TestFleetUpdateRefusesAnythingButOneStableVersion(t *testing.T) {
	dir := fleetInstall(t, "RESTIC_PASSWORD=set\nLINCHPIN_VERSION=0.1.0\n")
	for _, args := range [][]string{{}, {"0.2.0-rc.1"}, {"latest"}, {"0.2.0;id"}, {"0.2.0", "/etc/shadow"}} {
		if out, err := runFleetUpdate(t, dir, fleetPins, args...); err == nil {
			t.Errorf("accepted %q:\n%s", args, out)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "called")); err == nil {
		t.Fatal("update.sh ran for a refused request")
	}
}

// update.sh prints a newly created backup password, and a fleet update's output is a workflow log.
func TestFleetUpdateRefusesAnInstallWithoutABackupPassword(t *testing.T) {
	for _, env := range []string{"LINCHPIN_VERSION=0.1.0\n", "RESTIC_PASSWORD=\nLINCHPIN_VERSION=0.1.0\n"} {
		dir := fleetInstall(t, env)
		if out, err := runFleetUpdate(t, dir, fleetPins, "0.2.0"); err == nil || !strings.Contains(out, "backup password") {
			t.Errorf("env %q: err=%v\n%s", env, err, out)
		}
	}
}

func TestFleetUpdateNeedsPins(t *testing.T) {
	dir := fleetInstall(t, "RESTIC_PASSWORD=set\nLINCHPIN_VERSION=0.1.0\n")
	if out, err := runFleetUpdate(t, dir, "", "0.2.0"); err == nil {
		t.Fatalf("ran without pins:\n%s", out)
	}
}

func TestReleaseFleetJobOnlyTakesStableReleasesAndLeavesTheTailnet(t *testing.T) {
	workflow, err := os.ReadFile("../.github/workflows/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"if: ${{ !contains(github.ref_name, '-') && vars.LINCHPIN_FLEET != '' }}",
		"sudo -n /usr/local/sbin/linchpin-fleet-update",
		"run: sudo tailscale logout",
		// One hung server must not use up the whole job.
		"timeout 30m ssh",
		"-o ServerAliveInterval=30",
		// linchpin-fleet-update's "already on this version" exit code.
		"10) echo \"- $host: already on $version\"",
	} {
		if !strings.Contains(string(workflow), want) {
			t.Errorf("release.yml no longer contains %q", want)
		}
	}
	// The action receives the Tailscale OAuth secret, so it must be pinned to a commit, not a movable tag.
	if !regexp.MustCompile(`uses: tailscale/github-action@[0-9a-f]{40} # v`).Match(workflow) {
		t.Error("release.yml must pin tailscale/github-action to a full commit SHA")
	}
}

func exitCode(err error) int {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	if err != nil {
		return -1
	}
	return 0
}

// A re-run, or a release the server already has, must not take another backup and restart it.
func TestFleetUpdateSkipsAServerAlreadyOnTheVersion(t *testing.T) {
	dir := fleetInstall(t, "RESTIC_PASSWORD=set\nLINCHPIN_VERSION=0.2.0\n")
	out, err := runFleetUpdate(t, dir, fleetPins, "0.2.0")
	if exitCode(err) != 10 || !strings.Contains(out, "already on 0.2.0") {
		t.Fatalf("exit %d, want 10 with a message:\n%s", exitCode(err), out)
	}
	if _, err := os.Stat(filepath.Join(dir, "called")); err == nil {
		t.Fatal("update.sh ran for a server already on the version")
	}
}

// Older stable releases stay published. A re-run or a mistake must not roll a server back across migrations.
func TestFleetUpdateRefusesToDowngrade(t *testing.T) {
	for _, current := range []string{"0.3.0", "0.2.1", "1.0.0", "0.3.0-rc.1"} {
		dir := fleetInstall(t, "RESTIC_PASSWORD=set\nLINCHPIN_VERSION="+current+"\n")
		out, err := runFleetUpdate(t, dir, fleetPins, "0.2.0")
		if err == nil || exitCode(err) == 10 || !strings.Contains(out, "older") {
			t.Errorf("current %s: exit %d\n%s", current, exitCode(err), out)
		}
		if _, err := os.Stat(filepath.Join(dir, "called")); err == nil {
			t.Errorf("current %s: update.sh ran for a downgrade", current)
		}
	}
}

func TestFleetUpdateMovesForwardFromOlderAndCandidateVersions(t *testing.T) {
	for _, current := range []string{"0.1.9", "0.2.0-rc.4", "0.1.10"} {
		dir := fleetInstall(t, "RESTIC_PASSWORD=set\nLINCHPIN_VERSION="+current+"\n")
		if out, err := runFleetUpdate(t, dir, fleetPins, "0.2.0"); err != nil {
			t.Errorf("current %s: %v\n%s", current, err, out)
		}
	}
	// 0.10.0 is newer than 0.9.0: versions compare by number, not as text.
	dir := fleetInstall(t, "RESTIC_PASSWORD=set\nLINCHPIN_VERSION=0.9.0\n")
	if out, err := runFleetUpdate(t, dir, fleetPins, "0.10.0"); err != nil {
		t.Errorf("0.9.0 to 0.10.0: %v\n%s", err, out)
	}
}

// Without a known current version the command cannot tell an update from a downgrade.
func TestFleetUpdateRefusesAnInstallWithoutAKnownVersion(t *testing.T) {
	for _, env := range []string{"RESTIC_PASSWORD=set\n", "RESTIC_PASSWORD=set\nLINCHPIN_VERSION=latest\n"} {
		dir := fleetInstall(t, env)
		if out, err := runFleetUpdate(t, dir, fleetPins, "0.2.0"); err == nil || !strings.Contains(out, "by hand") {
			t.Errorf("env %q: err=%v\n%s", env, err, out)
		}
	}
}

func TestFleetUpdateRefusesOversizedPins(t *testing.T) {
	dir := fleetInstall(t, "RESTIC_PASSWORD=set\nLINCHPIN_VERSION=0.1.0\n")
	big := fleetPins + strings.Repeat("#", 4096)
	if out, err := runFleetUpdate(t, dir, big, "0.2.0"); err == nil || !strings.Contains(out, "4096") {
		t.Fatalf("accepted %d bytes of pins: err=%v\n%s", len(big), err, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "called")); err == nil {
		t.Fatal("update.sh ran with truncated pins")
	}
}
