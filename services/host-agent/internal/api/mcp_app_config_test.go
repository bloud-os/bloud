// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"net/http/httptest"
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

const mcpAppConfigBearer = "app-config-bearer-DO-NOT-LEAK"

// mcpAppConfigServer is the wired test server for the per-app config tools:
// the handles a test asserts against, next to the endpoint itself.
type mcpAppConfigServer struct {
	ts       *httptest.Server
	bus      *eventbus.Bus
	orch     *recordingOrchestrator
	settings *fakeAISettings
	apps     *FakeAppStore
}

// newMCPAppConfigServer wires the /mcp endpoint over fakes: the bearer in
// the secret store, catalog apps with a declared config block, without one,
// and uninstalled, the notes and bare apps installed, a recording
// orchestrator, and a settings store that starts without the write flag.
func newMCPAppConfigServer(t *testing.T) *mcpAppConfigServer {
	t.Helper()

	secrets := newFakeSecrets()
	require.NoError(t, secrets.SetAppSecret(mcpAppName, "httpToken", mcpAppConfigBearer))

	cat := NewFakeCatalogCache()
	cat.AddApp(&catalog.App{
		CatalogID:   "notes",
		DisplayName: "Notes",
		Port:        8080,
		Config: map[string]catalog.ConfigField{
			"enabled": {Type: "bool", Default: false},
			"title":   {Type: "string", Default: "Notes"},
			"limit":   {Type: "int", Default: 5},
			"level":   {Type: "string", Enum: []string{"low", "high"}, Default: "low"},
		},
	})
	cat.AddApp(&catalog.App{
		CatalogID:   "plain",
		DisplayName: "Plain",
		Port:        9090,
	})
	cat.AddApp(&catalog.App{
		CatalogID:   "bare",
		DisplayName: "Bare",
		Port:        9091,
	})
	appStore := NewFakeAppStore()
	require.NoError(t, appStore.Install("notes", "Notes", "1.0", nil, nil))
	require.NoError(t, appStore.Install("bare", "Bare", "1.0", nil, nil))

	orch := &recordingOrchestrator{}
	settings := &fakeAISettings{values: map[string]string{}}
	bus := eventbus.New()
	logger := newTestSlogger()

	settingsMod := &settingsModule{
		prefsStore:      NewFakePreferencesStore(),
		authentikClient: NewFakeSettingsAuthentikClient(),
		orch:            orch,
		settingsStore:   settings,
		logger:          logger,
	}
	mods := &routerModules{
		apps:     NewAppsModule(cat, appStore, orch, logger),
		settings: settingsMod,
		external: &externalAppsModule{orch: orch, catalog: cat, logger: logger},
	}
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
	return &mcpAppConfigServer{ts: ts, bus: bus, orch: orch, settings: settings, apps: appStore}
}

// mcpAppConfigSession connects a real MCP client with the published bearer.
func mcpAppConfigSession(t *testing.T, ts *httptest.Server) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:   ts.URL + "/mcp",
		HTTPClient: bearerClient(mcpAppConfigBearer),
	}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// enableMCPAppConfigWrites opens the write gate the way the settings API
// stores it.
func enableMCPAppConfigWrites(t *testing.T, srv *mcpAppConfigServer) {
	t.Helper()
	require.NoError(t, srv.settings.Set(store.SettingMCPWriteEnabled, "true"))
}

// The schema tool returns the declared config fields, and an empty schema for
// an app that declares none. An unknown app is a tool error.
func TestMCPAppConfig_Schema(t *testing.T) {
	srv := newMCPAppConfigServer(t)
	session := mcpAppConfigSession(t, srv.ts)

	result := callTool(t, session, "bloud_get_app_config_schema",
		map[string]any{"app": "notes"})
	require.False(t, result.IsError)
	var doc appConfigSchemaDoc
	structured(t, result, &doc)
	assert.Equal(t, "notes", doc.App)
	require.Len(t, doc.Schema, 4)
	assert.Equal(t, "bool", doc.Schema["enabled"].Type)
	assert.Equal(t, "string", doc.Schema["title"].Type)
	assert.Equal(t, "int", doc.Schema["limit"].Type)
	assert.Equal(t, []string{"low", "high"}, doc.Schema["level"].Enum)

	// An app with no config block answers with an empty schema, not an error.
	result = callTool(t, session, "bloud_get_app_config_schema",
		map[string]any{"app": "plain"})
	require.False(t, result.IsError)
	var plainDoc appConfigSchemaDoc
	structured(t, result, &plainDoc)
	assert.Equal(t, "plain", plainDoc.App)
	assert.Empty(t, plainDoc.Schema)

	// An unknown catalog app is a tool error.
	result = callTool(t, session, "bloud_get_app_config_schema",
		map[string]any{"app": "ghost"})
	assert.True(t, result.IsError)
}

// The get tool returns the declared defaults, and the stored override when a
// value is stored. An uninstalled or unknown app is a tool error.
func TestMCPAppConfig_GetValues(t *testing.T) {
	srv := newMCPAppConfigServer(t)
	session := mcpAppConfigSession(t, srv.ts)

	// Defaults: every declared key carries its default.
	result := callTool(t, session, "bloud_get_app_config",
		map[string]any{"app": "notes"})
	require.False(t, result.IsError)
	var doc appConfigValuesDoc
	structured(t, result, &doc)
	assert.Equal(t, "notes", doc.App)
	assert.Equal(t, false, doc.Values["enabled"])
	assert.Equal(t, "Notes", doc.Values["title"])
	assert.EqualValues(t, 5, doc.Values["limit"])
	assert.Equal(t, "low", doc.Values["level"])

	// A stored override replaces the default for its key only.
	require.NoError(t, srv.apps.SetAppConfig("notes", map[string]any{"title": "My Notes"}))
	result = callTool(t, session, "bloud_get_app_config",
		map[string]any{"app": "notes"})
	require.False(t, result.IsError)
	var overridden appConfigValuesDoc
	structured(t, result, &overridden)
	assert.Equal(t, "My Notes", overridden.Values["title"])
	assert.Equal(t, "low", overridden.Values["level"], "the untouched keys keep their defaults")

	// An app in the catalog that is not installed is a tool error.
	result = callTool(t, session, "bloud_get_app_config",
		map[string]any{"app": "plain"})
	assert.True(t, result.IsError)

	// An unknown app is a tool error.
	result = callTool(t, session, "bloud_get_app_config",
		map[string]any{"app": "ghost"})
	assert.True(t, result.IsError)
}

// The write gate fails closed: with the flag off the set tool refuses, names
// the setting, and stores nothing.
func TestMCPAppConfig_SetGateClosed(t *testing.T) {
	srv := newMCPAppConfigServer(t)
	session := mcpAppConfigSession(t, srv.ts)

	result := callTool(t, session, "bloud_set_app_config",
		map[string]any{"app": "notes", "key": "title", "value": "My Notes"})
	assert.True(t, result.IsError)
	assert.Contains(t, toolErrorText(t, result), store.SettingMCPWriteEnabled)

	stored, err := srv.apps.GetAppConfig("notes")
	require.NoError(t, err)
	assert.Empty(t, stored, "a refused write stores nothing")
	assert.Empty(t, srv.orch.intents, "a refused write submits no intent")
}

// A valid bool, string, and int value each store through AppStore.SetAppConfig,
// submit a reconcile intent, and answer with the new effective values.
func TestMCPAppConfig_SetValidValues(t *testing.T) {
	srv := newMCPAppConfigServer(t)
	enableMCPAppConfigWrites(t, srv)
	session := mcpAppConfigSession(t, srv.ts)

	cases := []struct {
		key    string
		value  any
		stored any
	}{
		{"enabled", true, true},
		{"title", "My Notes", "My Notes"},
		{"limit", 42, 42},
	}
	for _, c := range cases {
		before := len(srv.orch.intents)
		result := callTool(t, session, "bloud_set_app_config",
			map[string]any{"app": "notes", "key": c.key, "value": c.value})
		require.False(t, result.IsError, c.key)
		var doc appConfigValuesDoc
		structured(t, result, &doc)
		assert.EqualValues(t, c.value, doc.Values[c.key], c.key)

		stored, err := srv.apps.GetAppConfig("notes")
		require.NoError(t, err)
		assert.Equal(t, c.stored, stored[c.key], c.key)

		assert.Len(t, srv.orch.intents, before+1, c.key)
		lastAppConfigIntent[orchestrator.ReconcileIntent](t, srv)
	}
}

// A wrong type, an unknown key, and an enum mismatch are each refused without
// a write and without an intent.
func TestMCPAppConfig_SetInvalidValues(t *testing.T) {
	srv := newMCPAppConfigServer(t)
	enableMCPAppConfigWrites(t, srv)
	session := mcpAppConfigSession(t, srv.ts)

	cases := []struct {
		name string
		args map[string]any
	}{
		{"wrong_type_bool", map[string]any{"app": "notes", "key": "enabled", "value": "yes"}},
		{"wrong_type_string", map[string]any{"app": "notes", "key": "title", "value": 7}},
		{"wrong_type_int", map[string]any{"app": "notes", "key": "limit", "value": "many"}},
		{"fractional_int", map[string]any{"app": "notes", "key": "limit", "value": 3.5}},
		{"unknown_key", map[string]any{"app": "notes", "key": "nope", "value": true}},
		{"enum_mismatch", map[string]any{"app": "notes", "key": "level", "value": "medium"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			before := len(srv.orch.intents)
			result := callTool(t, session, "bloud_set_app_config", c.args)
			assert.True(t, result.IsError, c.name)
			stored, err := srv.apps.GetAppConfig("notes")
			require.NoError(t, err)
			assert.Empty(t, stored, "a refused write stores nothing")
			assert.Len(t, srv.orch.intents, before, "a refused write submits no intent")
		})
	}
}

// A write to a Bloud-managed property is refused with an error that names the
// property and says where Bloud manages it. An unknown non-managed key lists
// the declared keys.
func TestMCPAppConfig_SetManagedProperty(t *testing.T) {
	srv := newMCPAppConfigServer(t)
	enableMCPAppConfigWrites(t, srv)
	session := mcpAppConfigSession(t, srv.ts)

	for _, key := range []string{"port", "public_url", "image", "volumes"} {
		result := callTool(t, session, "bloud_set_app_config",
			map[string]any{"app": "notes", "key": key, "value": "x"})
		assert.True(t, result.IsError, key)
		text := toolErrorText(t, result)
		assert.Contains(t, text, key, "the error names the property")
		assert.Contains(t, text, "Bloud manages it", key)
	}

	// An unknown key that is not a managed property lists the declared keys.
	result := callTool(t, session, "bloud_set_app_config",
		map[string]any{"app": "notes", "key": "nope", "value": "x"})
	assert.True(t, result.IsError)
	text := toolErrorText(t, result)
	assert.Contains(t, text, "enabled")
	assert.Contains(t, text, "title")
	assert.Contains(t, text, "limit")
	assert.Contains(t, text, "level")

	// An app that declares no config says so.
	result = callTool(t, session, "bloud_set_app_config",
		map[string]any{"app": "bare", "key": "nope", "value": "x"})
	assert.True(t, result.IsError)
	assert.Contains(t, toolErrorText(t, result), "declares no config")
}

// A set on an uninstalled or unknown app is a tool error and stores nothing.
func TestMCPAppConfig_SetUnknownOrUninstalledApp(t *testing.T) {
	srv := newMCPAppConfigServer(t)
	enableMCPAppConfigWrites(t, srv)
	session := mcpAppConfigSession(t, srv.ts)

	result := callTool(t, session, "bloud_set_app_config",
		map[string]any{"app": "plain", "key": "title", "value": "x"})
	assert.True(t, result.IsError)
	assert.Contains(t, toolErrorText(t, result), "not installed")

	result = callTool(t, session, "bloud_set_app_config",
		map[string]any{"app": "ghost", "key": "title", "value": "x"})
	assert.True(t, result.IsError)
	assert.Empty(t, srv.orch.intents, "a refused write submits no intent")
}

// The activity event carries the tool name and the app target, and never the
// config value.
func TestMCPAppConfig_SetEventCarriesNoValue(t *testing.T) {
	srv := newMCPAppConfigServer(t)
	enableMCPAppConfigWrites(t, srv)
	ch, cancel := srv.bus.Subscribe()
	defer cancel()
	session := mcpAppConfigSession(t, srv.ts)

	const value = "value-DO-NOT-LEAK-into-the-event"
	result := callTool(t, session, "bloud_set_app_config",
		map[string]any{"app": "notes", "key": "title", "value": value})
	require.False(t, result.IsError)

	select {
	case evt := <-ch:
		assert.Equal(t, eventbus.TypeActivity, evt.Type)
		require.NotNil(t, evt.Activity)
		assert.Equal(t, "mcp_tool", evt.Activity.Event)
		assert.Equal(t, "bloud_set_app_config notes", evt.Activity.Detail)
		assert.NotContains(t, evt.Activity.Detail, value, "the event never carries the value")
	case <-time.After(5 * time.Second):
		t.Fatal("no activity event published for bloud_set_app_config")
	}
}

// lastAppConfigIntent returns the last submitted intent as the given type.
func lastAppConfigIntent[T orchestrator.Intent](t *testing.T, srv *mcpAppConfigServer) T {
	t.Helper()
	require.NotEmpty(t, srv.orch.intents, "an intent was submitted")
	intent, ok := srv.orch.intents[len(srv.orch.intents)-1].(T)
	require.True(t, ok, "the last intent is a %T", srv.orch.intents[len(srv.orch.intents)-1])
	return intent
}
