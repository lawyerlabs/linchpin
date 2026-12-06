package backupstatus

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var now = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

// secretError is error text the writer must not produce, but the reader must never pass on if it does.
const secretError = "s3://AKIAEXAMPLE:hunter2@bucket.example.com/linchpin failed at /opt/linchpin/.env"

func statusJSON(lastSuccess string, local, offsite map[string]any) string {
	repo := func(name string, fields map[string]any) map[string]any {
		out := map[string]any{
			"name": name, "configured": true, "last_attempt_at": "2026-12-04T03:00:00Z",
			"last_success_at": "2026-12-04T03:00:41Z", "result": "ok", "error_code": "", "error": "",
		}
		for k, v := range fields {
			out[k] = v
		}
		return out
	}
	doc := map[string]any{
		"version":         1,
		"last_attempt_at": "2026-12-04T03:00:00Z",
		"last_success_at": nil,
		"repositories":    []any{repo("local", local), repo("offsite", offsite)},
	}
	if lastSuccess != "" {
		doc["last_success_at"] = lastSuccess
	}
	data, _ := json.Marshal(doc)
	return string(data)
}

var offsiteOff = map[string]any{"configured": false, "result": "not_configured", "last_attempt_at": nil, "last_success_at": nil}

func writeFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "status.json")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func read(t *testing.T, content string) Status {
	t.Helper()
	return NewReader(writeFile(t, content)).WithClock(func() time.Time { return now }).Read()
}

func TestReadStates(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    State
	}{
		{"ok with both repositories", statusJSON("2026-12-04T03:00:41Z", nil, nil), StateOK},
		{"ok with local only", statusJSON("2026-12-04T03:00:41Z", nil, offsiteOff), StateOK},
		{"exactly 26 hours is not stale", statusJSON("2026-12-03T10:00:00Z", nil, nil), StateOK},
		{"just over 26 hours is stale", statusJSON("2026-12-03T09:59:59Z", nil, nil), StateStale},
		{"no success yet is stale", statusJSON("", nil, nil), StateStale},
		{"local failing", statusJSON("2026-12-04T03:00:41Z", map[string]any{"result": "failed", "error_code": "dump_failed"}, nil), StateFailing},
		{"offsite failing", statusJSON("2026-12-04T03:00:41Z", nil, map[string]any{"result": "failed", "error_code": "repo_unreachable"}), StateFailing},
		{"failing wins over stale", statusJSON("2026-11-01T00:00:00Z", nil, map[string]any{"result": "failed"}), StateFailing},
		{"unconfigured failed repository is ignored", statusJSON("2026-12-04T03:00:41Z", nil, map[string]any{"configured": false, "result": "failed"}), StateOK},
		{"running is not failing", statusJSON("2026-12-04T03:00:41Z", map[string]any{"result": "running"}, nil), StateOK},
		{"unparsable file", "{not json", StateNotConfigured},
		{"empty file", "", StateNotConfigured},
		{"version mismatch", strings.Replace(statusJSON("2026-12-04T03:00:41Z", nil, nil), `"version":1`, `"version":2`, 1), StateNotConfigured},
		{"missing version", strings.Replace(statusJSON("2026-12-04T03:00:41Z", nil, nil), `,"version":1`, ``, 1), StateNotConfigured},
		{"bad timestamp", strings.Replace(statusJSON("2026-12-04T03:00:41Z", nil, nil), `"2026-12-04T03:00:41Z"`, `"yesterday"`, 1), StateNotConfigured},
		{"unknown repository name", statusJSON("2026-12-04T03:00:41Z", nil, map[string]any{"name": "s3://key:secret@host/bucket"}), StateNotConfigured},
		{"unknown result", statusJSON("2026-12-04T03:00:41Z", map[string]any{"result": "exploded"}, nil), StateNotConfigured},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, read(t, tt.content).State)
		})
	}
}

func TestReadNotConfiguredWithoutSettingOrFile(t *testing.T) {
	assert.Equal(t, NotConfigured(), NewReader("").Read())
	assert.Equal(t, NotConfigured(), NewReader("   ").Read())
	var nilReader *Reader
	assert.Equal(t, NotConfigured(), nilReader.Read())
	missing := filepath.Join(t.TempDir(), "absent", "status.json")
	assert.Equal(t, NotConfigured(), NewReader(missing).Read())
	assert.Equal(t, NotConfigured(), NewReader(t.TempDir()).Read(), "a directory is unreadable as a file")
}

func TestReadTooLargeFile(t *testing.T) {
	assert.Equal(t, StateNotConfigured, read(t, strings.Repeat(" ", maxFileBytes+1)).State)
}

func TestReadStaleUsesClock(t *testing.T) {
	path := writeFile(t, statusJSON("2026-12-04T03:00:41Z", nil, nil))
	clock := now
	reader := NewReader(path).WithClock(func() time.Time { return clock })
	assert.Equal(t, StateOK, reader.Read().State)
	clock = time.Date(2026, 12, 5, 5, 0, 42, 0, time.UTC)
	assert.Equal(t, StateStale, reader.Read().State)
}

func TestReadReturnsFieldsWithoutSecrets(t *testing.T) {
	status := read(t, statusJSON("2026-12-04T03:00:41Z", nil, map[string]any{
		"result": "failed", "error_code": "auth_failed", "error": secretError,
		"repository_url": "s3://AKIAEXAMPLE:hunter2@bucket", "path": "/opt/linchpin/backups",
	}))
	require.Equal(t, StateFailing, status.State)
	assert.True(t, status.OffsiteConfigured)
	require.Len(t, status.Repositories, 2)
	assert.Equal(t, "local", status.Repositories[0].Name)
	offsite := status.Repositories[1]
	assert.Equal(t, "offsite", offsite.Name)
	assert.Equal(t, "failed", offsite.Result)
	assert.Equal(t, "auth_failed", offsite.ErrorCode)
	require.NotNil(t, status.LastSuccessAt)
	assert.Equal(t, "2026-12-04T03:00:41Z", status.LastSuccessAt.Format(time.RFC3339))

	encoded, err := json.Marshal(status)
	require.NoError(t, err)
	for _, leak := range []string{"hunter2", "AKIA", "s3://", "/opt/", "bucket", `"error"`, "repository_url", `"path"`} {
		assert.NotContains(t, string(encoded), leak)
	}
}

func TestReadMapsUnknownErrorCodes(t *testing.T) {
	status := read(t, statusJSON("2026-12-04T03:00:41Z", map[string]any{"result": "failed", "error_code": "password hunter2 rejected"}, nil))
	assert.Equal(t, "unknown", status.Repositories[0].ErrorCode)
}

func TestReadOffsiteNotConfigured(t *testing.T) {
	status := read(t, statusJSON("2026-12-04T03:00:41Z", nil, offsiteOff))
	assert.False(t, status.OffsiteConfigured)
	assert.Equal(t, "not_configured", status.Repositories[1].Result)
	assert.Nil(t, status.Repositories[1].LastAttemptAt)
}

func TestReadNormalizesTimesToUTC(t *testing.T) {
	status := read(t, statusJSON("2026-12-03T22:00:41-05:00", nil, nil))
	require.NotNil(t, status.LastSuccessAt)
	assert.Equal(t, time.UTC, status.LastSuccessAt.Location())
	assert.Equal(t, StateOK, status.State)
}

func TestNotConfiguredEncodesEmptyRepositories(t *testing.T) {
	encoded, err := json.Marshal(NotConfigured())
	require.NoError(t, err)
	assert.JSONEq(t, `{"state":"not_configured","last_success_at":null,"last_attempt_at":null,"offsite_configured":false,"repositories":[]}`, string(encoded))
}
