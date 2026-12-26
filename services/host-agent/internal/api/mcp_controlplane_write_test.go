// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/orchestrator"
	"github.com/bloud-os/bloud/services/host-agent/internal/eventbus"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/go-chi/chi/v5"
	mcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const mcpWriteBearer = "write-plane-bearer-DO-NOT-LEAK"

// mcpWriteSecretArg is a credential-shaped value that a tool call may carry.
// No activity event detail may contain it: the event names the tool and the
// target, never the argument values.
const mcpWriteSecretArg = "sk-secret-value-DO-NOT-LEAK"

// mcpWriteCatalogYAML is one loadable app definition, the metadata the
// refresh-catalog tool reads from a real apps directory.
const mcpWriteCatalogYAML = `name: test-app
displayName: Test App
description: A test application
category: testing
version: 1.0.0
dependencies: []
resources:
  minRam: 128
  minDisk: 1
  gpu: false
sso:
  enabled: false
  protocol: ""
  blueprint: ""
defaultConfig: {}
healthCheck:
  path: /health
  interval: 30
  timeout: 5
docs:
  homepage: https://example.com
  source: https://github.com/example/test-app
tags:
  - test
`

// mcpWriteServer is the wired write-plane test server: the handles a test
// asserts against, next to the endpoint itself.
type mcpWriteServer struct {
	ts       *httptest.Server
	bus      *eventbus.Bus
	orch     *recordingOrchestrator
	settings *fakeAISettings
	appStore *FakeAppStore
}

// newMCPWriteServer wires the /mcp endpoint the way buildRouterModules
// wires it, over fakes: the bearer in the secret store, two catalog apps,
// one installed app, a recording orchestrator, a real apps directory for
// the catalog refresh tool, and a settings store that starts without the
// write flag.
func newMCPWriteServer(t *testing.T) *mcpWriteServer {
	t.Helper()

	secrets := newFakeSecrets()
	require.NoError(t, secrets.SetAppSecret(mcpAppName, "httpToken", mcpWriteBearer))

	cat := NewFakeCatalogCache()
	cat.AddApp(&catalog.App{CatalogID: "immich", DisplayName: "Immich", Port: 2283})
	cat.AddApp(&catalog.App{CatalogID: "jellyfin", DisplayName: "Jellyfin", Port: 8096})
	cat.AddApp(&catalog.App{CatalogID: "hermes", DisplayName: "Hermes", AgentRuntime: true})

	appStore := NewFakeAppStore()
	appStore.AddApp(&store.InstalledApp{CatalogID: "immich", DisplayName: "Immich", Status: "running", Port: 2283})

	orch := &recordingOrchestrator{}
	appsMod := NewAppsModule(cat, appStore, orch, newTestSlogger())

	appsDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(appsDir, "test-app"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(appsDir, "test-app", "metadata.yaml"),
		[]byte(mcpWriteCatalogYAML), 0644))
	appsMod.SetAppsDir(appsDir)

	settings := &fakeAISettings{values: map[string]string{}}

	bus := eventbus.New()
	mods := &routerModules{apps: appsMod}
	deps := &routerDeps{
		catalogCache:  cat,
		appStore:      appStore,
		secrets:       secrets,
		eventsBus:     bus,
		settingsStore: settings,
	}
	mod := newMCPModule(deps, ServerConfig{}, mods)

	r := chi.NewRouter()
	NewMCPRouter(mod, r)
	ts := httptest.NewServer(r)
	t.Cleanup(ts.Close)
	return &mcpWriteServer{ts: ts, bus: bus, orch: orch, settings: settings, appStore: appStore}
}

// mcpWriteSession connects a real MCP client with the published bearer.
func mcpWriteSession(t *testing.T, ts *httptest.Server) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:   ts.URL + "/mcp",
		HTTPClient: bearerClient(mcpWriteBearer),
	}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// enableMCPWrites opens the write gate the way the settings API stores it.
func enableMCPWrites(t *testing.T, srv *mcpWriteServer) {
	t.Helper()
	require.NoError(t, srv.settings.Set(store.SettingMCPWriteEnabled, "true"))
}

// lastIntentOf returns the last submitted intent as the given type.
func lastIntentOf[T orchestrator.Intent](t *testing.T, srv *mcpWriteServer) T {
	t.Helper()
	require.NotEmpty(t, srv.orch.intents, "an intent was submitted")
	intent, ok := srv.orch.intents[len(srv.orch.intents)-1].(T)
	require.True(t, ok, "the last intent is a %T", srv.orch.intents[len(srv.orch.intents)-1])
	return intent
}

// The gate fails closed: with the flag absent or false, every write tool
// refuses, names the setting, and submits no intent. The app store keeps
// exactly the row it started with.
func TestMCPControlPlane_WriteGateClosed(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value string // "" keeps the row absent
	}{
		{"flag_absent", ""},
		{"flag_false", "false"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := newMCPWriteServer(t)
			if tc.value != "" {
				require.NoError(t, srv.settings.Set(store.SettingMCPWriteEnabled, tc.value))
			}
			session := mcpWriteSession(t, srv.ts)

			calls := []struct {
				tool string
				args map[string]any
			}{
				{"bloud_install_app", map[string]any{"app": "jellyfin"}},
				{"bloud_uninstall_app", map[string]any{"app": "immich", "confirm": "immich"}},
				{"bloud_rename_app", map[string]any{"app": "immich", "displayName": "New name"}},
				{"bloud_refresh_catalog", nil},
			}
			for _, c := range calls {
				result := callTool(t, session, c.tool, c.args)
				assert.True(t, result.IsError, c.tool)
				assert.Contains(t, toolErrorText(t, result), store.SettingMCPWriteEnabled, c.tool)
			}

			assert.Empty(t, srv.orch.intents, "a refused write submits no intent")
			installed, err := srv.appStore.GetAll()
			require.NoError(t, err)
			require.Len(t, installed, 1)
			assert.Equal(t, "running", string(installed[0].Status), "the store is untouched")
		})
	}
}

// With the flag true, each write tool calls the service and returns its
// result: the intent reference and the record the service reports.
func TestMCPControlPlane_WriteToolsWithFlagEnabled(t *testing.T) {
	srv := newMCPWriteServer(t)
	enableMCPWrites(t, srv)
	session := mcpWriteSession(t, srv.ts)

	// Install: the intent carries the app, the response carries the intent
	// reference and the synthesized installing record.
	result := callTool(t, session, "bloud_install_app", map[string]any{"app": "jellyfin"})
	require.False(t, result.IsError)
	var installDoc installAppDoc
	structured(t, result, &installDoc)
	install := lastIntentOf[orchestrator.InstallAppIntent](t, srv)
	assert.Equal(t, "jellyfin", install.AppName)
	assert.Equal(t, install.IntentID(), installDoc.IntentID)
	require.NotNil(t, installDoc.App)
	assert.Equal(t, "jellyfin", installDoc.App.CatalogID)
	assert.Equal(t, "installing", string(installDoc.App.Status))

	// Uninstall: clearData defaults to false.
	result = callTool(t, session, "bloud_uninstall_app", map[string]any{"app": "immich", "confirm": "immich"})
	require.False(t, result.IsError)
	var uninstallDoc uninstallAppDoc
	structured(t, result, &uninstallDoc)
	uninstall := lastIntentOf[orchestrator.UninstallAppIntent](t, srv)
	assert.Equal(t, "immich", uninstall.AppName)
	assert.False(t, uninstall.ClearData, "clearData defaults to false")
	assert.Equal(t, uninstall.IntentID(), uninstallDoc.IntentID)

	// Rename: the intent carries the new display name.
	result = callTool(t, session, "bloud_rename_app", map[string]any{"app": "immich", "displayName": "Family Photos"})
	require.False(t, result.IsError)
	var renameDoc renameAppDoc
	structured(t, result, &renameDoc)
	rename := lastIntentOf[orchestrator.RenameAppIntent](t, srv)
	assert.Equal(t, "immich", rename.AppName)
	assert.Equal(t, "Family Photos", rename.DisplayName)
	assert.Equal(t, rename.IntentID(), renameDoc.IntentID)
	assert.Equal(t, "Family Photos", renameDoc.DisplayName)

	// Refresh catalog: the tool reloads the catalog from the apps directory.
	result = callTool(t, session, "bloud_refresh_catalog", nil)
	require.False(t, result.IsError)
	var refreshDoc refreshCatalogDoc
	structured(t, result, &refreshDoc)
	assert.Equal(t, "catalog refreshed", refreshDoc.Status)
}

// Uninstall is the danger tier: a missing, empty, or wrong confirm refuses,
// and no uninstall intent is submitted.
func TestMCPControlPlane_UninstallConfirmation(t *testing.T) {
	srv := newMCPWriteServer(t)
	enableMCPWrites(t, srv)
	session := mcpWriteSession(t, srv.ts)

	cases := []struct {
		name string
		args map[string]any
	}{
		{"missing_confirm", map[string]any{"app": "immich"}},
		{"empty_confirm", map[string]any{"app": "immich", "confirm": ""}},
		{"wrong_case_confirm", map[string]any{"app": "immich", "confirm": "Immich"}},
		{"wrong_confirm", map[string]any{"app": "immich", "confirm": "jellyfin"}},
		{"padded_confirm", map[string]any{"app": "immich", "confirm": " immich"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			before := len(srv.orch.intents)
			result := callTool(t, session, "bloud_uninstall_app", c.args)
			assert.True(t, result.IsError)
			assert.Contains(t, toolErrorText(t, result), "immich", "the error names the target")
			assert.Len(t, srv.orch.intents, before, "a refused uninstall submits no intent")
		})
	}
}

// clearData true passes through to the service.
func TestMCPControlPlane_UninstallClearData(t *testing.T) {
	srv := newMCPWriteServer(t)
	enableMCPWrites(t, srv)
	session := mcpWriteSession(t, srv.ts)

	result := callTool(t, session, "bloud_uninstall_app", map[string]any{
		"app": "immich", "confirm": "immich", "clearData": true,
	})
	require.False(t, result.IsError)
	uninstall := lastIntentOf[orchestrator.UninstallAppIntent](t, srv)
	assert.True(t, uninstall.ClearData)
}

// An app the catalog does not know is a tool error on all three app tools,
// and no intent is submitted for it.
func TestMCPControlPlane_WriteUnknownApp(t *testing.T) {
	srv := newMCPWriteServer(t)
	enableMCPWrites(t, srv)
	session := mcpWriteSession(t, srv.ts)

	calls := []struct {
		tool string
		args map[string]any
	}{
		{"bloud_install_app", map[string]any{"app": "no-such-app"}},
		{"bloud_uninstall_app", map[string]any{"app": "no-such-app", "confirm": "no-such-app"}},
		{"bloud_rename_app", map[string]any{"app": "no-such-app", "displayName": "Whatever"}},
	}
	for _, c := range calls {
		result := callTool(t, session, c.tool, c.args)
		assert.True(t, result.IsError, c.tool)
		assert.Contains(t, toolErrorText(t, result), "no-such-app", c.tool)
	}
	assert.Empty(t, srv.orch.intents, "an unknown app submits no intent")
}

// Every write call publishes one activity event carrying the tool name and
// the target, and the detail never carries an argument value.
func TestMCPControlPlane_WriteActivityEvents(t *testing.T) {
	srv := newMCPWriteServer(t)
	enableMCPWrites(t, srv)
	ch, cancel := srv.bus.Subscribe()
	defer cancel()
	session := mcpWriteSession(t, srv.ts)

	calls := []struct {
		tool   string
		target string
		args   map[string]any
	}{
		{"bloud_install_app", "jellyfin", map[string]any{"app": "jellyfin"}},
		{"bloud_uninstall_app", "immich", map[string]any{"app": "immich", "confirm": "immich"}},
		{"bloud_rename_app", "immich", map[string]any{"app": "immich", "displayName": "Family Photos"}},
		{"bloud_refresh_catalog", "", nil},
	}
	for _, c := range calls {
		result := callTool(t, session, c.tool, c.args)
		require.False(t, result.IsError, c.tool)
		select {
		case evt := <-ch:
			assert.Equal(t, eventbus.TypeActivity, evt.Type, c.tool)
			require.NotNil(t, evt.Activity, c.tool)
			assert.Equal(t, "mcp_tool", evt.Activity.Event, c.tool)
			assert.Equal(t, c.tool+" "+c.target, evt.Activity.Detail, c.tool)
			assert.NotContains(t, evt.Activity.Detail, "Family Photos", c.tool)
		case <-time.After(5 * time.Second):
			t.Fatalf("no activity event published for %s", c.tool)
		}
	}
}

// A refused call is audited too: the activity event names the tool and the
// target, and a credential-shaped argument value is not in the detail.
func TestMCPControlPlane_WriteEventDetailCarriesNoArgumentValues(t *testing.T) {
	srv := newMCPWriteServer(t)
	enableMCPWrites(t, srv)
	ch, cancel := srv.bus.Subscribe()
	defer cancel()
	session := mcpWriteSession(t, srv.ts)

	result := callTool(t, session, "bloud_uninstall_app", map[string]any{
		"app": "immich", "confirm": mcpWriteSecretArg,
	})
	require.True(t, result.IsError)
	assert.NotContains(t, toolErrorText(t, result), mcpWriteSecretArg,
		"the refusal does not echo the argument value")

	select {
	case evt := <-ch:
		assert.Equal(t, eventbus.TypeActivity, evt.Type)
		require.NotNil(t, evt.Activity)
		assert.Equal(t, "mcp_tool", evt.Activity.Event)
		assert.Equal(t, "bloud_uninstall_app immich", evt.Activity.Detail)
		assert.NotContains(t, evt.Activity.Detail, mcpWriteSecretArg)
	case <-time.After(5 * time.Second):
		t.Fatal("no activity event published for the refused call")
	}
}

// A derived app refuses install and uninstall through the MCP tools with the
// same message the HTTP API returns, and submits no intent.
func TestMCPControlPlane_DerivedAppRefused(t *testing.T) {
	srv := newMCPWriteServer(t)
	enableMCPWrites(t, srv)
	session := mcpWriteSession(t, srv.ts)

	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"bloud_install_app", map[string]any{"app": "hermes"}},
		{"bloud_uninstall_app", map[string]any{"app": "hermes", "confirm": "hermes"}},
	} {
		result := callTool(t, session, c.tool, c.args)
		assert.True(t, result.IsError, c.tool)
		text := toolErrorText(t, result)
		assert.Contains(t, text, "inference", c.tool)
		assert.Contains(t, text, "hermes", c.tool)
	}
	assert.Empty(t, srv.orch.intents, "a refused derived app submits no intent")
}
