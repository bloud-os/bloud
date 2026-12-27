// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/endpoints"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/bloud-os/bloud/services/host-agent/internal/testdb"
)

func derivedApp(id string, runtime bool, targets ...string) *catalog.App {
	return &catalog.App{
		CatalogID:     id,
		DisplayName:   id,
		Version:       "1",
		AgentRuntime:  runtime,
		AgentToolsFor: targets,
	}
}

func TestDesiredDerivedApps_Combinations(t *testing.T) {
	apps := []*catalog.App{
		derivedApp("hermes", true),
		derivedApp("immich-mcp", false, "immich"),
		derivedApp("arr-mcp", false, "sonarr", "jellyfin"),
		{CatalogID: "immich", DisplayName: "Immich"},
	}

	assert.Empty(t, desiredDerivedApps(apps, map[string]bool{"immich": true}, false),
		"with inference unset, no app is derived")

	assert.Equal(t, []string{"hermes"},
		desiredDerivedApps(apps, map[string]bool{}, true),
		"with inference set and no target installed, only the runtime is derived")

	assert.Equal(t, []string{"hermes", "immich-mcp"},
		desiredDerivedApps(apps, map[string]bool{"immich": true}, true))

	assert.Equal(t, []string{"arr-mcp", "hermes"},
		desiredDerivedApps(apps, map[string]bool{"jellyfin": true}, true))

	assert.Equal(t, []string{"arr-mcp", "hermes", "immich-mcp"},
		desiredDerivedApps(apps, map[string]bool{"immich": true, "sonarr": true}, true))
}

// derivedHarness wires the converge harness with the real endpoint stores so
// the inference condition and the binding read the same rows.
func derivedHarness(t *testing.T) *convergeHarness {
	t.Helper()
	h := newConvergeHarness(t)
	db := testdb.SetupTestDB(t)
	h.orch.settings = newFakeSettings()
	h.orch.externalApps = store.NewExternalAppStore(db)
	h.orch.ai = endpoints.New(h.orch.settings, h.orch.externalApps, newFakeSecrets())
	h.orch.dataDir = t.TempDir()
	h.catalogCache.AddApp(&catalog.App{CatalogID: "hermes", DisplayName: "Hermes", Version: "1", AgentRuntime: true})
	h.catalogCache.AddApp(&catalog.App{
		CatalogID: "hermes-webui", DisplayName: "Hermes Web UI", Version: "1",
		Integrations: map[string]catalog.Integration{
			"agentApi": {
				Required:   true,
				Compatible: []catalog.CompatibleApp{{App: "hermes", Default: true}},
			},
		},
	})
	h.catalogCache.AddApp(&catalog.App{
		CatalogID: "immich-mcp", DisplayName: "Immich MCP", Version: "1",
		AgentToolsFor: []string{"immich"},
	})
	h.catalogCache.AddApp(&catalog.App{CatalogID: "immich", DisplayName: "Immich", Version: "1"})
	return h
}

func configureInference(t *testing.T, orch *Orchestrator, model string) {
	t.Helper()
	require.NoError(t, orch.ai.Save(endpoints.Endpoint{
		ID: "ep", Name: "Primary", BaseURL: "https://inference.example.com/v1",
	}))
	require.NoError(t, orch.ai.SetSelection(endpoints.ContractInference,
		endpoints.Selection{EndpointID: "ep", Model: model}))
}

func TestInferenceConditionMatchesTheInferenceBinding(t *testing.T) {
	h := derivedHarness(t)
	appStore := NewFakeAppStore()
	install(t, appStore, "hermes", nil)
	consumer := inferenceConsumer("hermes", instanceSrc)
	consumer.AgentRuntime = true
	orch, _ := bindingsOrchestrator(t, appStore, consumer)
	orch.settings = h.orch.settings
	orch.externalApps = h.orch.externalApps
	orch.ai = h.orch.ai

	assert.False(t, orch.inferenceConfigured())
	assert.Empty(t, orch.buildIntegrations("hermes", consumer).Inference)

	configureInference(t, orch, "")
	assert.False(t, orch.inferenceConfigured(), "a selection with no model source is not configured")
	assert.Empty(t, orch.buildIntegrations("hermes", consumer).Inference)

	require.NoError(t, orch.ai.SetSelection(endpoints.ContractInference,
		endpoints.Selection{EndpointID: "ep", Model: "gpt-4o"}))
	assert.True(t, orch.inferenceConfigured())
	assert.NotEmpty(t, orch.buildIntegrations("hermes", consumer).Inference)

	require.NoError(t, orch.ai.Remove("ep"))
	assert.False(t, orch.inferenceConfigured())
	assert.Empty(t, orch.buildIntegrations("hermes", consumer).Inference)
}

func TestConvergeDerived_InstallsDesiredAppsAndAdoptsManualInstall(t *testing.T) {
	h := derivedHarness(t)
	configureInference(t, h.orch, "gpt-4o")
	// A target app is installed by hand, and a wrapper was installed by hand
	// before inference was configured.
	h.appStore.AddApp(&store.InstalledApp{CatalogID: "immich", DisplayName: "Immich", Status: "running"})
	h.appStore.AddApp(&store.InstalledApp{CatalogID: "immich-mcp", DisplayName: "Immich MCP", Status: "running"})

	h.orch.converge(context.Background(), []Intent{NewReconcileIntent()})

	adopted, err := h.appStore.GetByCatalogID("immich-mcp")
	require.NoError(t, err)
	require.NotNil(t, adopted)
	assert.True(t, adopted.Derived, "an existing manual install becomes derived on the first pass")

	queued := h.orch.queue.Drain()
	require.Len(t, queued, 1, "Hermes is missing and should be requested")
	installIntent, ok := queued[0].(InstallAppIntent)
	require.True(t, ok)
	assert.Equal(t, "hermes", installIntent.AppName)
	assert.True(t, installIntent.Derived)

	h.orch.converge(context.Background(), queued)
	row, err := h.appStore.GetByCatalogID("hermes")
	require.NoError(t, err)
	require.NotNil(t, row)
	assert.True(t, row.Derived, "the recorded row carries the derived flag")
}

func TestConvergeDerived_ManualInstallStaysWhenInferenceIsUnset(t *testing.T) {
	h := derivedHarness(t)
	h.appStore.AddApp(&store.InstalledApp{CatalogID: "hermes", DisplayName: "Hermes", Status: "running"})
	h.appStore.AddApp(&store.InstalledApp{CatalogID: "immich-mcp", DisplayName: "Immich MCP", Status: "running"})
	h.appStore.AddApp(&store.InstalledApp{CatalogID: "immich", DisplayName: "Immich", Status: "running"})

	h.orch.converge(context.Background(), []Intent{NewReconcileIntent()})

	assert.Empty(t, h.orch.queue.Drain(), "a manual install with inference unset queues no uninstall")
	for _, id := range []string{"hermes", "immich-mcp"} {
		row, err := h.appStore.GetByCatalogID(id)
		require.NoError(t, err)
		require.NotNil(t, row, id+" stays installed")
		assert.False(t, row.Derived, id+" keeps Derived=false")
		assert.NotEqual(t, store.AppStatusUninstalling, row.Status)
	}
}

func TestConvergeDerived_ClearingInferenceAfterAdoptionUninstalls(t *testing.T) {
	h := derivedHarness(t)
	configureInference(t, h.orch, "gpt-4o")
	h.appStore.AddApp(&store.InstalledApp{CatalogID: "hermes", DisplayName: "Hermes", Status: "running"})
	h.appStore.AddApp(&store.InstalledApp{CatalogID: "immich", DisplayName: "Immich", Status: "running"})
	h.appStore.AddApp(&store.InstalledApp{CatalogID: "immich-mcp", DisplayName: "Immich MCP", Status: "running"})

	h.orch.converge(context.Background(), []Intent{NewReconcileIntent()})
	assert.Empty(t, h.orch.queue.Drain())

	require.NoError(t, h.orch.ai.Remove("ep"))
	h.orch.converge(context.Background(), []Intent{NewReconcileIntent()})
	queued := h.orch.queue.Drain()
	require.Len(t, queued, 2)
	byApp := map[string]UninstallAppIntent{}
	for _, intent := range queued {
		uninstall, ok := intent.(UninstallAppIntent)
		require.True(t, ok)
		assert.False(t, uninstall.ClearData)
		byApp[uninstall.AppName] = uninstall
	}
	assert.Contains(t, byApp, "hermes")
	assert.Contains(t, byApp, "immich-mcp")
}

func TestConvergeDerived_ClearingInferenceUninstallsWithKeepData(t *testing.T) {
	h := derivedHarness(t)
	configureInference(t, h.orch, "gpt-4o")
	h.appStore.AddApp(&store.InstalledApp{CatalogID: "hermes", DisplayName: "Hermes", Status: "running", Derived: true})
	h.appStore.AddApp(&store.InstalledApp{CatalogID: "immich-mcp", DisplayName: "Immich MCP", Status: "running", Derived: true})
	// immich is not installed, so immich-mcp is already not desired; its data
	// directory must survive the keep-data removal.
	dataDir := filepath.Join(h.orch.dataDir, "apps", "immich-mcp", "data")
	require.NoError(t, os.MkdirAll(dataDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dataDir, "state"), []byte("keep"), 0o644))

	require.NoError(t, h.orch.ai.Remove("ep"))
	h.orch.converge(context.Background(), []Intent{NewReconcileIntent()})

	queued := h.orch.queue.Drain()
	require.Len(t, queued, 2)
	byApp := map[string]UninstallAppIntent{}
	for _, intent := range queued {
		uninstall, ok := intent.(UninstallAppIntent)
		require.True(t, ok, "expected an uninstall intent, got %T", intent)
		byApp[uninstall.AppName] = uninstall
	}
	assert.Contains(t, byApp, "hermes")
	assert.Contains(t, byApp, "immich-mcp")
	assert.False(t, byApp["hermes"].ClearData)
	assert.False(t, byApp["immich-mcp"].ClearData)

	h.orch.converge(context.Background(), queued)
	for _, id := range []string{"hermes", "immich-mcp"} {
		row, err := h.appStore.GetByCatalogID(id)
		require.NoError(t, err)
		assert.Nil(t, row, id+" should be removed")
	}
	_, err := os.Stat(dataDir)
	assert.NoError(t, err, "keep-data removal leaves the app data directory on disk")
}

func TestConvergeDerived_KeepsRuntimeRequiredByAnInstalledApp(t *testing.T) {
	h := derivedHarness(t)
	// An installed Hermes Web UI requires Hermes' agentApi, so the derived pass
	// must not remove Hermes while inference is unset or after it is cleared.
	h.appStore.AddApp(&store.InstalledApp{CatalogID: "hermes", DisplayName: "Hermes", Status: "running"})
	h.appStore.AddApp(&store.InstalledApp{CatalogID: "hermes-webui", DisplayName: "Hermes Web UI", Status: "running"})

	h.orch.converge(context.Background(), []Intent{NewReconcileIntent()})
	assert.Empty(t, h.orch.queue.Drain(), "an installed dependent keeps Hermes installed")
	row, err := h.appStore.GetByCatalogID("hermes")
	require.NoError(t, err)
	require.NotNil(t, row)
	assert.NotEqual(t, store.AppStatusUninstalling, row.Status)

	configureInference(t, h.orch, "gpt-4o")
	h.orch.converge(context.Background(), []Intent{NewReconcileIntent()})
	assert.Empty(t, h.orch.queue.Drain())
	require.NoError(t, h.orch.ai.Remove("ep"))
	h.orch.converge(context.Background(), []Intent{NewReconcileIntent()})
	assert.Empty(t, h.orch.queue.Drain(),
		"clearing inference must not remove Hermes while its dependent is installed")

	// Removing the dependent releases Hermes on the next pass.
	require.NoError(t, h.appStore.Uninstall("hermes-webui"))
	h.orch.converge(context.Background(), []Intent{NewReconcileIntent()})
	queued := h.orch.queue.Drain()
	require.Len(t, queued, 1)
	uninstall, ok := queued[0].(UninstallAppIntent)
	require.True(t, ok)
	assert.Equal(t, "hermes", uninstall.AppName)
	assert.False(t, uninstall.ClearData)
}
