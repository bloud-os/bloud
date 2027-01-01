// SPDX-License-Identifier: AGPL-3.0-only

package catalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeRelationApp(t *testing.T, root, name, body string) {
	t.Helper()
	dir := filepath.Join(root, name)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	meta := "name: " + name + "\ndisplayName: " + name + "\ndescription: relation test app\ncategory: media\nport: 8080\n" + body
	require.NoError(t, os.WriteFile(filepath.Join(dir, "metadata.yaml"), []byte(meta), 0o644))
}

func TestLoadAll_ResolvesIntegrationRelations(t *testing.T) {
	root := t.TempDir()
	writeRelationApp(t, root, "jellyfin", `provides:
  mediaServer:
    secrets: [adminPassword]
    values:
      adminUsername: admin
`)
	writeRelationApp(t, root, "seerr", `integrations:
  mediaServer:
    required: false
    compatible:
      - app: jellyfin
  proxy:
    required: true
    compatible:
      - app: traefik
        default: true
  sso:
    required: false
    compatible:
      - app: authentik
`)
	writeRelationApp(t, root, "solo", "")
	writeRelationApp(t, root, "ghost", `integrations:
  mediaServer:
    required: false
    compatible:
      - app: jellyfin
      - app: not-in-catalog
      - source: setting
  caldav:
    required: false
    compatible:
      - app: authentik
  pvr:
    required: false
    compatible:
      - app: traefik
`)
	writeRelationApp(t, root, "traefik", "isSystem: true\n")
	writeRelationApp(t, root, "authentik", "isSystem: true\n")

	apps, err := NewLoader(root).LoadAll()
	require.NoError(t, err)

	assert.Equal(t, []string{"ghost", "seerr"}, apps["jellyfin"].UsedBy)
	assert.Empty(t, apps["jellyfin"].WorksWith)

	assert.Empty(t, apps["seerr"].UsedBy)
	assert.Equal(t, []string{"jellyfin"}, apps["seerr"].WorksWith)

	assert.NotNil(t, apps["solo"].UsedBy)
	assert.NotNil(t, apps["solo"].WorksWith)
	assert.Empty(t, apps["solo"].UsedBy)
	assert.Empty(t, apps["solo"].WorksWith)

	assert.Equal(t, []string{"jellyfin"}, apps["ghost"].WorksWith)
	assert.NotContains(t, apps["ghost"].WorksWith, "not-in-catalog")
	assert.NotContains(t, apps["ghost"].WorksWith, "")
	assert.NotContains(t, apps["ghost"].WorksWith, "traefik")
	assert.NotContains(t, apps["ghost"].WorksWith, "authentik")

	for _, app := range apps {
		assert.NotContains(t, app.UsedBy, "traefik")
		assert.NotContains(t, app.UsedBy, "authentik")
		assert.NotContains(t, app.WorksWith, "traefik")
		assert.NotContains(t, app.WorksWith, "authentik")
	}
}

func TestCatalogPayload_RelationListsAreAlwaysPresent(t *testing.T) {
	root := t.TempDir()
	writeRelationApp(t, root, "jellyfin", `provides:
  mediaServer:
    secrets: [adminPassword]
    values:
      adminUsername: admin
`)
	writeRelationApp(t, root, "seerr", `integrations:
  mediaServer:
    required: false
    compatible:
      - app: jellyfin
`)
	writeRelationApp(t, root, "solo", "")

	cache := NewMemoryCache()
	require.NoError(t, cache.Refresh(NewLoader(root)))
	data, err := cache.GetAllAsJSON()
	require.NoError(t, err)

	var payload struct {
		Apps []map[string]any `json:"apps"`
	}
	require.NoError(t, json.Unmarshal(data, &payload))
	require.Len(t, payload.Apps, 3)

	byID := map[string]map[string]any{}
	for _, app := range payload.Apps {
		byID[app["catalogId"].(string)] = app
	}
	assert.Equal(t, []any{"jellyfin"}, byID["seerr"]["worksWith"])
	assert.Equal(t, []any{"seerr"}, byID["jellyfin"]["usedBy"])
	for _, app := range []map[string]any{byID["solo"], byID["jellyfin"]} {
		_, hasUsedBy := app["usedBy"]
		_, hasWorksWith := app["worksWith"]
		assert.True(t, hasUsedBy, "usedBy must be present even when empty")
		assert.True(t, hasWorksWith, "worksWith must be present even when empty")
		assert.NotNil(t, app["usedBy"])
		assert.NotNil(t, app["worksWith"])
	}
}

func TestLoadAll_HidesMCPWrapperBehindServedApps(t *testing.T) {
	root := t.TempDir()
	writeRelationApp(t, root, "homeassistant", "")
	writeRelationApp(t, root, "radarr", "")
	writeRelationApp(t, root, "ha-mcp", `agentToolsFor: [homeassistant]
integrations:
  appApi:
    required: true
    compatible:
      - app: homeassistant
        default: true
`)
	writeRelationApp(t, root, "arr-mcp", `agentToolsFor: [radarr, homeassistant]
integrations:
  appApi:
    required: true
    compatible:
      - app: homeassistant
        default: true
  pvr:
    required: true
    compatible:
      - app: radarr
        default: true
`)
	writeRelationApp(t, root, "hermes", `integrations:
  mcp:
    required: false
    compatible:
      - app: ha-mcp
      - app: arr-mcp
`)

	apps, err := NewLoader(root).LoadAll()
	require.NoError(t, err)

	assert.Equal(t, []string{"hermes"}, apps["homeassistant"].UsedBy)
	assert.Equal(t, []string{"hermes"}, apps["radarr"].UsedBy)
	assert.Equal(t, []string{"homeassistant", "radarr"}, apps["hermes"].WorksWith)

	for _, wrapper := range []string{"ha-mcp", "arr-mcp"} {
		assert.Empty(t, apps[wrapper].UsedBy)
		assert.Empty(t, apps[wrapper].WorksWith)
	}
	for _, app := range apps {
		assert.NotContains(t, app.UsedBy, "ha-mcp")
		assert.NotContains(t, app.UsedBy, "arr-mcp")
		assert.NotContains(t, app.WorksWith, "ha-mcp")
		assert.NotContains(t, app.WorksWith, "arr-mcp")
	}
}
