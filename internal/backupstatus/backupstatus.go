// Package backupstatus reads the self-hosted backup status file and turns it into a health state
// that is safe to show to instance administrators.
//
// The file is written by the self-host backup service. Its shape and the reading rules are the
// v1 contract in plans/selfhost-backups/backup-status-contract.md. The reader never returns the
// file's error text, file paths or repository locations.
package backupstatus

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
)

// State is the computed backup health.
type State string

const (
	StateOK            State = "ok"
	StateStale         State = "stale"
	StateFailing       State = "failing"
	StateNotConfigured State = "not_configured"
)

// StaleAfter is how long after the last full success the backups count as stale.
const StaleAfter = 26 * time.Hour

// SupportedVersion is the status file contract version this reader understands.
const SupportedVersion = 1

// maxFileBytes bounds how much of the status file is read.
const maxFileBytes = 64 << 10

// Repository names, in the order the contract lists them.
const (
	RepositoryLocal   = "local"
	RepositoryOffsite = "offsite"
)

// Repository results.
const (
	ResultOK            = "ok"
	ResultFailed        = "failed"
	ResultRunning       = "running"
	ResultNotConfigured = "not_configured"
)

var validResults = map[string]bool{
	ResultOK: true, ResultFailed: true, ResultRunning: true, ResultNotConfigured: true,
}

var validErrorCodes = map[string]bool{
	"dump_failed": true, "repo_locked": true, "repo_unreachable": true, "auth_failed": true,
	"backup_failed": true, "prune_failed": true, "unknown": true,
}

// RepositoryStatus is one backup destination's latest result.
type RepositoryStatus struct {
	Name          string     `json:"name" example:"offsite"`
	Configured    bool       `json:"configured"`
	Result        string     `json:"result" example:"failed" enums:"ok,failed,running,not_configured"`
	LastSuccessAt *time.Time `json:"last_success_at"`
	LastAttemptAt *time.Time `json:"last_attempt_at"`
	ErrorCode     string     `json:"error_code" example:"repo_unreachable"`
}

// Status is the backup health returned to instance administrators.
type Status struct {
	State             State              `json:"state" example:"ok" enums:"ok,stale,failing,not_configured"`
	LastSuccessAt     *time.Time         `json:"last_success_at"`
	LastAttemptAt     *time.Time         `json:"last_attempt_at"`
	OffsiteConfigured bool               `json:"offsite_configured"`
	Repositories      []RepositoryStatus `json:"repositories"`
}

// NotConfigured is the status reported when there is no usable status file.
func NotConfigured() Status {
	return Status{State: StateNotConfigured, Repositories: []RepositoryStatus{}}
}

// fileRepository and file mirror the status file. The error text is deliberately not decoded.
type fileRepository struct {
	Name          string     `json:"name"`
	Configured    bool       `json:"configured"`
	LastAttemptAt *time.Time `json:"last_attempt_at"`
	LastSuccessAt *time.Time `json:"last_success_at"`
	Result        string     `json:"result"`
	ErrorCode     string     `json:"error_code"`
}

type file struct {
	Version       *int             `json:"version"`
	LastAttemptAt *time.Time       `json:"last_attempt_at"`
	LastSuccessAt *time.Time       `json:"last_success_at"`
	Repositories  []fileRepository `json:"repositories"`
}

// Reader reads the status file on each call. It is safe for concurrent use.
type Reader struct {
	path string
	now  func() time.Time

	mu         sync.Mutex
	lastReason string
}

// NewReader returns a reader for the status file at path. An empty path means backups are not
// configured on this installation.
func NewReader(path string) *Reader {
	return &Reader{path: strings.TrimSpace(path), now: time.Now}
}

// WithClock replaces the reader's clock, for tests.
func (r *Reader) WithClock(now func() time.Time) *Reader {
	r.now = now
	return r
}

// Read returns the current backup health. It never fails: anything unusable is not_configured.
func (r *Reader) Read() Status {
	if r == nil || r.path == "" {
		return NotConfigured()
	}
	data, reason := r.load()
	if reason != "" {
		r.note(reason)
		return NotConfigured()
	}
	status, reason := Evaluate(data, r.now())
	r.note(reason)
	return status
}

func (r *Reader) load() ([]byte, string) {
	f, err := os.Open(r.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, "status file missing"
		}
		return nil, "status file unreadable"
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err != nil {
		return nil, "status file unreadable"
	}
	if len(data) > maxFileBytes {
		return nil, "status file too large"
	}
	return data, ""
}

// note logs once whenever the reason backups are not reported changes, so repeated requests
// do not repeat the line. The path and file contents are never logged.
func (r *Reader) note(reason string) {
	r.mu.Lock()
	changed := reason != r.lastReason
	r.lastReason = reason
	r.mu.Unlock()
	if changed && reason != "" {
		log.Info().Str("reason", reason).Msg("Backup status not available; reporting not_configured")
	}
}

// Evaluate parses a status file and computes its state at now. A non-empty reason explains a
// not_configured result.
func Evaluate(data []byte, now time.Time) (Status, string) {
	var parsed file
	if err := json.Unmarshal(data, &parsed); err != nil {
		return NotConfigured(), "status file not valid JSON"
	}
	if parsed.Version == nil || *parsed.Version != SupportedVersion {
		return NotConfigured(), "status file version not supported"
	}

	repositories := make([]RepositoryStatus, 0, 2)
	seen := map[string]bool{}
	for _, repo := range parsed.Repositories {
		if repo.Name != RepositoryLocal && repo.Name != RepositoryOffsite {
			return NotConfigured(), "status file has an unknown repository"
		}
		if seen[repo.Name] {
			return NotConfigured(), "status file repeats a repository"
		}
		seen[repo.Name] = true
		if !validResults[repo.Result] {
			return NotConfigured(), "status file has an unknown result"
		}
		code := repo.ErrorCode
		if code != "" && !validErrorCodes[code] {
			code = "unknown"
		}
		repositories = append(repositories, RepositoryStatus{
			Name:          repo.Name,
			Configured:    repo.Configured,
			Result:        repo.Result,
			LastSuccessAt: utc(repo.LastSuccessAt),
			LastAttemptAt: utc(repo.LastAttemptAt),
			ErrorCode:     code,
		})
	}

	status := Status{
		LastSuccessAt: utc(parsed.LastSuccessAt),
		LastAttemptAt: utc(parsed.LastAttemptAt),
		Repositories:  repositories,
	}
	for _, repo := range repositories {
		if repo.Name == RepositoryOffsite {
			status.OffsiteConfigured = repo.Configured
		}
	}

	switch {
	case anyConfiguredFailed(repositories):
		status.State = StateFailing
	case status.LastSuccessAt == nil || now.Sub(*status.LastSuccessAt) > StaleAfter:
		status.State = StateStale
	default:
		status.State = StateOK
	}
	return status, ""
}

func anyConfiguredFailed(repositories []RepositoryStatus) bool {
	for _, repo := range repositories {
		if repo.Configured && repo.Result == ResultFailed {
			return true
		}
	}
	return false
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := t.UTC()
	return &v
}
