package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCLIJSONInputParserBranches(t *testing.T) {
	settings, err := parseTenantSettingsInput("", "")
	require.NoError(t, err)
	assert.Nil(t, settings)

	settings, err = parseTenantSettingsInput(`{"country_code":"EE","timezone":"America/Toronto"}`, "")
	require.NoError(t, err)
	require.NotNil(t, settings)
	assert.Equal(t, "EE", settings.CountryCode)

	settingsPath := filepath.Join(t.TempDir(), "tenant-settings.json")
	require.NoError(t, os.WriteFile(settingsPath, []byte(`{"country_code":"US","timezone":"UTC"}`), 0o600))
	settings, err = parseTenantSettingsInput("", settingsPath)
	require.NoError(t, err)
	require.NotNil(t, settings)
	assert.Equal(t, "UTC", settings.Timezone)

	_, err = parseTenantSettingsInput(`{"country_code":"EE"}`, settingsPath)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "use either settings-json or settings-file")

	_, err = parseTenantSettingsInput("", filepath.Join(t.TempDir(), "missing.json"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "read settings file")

	_, err = parseTenantSettingsInput("{bad json", "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "parse tenant settings JSON")

	raw, err := parseRawJSONInput("", "", "")
	require.NoError(t, err)
	assert.Nil(t, raw)

	raw, err = parseRawJSONInput("", "", `{"enabled":true}`)
	require.NoError(t, err)
	assert.JSONEq(t, `{"enabled":true}`, string(raw))

	raw, err = parseRawJSONInput(`{"threshold":5}`, "", "")
	require.NoError(t, err)
	assert.JSONEq(t, `{"threshold":5}`, string(raw))

	rawPath := filepath.Join(t.TempDir(), "settings.json")
	require.NoError(t, os.WriteFile(rawPath, []byte(`{"mode":"strict"}`), 0o600))
	raw, err = parseRawJSONInput("", rawPath, "")
	require.NoError(t, err)
	assert.JSONEq(t, `{"mode":"strict"}`, string(raw))

	_, err = parseRawJSONInput(`{"mode":"inline"}`, rawPath, "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "use either settings-json or settings-file")

	_, err = parseRawJSONInput("", filepath.Join(t.TempDir(), "missing.json"), "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "read settings file")

	_, err = parseRawJSONInput("{bad json", "", "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "parse JSON")
}
