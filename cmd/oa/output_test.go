package main

import (
	"bytes"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/internal/plugin"
	"github.com/lawyerlabs/linchpin/internal/tenant"
)

func TestPrintJSON(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	err := printJSON(&buf, map[string]string{"status": "ok"})
	require.NoError(t, err)
	assert.Contains(t, buf.String(), "\"status\": \"ok\"")

	buf.Reset()
	err = printRawJSON(&buf, []byte(`{"status":"ok"}`))
	require.NoError(t, err)
	assert.Contains(t, buf.String(), "\"status\": \"ok\"")

	buf.Reset()
	printLoginResponse(&buf, &loginResponse{
		AccessToken:  "jwt-123",
		RefreshToken: "refresh-123",
		TokenType:    "Bearer",
		ExpiresIn:    900,
		User:         &currentUser{ID: "user-1", Name: "CLI User", Email: "cli@example.com"},
	})
	assert.Contains(t, buf.String(), "Access token: jwt-123")
	assert.Contains(t, buf.String(), "Refresh token: refresh-123")
	assert.Contains(t, buf.String(), "Token type: Bearer")
	assert.Contains(t, buf.String(), "Expires in: 900 seconds")
	assert.Contains(t, buf.String(), "User: CLI User <cli@example.com> (user-1)")
}

func TestOutputHelperBranches(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	require.ErrorContains(t, printJSON(&buf, make(chan int)), "encode json output")
	require.NoError(t, printRawJSON(&buf, []byte("not json")))
	assert.Equal(t, "not json\n", buf.String())

	buf.Reset()
	printRefreshSessions(&buf, nil)
	assert.Equal(t, "No refresh sessions found\n", buf.String())

	buf.Reset()
	now := time.Now()
	printRefreshSessions(&buf, []refreshSession{
		{ID: "session-revoked", ExpiresAt: now.Add(time.Hour), RevokedAt: &now},
		{ID: "session-expired", ExpiresAt: now.Add(-time.Hour)},
	})
	assert.Contains(t, buf.String(), "revoked")
	assert.Contains(t, buf.String(), "expired")

	buf.Reset()
	record := &tenant.Tenant{ID: "tenant-1", Name: "Alpha"}
	record.Settings.RegCode = "REG-1"
	printTenant(&buf, record)
	assert.Contains(t, buf.String(), "Registration code: REG-1")

	buf.Reset()
	printPluginRuntimeStatus(&buf, nil)
	assert.Equal(t, "No plugin runtime status\n", buf.String())

	buf.Reset()
	pid := 4242
	printPluginRuntimeStatus(&buf, &plugin.PluginRuntimeStatus{PluginName: "matter-notes", PID: &pid, BackoffUntil: &now, LastError: "exited"})
	assert.Contains(t, buf.String(), "matter-notes")
	assert.Contains(t, buf.String(), "4242")
	assert.Contains(t, buf.String(), "Backoff until:")
	assert.Contains(t, buf.String(), "Last error: exited")

	pluginID := uuid.New()
	assert.Equal(t, "-", formatRuntimePluginName(nil))
	assert.Equal(t, pluginID.String(), formatRuntimePluginName(&plugin.PluginRuntimeStatus{PluginID: pluginID}))
	assert.Equal(t, "-", formatRuntimePluginName(&plugin.PluginRuntimeStatus{}))
	assert.Equal(t, "short", tokenPreview("short"))
}
