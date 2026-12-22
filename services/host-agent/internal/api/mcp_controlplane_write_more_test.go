// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/orchestrator"
	"github.com/bloud-os/bloud/services/host-agent/internal/eventbus"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/bloud-os/bloud/services/host-agent/internal/timezone"
	"github.com/go-chi/chi/v5"
	mcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const mcpMoreBearer = "more-plane-bearer-DO-NOT-LEAK"

// mcpMoreSecret is a credential-shaped value the add-external-app tool may
// carry. No response and no activity event detail may contain it.
const mcpMoreSecret = "sk-external-app-secret-DO-NOT-LEAK"

// mcpMoreServer is the wired test server for the settings, user, and
// external-app write tools: the handles a test asserts against, next to the
// endpoint itself.
type mcpMoreServer struct {
	ts       *httptest.Server
	bus      *eventbus.Bus
	orch     *recordingOrchestrator
	settings *fakeAISettings
	ak       *FakeSettingsAuthentikClient
	prefs    *FakePreferencesStore
}

// newMCPMoreServer wires the /mcp endpoint over fakes: the bearer in the
// secret store, one catalog app that provides a contract (for the provider
// validation path), a recording orchestrator, a settings store that starts
// without the write flag, and a settings module with the same fakes the
// dashboard handlers run on.
func newMCPMoreServer(t *testing.T) *mcpMoreServer {
	t.Helper()

	secrets := newFakeSecrets()
	require.NoError(t, secrets.SetAppSecret(mcpAppName, "httpToken", mcpMoreBearer))

	cat := NewFakeCatalogCache()
	cat.AddApp(&catalog.App{
		CatalogID:   "affine",
		DisplayName: "AFFiNE",
		Port:        3010,
		Provides: catalog.Provides{
			"appApi": catalog.ContractProvides{
				Secrets:       []string{"password"},
				RuntimeValues: []string{"username", "workspaceId"},
			},
		},
	})
	appStore := NewFakeAppStore()

	orch := &recordingOrchestrator{}
	settings := &fakeAISettings{values: map[string]string{}}
	ak := NewFakeSettingsAuthentikClient()
	prefs := NewFakePreferencesStore()
	bus := eventbus.New()
	logger := newTestSlogger()

	settingsMod := &settingsModule{
		prefsStore:      prefs,
		authentikClient: ak,
		orch:            orch,
		settingsStore:   settings,
		timezone:        timezone.NewResolver(settings, store.SettingTimezone, logger),
		logger:          logger,
	}
	externalMod := &externalAppsModule{orch: orch, catalog: cat, logger: logger}

	mods := &routerModules{
		apps:     NewAppsModule(cat, appStore, orch, logger),
		settings: settingsMod,
		external: externalMod,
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
	return &mcpMoreServer{ts: ts, bus: bus, orch: orch, settings: settings, ak: ak, prefs: prefs}
}

// mcpMoreSession connects a real MCP client with the published bearer.
func mcpMoreSession(t *testing.T, ts *httptest.Server) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:   ts.URL + "/mcp",
		HTTPClient: bearerClient(mcpMoreBearer),
	}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// enableMCPMoreWrites opens the write gate the way the settings API stores it.
func enableMCPMoreWrites(t *testing.T, srv *mcpMoreServer) {
	t.Helper()
	require.NoError(t, srv.settings.Set(store.SettingMCPWriteEnabled, "true"))
}

// lastMoreIntent returns the last submitted intent as the given type.
func lastMoreIntent[T orchestrator.Intent](t *testing.T, srv *mcpMoreServer) T {
	t.Helper()
	require.NotEmpty(t, srv.orch.intents, "an intent was submitted")
	intent, ok := srv.orch.intents[len(srv.orch.intents)-1].(T)
	require.True(t, ok, "the last intent is a %T", srv.orch.intents[len(srv.orch.intents)-1])
	return intent
}

// The gate fails closed: with the flag absent, all four tools refuse, name
// the setting, and write no row, create no user, and submit no intent.
func TestMCPControlPlaneMore_WriteGateClosed(t *testing.T) {
	srv := newMCPMoreServer(t)
	session := mcpMoreSession(t, srv.ts)

	calls := []struct {
		tool string
		args map[string]any
	}{
		{"bloud_set_setting", map[string]any{"key": "timezone", "value": "Europe/Berlin"}},
		{"bloud_create_user", map[string]any{"username": "alice", "password": "pw", "role": "member"}},
		{"bloud_delete_user", map[string]any{"username": "bob", "confirm": "bob"}},
		{"bloud_add_external_app", map[string]any{
			"kind": "launcher", "name": "Photos", "url": "https://photos.example.com",
		}},
	}
	for _, c := range calls {
		result := callTool(t, session, c.tool, c.args)
		assert.True(t, result.IsError, c.tool)
		assert.Contains(t, toolErrorText(t, result), store.SettingMCPWriteEnabled, c.tool)
	}

	assert.Empty(t, srv.orch.intents, "a refused write submits no intent")
	assert.NotContains(t, srv.settings.values, store.SettingTimezone)
	assert.Empty(t, srv.ak.users, "no user was created")
}

// bloud_set_setting writes the three allowlisted keys through the same
// methods the settings handlers use, and returns the canonical value.
func TestMCPControlPlaneMore_SetSetting(t *testing.T) {
	srv := newMCPMoreServer(t)
	enableMCPMoreWrites(t, srv)
	session := mcpMoreSession(t, srv.ts)

	// public_url: the parser canonicalizes the origin, the row holds it, and a
	// reconcile intent is submitted.
	result := callTool(t, session, "bloud_set_setting",
		map[string]any{"key": "public_url", "value": "bloud.example.com"})
	require.False(t, result.IsError)
	var urlDoc setSettingDoc
	structured(t, result, &urlDoc)
	assert.Equal(t, "public_url", urlDoc.Key)
	assert.Equal(t, "http://bloud.example.com", urlDoc.Value)
	assert.Equal(t, "http://bloud.example.com", srv.settings.values[store.SettingPublicURL])
	lastMoreIntent[orchestrator.ReconcileIntent](t, srv)

	// timezone: the zone is trimmed to its canonical form and a reconcile
	// intent is submitted.
	before := len(srv.orch.intents)
	result = callTool(t, session, "bloud_set_setting",
		map[string]any{"key": "timezone", "value": " Europe/Berlin "})
	require.False(t, result.IsError)
	var tzDoc setSettingDoc
	structured(t, result, &tzDoc)
	assert.Equal(t, "timezone", tzDoc.Key)
	assert.Equal(t, "Europe/Berlin", tzDoc.Value)
	assert.Equal(t, "Europe/Berlin", srv.settings.values[store.SettingTimezone])
	assert.Len(t, srv.orch.intents, before+1, "the timezone write asks for a pass")

	// mcp_write_enabled: the literal flag is stored, and no reconcile intent
	// is submitted for it.
	before = len(srv.orch.intents)
	result = callTool(t, session, "bloud_set_setting",
		map[string]any{"key": "mcp_write_enabled", "value": "false"})
	require.False(t, result.IsError)
	var flagDoc setSettingDoc
	structured(t, result, &flagDoc)
	assert.Equal(t, "false", flagDoc.Value)
	assert.Equal(t, "false", srv.settings.values[store.SettingMCPWriteEnabled])
	assert.Len(t, srv.orch.intents, before, "the gate write submits no intent")
}

// bloud_set_setting refuses keys outside the allowlist, including a
// secret-looking key, and refuses values its parser rejects.
func TestMCPControlPlaneMore_SetSettingRefusals(t *testing.T) {
	srv := newMCPMoreServer(t)
	enableMCPMoreWrites(t, srv)
	session := mcpMoreSession(t, srv.ts)

	cases := []struct {
		name string
		args map[string]any
	}{
		{"unknown_key", map[string]any{"key": "authentik_api_token", "value": "x"}},
		{"secret_looking_key", map[string]any{"key": "httpToken", "value": "x"}},
		{"empty_key", map[string]any{"key": "", "value": "x"}},
		{"bad_url", map[string]any{"key": "public_url", "value": "not a url"}},
		{"bad_timezone", map[string]any{"key": "timezone", "value": "Mars/Olympus"}},
		{"bad_flag_value", map[string]any{"key": "mcp_write_enabled", "value": "yes"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			before := len(srv.orch.intents)
			result := callTool(t, session, "bloud_set_setting", c.args)
			assert.True(t, result.IsError, "the refusal is a tool error")
			if c.args["key"] == "authentik_api_token" || c.args["key"] == "httpToken" || c.args["key"] == "" {
				assert.Contains(t, toolErrorText(t, result), "public_url",
					"the error names the allowed keys")
			}
			assert.Len(t, srv.orch.intents, before, "a refused write submits no intent")
		})
	}
	assert.NotContains(t, srv.settings.values, store.SettingPublicURL)
	assert.NotContains(t, srv.settings.values, store.SettingTimezone)
	assert.Equal(t, "true", srv.settings.values[store.SettingMCPWriteEnabled],
		"no refusal touched the gate row")
}

// bloud_create_user creates through the shared method: the Authentik create,
// the admin group for an admin role, and the local preferences. The default
// role is member.
func TestMCPControlPlaneMore_CreateUser(t *testing.T) {
	srv := newMCPMoreServer(t)
	enableMCPMoreWrites(t, srv)
	session := mcpMoreSession(t, srv.ts)

	// Admin role: the user lands in the Authentik admins group.
	result := callTool(t, session, "bloud_create_user",
		map[string]any{"username": "alice", "password": "pw-alice", "role": "admin"})
	require.False(t, result.IsError)
	var created createdUser
	structured(t, result, &created)
	assert.Equal(t, "alice", created.Username)
	assert.Equal(t, store.RoleAdmin, created.Role)
	assert.NotZero(t, created.ID)
	assert.Equal(t, "alice", srv.ak.lastCreatedUser)
	assert.Equal(t, "authentik Admins", srv.ak.lastAddedGroup)
	assert.Contains(t, srv.prefs.users, "alice", "local preferences were ensured")

	// Default role: member, and no group is touched.
	srv.ak.lastAddedGroup = ""
	result = callTool(t, session, "bloud_create_user",
		map[string]any{"username": "bob", "password": "pw-bob"})
	require.False(t, result.IsError)
	structured(t, result, &created)
	assert.Equal(t, "bob", created.Username)
	assert.Equal(t, store.RoleMember, created.Role)
	assert.Empty(t, srv.ak.lastAddedGroup, "a member joins no group")
}

// bloud_create_user validates its fields: empty username or password, and a
// role outside member/admin, are tool errors.
func TestMCPControlPlaneMore_CreateUserValidation(t *testing.T) {
	srv := newMCPMoreServer(t)
	enableMCPMoreWrites(t, srv)
	session := mcpMoreSession(t, srv.ts)

	cases := []struct {
		name string
		args map[string]any
	}{
		{"empty_username", map[string]any{"username": "", "password": "pw"}},
		{"empty_password", map[string]any{"username": "alice", "password": ""}},
		{"bad_role", map[string]any{"username": "alice", "password": "pw", "role": "root"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			result := callTool(t, session, "bloud_create_user", c.args)
			assert.True(t, result.IsError, c.name)
		})
	}
	assert.Empty(t, srv.ak.users, "a refused create creates no user")
}

// The create activity event carries the username as the target, and never
// the password.
func TestMCPControlPlaneMore_CreateUserEventCarriesNoPassword(t *testing.T) {
	srv := newMCPMoreServer(t)
	enableMCPMoreWrites(t, srv)
	ch, cancel := srv.bus.Subscribe()
	defer cancel()
	session := mcpMoreSession(t, srv.ts)

	const password = "pw-DO-NOT-LEAK-into-the-event"
	result := callTool(t, session, "bloud_create_user",
		map[string]any{"username": "alice", "password": password, "role": "member"})
	require.False(t, result.IsError)

	select {
	case evt := <-ch:
		assert.Equal(t, eventbus.TypeActivity, evt.Type)
		require.NotNil(t, evt.Activity)
		assert.Equal(t, "mcp_tool", evt.Activity.Event)
		assert.Equal(t, "bloud_create_user alice", evt.Activity.Detail)
		assert.NotContains(t, evt.Activity.Detail, password, "the event never carries the password")
	case <-time.After(5 * time.Second):
		t.Fatal("no activity event published for bloud_create_user")
	}
}

// bloud_delete_user is the danger tier: a missing or wrong confirm refuses
// and deletes nothing; the exact confirm deletes through the shared method.
func TestMCPControlPlaneMore_DeleteUser(t *testing.T) {
	srv := newMCPMoreServer(t)
	enableMCPMoreWrites(t, srv)
	session := mcpMoreSession(t, srv.ts)

	// Seed a user the delete targets.
	_, err := srv.ak.CreateUser(context.Background(), "bob", "pw-bob")
	require.NoError(t, err)
	require.NoError(t, srv.prefs.EnsureUser("bob"))

	cases := []struct {
		name string
		args map[string]any
	}{
		{"missing_confirm", map[string]any{"username": "bob"}},
		{"empty_confirm", map[string]any{"username": "bob", "confirm": ""}},
		{"wrong_confirm", map[string]any{"username": "bob", "confirm": "alice"}},
		{"wrong_case_confirm", map[string]any{"username": "bob", "confirm": "Bob"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			result := callTool(t, session, "bloud_delete_user", c.args)
			assert.True(t, result.IsError, c.name)
			assert.Contains(t, toolErrorText(t, result), "bob", "the refusal names the target")
			assert.Contains(t, srv.ak.users, "bob", "a refused delete keeps the user")
		})
	}

	// The exact confirm deletes.
	result := callTool(t, session, "bloud_delete_user",
		map[string]any{"username": "bob", "confirm": "bob"})
	require.False(t, result.IsError)
	var doc deleteUserDoc
	structured(t, result, &doc)
	assert.Equal(t, "deleted", doc.Status)
	assert.NotContains(t, srv.ak.users, "bob", "the user is gone from Authentik")
	assert.NotContains(t, srv.prefs.users, "bob", "the local preferences are gone")
}

// bloud_add_external_app validates through the shared validator, submits an
// add intent with a fresh UUID, and answers in the handler's read-back
// shape. A provider credential is never in the response or the event.
func TestMCPControlPlaneMore_AddExternalApp(t *testing.T) {
	srv := newMCPMoreServer(t)
	enableMCPMoreWrites(t, srv)
	session := mcpMoreSession(t, srv.ts)

	// A launcher: kind defaults when absent, the URL is canonicalized, and the
	// intent carries a fresh UUID.
	result := callTool(t, session, "bloud_add_external_app", map[string]any{
		"name": "Photos", "url": "https://photos.example.com", "icon": "photo",
	})
	require.False(t, result.IsError)
	var doc addExternalAppDoc
	structured(t, result, &doc)
	assert.Equal(t, "accepted", doc.Status)
	assert.NotEmpty(t, doc.IntentID)

	add := lastMoreIntent[orchestrator.AddExternalAppIntent](t, srv)
	assert.Equal(t, doc.IntentID, add.IntentID())
	assert.NotEmpty(t, add.Spec.ID, "the spec carries a fresh UUID")
	assert.Equal(t, add.Spec.ID, doc.App.ID)
	assert.Equal(t, "launcher", add.Spec.Kind)
	assert.Equal(t, "Photos", add.Spec.Name)
	assert.Equal(t, "https://photos.example.com", add.Spec.URL)
	assert.Empty(t, doc.App.SecretContracts, "a launcher carries no credential")

	// A provider with a credential: the response names the contract that
	// carries one, never the value, and the event detail carries neither.
	ch, cancel := srv.bus.Subscribe()
	defer cancel()
	result = callTool(t, session, "bloud_add_external_app", map[string]any{
		"kind":   "provider",
		"source": "app:affine",
		"name":   "Docs",
		"url":    "https://affine.example.com",
		"values": map[string]any{"appApi": map[string]any{"username": "op@example.com"}},
		"secrets": map[string]any{
			"appApi": mcpMoreSecret,
		},
	})
	require.False(t, result.IsError)

	raw, err := json.Marshal(result.StructuredContent)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), mcpMoreSecret, "the response carries no credential value")

	structured(t, result, &doc)
	assert.Equal(t, []string{"appApi"}, doc.App.SecretContracts)
	assert.Equal(t, "affine", doc.App.App)

	add = lastMoreIntent[orchestrator.AddExternalAppIntent](t, srv)
	assert.Equal(t, "provider", add.Spec.Kind)
	assert.Equal(t, mcpMoreSecret, add.Spec.Secrets["appApi"], "the intent carries the credential")

	select {
	case evt := <-ch:
		assert.Equal(t, eventbus.TypeActivity, evt.Type)
		require.NotNil(t, evt.Activity)
		assert.Equal(t, "bloud_add_external_app Docs", evt.Activity.Detail)
		assert.NotContains(t, evt.Activity.Detail, mcpMoreSecret,
			"the event never carries a credential value")
	case <-time.After(5 * time.Second):
		t.Fatal("no activity event published for bloud_add_external_app")
	}
}

// A validation failure is a tool error and submits no intent.
func TestMCPControlPlaneMore_AddExternalAppValidation(t *testing.T) {
	srv := newMCPMoreServer(t)
	enableMCPMoreWrites(t, srv)
	session := mcpMoreSession(t, srv.ts)

	cases := []struct {
		name string
		args map[string]any
	}{
		{"missing_name", map[string]any{"url": "https://photos.example.com"}},
		{"bad_url", map[string]any{"name": "Photos", "url": "ftp://photos.example.com"}},
		{"unknown_kind", map[string]any{"kind": "widget", "name": "Photos", "url": "https://photos.example.com"}},
		{"unknown_source", map[string]any{
			"kind": "provider", "source": "app:no-such-app",
			"name": "Docs", "url": "https://affine.example.com",
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			before := len(srv.orch.intents)
			result := callTool(t, session, "bloud_add_external_app", c.args)
			assert.True(t, result.IsError, c.name)
			assert.Len(t, srv.orch.intents, before, "a refused add submits no intent")
		})
	}
}

// Every one of the four tools publishes one activity event carrying the tool
// name and the target on the success path.
func TestMCPControlPlaneMore_ActivityEvents(t *testing.T) {
	srv := newMCPMoreServer(t)
	enableMCPMoreWrites(t, srv)
	ch, cancel := srv.bus.Subscribe()
	defer cancel()
	session := mcpMoreSession(t, srv.ts)

	_, err := srv.ak.CreateUser(context.Background(), "bob", "pw-bob")
	require.NoError(t, err)

	calls := []struct {
		tool   string
		target string
		args   map[string]any
	}{
		{"bloud_set_setting", "timezone", map[string]any{"key": "timezone", "value": "Europe/Berlin"}},
		{"bloud_create_user", "carol", map[string]any{"username": "carol", "password": "pw"}},
		{"bloud_delete_user", "bob", map[string]any{"username": "bob", "confirm": "bob"}},
		{"bloud_add_external_app", "Photos", map[string]any{
			"name": "Photos", "url": "https://photos.example.com",
		}},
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
