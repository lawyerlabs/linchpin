package docs

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

const updateEnv = "LINCHPIN_VERSION=0.1.0\nLINCHPIN_INSTALLATION_ID=firm-123\nDB_PASSWORD=private-db\nJWT_SECRET=private-jwt\nCREDENTIALS_MASTER_KEY=private-master\nRESTIC_PASSWORD=private-backup\n"

func TestSelfhostUpdateHardening(t *testing.T) {
	server, _ := fakeRelease(t, "")
	for _, tc := range []struct {
		name, env, remove, message, step string
		pinned, untouched                bool
	}{
		{name: "success"},
		{name: "pinned success", pinned: true},
		{name: "missing env", remove: ".env", message: "No installation found", step: "preflight", untouched: true},
		{name: "docker unavailable", env: "FAKE_INFO_EXIT=1", message: "Docker is not usable", step: "preflight-docker", untouched: true},
		{name: "compose unavailable", env: "FAKE_COMPOSE_EXIT=1", message: "Compose is not usable", step: "preflight-compose", untouched: true},
		{name: "disk full", env: "disk", message: "free disk space", step: "preflight-disk", untouched: true},
		{name: "database unavailable", env: "FAKE_DB_EXIT=1", message: "Database is not reachable", step: "preflight-database", untouched: true},
		{name: "pull failed", env: "FAKE_PULL_EXIT=1", message: "Could not pull", step: "image-pull", untouched: true},
		{name: "digest mismatch", env: "FAKE_DIGEST_MISMATCH=1", pinned: true, message: "pin differs", step: "image-verification", untouched: true},
		{name: "pinned pull failed", env: "FAKE_PULL_EXIT=1", pinned: true, message: "Could not pull", step: "image-pull", untouched: true},
		{name: "database backup failed", env: "FAKE_DUMP_EXIT=1", message: "Backup failed", step: "database-backup"},
		{name: "migration failed", env: "FAKE_MIGRATE_EXIT=42", message: "Migration failed (exit 42)", step: "migration"},
		{name: "startup failed", env: "FAKE_START_EXIT=1", message: "did not come back up", step: "startup"},
		{name: "zero API", env: "FAKE_API_IDS=", message: "exactly one", step: "scheduler-verification"},
		{name: "two APIs", env: "FAKE_API_IDS=api-one\napi-two", message: "exactly one", step: "scheduler-verification"},
		{name: "encrypted backup warning", env: "FAKE_PRE_UPDATE_EXIT=1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := installedCopy(t, updateEnv)
			pathEnv, dockerLog := stubBin(t)
			if tc.remove != "" {
				if err := os.Remove(filepath.Join(dir, tc.remove)); err != nil {
					t.Fatal(err)
				}
			}
			if tc.env == "disk" {
				bin := strings.Split(pathEnv, string(os.PathListSeparator))[0]
				if err := os.WriteFile(filepath.Join(bin, "df"), []byte("#!/bin/sh\nprintf 'Filesystem 1024-blocks Used Available Capacity Mounted\\nx 100 99 1 99%% /\\n'\n"), 0755); err != nil {
					t.Fatal(err)
				}
			}
			args := []string{filepath.Join(dir, "update.sh"), "0.2.0"}
			if tc.pinned {
				pins := filepath.Join(dir, "images.env")
				data := "LINCHPIN_API_IMAGE=ghcr.io/lawyerlabs/linchpin/api@sha256:" + strings.Repeat("0", 64) + "\nLINCHPIN_FRONTEND_IMAGE=ghcr.io/lawyerlabs/linchpin/frontend@sha256:" + strings.Repeat("0", 64) + "\n"
				if err := os.WriteFile(pins, []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
				args = append(args, pins)
			}
			cmd := exec.Command("bash", args...)
			cmd.Env = append(os.Environ(), "PATH="+pathEnv, "LINCHPIN_RELEASE_URL="+server.URL)
			if tc.env != "" && tc.env != "disk" {
				cmd.Env = append(cmd.Env, tc.env)
			}
			output, err := cmd.CombinedOutput()
			if (err != nil) != (tc.message != "") || !strings.Contains(string(output), tc.message) {
				t.Fatalf("unexpected result: %v\n%s", err, output)
			}
			calls, _ := os.ReadFile(dockerLog)
			log := string(calls)
			if tc.untouched {
				compose, _ := os.ReadFile(filepath.Join(dir, "docker-compose.yml"))
				if string(compose) != "# old compose file\n" {
					t.Fatal("release changed before interruption")
				}
				if tc.remove != ".env" {
					data, _ := os.ReadFile(filepath.Join(dir, ".env"))
					if string(data) != updateEnv {
						t.Fatal("settings changed before interruption")
					}
				}
				for _, forbidden := range []string{"compose stop", " migrate", "compose up", "pg_dump"} {
					if strings.Contains(log, forbidden) {
						t.Fatalf("unexpected mutation %q: %s", forbidden, log)
					}
				}
			}
			receipts, _ := filepath.Glob(filepath.Join(dir, "receipts", "*"))
			var receipt string
			for _, p := range receipts {
				if !strings.HasSuffix(p, ".log") {
					data, _ := os.ReadFile(p)
					receipt = string(data)
				}
			}
			if receipt == "" {
				t.Fatal("missing receipt")
			}
			info, _ := os.Stat(filepath.Join(dir, "receipts"))
			if info.Mode().Perm() != 0700 {
				t.Fatal("receipt directory not private")
			}
			for _, forbidden := range []string{"private-db", "private-jwt", "private-master", "private-backup", "DB_PASSWORD=", "JWT_SECRET=", "RESTIC_PASSWORD=", "CREDENTIALS_MASTER_KEY=", "private migration log"} {
				if strings.Contains(receipt, forbidden) {
					t.Fatalf("receipt disclosed %q", forbidden)
				}
			}
			if tc.step != "" && !strings.Contains(receipt, "failed_step="+tc.step+"\n") {
				t.Fatalf("wrong failed step: %s", receipt)
			}
			if tc.name == "migration failed" {
				if strings.Contains(log, "compose up") {
					t.Fatal("started services after failed migration")
				}
				if !strings.Contains(receipt, "migration_exit=42") {
					t.Fatal(receipt)
				}
				logs, _ := filepath.Glob(filepath.Join(dir, "receipts", "*.migration.log"))
				if len(logs) != 1 {
					t.Fatal("missing migration log")
				}
				data, _ := os.ReadFile(logs[0])
				if !strings.Contains(string(data), "private migration log") {
					t.Fatal("lost migration output")
				}
				if _, err := os.Stat(dockerLog + ".stopped"); err != nil {
					t.Fatal("API not left stopped")
				}
			}
			if tc.message == "" {
				prior := -1
				for _, call := range []string{"compose pull", "pg_dump", "backup run pre-update", "compose stop api", "compose ps --status running -q api", "compose run --rm --no-deps -T migrate", "compose up -d --no-deps"} {
					pos := strings.Index(log, call)
					if pos <= prior {
						t.Fatalf("wrong order for %q: %s", call, log)
					}
					prior = pos
				}
				if strings.Count(log, "compose run --rm --no-deps -T migrate") != 1 {
					t.Fatal("migration not run exactly once")
				}
				for _, want := range []string{"outcome=success", "previous_version=0.1.0", "new_version=0.2.0", "installation_id=firm-123", "preflight=passed", "migration_exit=0", "backup_freshness=TODO"} {
					if !strings.Contains(receipt, want) {
						t.Fatalf("missing %q: %s", want, receipt)
					}
				}
				if tc.name == "encrypted backup warning" && !strings.Contains(receipt, "backup=encrypted-failed-warning") {
					t.Fatal(receipt)
				}
			}
		})
	}
}

func TestSelfhostUpdateMissingSecrets(t *testing.T) {
	for _, key := range []string{"DB_PASSWORD", "JWT_SECRET", "CREDENTIALS_MASTER_KEY", "RESTIC_PASSWORD"} {
		for _, value := range []string{"", "\"\"", "''", "   "} {
			t.Run(key+"/"+value, func(t *testing.T) {
				lines := strings.Split(updateEnv, "\n")
				for i, line := range lines {
					if strings.HasPrefix(line, key+"=") {
						lines[i] = key + "=" + value
					}
				}
				original := strings.Join(lines, "\n")
				dir := installedCopy(t, original)
				pathEnv, logPath := stubBin(t)
				cmd := exec.Command("bash", filepath.Join(dir, "update.sh"), "0.2.0")
				cmd.Env = append(os.Environ(), "PATH="+pathEnv)
				output, err := cmd.CombinedOutput()
				if err == nil || !strings.Contains(string(output), "Required secret "+key) {
					t.Fatalf("%v: %s", err, output)
				}
				data, _ := os.ReadFile(filepath.Join(dir, ".env"))
				if string(data) != original {
					t.Fatal("settings changed")
				}
				log, _ := os.ReadFile(logPath)
				for _, bad := range []string{"pull", "stop", "migrate", "pg_dump", "up -d"} {
					if strings.Contains(string(log), bad) {
						t.Fatal(string(log))
					}
				}
			})
		}
	}
}

func TestSelfhostUpdateLock(t *testing.T) {
	dir := installedCopy(t, updateEnv)
	lock, err := os.OpenFile(filepath.Join(dir, ".deploy.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	pathEnv, log := stubBin(t)
	cmd := exec.Command("bash", filepath.Join(dir, "update.sh"), "0.2.0")
	cmd.Env = append(os.Environ(), "PATH="+pathEnv)
	output, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(output), "Another deployment is already running") {
		t.Fatalf("%v: %s", err, output)
	}
	if data, _ := os.ReadFile(log); len(data) != 0 {
		t.Fatalf("docker called while locked: %s", data)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, ".env")); string(data) != updateEnv {
		t.Fatal("settings changed while locked")
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "docker-compose.yml")); string(data) != "# old compose file\n" {
		t.Fatal("release changed while locked")
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	server, _ := fakeRelease(t, "")
	for i := 0; i < 2; i++ {
		output, err := runScript(t, filepath.Join(dir, "update.sh"), server.URL, nil, "0.2.0")
		if err != nil {
			t.Fatalf("retry after lock release: %v: %s", err, output)
		}
	}
}
