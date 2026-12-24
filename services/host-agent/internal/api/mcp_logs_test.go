// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/container"
	"github.com/bloud-os/bloud/services/host-agent/internal/containersvc"
	"github.com/bloud-os/bloud/services/host-agent/internal/eventbus"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/bloud-os/bloud/services/host-agent/internal/testdb"
	"github.com/go-chi/chi/v5"
	mcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newMCPLogsTestServer wires the /mcp endpoint over fakes for the log tool:
// the bearer in the secret store, the catalog and installed set, a fake
// container service, and a real event bus the activity assertions read.
func newMCPLogsTestServer(
	t *testing.T,
	installed []string,
	apps []*catalog.App,
	svc *containersvc.Fake,
	bus *eventbus.Bus,
) *httptest.Server {
	t.Helper()

	secrets := newFakeSecrets()
	require.NoError(t, secrets.SetAppSecret("bloud-mcp", "httpToken", testBearer))

	cat := NewFakeCatalogCache()
	for _, a := range apps {
		cat.AddApp(a)
	}
	appStore := NewFakeAppStore()
	for _, id := range installed {
		appStore.AddApp(&store.InstalledApp{CatalogID: id, DisplayName: id, Status: "running"})
	}

	mod := &mcpModule{catalog: cat, apps: appStore, secrets: secrets, containers: svc, events: bus}
	r := chi.NewRouter()
	NewMCPRouter(mod, r)
	ts := httptest.NewServer(r)
	t.Cleanup(ts.Close)
	return ts
}

func mcpLogsSession(t *testing.T, ts *httptest.Server) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:   ts.URL + "/mcp",
		HTTPClient: bearerClient(testBearer),
	}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func callAppLogs(t *testing.T, session *mcp.ClientSession, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "bloud_app_logs",
		Arguments: args,
	})
	require.NoError(t, err)
	return result
}

func decodeAppLogs(t *testing.T, result *mcp.CallToolResult) appLogsResult {
	t.Helper()
	raw, err := json.Marshal(result.StructuredContent)
	require.NoError(t, err)
	var doc appLogsResult
	require.NoError(t, json.Unmarshal(raw, &doc))
	return doc
}

func jellyfinApp() *catalog.App {
	return &catalog.App{
		CatalogID:   "jellyfin",
		DisplayName: "Jellyfin",
		Containers:  []catalog.ContainerDef{{Name: "apps-jellyfin"}},
	}
}

const jellyfinLogText = "line one\nline two\n"

// TestMCPAppLogsReturnsTailOfTheAppContainer drives the tool over the wire and
// asserts the output and the call the container service received: one container
// app resolves to its declared name, and the default tail is 100.
func TestMCPAppLogsReturnsTailOfTheAppContainer(t *testing.T) {
	svc := &containersvc.Fake{
		Containers: []container.ContainerInfo{{Name: "apps-jellyfin"}},
		LogText:    jellyfinLogText,
	}
	bus := eventbus.New()
	ts := newMCPLogsTestServer(t, []string{"jellyfin"}, []*catalog.App{jellyfinApp()}, svc, bus)
	session := mcpLogsSession(t, ts)

	result := callAppLogs(t, session, map[string]any{"app": "jellyfin"})
	require.False(t, result.IsError)

	doc := decodeAppLogs(t, result)
	assert.Equal(t, "jellyfin", doc.App)
	assert.Equal(t, "apps-jellyfin", doc.Container)
	assert.Equal(t, jellyfinLogText, doc.Logs)

	require.Len(t, svc.LogsCalls, 1)
	assert.Equal(t, "apps-jellyfin", svc.LogsCalls[0].Name)
	assert.Equal(t, 100, svc.LogsCalls[0].Tail, "the default tail is 100")
}

// TestMCPAppLogsExplicitTailAndClamps covers the tail contract: an explicit
// value reaches the service, a value above the cap clamps to 2000, and a value
// below 1 falls back to the default 100.
func TestMCPAppLogsExplicitTailAndClamps(t *testing.T) {
	cases := []struct {
		name string
		tail any
		want int
	}{
		{"explicit tail reaches the service", 50, 50},
		{"tail above the cap clamps to 2000", 5000, 2000},
		{"zero tail falls back to the default", 0, 100},
		{"negative tail falls back to the default", -5, 100},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &containersvc.Fake{
				Containers: []container.ContainerInfo{{Name: "apps-jellyfin"}},
				LogText:    jellyfinLogText,
			}
			ts := newMCPLogsTestServer(t, []string{"jellyfin"}, []*catalog.App{jellyfinApp()}, svc, eventbus.New())
			session := mcpLogsSession(t, ts)

			result := callAppLogs(t, session, map[string]any{"app": "jellyfin", "tail": tc.tail})
			require.False(t, result.IsError)

			require.Len(t, svc.LogsCalls, 1)
			assert.Equal(t, tc.want, svc.LogsCalls[0].Tail)
		})
	}
}

// TestMCPAppLogsResolvesTheLastDeclaredContainer pins the resolution rule for
// a multi-container app: the last declared container, the primary node.
func TestMCPAppLogsResolvesTheLastDeclaredContainer(t *testing.T) {
	app := &catalog.App{
		CatalogID: "immich",
		Containers: []catalog.ContainerDef{
			{Name: "apps-immich-postgresql"},
			{Name: "apps-immich-redis"},
			{Name: "apps-immich-server"},
		},
	}
	svc := &containersvc.Fake{
		Containers: []container.ContainerInfo{
			{Name: "apps-immich-postgresql"},
			{Name: "apps-immich-redis"},
			{Name: "apps-immich-server"},
		},
		LogText: jellyfinLogText,
	}
	ts := newMCPLogsTestServer(t, []string{"immich"}, []*catalog.App{app}, svc, eventbus.New())
	session := mcpLogsSession(t, ts)

	result := callAppLogs(t, session, map[string]any{"app": "immich"})
	require.False(t, result.IsError)

	doc := decodeAppLogs(t, result)
	assert.Equal(t, "apps-immich-server", doc.Container)
	require.Len(t, svc.LogsCalls, 1)
	assert.Equal(t, "apps-immich-server", svc.LogsCalls[0].Name)
}

// TestMCPAppLogsRefusesUnknownAppWithoutContainerAndMissingContainer covers
// the three refusal paths: each is a tool error, and the container service is
// never asked for a log of a container that does not exist.
func TestMCPAppLogsRefusesUnknownAppWithoutContainerAndMissingContainer(t *testing.T) {
	noContainers := &catalog.App{CatalogID: "system-only", Containers: nil}
	missing := &catalog.App{
		CatalogID:  "jellyfin",
		Containers: []catalog.ContainerDef{{Name: "apps-jellyfin"}},
	}

	cases := []struct {
		name      string
		installed []string
		apps      []*catalog.App
		args      map[string]any
	}{
		{
			name:      "unknown app is refused",
			installed: nil,
			apps:      []*catalog.App{jellyfinApp()},
			args:      map[string]any{"app": "jellyfin"},
		},
		{
			name:      "app without a declared container is refused",
			installed: []string{"system-only"},
			apps:      []*catalog.App{noContainers},
			args:      map[string]any{"app": "system-only"},
		},
		{
			name:      "missing container is refused",
			installed: []string{"jellyfin"},
			apps:      []*catalog.App{missing},
			args:      map[string]any{"app": "jellyfin"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &containersvc.Fake{} // no containers exist
			ts := newMCPLogsTestServer(t, tc.installed, tc.apps, svc, eventbus.New())
			session := mcpLogsSession(t, ts)

			result := callAppLogs(t, session, tc.args)
			assert.True(t, result.IsError)
			assert.Empty(t, svc.LogsCalls, "the tool must not read logs of a refused call")
		})
	}
}

// TestMCPAppLogsActivityEventCarriesToolAndAppOnly asserts the audit trail:
// the activity event names the tool and the app target, and never the log
// text. The event shape is the shared MCP activity helper's: event
// "mcp_tool", detail "<tool> <target>".
func TestMCPAppLogsActivityEventCarriesToolAndAppOnly(t *testing.T) {
	svc := &containersvc.Fake{
		Containers: []container.ContainerInfo{{Name: "apps-jellyfin"}},
		LogText:    jellyfinLogText,
	}
	bus := eventbus.New()
	ch, cancel := bus.Subscribe()
	defer cancel()

	ts := newMCPLogsTestServer(t, []string{"jellyfin"}, []*catalog.App{jellyfinApp()}, svc, bus)
	session := mcpLogsSession(t, ts)

	result := callAppLogs(t, session, map[string]any{"app": "jellyfin"})
	require.False(t, result.IsError)

	select {
	case evt := <-ch:
		require.Equal(t, eventbus.TypeActivity, evt.Type)
		require.NotNil(t, evt.Activity)
		assert.Equal(t, "mcp_tool", evt.Activity.Event)
		assert.Equal(t, "bloud_app_logs jellyfin", evt.Activity.Detail)
		assert.NotContains(t, evt.Activity.Detail, jellyfinLogText)
	case <-time.After(5 * time.Second):
		t.Fatal("no activity event reached the bus")
	}

	// Nothing else rides the bus: one call, one activity event.
	select {
	case extra := <-ch:
		t.Fatalf("unexpected second event: %+v", extra)
	case <-time.After(100 * time.Millisecond):
	}
}

// TestMCPAppLogsInputSchema pins the input contract: app is required and
// tail is optional.
func TestMCPAppLogsInputSchema(t *testing.T) {
	ts := newMCPLogsTestServer(t, nil, nil, &containersvc.Fake{}, eventbus.New())
	session := mcpLogsSession(t, ts)

	tools, err := session.ListTools(context.Background(), nil)
	require.NoError(t, err)
	var logs *mcp.Tool
	for _, tool := range tools.Tools {
		if tool.Name == "bloud_app_logs" {
			logs = tool
		}
	}
	require.NotNil(t, logs, "bloud_app_logs is registered")
	schema, ok := logs.InputSchema.(map[string]any)
	require.True(t, ok)
	required, ok := schema["required"].([]any)
	require.True(t, ok)
	assert.ElementsMatch(t, []any{"app"}, required)
	props, ok := schema["properties"].(map[string]any)
	require.True(t, ok)
	assert.Contains(t, props, "tail")
}

// appLogsTestEnv builds the real router over fakes for the per-app logs
// endpoint: the catalog and installed set, admin and member sessions, and the
// fake container service.
func appLogsTestEnv(
	t *testing.T,
	apps []*catalog.App,
	installed []string,
	svc *containersvc.Fake,
) (srv *httptest.Server, admin, member *http.Cookie) {
	t.Helper()

	db := testdb.SetupTestDB(t)
	cat := NewFakeCatalogCache()
	for _, app := range apps {
		cat.AddApp(app)
	}
	appStore := NewFakeAppStore()
	for _, id := range installed {
		appStore.AddApp(&store.InstalledApp{CatalogID: id, DisplayName: id, Status: store.AppStatusRunning})
	}
	sessStore := newFakeSessionStore()
	adminSess, err := sessStore.Create("u1", "admin1", store.RoleAdmin)
	require.NoError(t, err)
	memberSess, err := sessStore.Create("u2", "member1", store.RoleMember)
	require.NoError(t, err)

	tmpDir := t.TempDir()
	cfg := ServerConfig{
		AppsDir:           tmpDir,
		DataDir:           tmpDir,
		TraefikDynamicDir: tmpDir,
		Port:              8080,
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	router, _ := NewRouter(db, cfg, logger, func(o *routerOptions) {
		o.catalog = cat
		o.appStore = appStore
		o.sessionStore = sessStore
		o.containers = svc
	})
	srv = httptest.NewServer(router)
	t.Cleanup(srv.Close)
	return srv,
		&http.Cookie{Name: sessionCookieName, Value: adminSess.ID},
		&http.Cookie{Name: sessionCookieName, Value: memberSess.ID}
}

func getAppLogs(t *testing.T, srv *httptest.Server, target string, cookie *http.Cookie) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, srv.URL+target, nil)
	require.NoError(t, err)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	resp, err := srv.Client().Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp, body
}

// TestAppLogsReturnsJSONLines covers the happy path: an installed container
// app answers its log lines as {ts, app, line} objects in source order, with
// the newest line last, and the default tail is 100.
func TestAppLogsReturnsJSONLines(t *testing.T) {
	svc := &containersvc.Fake{
		State:   container.State{Exists: true, Running: true},
		LogText: "2026-12-24T14:00:00Z apps-jellyfin boot\nsecond line\n",
	}
	app := &catalog.App{
		CatalogID:   "jellyfin",
		DisplayName: "Jellyfin",
		Containers:  []catalog.ContainerDef{{Name: "apps-jellyfin"}},
	}
	srv, admin, _ := appLogsTestEnv(t, []*catalog.App{app}, []string{"jellyfin"}, svc)

	resp, body := getAppLogs(t, srv, "/api/apps/jellyfin/logs", admin)
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	var lines []appLogLine
	require.NoError(t, json.Unmarshal(body, &lines), "body %q", body)
	require.Len(t, lines, 2)
	assert.Equal(t, "jellyfin", lines[0].App)
	assert.Equal(t, "2026-12-24T14:00:00Z apps-jellyfin boot", lines[0].Line)
	assert.Equal(t, "2026-12-24T14:00:00Z", lines[0].TS)
	assert.Equal(t, "jellyfin", lines[1].App)
	assert.Equal(t, "second line", lines[1].Line)
	_, err := time.Parse(time.RFC3339Nano, lines[1].TS)
	assert.NoError(t, err, "a line without its own timestamp carries the read time")

	require.Len(t, svc.LogsCalls, 1)
	assert.Equal(t, "apps-jellyfin", svc.LogsCalls[0].Name)
	assert.Equal(t, 100, svc.LogsCalls[0].Tail)
}

// TestAppLogsEmptyAnswersEmptyArray keeps the response JSON array even when a
// container has logged nothing, so the logs page can check length without a
// null guard.
func TestAppLogsEmptyAnswersEmptyArray(t *testing.T) {
	svc := &containersvc.Fake{State: container.State{Exists: true, Running: true}}
	app := &catalog.App{
		CatalogID:  "jellyfin",
		Containers: []catalog.ContainerDef{{Name: "apps-jellyfin"}},
	}
	srv, admin, _ := appLogsTestEnv(t, []*catalog.App{app}, []string{"jellyfin"}, svc)

	resp, body := getAppLogs(t, srv, "/api/apps/jellyfin/logs", admin)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.JSONEq(t, "[]", string(body))
}

// TestAppLogsTailDefaultAndCap pins the tail query: missing or below one uses
// the default, an explicit value reaches the service, and a value above the
// cap clamps to 2000.
func TestAppLogsTailDefaultAndCap(t *testing.T) {
	cases := []struct {
		name  string
		query string
		want  int
	}{
		{"missing uses default", "", 100},
		{"explicit tail reaches service", "?tail=50", 50},
		{"zero uses default", "?tail=0", 100},
		{"negative uses default", "?tail=-5", 100},
		{"above cap clamps", "?tail=5000", 2000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &containersvc.Fake{
				State:   container.State{Exists: true, Running: true},
				LogText: "one line\n",
			}
			app := &catalog.App{
				CatalogID:  "jellyfin",
				Containers: []catalog.ContainerDef{{Name: "apps-jellyfin"}},
			}
			srv, admin, _ := appLogsTestEnv(t, []*catalog.App{app}, []string{"jellyfin"}, svc)

			resp, _ := getAppLogs(t, srv, "/api/apps/jellyfin/logs"+tc.query, admin)
			require.Equal(t, http.StatusOK, resp.StatusCode)
			require.Len(t, svc.LogsCalls, 1)
			assert.Equal(t, tc.want, svc.LogsCalls[0].Tail)
		})
	}
}

// TestAppLogsRejectsMalformedTail refuses a tail that is not a number rather
// than silently reading the default.
func TestAppLogsRejectsMalformedTail(t *testing.T) {
	svc := &containersvc.Fake{State: container.State{Exists: true, Running: true}}
	app := &catalog.App{
		CatalogID:  "jellyfin",
		Containers: []catalog.ContainerDef{{Name: "apps-jellyfin"}},
	}
	srv, admin, _ := appLogsTestEnv(t, []*catalog.App{app}, []string{"jellyfin"}, svc)

	resp, _ := getAppLogs(t, srv, "/api/apps/jellyfin/logs?tail=abc", admin)
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	assert.Empty(t, svc.LogsCalls)
}

// TestAppLogsRequiresAdmin pins the authorization gate: no session is 401, a
// signed-in member is 403, and neither reaches the container service.
func TestAppLogsRequiresAdmin(t *testing.T) {
	svc := &containersvc.Fake{
		State:   container.State{Exists: true, Running: true},
		LogText: "line\n",
	}
	app := &catalog.App{
		CatalogID:  "jellyfin",
		Containers: []catalog.ContainerDef{{Name: "apps-jellyfin"}},
	}
	srv, admin, member := appLogsTestEnv(t, []*catalog.App{app}, []string{"jellyfin"}, svc)

	resp, _ := getAppLogs(t, srv, "/api/apps/jellyfin/logs", nil)
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)

	resp, body := getAppLogs(t, srv, "/api/apps/jellyfin/logs", member)
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)
	assert.Contains(t, string(body), "Admin access required")
	assert.Empty(t, svc.LogsCalls)
	assert.Empty(t, svc.InspectCalls)

	resp, _ = getAppLogs(t, srv, "/api/apps/jellyfin/logs", admin)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Len(t, svc.LogsCalls, 1)
}

// TestAppLogsRefusals covers the clear errors for an unknown app, an app that
// declares no container, and a container that is stopped or absent.
func TestAppLogsRefusals(t *testing.T) {
	noContainer := &catalog.App{CatalogID: "bare", DisplayName: "Bare"}
	jellyfin := &catalog.App{
		CatalogID:  "jellyfin",
		Containers: []catalog.ContainerDef{{Name: "apps-jellyfin"}},
	}
	cases := []struct {
		name      string
		target    string
		installed []string
		state     container.State
		want      int
		mention   string
	}{
		{
			name:      "unknown app is 404",
			target:    "/api/apps/ghost/logs",
			installed: []string{"jellyfin"},
			state:     container.State{Exists: true, Running: true},
			want:      http.StatusNotFound,
			mention:   "ghost",
		},
		{
			name:      "app without a container is 400",
			target:    "/api/apps/bare/logs",
			installed: []string{"bare"},
			state:     container.State{Exists: true, Running: true},
			want:      http.StatusBadRequest,
			mention:   "bare",
		},
		{
			name:      "stopped container is 409",
			target:    "/api/apps/jellyfin/logs",
			installed: []string{"jellyfin"},
			state:     container.State{Exists: true, Running: false},
			want:      http.StatusConflict,
			mention:   "apps-jellyfin",
		},
		{
			name:      "absent container is 409",
			target:    "/api/apps/jellyfin/logs",
			installed: []string{"jellyfin"},
			state:     container.State{Exists: false, Running: false},
			want:      http.StatusConflict,
			mention:   "apps-jellyfin",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &containersvc.Fake{State: tc.state, LogText: "line\n"}
			srv, admin, _ := appLogsTestEnv(t,
				[]*catalog.App{jellyfin, noContainer}, tc.installed, svc)

			resp, body := getAppLogs(t, srv, tc.target, admin)
			assert.Equal(t, tc.want, resp.StatusCode)
			assert.Contains(t, string(body), tc.mention)
			assert.Empty(t, svc.LogsCalls, "a refused app must not read logs")
		})
	}
}
