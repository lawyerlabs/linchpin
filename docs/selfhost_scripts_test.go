package docs

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const selfhostDir = "../deploy/selfhost"

// releaseFiles are the files install.sh and update.sh fetch from a release.
var releaseFiles = []string{"docker-compose.yml", "serve.json", "update.sh"}

func sharedBlock(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(selfhostDir, name))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	start := strings.Index(text, "# --- shared by install.sh and update.sh")
	end := strings.Index(text, "# --- end shared ---")
	if start < 0 || end < start {
		t.Fatalf("%s has no shared block", name)
	}
	return text[start:end]
}

func TestSelfhostScriptsShareOneCopyOfReleaseAndSecretCode(t *testing.T) {
	if install, update := sharedBlock(t, "install.sh"), sharedBlock(t, "update.sh"); install != update {
		t.Fatal("the shared blocks in install.sh and update.sh differ; edit both the same way")
	}
}

func TestSelfhostReleaseStampsInstallerAndPublishesChecksums(t *testing.T) {
	install, err := os.ReadFile(filepath.Join(selfhostDir, "install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(install), "__LINCHPIN_RELEASE__"); n != 1 {
		t.Fatalf("install.sh must contain the release placeholder exactly once, found %d", n)
	}
	workflow, err := os.ReadFile("../.github/workflows/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`sed -i "s/__LINCHPIN_RELEASE__/${GITHUB_REF_NAME}/" dist/selfhost/install.sh`,
		"sha256sum docker-compose.yml serve.json install.sh update.sh > SHA256SUMS",
		"dist/selfhost/*",
		// Installs follow releases/latest, so a release is published only after every file is attached.
		"draft: true",
		`/releases/$RELEASE_ID" -d '{"draft":false}'`,
		"environment: release",
	} {
		if !strings.Contains(string(workflow), want) {
			t.Errorf("release.yml no longer contains %q", want)
		}
	}
}

// fakeRelease serves the repo's release files and their SHA256SUMS. corrupt names a file served with different
// content after its checksum was taken.
func fakeRelease(t *testing.T, corrupt string) (*httptest.Server, map[string][]byte) {
	t.Helper()
	files := map[string][]byte{}
	var sums strings.Builder
	for _, name := range releaseFiles {
		data, err := os.ReadFile(filepath.Join(selfhostDir, name))
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(data)
		sums.WriteString(hex.EncodeToString(sum[:]) + "  " + name + "\n")
		if name == corrupt {
			data = append(data, []byte("\n# tampered\n")...)
		}
		files[name] = data
	}
	files["SHA256SUMS"] = []byte(sums.String())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, ok := files[strings.TrimPrefix(r.URL.Path, "/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(data)
	}))
	t.Cleanup(server.Close)
	return server, files
}

// stubBin puts fake id and docker commands first on PATH. docker logs each call and answers the few calls whose
// output the scripts read. Like the real docker compose exec, it reads its standard input: when the installer is piped
// into bash, that input is the rest of the script. Docker networks on the fake host use FAKE_DOCKER_SUBNETS.
func stubBin(t *testing.T) (pathEnv, dockerLog string) {
	t.Helper()
	for _, tool := range []string{"bash", "curl", "openssl", "sha256sum", "awk", "sed", "python3"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not available", tool)
		}
	}
	bin := t.TempDir()
	dockerLog = filepath.Join(bin, "docker.log")
	stubs := map[string]string{
		"id": "#!/bin/sh\necho 0\n",
		"docker": `#!/bin/sh
# Strip candidate-only Compose options while retaining command order in the log.
if [ "$1" = compose ] && [ "$2" = --project-directory ]; then
  shift 7
  set -- compose "$@"
fi
echo "$*" >> "` + dockerLog + `"
case "$*" in
  "info") exit "${FAKE_INFO_EXIT:-0}" ;;
  "compose version") exit "${FAKE_COMPOSE_EXIT:-0}" ;;
  *pg_isready*) exit "${FAKE_DB_EXIT:-0}" ;;
  "compose pull"*) exit "${FAKE_PULL_EXIT:-0}" ;;
  "compose stop api") touch "` + dockerLog + `.stopped" ;;
  "compose run --rm --no-deps -T migrate") echo 'private migration log'; exit "${FAKE_MIGRATE_EXIT:-0}" ;;
  "compose up -d"*) rm -f "` + dockerLog + `.stopped"; exit "${FAKE_START_EXIT:-0}" ;;
  "compose ps --status running -q api")
    if [ ! -f "` + dockerLog + `.stopped" ]; then
      printf '%s\n' "${FAKE_API_IDS-api-container}"
    fi ;;
  "image inspect"*)
    if [ "${FAKE_DIGEST_MISMATCH:-}" != 1 ]; then
      case "$*" in *frontend*) service=frontend ;; *) service=api ;; esac
      printf 'ghcr.io/lawyerlabs/linchpin/%s@sha256:%064d\n' "$service" 0
    fi ;;
esac
case "$*" in
  "compose exec"*) cat > /dev/null ;;
esac
case "$*" in
  "network ls"*) echo fake-network ;;
  "network inspect"*) echo "${FAKE_DOCKER_SUBNETS:-172.17.0.0/16}" ;;
  *"pg_dump"*) [ "${FAKE_DUMP_EXIT:-0}" -eq 0 ] || exit "$FAKE_DUMP_EXIT"; echo "fake dump" ;;
  *"tailscale status --json"*) echo '{"CertDomains":["linchpin.example.ts.net"]}' ;;
  *"linchpin-backup init"*) exit "${FAKE_BACKUP_INIT_EXIT:-0}" ;;
  *"backup run pre-update"*) exit "${FAKE_PRE_UPDATE_EXIT:-0}" ;;
esac
exit 0
`,
	}
	for name, body := range stubs {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return bin + string(os.PathListSeparator) + os.Getenv("PATH"), dockerLog
}

func readEnv(t *testing.T, dir string) map[string]string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		if key, value, ok := strings.Cut(line, "="); ok {
			env[key] = value
		}
	}
	return env
}

func requireMasterKey(t *testing.T, value string) {
	t.Helper()
	key, err := base64.StdEncoding.DecodeString(value)
	if err != nil || len(key) != 32 {
		t.Fatalf("CREDENTIALS_MASTER_KEY is not 32 bytes of base64: %q", value)
	}
}

func requireFiles(t *testing.T, dir string, want map[string][]byte) {
	t.Helper()
	for _, name := range releaseFiles {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want[name]) {
			t.Errorf("%s was not replaced with the release copy", name)
		}
	}
	leftovers, _ := filepath.Glob(filepath.Join(dir, "*.new"))
	if len(leftovers) > 0 {
		t.Errorf("temporary downloads left behind: %v", leftovers)
	}
}

// installedCopy sets up an existing installation: update.sh beside a .env.
func installedCopy(t *testing.T, env string) string {
	t.Helper()
	dir := t.TempDir()
	update, err := os.ReadFile(filepath.Join(selfhostDir, "update.sh"))
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{
		"update.sh":          update,
		".env":               []byte(env),
		"docker-compose.yml": []byte("# old compose file\n"),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func runScript(t *testing.T, path, releaseURL string, env []string, args ...string) (string, error) {
	t.Helper()
	pathEnv, _ := stubBin(t)
	cmd := exec.Command("bash", append([]string{path}, args...)...)
	cmd.Env = append(os.Environ(), "PATH="+pathEnv, "LINCHPIN_RELEASE_URL="+releaseURL)
	cmd.Env = append(cmd.Env, env...)
	output, err := cmd.CombinedOutput()
	return string(output), err
}

func TestSelfhostUpdatePreservesSecretsAndPinsTheRelease(t *testing.T) {
	server, files := fakeRelease(t, "")
	dir := installedCopy(t, "DB_PASSWORD=keep-db\nJWT_SECRET=keep-jwt\nCREDENTIALS_MASTER_KEY=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\nRESTIC_PASSWORD=keep-backup\nLINCHPIN_VERSION=latest\nAPP_HOST=linchpin.example.ts.net\n")

	output, err := runScript(t, filepath.Join(dir, "update.sh"), server.URL, nil, "v0.2.0")
	if err != nil {
		t.Fatalf("update failed: %v\n%s", err, output)
	}
	env := readEnv(t, dir)
	if env["DB_PASSWORD"] != "keep-db" || env["JWT_SECRET"] != "keep-jwt" {
		t.Fatalf("existing secrets were changed: %v", env)
	}
	if env["LINCHPIN_VERSION"] != "0.2.0" {
		t.Fatalf("LINCHPIN_VERSION = %q, want 0.2.0", env["LINCHPIN_VERSION"])
	}
	requireMasterKey(t, env["CREDENTIALS_MASTER_KEY"])
	requireFiles(t, dir, files)
	if strings.Contains(output, env["CREDENTIALS_MASTER_KEY"]) {
		t.Fatal("update printed the generated master key")
	}
	dumps, _ := filepath.Glob(filepath.Join(dir, "backups", "linchpin_pre-update_*.dump"))
	if len(dumps) != 1 {
		t.Fatalf("expected one pre-update backup, found %v", dumps)
	}

	// A second update keeps the existing key.
	key := env["CREDENTIALS_MASTER_KEY"]
	if output, err := runScript(t, filepath.Join(dir, "update.sh"), server.URL, nil, "0.2.0"); err != nil {
		t.Fatalf("second update failed: %v\n%s", err, output)
	}
	if got := readEnv(t, dir)["CREDENTIALS_MASTER_KEY"]; got != key {
		t.Fatal("a second update replaced CREDENTIALS_MASTER_KEY")
	}
}

func TestSelfhostUpdateRefusesFilesThatDoNotMatchTheirChecksums(t *testing.T) {
	server, _ := fakeRelease(t, "serve.json")
	dir := installedCopy(t, "DB_PASSWORD=keep-db\nJWT_SECRET=keep-jwt\nCREDENTIALS_MASTER_KEY=a2VlcA==\nRESTIC_PASSWORD=keep-backup\nLINCHPIN_VERSION=0.1.0\n")
	pathEnv, dockerLog := stubBin(t)

	cmd := exec.Command("bash", filepath.Join(dir, "update.sh"), "0.2.0")
	cmd.Env = append(os.Environ(), "PATH="+pathEnv, "LINCHPIN_RELEASE_URL="+server.URL)
	output, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("update accepted a file that does not match its checksum:\n%s", output)
	}
	if !strings.Contains(string(output), "serve.json could not be downloaded or does not match") {
		t.Errorf("update did not name the bad file:\n%s", output)
	}
	env := readEnv(t, dir)
	if env["LINCHPIN_VERSION"] != "0.1.0" || env["CREDENTIALS_MASTER_KEY"] != "a2VlcA==" {
		t.Fatalf("settings changed after a failed download: %v", env)
	}
	compose, _ := os.ReadFile(filepath.Join(dir, "docker-compose.yml"))
	if string(compose) != "# old compose file\n" {
		t.Fatal("docker-compose.yml was replaced after a failed download")
	}
	leftovers, _ := filepath.Glob(filepath.Join(dir, "*.new"))
	if len(leftovers) > 0 {
		t.Errorf("temporary downloads left behind: %v", leftovers)
	}
	calls, _ := os.ReadFile(dockerLog)
	if strings.Contains(string(calls), "pull") || strings.Contains(string(calls), "up -d") {
		t.Fatalf("update pulled or restarted after a failed download:\n%s", calls)
	}
}

func TestSelfhostInstallFromAReleaseGeneratesSecretsOnce(t *testing.T) {
	server, files := fakeRelease(t, "")
	dir := filepath.Join(t.TempDir(), "linchpin")
	env := []string{
		"LINCHPIN_DIR=" + dir,
		"LINCHPIN_RELEASE=v0.3.0",
		"TS_AUTHKEY=tskey-auth-test",
		"TS_HOSTNAME=Linchpin Test",
	}

	// Piped like the guide's curl | bash, so the script has no file of its own.
	pipe := func() (string, error) {
		output, _, err := pipeInstall(t, server.URL, env)
		return output, err
	}

	output, err := pipe()
	if err != nil {
		t.Fatalf("install failed: %v\n%s", err, output)
	}
	got := readEnv(t, dir)
	if !regexp.MustCompile(`^[0-9a-f]{48}$`).MatchString(got["DB_PASSWORD"]) ||
		!regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(got["JWT_SECRET"]) {
		t.Fatalf("install did not generate DB_PASSWORD and JWT_SECRET: %v", got)
	}
	requireMasterKey(t, got["CREDENTIALS_MASTER_KEY"])
	for key, want := range map[string]string{
		"LINCHPIN_VERSION": "0.3.0",
		"APP_HOST":         "linchpin.example.ts.net",
		"TS_HOSTNAME":      "linchpin-test",
		"TS_AUTHKEY":       "",
		// The fake host's Docker networks use 172.17.0.0/16, so the first choice is free.
		"LINCHPIN_NETWORK_PREFIX": "172.30.209",
	} {
		if got[key] != want {
			t.Errorf("%s = %q, want %q", key, got[key], want)
		}
	}
	info, err := os.Stat(filepath.Join(dir, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf(".env mode = %v, want 0600", info.Mode().Perm())
	}
	requireFiles(t, dir, files)

	// Running the installer again keeps every secret.
	if output, err := pipe(); err != nil {
		t.Fatalf("second install failed: %v\n%s", err, output)
	}
	again := readEnv(t, dir)
	for _, key := range []string{"DB_PASSWORD", "JWT_SECRET", "CREDENTIALS_MASTER_KEY", "LINCHPIN_NETWORK_PREFIX"} {
		if again[key] != got[key] {
			t.Errorf("running the installer again replaced %s", key)
		}
	}
}

func TestSelfhostInstallAvoidsDockerNetworksAlreadyOnTheServer(t *testing.T) {
	server, _ := fakeRelease(t, "")

	// Another app's network already covers Linchpin's usual 172.30.209.0/24.
	dir := filepath.Join(t.TempDir(), "linchpin")
	if output, _, err := pipeInstall(t, server.URL, installEnv(dir, "FAKE_DOCKER_SUBNETS=172.17.0.0/16 172.30.0.0/16")); err != nil {
		t.Fatalf("install failed: %v\n%s", err, output)
	}
	if got := readEnv(t, dir)["LINCHPIN_NETWORK_PREFIX"]; got != "172.31.209" {
		t.Fatalf("LINCHPIN_NETWORK_PREFIX = %q, want the next free choice 172.31.209", got)
	}

	// An install made before the setting existed keeps the network it was created with.
	old := filepath.Join(t.TempDir(), "linchpin")
	if err := os.MkdirAll(old, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, ".env"), []byte("APP_HOST=linchpin.example.ts.net\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if output, _, err := pipeInstall(t, server.URL, installEnv(old, "FAKE_DOCKER_SUBNETS=172.30.209.0/24")); err != nil {
		t.Fatalf("install over an existing installation failed: %v\n%s", err, output)
	}
	if got := readEnv(t, old)["LINCHPIN_NETWORK_PREFIX"]; got != "172.30.209" {
		t.Fatalf("LINCHPIN_NETWORK_PREFIX = %q, want the original 172.30.209", got)
	}
}

func TestSelfhostComposeUsesTheChosenNetwork(t *testing.T) {
	compose, err := os.ReadFile(filepath.Join(selfhostDir, "docker-compose.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(compose), "172.30.209.") {
		t.Fatal("docker-compose.yml has a fixed 172.30.209 address; use ${LINCHPIN_NETWORK_PREFIX:-172.30.209}")
	}
	for _, want := range []string{
		"ipv4_address: ${LINCHPIN_NETWORK_PREFIX:-172.30.209}.10",
		"TRUSTED_PROXY_CIDRS=${LINCHPIN_NETWORK_PREFIX:-172.30.209}.10/32",
		"subnet: ${LINCHPIN_NETWORK_PREFIX:-172.30.209}.0/24",
	} {
		if !strings.Contains(string(compose), want) {
			t.Errorf("docker-compose.yml is missing %q", want)
		}
	}
}
