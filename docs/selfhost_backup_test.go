package docs

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// pipeInstall runs install.sh the way the guide does (curl | bash), against a fake release.
func pipeInstall(t *testing.T, releaseURL string, env []string) (string, string, error) {
	t.Helper()
	pathEnv, dockerLog := stubBin(t)
	script, err := os.ReadFile(filepath.Join(selfhostDir, "install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", "-s")
	cmd.Stdin = strings.NewReader(string(script))
	cmd.Env = append(os.Environ(), "PATH="+pathEnv, "LINCHPIN_RELEASE_URL="+releaseURL)
	cmd.Env = append(cmd.Env, env...)
	output, err := cmd.CombinedOutput()
	calls, _ := os.ReadFile(dockerLog)
	return string(output), string(calls), err
}

func installEnv(dir string, extra ...string) []string {
	return append([]string{
		"LINCHPIN_DIR=" + dir,
		"LINCHPIN_RELEASE=v0.3.0",
		"TS_AUTHKEY=tskey-auth-test",
		"TS_HOSTNAME=linchpin",
		// The caller's own off-site settings must not leak into the test.
		"LINCHPIN_OFFSITE=", "RESTIC_S3_REPOSITORY=", "AWS_ACCESS_KEY_ID=", "AWS_SECRET_ACCESS_KEY=", "SPACES_BUCKET=",
		"LINCHPIN_EMAIL=", "SMTP_HOST=", "SMTP_PORT=", "SMTP_USERNAME=", "SMTP_PASSWORD=", "SMTP_FROM_EMAIL=", "SMTP_FROM_NAME=",
	}, extra...)
}

var resticPassword = regexp.MustCompile(`^[A-Za-z0-9+/]{44}$`)

func TestSelfhostInstallShowsTheBackupPasswordOnceAndChecksBackups(t *testing.T) {
	server, _ := fakeRelease(t, "")
	dir := filepath.Join(t.TempDir(), "linchpin")

	output, calls, err := pipeInstall(t, server.URL, installEnv(dir))
	if err != nil {
		t.Fatalf("install failed: %v\n%s", err, output)
	}
	password := readEnv(t, dir)["RESTIC_PASSWORD"]
	if !resticPassword.MatchString(password) {
		t.Fatalf("RESTIC_PASSWORD was not generated as 33 random bytes in base64: %q", password)
	}
	if n := strings.Count(output, password); n != 1 {
		t.Fatalf("the backup password was printed %d times, want exactly once", n)
	}
	if !strings.Contains(output, "STORE THIS NOW") {
		t.Error("the backup password was shown without the store-it-now warning")
	}
	if !strings.Contains(output, "No off-site backup is set up") {
		t.Error("install without off-site backup did not warn that every backup is on the server")
	}
	for _, want := range []string{"exec -T backup linchpin-backup init", "exec -T backup linchpin-backup run install"} {
		if !strings.Contains(calls, want) {
			t.Errorf("install did not run %q; docker calls:\n%s", want, calls)
		}
	}

	// A second run keeps the password and never shows it again.
	output, _, err = pipeInstall(t, server.URL, installEnv(dir))
	if err != nil {
		t.Fatalf("second install failed: %v\n%s", err, output)
	}
	if got := readEnv(t, dir)["RESTIC_PASSWORD"]; got != password {
		t.Fatal("running the installer again replaced RESTIC_PASSWORD")
	}
	if strings.Contains(output, password) || strings.Contains(output, "STORE THIS NOW") {
		t.Fatal("running the installer again showed the backup password")
	}
}

func TestSelfhostInstallSetsUpSpacesWithoutPrintingTheKey(t *testing.T) {
	server, _ := fakeRelease(t, "")
	dir := filepath.Join(t.TempDir(), "linchpin")
	output, _, err := pipeInstall(t, server.URL, installEnv(dir,
		"LINCHPIN_OFFSITE=spaces", "SPACES_BUCKET=firm-backups",
		"AWS_ACCESS_KEY_ID=DO00TESTKEYID", "AWS_SECRET_ACCESS_KEY=test/secret+value"))
	if err != nil {
		t.Fatalf("install failed: %v\n%s", err, output)
	}
	env := readEnv(t, dir)
	for key, want := range map[string]string{
		"RESTIC_S3_REPOSITORY":  "s3:tor1.digitaloceanspaces.com/firm-backups",
		"AWS_ACCESS_KEY_ID":     "DO00TESTKEYID",
		"AWS_SECRET_ACCESS_KEY": "test/secret+value",
	} {
		if env[key] != want {
			t.Errorf("%s = %q, want %q", key, env[key], want)
		}
	}
	if strings.Contains(output, "test/secret+value") || strings.Contains(output, "DO00TESTKEYID") {
		t.Fatal("install printed the off-site key")
	}
	if strings.Contains(output, "No off-site backup is set up") {
		t.Error("install warned about missing off-site backup although it was set up")
	}
}

func TestSelfhostInstallRejectsABadBucketName(t *testing.T) {
	server, _ := fakeRelease(t, "")
	dir := filepath.Join(t.TempDir(), "linchpin")
	output, calls, err := pipeInstall(t, server.URL, installEnv(dir,
		"LINCHPIN_OFFSITE=spaces", "SPACES_BUCKET=Bad Bucket", "AWS_ACCESS_KEY_ID=a", "AWS_SECRET_ACCESS_KEY=b"))
	if err == nil || !strings.Contains(output, "is not a valid bucket name") {
		t.Fatalf("install accepted a bad bucket name: %v\n%s", err, output)
	}
	if strings.Contains(calls, "up -d") {
		t.Fatal("install started Linchpin before the off-site settings were valid")
	}
}

func TestSelfhostInstallDropsOffsiteSettingsTheBucketRefuses(t *testing.T) {
	server, _ := fakeRelease(t, "")
	dir := filepath.Join(t.TempDir(), "linchpin")
	output, calls, err := pipeInstall(t, server.URL, installEnv(dir,
		"FAKE_BACKUP_INIT_EXIT=2", "LINCHPIN_OFFSITE=s3",
		"RESTIC_S3_REPOSITORY=s3:s3.ca-central-1.amazonaws.com/firm-backups",
		"AWS_ACCESS_KEY_ID=AKIATESTKEY", "AWS_SECRET_ACCESS_KEY=wrong-secret"))
	if err == nil {
		t.Fatalf("install succeeded although the off-site bucket refused the key:\n%s", output)
	}
	if !strings.Contains(output, "off-site backup could not be set up") {
		t.Errorf("install did not explain the off-site failure:\n%s", output)
	}
	if strings.Contains(output, "wrong-secret") {
		t.Fatal("install printed the off-site secret key")
	}
	env := readEnv(t, dir)
	for _, key := range []string{"RESTIC_S3_REPOSITORY", "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY"} {
		if env[key] != "" {
			t.Errorf("%s was kept after the bucket refused the key", key)
		}
	}
	if !strings.Contains(calls, "linchpin-backup run install") {
		t.Error("install did not still take the first local backup")
	}
}

func TestSelfhostInstallFailsWhenTheLocalBackupCannotBeCreated(t *testing.T) {
	server, _ := fakeRelease(t, "")
	dir := filepath.Join(t.TempDir(), "linchpin")
	output, _, err := pipeInstall(t, server.URL, installEnv(dir, "FAKE_BACKUP_INIT_EXIT=1"))
	if err == nil || !strings.Contains(output, "encrypted backup on this server could not be created") {
		t.Fatalf("install did not fail clearly when the local repository failed: %v\n%s", err, output)
	}
}

func TestSelfhostUpdateCreatesTheBackupPasswordAndBacksUpBeforeRestarting(t *testing.T) {
	server, _ := fakeRelease(t, "")
	dir := installedCopy(t, "DB_PASSWORD=keep-db\nJWT_SECRET=keep-jwt\nLINCHPIN_VERSION=0.1.0\n")
	pathEnv, dockerLog := stubBin(t)
	update := func(extra ...string) (string, error) {
		cmd := exec.Command("bash", filepath.Join(dir, "update.sh"), "0.2.0")
		cmd.Env = append(os.Environ(), "PATH="+pathEnv, "LINCHPIN_RELEASE_URL="+server.URL)
		cmd.Env = append(cmd.Env, extra...)
		output, err := cmd.CombinedOutput()
		return string(output), err
	}

	output, err := update()
	if err != nil {
		t.Fatalf("update failed: %v\n%s", err, output)
	}
	password := readEnv(t, dir)["RESTIC_PASSWORD"]
	if !resticPassword.MatchString(password) {
		t.Fatalf("update did not generate RESTIC_PASSWORD: %q", password)
	}
	if n := strings.Count(output, password); n != 1 {
		t.Fatalf("update printed the new backup password %d times, want exactly once", n)
	}
	calls, _ := os.ReadFile(dockerLog)
	backup := strings.Index(string(calls), "run --rm --no-deps -T -e BACKUP_SKIP_DUMP=1 backup run pre-update")
	pull := strings.Index(string(calls), "compose pull")
	restart := strings.Index(string(calls), "compose up -d")
	if backup < 0 || backup < pull || backup > restart {
		t.Fatalf("update did not take the encrypted backup after pulling and before restarting:\n%s", calls)
	}

	// The next update keeps the password and does not show it.
	output, err = update()
	if err != nil {
		t.Fatalf("second update failed: %v\n%s", err, output)
	}
	if got := readEnv(t, dir)["RESTIC_PASSWORD"]; got != password {
		t.Fatal("a second update replaced RESTIC_PASSWORD")
	}
	if strings.Contains(output, password) {
		t.Fatal("a second update showed the backup password")
	}

	// A failed encrypted backup is reported, but the update goes on: the plain dump is already saved.
	output, err = update("FAKE_PRE_UPDATE_EXIT=1")
	if err != nil {
		t.Fatalf("update stopped because the encrypted backup failed: %v\n%s", err, output)
	}
	if !strings.Contains(output, "The encrypted backup did not finish") {
		t.Errorf("update did not warn about the failed encrypted backup:\n%s", output)
	}
}

func TestSelfhostComposeWiresTheBackupService(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(selfhostDir, "docker-compose.yml"))
	if err != nil {
		t.Fatal(err)
	}
	compose := string(data)
	for _, want := range []string{
		"image: ${LINCHPIN_BACKUP_IMAGE:-ghcr.io/lawyerlabs/linchpin/backup:${LINCHPIN_VERSION:?Set a release version}}",
		"- ./backups:/backups",
		"- documents:/documents:ro",
		"- backup_status:/status",
		"- backup_status:/backup-status:ro",
		"- BACKUP_STATUS_FILE=/backup-status/status.json",
		"- RESTIC_PASSWORD=${RESTIC_PASSWORD:-}",
	} {
		if !strings.Contains(compose, want) {
			t.Errorf("docker-compose.yml no longer contains %q", want)
		}
	}
	workflow, err := os.ReadFile("../.github/workflows/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"images: ${{ env.REGISTRY }}/${{ env.IMAGE_NAME }}/backup",
		"context: deploy/selfhost/backup",
		`source="${REGISTRY}/${IMAGE_NAME}/backup:${RC#v}"`,
	} {
		if !strings.Contains(string(workflow), want) {
			t.Errorf("release.yml no longer contains %q", want)
		}
	}
}

// backupStatus is the version 1 status file shared with the backup health API.
type backupStatus struct {
	Version       int     `json:"version"`
	LastAttemptAt *string `json:"last_attempt_at"`
	LastSuccessAt *string `json:"last_success_at"`
	Repositories  []struct {
		Name          string  `json:"name"`
		Configured    bool    `json:"configured"`
		LastAttemptAt *string `json:"last_attempt_at"`
		LastSuccessAt *string `json:"last_success_at"`
		Result        string  `json:"result"`
		ErrorCode     string  `json:"error_code"`
		Error         string  `json:"error"`
	} `json:"repositories"`
}

// backupScript runs linchpin-backup.sh with fake restic and pg_dump. FAKE_RESTIC_FAIL_REPO names the repository
// address whose commands fail with FAKE_RESTIC_FAIL_EXIT and print FAKE_RESTIC_FAIL_MSG.
type backupScript struct {
	t                    *testing.T
	bin, backups, status string
}

func newBackupScript(t *testing.T) *backupScript {
	t.Helper()
	for _, tool := range []string{"sh", "flock", "timeout", "mktemp", "find"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not available", tool)
		}
	}
	root := t.TempDir()
	s := &backupScript{t: t, bin: filepath.Join(root, "bin"), backups: filepath.Join(root, "backups"), status: filepath.Join(root, "status")}
	for _, dir := range []string{s.bin, s.backups, s.status, filepath.Join(root, "documents"), filepath.Join(root, "settings")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	stubs := map[string]string{
		"restic": `#!/bin/sh
case "$*" in *"-r $FAKE_RESTIC_FAIL_REPO "*)
  [ -n "$FAKE_RESTIC_FAIL_REPO" ] && { echo "$FAKE_RESTIC_FAIL_MSG" >&2; exit "$FAKE_RESTIC_FAIL_EXIT"; } ;;
esac
exit 0
`,
		"pg_dump": `#!/bin/sh
[ -n "$FAKE_PG_FAIL" ] && exit 1
while [ $# -gt 0 ]; do [ "$1" = -f ] && echo dump > "$2"; shift; done
`,
	}
	for name, body := range stubs {
		if err := os.WriteFile(filepath.Join(s.bin, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func (s *backupScript) run(env ...string) (backupStatus, string, error) {
	s.t.Helper()
	root := filepath.Dir(s.bin)
	cmd := exec.Command("sh", filepath.Join(selfhostDir, "backup", "linchpin-backup.sh"), "run", "nightly")
	cmd.Env = append(os.Environ(),
		"PATH="+s.bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"BACKUPS_DIR="+s.backups, "DOCUMENTS_DIR="+filepath.Join(root, "documents"),
		"SETTINGS_DIR="+filepath.Join(root, "settings"), "STATUS_DIR="+s.status,
		"RESTIC_CACHE_DIR="+filepath.Join(root, "cache"), "RESTIC_PASSWORD=test-password",
		"RESTIC_S3_REPOSITORY=", "AWS_ACCESS_KEY_ID=", "AWS_SECRET_ACCESS_KEY=", "BACKUP_SKIP_DUMP=",
		"FAKE_RESTIC_FAIL_REPO=", "FAKE_PG_FAIL=")
	cmd.Env = append(cmd.Env, env...)
	output, err := cmd.CombinedOutput()
	data, readErr := os.ReadFile(filepath.Join(s.status, "status.json"))
	if readErr != nil {
		s.t.Fatalf("no status file: %v\n%s", readErr, output)
	}
	var status backupStatus
	if err := json.Unmarshal(data, &status); err != nil {
		s.t.Fatalf("status file is not JSON: %v\n%s", err, data)
	}
	// The contract fixes the field set; reject anything extra.
	var raw map[string]any
	_ = json.Unmarshal(data, &raw)
	if len(raw) != 4 {
		s.t.Fatalf("status has fields %v, want version, last_attempt_at, last_success_at, repositories", raw)
	}
	if status.Version != 1 || len(status.Repositories) != 2 ||
		status.Repositories[0].Name != "local" || status.Repositories[1].Name != "offsite" {
		s.t.Fatalf("status does not follow the version 1 shape:\n%s", data)
	}
	for _, at := range []*string{status.LastAttemptAt, status.LastSuccessAt, status.Repositories[0].LastAttemptAt,
		status.Repositories[0].LastSuccessAt, status.Repositories[1].LastAttemptAt, status.Repositories[1].LastSuccessAt} {
		if at == nil {
			continue
		}
		if parsed, err := time.Parse(time.RFC3339, *at); err != nil || !strings.HasSuffix(*at, "Z") || parsed.Location() != time.UTC {
			s.t.Errorf("time %q is not RFC 3339 in UTC", *at)
		}
	}
	if _, err := os.Stat(filepath.Join(s.status, "status.json.tmp")); err == nil {
		s.t.Error("status.json.tmp was left behind")
	}
	return status, string(data), err
}

func TestSelfhostBackupScriptWritesTheStatusContract(t *testing.T) {
	s := newBackupScript(t)
	const offsite = "s3:tor1.digitaloceanspaces.com/firm-bucket"
	withOffsite := []string{"RESTIC_S3_REPOSITORY=" + offsite, "AWS_ACCESS_KEY_ID=DO00KEY", "AWS_SECRET_ACCESS_KEY=s3cr3t"}

	// Local only: off-site is reported as not configured.
	status, _, err := s.run()
	if err != nil {
		t.Fatalf("local-only run failed: %v", err)
	}
	local, off := status.Repositories[0], status.Repositories[1]
	if !local.Configured || local.Result != "ok" || local.LastSuccessAt == nil || status.LastSuccessAt == nil {
		t.Fatalf("local-only run was not recorded as a success: %+v", status)
	}
	if off.Configured || off.Result != "not_configured" || off.LastAttemptAt != nil || off.LastSuccessAt != nil {
		t.Fatalf("unconfigured off-site entry is wrong: %+v", off)
	}
	if dumps, _ := filepath.Glob(filepath.Join(s.backups, "linchpin_*.dump")); len(dumps) != 1 {
		t.Fatalf("expected one database dump, found %v", dumps)
	}

	// Both repositories succeed.
	status, _, err = s.run(withOffsite...)
	if err != nil {
		t.Fatalf("run with off-site failed: %v", err)
	}
	if r := status.Repositories[1]; !r.Configured || r.Result != "ok" || r.LastSuccessAt == nil {
		t.Fatalf("off-site success not recorded: %+v", r)
	}
	lastGood := *status.LastSuccessAt

	// The bucket refuses the key: off-site fails with auth_failed, local stays ok, and the run is not a success.
	time.Sleep(1100 * time.Millisecond) // a new second, so a wrongly updated last_success_at would show
	status, data, err := s.run(append(withOffsite, "FAKE_RESTIC_FAIL_REPO="+offsite, "FAKE_RESTIC_FAIL_EXIT=1",
		"FAKE_RESTIC_FAIL_MSG=Fatal: unable to open config file: Stat: Access Denied. s3cr3t firm-bucket")...)
	if err == nil {
		t.Fatal("a run with a failed repository exited 0")
	}
	if r := status.Repositories[1]; r.Result != "failed" || r.ErrorCode != "auth_failed" || r.Error == "" {
		t.Fatalf("refused key not reported as auth_failed: %+v", r)
	}
	if status.Repositories[0].Result != "ok" {
		t.Fatalf("local result changed by an off-site failure: %+v", status.Repositories[0])
	}
	if status.LastSuccessAt == nil || *status.LastSuccessAt != lastGood {
		t.Fatalf("last_success_at moved on a failed run: %v, want %s", status.LastSuccessAt, lastGood)
	}
	for _, secret := range []string{"s3cr3t", "firm-bucket", "DO00KEY", "test-password", "Access Denied", "tor1"} {
		if strings.Contains(data, secret) {
			t.Fatalf("status file contains %q:\n%s", secret, data)
		}
	}

	// An unreachable repository and a locked one get their own codes.
	for msg, want := range map[string]string{
		"dial tcp: lookup example: no such host": "repo_unreachable",
		"repository is already locked by PID 1":  "repo_locked",
		"something unexpected":                   "unknown",
	} {
		status, _, _ = s.run(append(withOffsite, "FAKE_RESTIC_FAIL_REPO="+offsite, "FAKE_RESTIC_FAIL_EXIT=1",
			"FAKE_RESTIC_FAIL_MSG="+msg)...)
		if got := status.Repositories[1].ErrorCode; got != want {
			t.Errorf("restic error %q gave error_code %q, want %q", msg, got, want)
		}
	}

	// A wrong password (restic exit 12) on the local repository.
	status, _, _ = s.run("FAKE_RESTIC_FAIL_REPO="+filepath.Join(s.backups, "restic"), "FAKE_RESTIC_FAIL_EXIT=12",
		"FAKE_RESTIC_FAIL_MSG=Fatal: wrong password or no key found")
	if r := status.Repositories[0]; r.Result != "failed" || r.ErrorCode != "auth_failed" {
		t.Fatalf("wrong password not reported as auth_failed: %+v", r)
	}

	// The database dump fails: files are still backed up, but every repository reports dump_failed.
	status, _, err = s.run(append(withOffsite, "FAKE_PG_FAIL=1")...)
	if err == nil {
		t.Fatal("a run without a database dump exited 0")
	}
	for _, r := range status.Repositories {
		if r.Result != "failed" || r.ErrorCode != "dump_failed" {
			t.Errorf("%s after a failed dump: %+v", r.Name, r)
		}
	}
	if leftovers, _ := filepath.Glob(filepath.Join(s.backups, "*.tmp")); len(leftovers) > 0 {
		t.Errorf("failed dump left %v", leftovers)
	}

	// No password: nothing can be encrypted.
	status, _, err = s.run("RESTIC_PASSWORD=")
	if err == nil || status.Repositories[0].Result != "failed" || status.Repositories[0].ErrorCode != "unknown" {
		t.Fatalf("a run without RESTIC_PASSWORD was not reported as failed: %+v", status.Repositories[0])
	}
}
