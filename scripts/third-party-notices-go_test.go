package scripts_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Fixture module links github.com/boombuler/barcode, which the repo's go.sum already pins, so the
// build runs offline from the module cache.
const fixtureMod = "module fixture\n\ngo 1.26\n\nrequire github.com/boombuler/barcode v1.1.0\n"
const fixtureMain = "package main\n\nimport _ \"github.com/boombuler/barcode\"\n\nfunc main() {}\n"

func buildFixtureBinary(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain not on PATH")
	}
	dir := t.TempDir()
	goSum, err := os.ReadFile("../go.sum")
	if err != nil {
		t.Fatal(err)
	}
	// Keep only the barcode sum lines so the fixture's go.sum matches the repo's pins.
	var sums []string
	for _, line := range strings.Split(string(goSum), "\n") {
		if strings.HasPrefix(line, "github.com/boombuler/barcode ") {
			sums = append(sums, line)
		}
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", fixtureMod)
	write("go.sum", strings.Join(sums, "\n")+"\n")
	write("main.go", fixtureMain)
	bin := filepath.Join(dir, "fixture")
	build := exec.Command("go", "build", "-o", bin, ".")
	build.Dir = dir
	build.Env = append(os.Environ(), "GOPROXY=off", "GOSUMDB=off", "GOFLAGS=-mod=mod")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("offline fixture build unavailable: %v\n%s", err, out)
	}
	return bin
}

// runNotices runs the script with the given module cache. The pinned toolchain is resolved from
// the module cache, so the cache must still expose golang.org/toolchain (see linkToolchain).
func runNotices(t *testing.T, modcache string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("sh", append([]string{"third-party-notices-go.sh"}, args...)...)
	cmd.Env = append(os.Environ(), "GOMODCACHE="+modcache)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// linkToolchain gives an empty module cache access to the already-downloaded pinned toolchain,
// so the failure test stays offline and only the linked module's directory is missing.
func linkToolchain(t *testing.T, modcache string) {
	t.Helper()
	real := filepath.Join(goModCache(t), "golang.org")
	if err := os.Symlink(real, filepath.Join(modcache, "golang.org")); err != nil {
		t.Fatal(err)
	}
}

func TestGoNoticesIncludeStdlibAndLinkedModule(t *testing.T) {
	bin := buildFixtureBinary(t)
	out, err := runNotices(t, goModCache(t), bin)
	if err != nil {
		t.Fatalf("expected success, got %v\n%s", err, out)
	}
	if !strings.Contains(out, "Go standard library (go1.") {
		t.Errorf("missing standard library section:\n%.500s", out)
	}
	if !strings.Contains(out, "github.com/boombuler/barcode@v1.1.0") {
		t.Errorf("missing linked module section")
	}
	if !strings.Contains(out, "The MIT License (MIT)") {
		t.Errorf("linked module license text not inlined")
	}
}

func TestGoNoticesIncludeLocalReplacement(t *testing.T) {
	dir := t.TempDir()
	dependency := filepath.Join(dir, "dependency")
	if err := os.Mkdir(dependency, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"go.mod":   "module example.com/dependency\n\ngo 1.26\n",
		"value.go": "package dependency\n\nconst Value = true\n",
		"LICENSE":  "local replacement license\n",
	} {
		if err := os.WriteFile(filepath.Join(dependency, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	app := filepath.Join(dir, "app")
	if err := os.Mkdir(app, 0o755); err != nil {
		t.Fatal(err)
	}
	mod := "module fixture\n\ngo 1.26\n\nrequire example.com/dependency v0.0.0\nreplace example.com/dependency => " + dependency + "\n"
	if err := os.WriteFile(filepath.Join(app, "go.mod"), []byte(mod), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "main.go"), []byte("package main\n\nimport _ \"example.com/dependency\"\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(app, "fixture")
	build := exec.Command("go", "build", "-o", bin, ".")
	build.Dir = app
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build local replacement fixture: %v\n%s", err, out)
	}
	script, err := filepath.Abs("third-party-notices-go.sh")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", script, bin)
	cmd.Dir = app
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("expected success, got %v\n%s", err, out)
	}
	if !strings.Contains(string(out), dependency+"@(devel)") || !strings.Contains(string(out), "local replacement license") {
		t.Fatalf("local replacement notice missing:\n%s", out)
	}
}

func TestGoNoticesRejectRelativeLocalReplacement(t *testing.T) {
	dir := t.TempDir()
	dependency := filepath.Join(dir, "dependency")
	if err := os.Mkdir(dependency, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"go.mod":   "module example.com/dependency\n\ngo 1.26\n",
		"value.go": "package dependency\n\nconst Value = true\n",
		"LICENSE":  "local replacement license\n",
	} {
		if err := os.WriteFile(filepath.Join(dependency, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	app := filepath.Join(dir, "app")
	if err := os.Mkdir(app, 0o755); err != nil {
		t.Fatal(err)
	}
	mod := "module fixture\n\ngo 1.26\n\nrequire example.com/dependency v0.0.0\nreplace example.com/dependency => ../dependency\n"
	if err := os.WriteFile(filepath.Join(app, "go.mod"), []byte(mod), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "main.go"), []byte("package main\n\nimport _ \"example.com/dependency\"\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(app, "fixture")
	build := exec.Command("go", "build", "-o", bin, ".")
	build.Dir = app
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build relative replacement fixture: %v\n%s", err, out)
	}
	out, err := runNotices(t, goModCache(t), bin)
	if err == nil {
		t.Fatalf("expected relative replacement failure:\n%s", out)
	}
	if !strings.Contains(out, "relative module replacement ../dependency cannot be resolved") {
		t.Fatalf("unexpected error:\n%s", out)
	}
}

func TestGoNoticesFailWhenLinkedModuleLicenseUnresolved(t *testing.T) {
	bin := buildFixtureBinary(t)
	// An empty module cache leaves the linked module with no directory, so no license resolves.
	cache := t.TempDir()
	linkToolchain(t, cache)
	out, err := runNotices(t, cache, bin)
	if err == nil {
		t.Fatalf("expected failure for unresolved license, got success:\n%.500s", out)
	}
	if !strings.Contains(out, "no license file for github.com/boombuler/barcode@v1.1.0") {
		t.Errorf("unexpected error output:\n%s", out)
	}
}

func goModCache(t *testing.T) string {
	t.Helper()
	out, err := exec.Command("go", "env", "GOMODCACHE").Output()
	if err != nil {
		t.Skipf("go env GOMODCACHE: %v", err)
	}
	return strings.TrimSpace(string(out))
}
