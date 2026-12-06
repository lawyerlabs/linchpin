package plugin

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPluginLifecycleContract(t *testing.T) {
	ctx := context.Background()

	// Fake manifest YAML with a frontend slot
	manifestYAML := `name: lifecycle-plugin
display_name: Lifecycle Plugin
version: 1.0.0
description: Contract test plugin
permissions:
  - storage:read
frontend:
  components: dist/components.js
  slots:
    - name: assets
      component: AssetsWidget
      label: Assets
      kind: card
`

	// Install a fake git binary that writes the manifest on clone
	binDir := t.TempDir()
	gitPath := filepath.Join(binDir, "git")
	script := `#!/bin/sh
if [ "$1" = "clone" ]; then
  target="$5"
  mkdir -p "$target"
  cat > "$target/plugin.yaml" <<'YAML'
` + manifestYAML + `YAML
  echo MIT > "$target/LICENSE"
  exit 0
fi
exit 1
`
	require.NoError(t, os.WriteFile(gitPath, []byte(script), 0700))
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	repo := NewMockRepository()
	service := NewServiceWithRepository(repo, nil, t.TempDir())

	// Step 1: Install the plugin
	installed, err := service.InstallPlugin(ctx, "https://github.com/owner/lifecycle-plugin")
	require.NoError(t, err)
	require.NotNil(t, installed)
	assert.Equal(t, "lifecycle-plugin", installed.Name)
	assert.Equal(t, StateInstalled, installed.State)

	// Step 2: Enable the plugin with granted permissions
	err = service.EnablePlugin(ctx, installed.ID, []string{"storage:read"})
	require.NoError(t, err)

	// Verify state transition to enabled
	enabled, err := service.GetPlugin(ctx, installed.ID)
	require.NoError(t, err)
	assert.Equal(t, StateEnabled, enabled.State)
	assert.Contains(t, enabled.GrantedPermissions, "storage:read")

	// Step 3: Enable plugin for a tenant
	tenantID := uuid.New()
	err = service.EnableForTenant(ctx, tenantID, installed.ID, nil)
	require.NoError(t, err)

	// Step 4: GetActiveSlots returns the slot from the manifest
	slots, err := service.GetActiveSlots(ctx, tenantID)
	require.NoError(t, err)
	require.Len(t, slots, 1)
	assert.Equal(t, SlotAssets, slots[0].Name)
	assert.Equal(t, "AssetsWidget", slots[0].Component)

	// Step 5: Disable for tenant and verify slots become empty
	err = service.DisableForTenant(ctx, tenantID, installed.ID)
	require.NoError(t, err)

	slotsAfter, err := service.GetActiveSlots(ctx, tenantID)
	require.NoError(t, err)
	assert.Empty(t, slotsAfter)

	// Step 6: Disable plugin at instance level
	err = service.DisablePlugin(ctx, installed.ID)
	require.NoError(t, err)

	disabled, err := service.GetPlugin(ctx, installed.ID)
	require.NoError(t, err)
	assert.Equal(t, StateDisabled, disabled.State)
}
