// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bloud-os/bloud/pkg/authentik"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/orchestrator"
	"github.com/bloud-os/bloud/services/host-agent/internal/eventbus"
	"github.com/bloud-os/bloud/services/host-agent/internal/hostset"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/bloud-os/bloud/services/host-agent/internal/timezone"
	"github.com/go-chi/chi/v5"
	mcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const mcpReadBearer = "read-plane-bearer-DO-NOT-LEAK"

// mcpProviderSecret is a credential value no tool response may ever contain,
// stored under the external-app scope the tests wire.
const mcpProviderSecret = "provider-secret-DO-NOT-LEAK"

// newMCPControlPlaneServer wires the /mcp endpoint the way buildRouterModules
// wires it, over fakes: the bearer in the secret store, one multi-container
// app installed, one external provider with a stored credential, and a fake
// identity provider. auth may be nil to stand in for a missing Authentik.
func newMCPControlPlaneServer(t *testing.T, auth AuthentikUserManagerInterface) (*httptest.Server, *eventbus.Bus) {
	t.Helper()

	secrets := newFakeSecrets()
	require.NoError(t, secrets.SetAppSecret(mcpAppName, "httpToken", mcpReadBearer))

	cat := NewFakeCatalogCache()
	cat.AddApp(&catalog.App{
		CatalogID:   "immich",
		DisplayName: "Immich",
		Containers: []catalog.ContainerDef{
			{Name: "apps-immich-postgres"},
			{Name: "apps-immich-server", DependsOn: []string{"apps-immich-postgres"}},
		},
	})

	appStore := NewFakeAppStore()
	appStore.AddApp(&store.InstalledApp{
		CatalogID: "immich", DisplayName: "Immich", Status: "running", Port: 2283,
	})

	appsMod := NewAppsModule(cat, appStore, nil, newTestSlogger())

	// The engine reports one container still configuring: the app-status tool
	// must show the target, the actual phase, and the error, the way the
	// developer graph shows them.
	sysOrch := newFakeSystemOrchestrator()
	sysOrch.states = map[string]orchestrator.NodeState{
		"apps-immich-postgres": {Phase: "running", Target: "running"},
		"apps-immich-server": {
			Phase: "configuring", Target: "running",
			Reason: "postgres not reachable", InFlight: true,
		},
	}
	systemMod := &systemModule{
		appStore: appStore,
		catalog:  cat,
		orch:     sysOrch,
		logger:   newTestSlogger(),
	}

	settingsMod := &settingsModule{
		authentikClient: auth,
		timezone:        timezone.Fixed("Europe/Berlin"),
		hostState:       hostset.Static(hostset.New(addr(t, "http://bloud.example.com:8080"))),
		logger:          newTestSlogger(),
	}

	extStore := newExternalAppsTestStore(t)
	require.NoError(t, extStore.Upsert(&store.ExternalApp{
		ID:     "photos",
		Kind:   string(store.ExternalAppKindProvider),
		Source: store.ExternalAppSourceForContract("inference"),
		Name:   "Photos",
		URL:    "https://photos.example.com",
		Values: `{"inference":{"model":"photo-model"}}`,
	}))
	// A credential under the provider's scope: the list response must name
	// the contract, never this value.
	require.NoError(t, secrets.SetAppSecret(store.ExternalSecretScope("photos"), "inference", mcpProviderSecret))
	externalMod := &externalAppsModule{
		externalApps: extStore,
		secrets:      secrets,
		catalog:      cat,
		logger:       newTestSlogger(),
	}

	bus := eventbus.New()

	mods := &routerModules{
		apps:     appsMod,
		settings: settingsMod,
		system:   systemMod,
		external: externalMod,
	}
	deps := &routerDeps{
		catalogCache: cat,
		appStore:     appStore,
		secrets:      secrets,
		eventsBus:    bus,
		externalApps: extStore,
	}
	// The control-plane tools never read container state, so the log tool's
	// container service is nil here.
	mod := newMCPModule(deps, ServerConfig{}, mods)

	r := chi.NewRouter()
	NewMCPRouter(mod, r)
	ts := httptest.NewServer(r)
	t.Cleanup(ts.Close)
	return ts, bus
}

// mcpReadSession connects a real MCP client with the published bearer.
func mcpReadSession(t *testing.T, ts *httptest.Server) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:   ts.URL + "/mcp",
		HTTPClient: bearerClient(mcpReadBearer),
	}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// callTool calls a tool and requires a non-error transport. A tool error
// arrives as a result with IsError set, not as a transport error.
func callTool(t *testing.T, session *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      name,
		Arguments: args,
	})
	require.NoError(t, err)
	return result
}

// structured decodes a tool result's structured content into out.
func structured(t *testing.T, result *mcp.CallToolResult, out any) {
	t.Helper()
	raw, err := json.Marshal(result.StructuredContent)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, out))
}

// toolErrorText returns the text of an error tool result, which is where the
// SDK packs the error a handler returned.
func toolErrorText(t *testing.T, result *mcp.CallToolResult) string {
	t.Helper()
	var texts []string
	for _, c := range result.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			texts = append(texts, tc.Text)
		}
	}
	return strings.Join(texts, "\n")
}

// TestMCPControlPlane_ToolList covers the registration: the wiring tool,
// the log tool, the control-plane read tools, and the write tools, and
// nothing else.
func TestMCPControlPlane_ToolList(t *testing.T) {
	ts, _ := newMCPControlPlaneServer(t, NewFakeSettingsAuthentikClient())
	session := mcpReadSession(t, ts)

	tools, err := session.ListTools(context.Background(), nil)
	require.NoError(t, err)
	names := make([]string, 0, len(tools.Tools))
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
	}
	assert.ElementsMatch(t, []string{
		"bloud_wiring",
		"bloud_app_logs",
		"bloud_list_apps",
		"bloud_list_catalog",
		"bloud_app_status",
		"bloud_get_settings",
		"bloud_list_users",
		"bloud_list_external_apps",
		"bloud_get_app_config_schema",
		"bloud_get_app_config",
		"bloud_install_app",
		"bloud_uninstall_app",
		"bloud_rename_app",
		"bloud_refresh_catalog",
		"bloud_set_app_config",
		"bloud_set_setting",
		"bloud_create_user",
		"bloud_delete_user",
		"bloud_add_external_app",
		"bloud_app_exec",
	}, names)
}

// TestMCPControlPlane_ListApps covers bloud_list_apps: every installed app
// with its catalog ID, display name, status, port, and last error.
func TestMCPControlPlane_ListApps(t *testing.T) {
	ts, _ := newMCPControlPlaneServer(t, NewFakeSettingsAuthentikClient())
	session := mcpReadSession(t, ts)

	result := callTool(t, session, "bloud_list_apps", nil)
	require.False(t, result.IsError)

	var doc mcpAppList
	structured(t, result, &doc)
	require.Len(t, doc.Apps, 1)
	assert.Equal(t, "immich", doc.Apps[0].CatalogID)
	assert.Equal(t, "Immich", doc.Apps[0].DisplayName)
	assert.Equal(t, "running", doc.Apps[0].Status)
	assert.Equal(t, 2283, doc.Apps[0].Port)
	assert.Empty(t, doc.Apps[0].LastError)
}

// TestMCPControlPlane_ListCatalog covers bloud_list_catalog: the installable
// catalog with its installed flag, and the optional query filter.
func TestMCPControlPlane_ListCatalog(t *testing.T) {
	ts, _ := newMCPControlPlaneServer(t, NewFakeSettingsAuthentikClient())
	session := mcpReadSession(t, ts)

	result := callTool(t, session, "bloud_list_catalog", nil)
	require.False(t, result.IsError)
	var doc mcpCatalogList
	structured(t, result, &doc)
	require.Len(t, doc.Apps, 1)
	assert.Equal(t, "immich", doc.Apps[0].CatalogID)
	assert.Equal(t, "Immich", doc.Apps[0].DisplayName)
	assert.True(t, doc.Apps[0].Installed)

	filtered := callTool(t, session, "bloud_list_catalog", map[string]any{"query": "photos"})
	require.False(t, filtered.IsError)
	var none mcpCatalogList
	structured(t, filtered, &none)
	assert.Empty(t, none.Apps)
}

// TestMCPControlPlane_AppStatus covers bloud_app_status: the app node and
// its container nodes, with target state, actual state, and error, built the
// way the developer graph builds them.
func TestMCPControlPlane_AppStatus(t *testing.T) {
	ts, _ := newMCPControlPlaneServer(t, NewFakeSettingsAuthentikClient())
	session := mcpReadSession(t, ts)

	result := callTool(t, session, "bloud_app_status", map[string]any{"app": "immich"})
	require.False(t, result.IsError)

	var doc appStatusDoc
	structured(t, result, &doc)

	// The app node rolls up its containers: one is still configuring, so the
	// app is not "running" and carries that container's reason.
	assert.Equal(t, "immich", doc.App.ID)
	assert.Equal(t, "running", doc.App.Status, "the stored app status")
	assert.Equal(t, "configuring", doc.App.Phase, "the rollup of the containers")
	assert.Equal(t, "postgres not reachable", doc.App.Reason)
	assert.True(t, doc.App.InFlight)

	require.Len(t, doc.Containers, 2)
	server, ok := graphNodeByName(doc.Containers, "apps-immich-server")
	require.True(t, ok)
	assert.Equal(t, "configuring", server.Phase, "actual state")
	assert.Equal(t, "running", server.Target, "target state")
	assert.Equal(t, "postgres not reachable", server.Reason, "error")

	postgres, ok := graphNodeByName(doc.Containers, "apps-immich-postgres")
	require.True(t, ok)
	assert.Equal(t, "running", postgres.Phase)
	assert.Equal(t, "running", postgres.Target)
}

// TestMCPControlPlane_AppStatusUnknownApp is the failure path: an app that
// is not installed comes back as a tool error, not an empty report.
func TestMCPControlPlane_AppStatusUnknownApp(t *testing.T) {
	ts, _ := newMCPControlPlaneServer(t, NewFakeSettingsAuthentikClient())
	session := mcpReadSession(t, ts)

	result := callTool(t, session, "bloud_app_status", map[string]any{"app": "no-such-app"})
	require.True(t, result.IsError)
	assert.Contains(t, toolErrorText(t, result), "no-such-app")
}

// TestMCPControlPlane_Settings covers bloud_get_settings: the live address
// and the instance clock, and nothing else.
func TestMCPControlPlane_Settings(t *testing.T) {
	ts, _ := newMCPControlPlaneServer(t, NewFakeSettingsAuthentikClient())
	session := mcpReadSession(t, ts)

	result := callTool(t, session, "bloud_get_settings", nil)
	require.False(t, result.IsError)

	var doc settingsDoc
	structured(t, result, &doc)
	assert.Equal(t, "http://bloud.example.com:8080", doc.PublicURL)
	assert.Equal(t, "Europe/Berlin", doc.Timezone)
}

// TestMCPControlPlane_ListUsers covers bloud_list_users: the managed users
// with username, email, admin flag, and active flag.
func TestMCPControlPlane_ListUsers(t *testing.T) {
	auth := NewFakeSettingsAuthentikClient()
	auth.users["alice"] = &authentik.ManagedUserInfo{
		ID: 1, Username: "alice", Email: "alice@example.com",
		IsAdmin: true, IsActive: true,
	}
	ts, _ := newMCPControlPlaneServer(t, auth)
	session := mcpReadSession(t, ts)

	result := callTool(t, session, "bloud_list_users", nil)
	require.False(t, result.IsError)

	var doc mcpUserList
	structured(t, result, &doc)
	require.Len(t, doc.Users, 1)
	assert.Equal(t, "alice", doc.Users[0].Username)
	assert.Equal(t, "alice@example.com", doc.Users[0].Email)
	assert.True(t, doc.Users[0].IsAdmin)
	assert.True(t, doc.Users[0].IsActive)
}

// TestMCPControlPlane_ListUsersMissingAuthentik is the failure path: with no
// identity provider, the tool errors instead of reporting an empty list.
func TestMCPControlPlane_ListUsersMissingAuthentik(t *testing.T) {
	ts, _ := newMCPControlPlaneServer(t, nil)
	session := mcpReadSession(t, ts)

	result := callTool(t, session, "bloud_list_users", nil)
	require.True(t, result.IsError)
	assert.Contains(t, toolErrorText(t, result), "authentik")
}

// TestMCPControlPlane_ExternalApps covers bloud_list_external_apps: the same
// response shape the dashboard's external-apps route serves, naming the
// contracts with a stored credential and never the values.
func TestMCPControlPlane_ExternalApps(t *testing.T) {
	ts, _ := newMCPControlPlaneServer(t, NewFakeSettingsAuthentikClient())
	session := mcpReadSession(t, ts)

	result := callTool(t, session, "bloud_list_external_apps", nil)
	require.False(t, result.IsError)

	var doc mcpExternalAppList
	structured(t, result, &doc)
	require.Len(t, doc.Apps, 1)
	assert.Equal(t, "photos", doc.Apps[0].ID)
	assert.Equal(t, "Photos", doc.Apps[0].Name)
	assert.Equal(t, "https://photos.example.com", doc.Apps[0].URL)
	assert.Equal(t, []string{"inference"}, doc.Apps[0].SecretContracts)

	raw, err := json.Marshal(result.StructuredContent)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), mcpProviderSecret)
}

// TestMCPControlPlane_NoSecretMaterial drives every read tool and asserts no
// response contains the endpoint bearer or a stored credential value.
func TestMCPControlPlane_NoSecretMaterial(t *testing.T) {
	auth := NewFakeSettingsAuthentikClient()
	ts, _ := newMCPControlPlaneServer(t, auth)
	session := mcpReadSession(t, ts)

	for _, name := range []string{
		"bloud_wiring",
		"bloud_list_apps",
		"bloud_list_catalog",
		"bloud_app_status",
		"bloud_get_settings",
		"bloud_list_users",
		"bloud_list_external_apps",
	} {
		args := map[string]any{}
		if name == "bloud_app_status" {
			args["app"] = "immich"
		}
		result := callTool(t, session, name, args)
		require.False(t, result.IsError, name)
		raw, err := json.Marshal(result.StructuredContent)
		require.NoError(t, err)
		assert.NotContains(t, string(raw), mcpReadBearer, name)
		assert.NotContains(t, string(raw), mcpProviderSecret, name)
	}
}

// TestMCPControlPlane_ActivityEvents covers the audit trail: every tool call
// publishes one activity event carrying the tool name and the target.
func TestMCPControlPlane_ActivityEvents(t *testing.T) {
	ts, bus := newMCPControlPlaneServer(t, NewFakeSettingsAuthentikClient())
	ch, cancel := bus.Subscribe()
	defer cancel()
	session := mcpReadSession(t, ts)

	calls := []struct {
		tool   string
		target string
		args   map[string]any
	}{
		{"bloud_wiring", "", nil},
		{"bloud_list_apps", "", nil},
		{"bloud_list_catalog", "", nil},
		{"bloud_app_status", "immich", map[string]any{"app": "immich"}},
		{"bloud_get_settings", "", nil},
		{"bloud_list_users", "", nil},
		{"bloud_list_external_apps", "", nil},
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
		case <-time.After(5 * time.Second):
			t.Fatalf("no activity event published for %s", c.tool)
		}
	}
}
