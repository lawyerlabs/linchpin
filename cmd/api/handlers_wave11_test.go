package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lawyerlabs/linchpin/internal/plugin"
)

func TestWave11PluginInstallSuccess(t *testing.T) {
	h, _ := setupPluginTestHandlers(t)
	t.Setenv("DEMO_MODE", "true")

	req := httptest.NewRequest(http.MethodPost, "/admin/plugins/install", mustJSONReader(t, plugin.InstallPluginRequest{
		RepositoryURL: plugin.DemoInstallFixtureRepositoryURL,
	}))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	h.InstallPlugin(rec, req)

	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var installed plugin.Plugin
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&installed))
	assert.Equal(t, plugin.DemoInstallFixtureRepositoryURL, installed.RepositoryURL)
}

func TestWave11PluginRegistryAndRuntimeBranches(t *testing.T) {
	t.Run("sync registry maps success", func(t *testing.T) {
		h, _ := setupPluginTestHandlers(t)
		registryID := uuid.New()
		original := syncPluginRegistryWithService
		syncPluginRegistryWithService = func(context.Context, *plugin.Service, uuid.UUID) error {
			return nil
		}
		defer func() { syncPluginRegistryWithService = original }()

		req := withURLParams(httptest.NewRequest(http.MethodPost, "/admin/plugin-registries/"+registryID.String()+"/sync", nil), map[string]string{"id": registryID.String()})
		rec := httptest.NewRecorder()

		h.SyncPluginRegistry(rec, req)

		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Contains(t, rec.Body.String(), `"status":"synced"`)
	})

	t.Run("restart runtime maps unavailable", func(t *testing.T) {
		h, _ := setupPluginTestHandlers(t)
		pluginID := uuid.New()
		original := restartPluginRuntimeWithService
		restartPluginRuntimeWithService = func(context.Context, *plugin.Service, uuid.UUID) (*plugin.PluginRuntimeStatus, error) {
			return nil, plugin.ErrPluginRuntimeUnavailable
		}
		defer func() { restartPluginRuntimeWithService = original }()

		req := withURLParams(httptest.NewRequest(http.MethodPost, "/admin/plugins/"+pluginID.String()+"/runtime/restart", nil), map[string]string{"id": pluginID.String()})
		rec := httptest.NewRecorder()

		h.RestartPluginRuntime(rec, req)

		require.Equal(t, http.StatusBadGateway, rec.Code, rec.Body.String())
		assert.Contains(t, rec.Body.String(), plugin.ErrPluginRuntimeUnavailable.Error())
	})

	t.Run("restart runtime maps success", func(t *testing.T) {
		h, _ := setupPluginTestHandlers(t)
		pluginID := uuid.New()
		original := restartPluginRuntimeWithService
		restartPluginRuntimeWithService = func(context.Context, *plugin.Service, uuid.UUID) (*plugin.PluginRuntimeStatus, error) {
			return &plugin.PluginRuntimeStatus{PluginID: pluginID, State: plugin.RuntimeStateRunning}, nil
		}
		defer func() { restartPluginRuntimeWithService = original }()

		req := withURLParams(httptest.NewRequest(http.MethodPost, "/admin/plugins/"+pluginID.String()+"/runtime/restart", nil), map[string]string{"id": pluginID.String()})
		rec := httptest.NewRecorder()

		h.RestartPluginRuntime(rec, req)

		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Contains(t, rec.Body.String(), `"state":"running"`)
	})
}

func mustJSONReader(t *testing.T, value any) *strings.Reader {
	t.Helper()
	payload, err := json.Marshal(value)
	require.NoError(t, err)
	return strings.NewReader(string(payload))
}
