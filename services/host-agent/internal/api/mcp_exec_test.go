// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/container"
	"github.com/bloud-os/bloud/services/host-agent/internal/containersvc"
	"github.com/bloud-os/bloud/services/host-agent/internal/eventbus"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/go-chi/chi/v5"
	mcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const mcpExecBearer = "exec-plane-bearer-DO-NOT-LEAK"

// mcpExecServer is the wired exec-plane test server: the endpoint, the
// container service fake the exec tool drives, and the handles a test
// asserts against.
type mcpExecServer struct {
	ts         *httptest.Server
	bus        *eventbus.Bus
	settings   *fakeAISettings
	containers *containersvc.Fake
	appStore   *FakeAppStore
}

// newMCPExecServer wires the /mcp endpoint over fakes: the bearer in the
// secret store, three catalog apps (one single-container, one
// two-container, one container-less), all installed, a running container
// state, and a settings store that starts without the write flag.
func newMCPExecServer(t *testing.T) *mcpExecServer {
	t.Helper()

	secrets := newFakeSecrets()
	require.NoError(t, secrets.SetAppSecret(mcpAppName, "httpToken", mcpExecBearer))

	cat := NewFakeCatalogCache()
	cat.AddApp(&catalog.App{
		CatalogID:   "immich",
		DisplayName: "Immich",
		Containers:  []catalog.ContainerDef{{Name: "apps-immich", Image: "example/immich"}},
	})
	cat.AddApp(&catalog.App{
		CatalogID: "multi",
		Containers: []catalog.ContainerDef{
			{Name: "apps-multi-db", Image: "example/db"},
			{Name: "apps-multi-server", Image: "example/server"},
		},
	})
	cat.AddApp(&catalog.App{
		CatalogID:   "headless",
		DisplayName: "Headless",
		// No containers: a container-less app.
	})
	cat.AddApp(&catalog.App{
		CatalogID:   "orphan",
		DisplayName: "Orphan",
		Containers:  []catalog.ContainerDef{{Name: "apps-orphan", Image: "example/orphan"}},
		// Not installed: the installed set is what answers "is it installed".
	})

	appStore := NewFakeAppStore()
	appStore.AddApp(&store.InstalledApp{CatalogID: "immich", DisplayName: "Immich", Status: "running", Port: 2283})
	appStore.AddApp(&store.InstalledApp{CatalogID: "multi", DisplayName: "Multi", Status: "running"})
	appStore.AddApp(&store.InstalledApp{CatalogID: "headless", DisplayName: "Headless", Status: "running"})

	containers := &containersvc.Fake{
		State: container.State{Exists: true, Running: true},
	}

	settings := &fakeAISettings{values: map[string]string{}}

	bus := eventbus.New()
	mods := &routerModules{apps: NewAppsModule(cat, appStore, nil, newTestSlogger())}
	deps := &routerDeps{
		catalogCache:  cat,
		appStore:      appStore,
		secrets:       secrets,
		eventsBus:     bus,
		settingsStore: settings,
		containers:    containers,
	}
	mod := newMCPModule(deps, ServerConfig{}, mods)

	r := chi.NewRouter()
	NewMCPRouter(mod, r)
	ts := httptest.NewServer(r)
	t.Cleanup(ts.Close)
	return &mcpExecServer{ts: ts, bus: bus, settings: settings, containers: containers, appStore: appStore}
}

// execSession connects a real MCP client with the published bearer.
func execSession(t *testing.T, ts *httptest.Server) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:   ts.URL + "/mcp",
		HTTPClient: bearerClient(mcpExecBearer),
	}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// enableExecWrites opens the write gate the way the settings API stores it.
func enableExecWrites(t *testing.T, srv *mcpExecServer) {
	t.Helper()
	require.NoError(t, srv.settings.Set(store.SettingMCPWriteEnabled, "true"))
}

// The exec tool is registered on the endpoint.
func TestMCPExec_ToolRegistered(t *testing.T) {
	srv := newMCPExecServer(t)
	session := execSession(t, srv.ts)

	tools, err := session.ListTools(context.Background(), nil)
	require.NoError(t, err)
	names := make([]string, 0, len(tools.Tools))
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
	}
	assert.Contains(t, names, "bloud_app_exec")
}

// The gate fails closed: with the write flag off the exec tool refuses and
// never calls the container service.
func TestMCPExec_WriteGateClosed(t *testing.T) {
	srv := newMCPExecServer(t)
	session := execSession(t, srv.ts)

	result := callTool(t, session, "bloud_app_exec", map[string]any{
		"app":     "immich",
		"command": []string{"echo", "hi"},
		"confirm": "immich",
	})
	assert.True(t, result.IsError)
	assert.Contains(t, toolErrorText(t, result), store.SettingMCPWriteEnabled)
	assert.Empty(t, srv.containers.ExecCalls, "a refused exec never runs the command")
	assert.Empty(t, srv.containers.InspectCalls, "a refused exec never inspects the container")
}

// The danger tier: a missing or wrong confirm refuses and never runs the
// command. The error names the target, not the presented value.
func TestMCPExec_Confirmation(t *testing.T) {
	srv := newMCPExecServer(t)
	enableExecWrites(t, srv)
	session := execSession(t, srv.ts)

	cases := []struct {
		name string
		args map[string]any
	}{
		{"missing_confirm", map[string]any{"app": "immich", "command": []string{"echo", "hi"}}},
		{"empty_confirm", map[string]any{"app": "immich", "command": []string{"echo", "hi"}, "confirm": ""}},
		{"wrong_case_confirm", map[string]any{"app": "immich", "command": []string{"echo", "hi"}, "confirm": "Immich"}},
		{"wrong_confirm", map[string]any{"app": "immich", "command": []string{"echo", "hi"}, "confirm": "multi"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			result := callTool(t, session, "bloud_app_exec", c.args)
			assert.True(t, result.IsError)
			assert.Contains(t, toolErrorText(t, result), "immich")
			assert.Empty(t, srv.containers.ExecCalls, "a refused exec never runs the command")
		})
	}
}

// An empty command refuses and never runs.
func TestMCPExec_EmptyCommand(t *testing.T) {
	srv := newMCPExecServer(t)
	enableExecWrites(t, srv)
	session := execSession(t, srv.ts)

	result := callTool(t, session, "bloud_app_exec", map[string]any{
		"app":     "immich",
		"command": []string{},
		"confirm": "immich",
	})
	assert.True(t, result.IsError)
	assert.Empty(t, srv.containers.ExecCalls)
}

// An app that is not installed refuses, and a container-less app refuses.
// Neither reaches the container service.
func TestMCPExec_AppResolutions(t *testing.T) {
	srv := newMCPExecServer(t)
	enableExecWrites(t, srv)
	session := execSession(t, srv.ts)

	result := callTool(t, session, "bloud_app_exec", map[string]any{
		"app":     "orphan",
		"command": []string{"echo", "hi"},
		"confirm": "orphan",
	})
	assert.True(t, result.IsError)
	assert.Contains(t, toolErrorText(t, result), "orphan")

	result = callTool(t, session, "bloud_app_exec", map[string]any{
		"app":     "headless",
		"command": []string{"echo", "hi"},
		"confirm": "headless",
	})
	assert.True(t, result.IsError)
	assert.Contains(t, toolErrorText(t, result), "headless")

	assert.Empty(t, srv.containers.ExecCalls)
	assert.Empty(t, srv.containers.InspectCalls)
}

// A stopped container refuses with a tool error and never runs the command.
func TestMCPExec_StoppedContainer(t *testing.T) {
	srv := newMCPExecServer(t)
	enableExecWrites(t, srv)
	srv.containers.State = container.State{Exists: true, Running: false}
	session := execSession(t, srv.ts)

	result := callTool(t, session, "bloud_app_exec", map[string]any{
		"app":     "immich",
		"command": []string{"echo", "hi"},
		"confirm": "immich",
	})
	assert.True(t, result.IsError)
	assert.Contains(t, toolErrorText(t, result), "apps-immich")
	assert.Empty(t, srv.containers.ExecCalls)
}

// A valid call returns the captured output and exit code, and calls the
// container service with the app's declared container name and the argv.
func TestMCPExec_ValidCall(t *testing.T) {
	srv := newMCPExecServer(t)
	enableExecWrites(t, srv)
	srv.containers.Result = containersvc.ExecResult{Stdout: "hi\n", Stderr: "", ExitCode: 0}
	session := execSession(t, srv.ts)

	result := callTool(t, session, "bloud_app_exec", map[string]any{
		"app":     "immich",
		"command": []string{"echo", "hi"},
		"confirm": "immich",
	})
	require.False(t, result.IsError)
	var doc appExecDoc
	structured(t, result, &doc)
	assert.Equal(t, "hi\n", doc.Stdout)
	assert.Equal(t, "", doc.Stderr)
	assert.Equal(t, 0, doc.ExitCode)

	require.Len(t, srv.containers.ExecCalls, 1)
	assert.Equal(t, "apps-immich", srv.containers.ExecCalls[0].Name)
	assert.Equal(t, []string{"echo", "hi"}, srv.containers.ExecCalls[0].Cmd)
}

// A non-zero exit code is a completed command result, not a transport
// error: the tool answers with the code.
func TestMCPExec_NonZeroExit(t *testing.T) {
	srv := newMCPExecServer(t)
	enableExecWrites(t, srv)
	srv.containers.Result = containersvc.ExecResult{Stdout: "", Stderr: "no such file", ExitCode: 127}
	session := execSession(t, srv.ts)

	result := callTool(t, session, "bloud_app_exec", map[string]any{
		"app":     "immich",
		"command": []string{"no-such-binary"},
		"confirm": "immich",
	})
	require.False(t, result.IsError, "a non-zero exit is a result, not a tool error")
	var doc appExecDoc
	structured(t, result, &doc)
	assert.Equal(t, 127, doc.ExitCode)
	assert.Equal(t, "no such file", doc.Stderr)
}

// A runtime failure that stops the command from starting is a tool error.
func TestMCPExec_TransportFailure(t *testing.T) {
	srv := newMCPExecServer(t)
	enableExecWrites(t, srv)
	srv.containers.ExecErr = assert.AnError
	session := execSession(t, srv.ts)

	result := callTool(t, session, "bloud_app_exec", map[string]any{
		"app":     "immich",
		"command": []string{"echo", "hi"},
		"confirm": "immich",
	})
	assert.True(t, result.IsError)
}

// A multi-container app with no explicit container argument execs into the
// last declared container, the same resolution the terminal handler uses.
func TestMCPExec_MultiContainerUsesLastDeclared(t *testing.T) {
	srv := newMCPExecServer(t)
	enableExecWrites(t, srv)
	srv.containers.Result = containersvc.ExecResult{Stdout: "ok", ExitCode: 0}
	session := execSession(t, srv.ts)

	result := callTool(t, session, "bloud_app_exec", map[string]any{
		"app":     "multi",
		"command": []string{"true"},
		"confirm": "multi",
	})
	require.False(t, result.IsError)
	require.Len(t, srv.containers.ExecCalls, 1)
	assert.Equal(t, "apps-multi-server", srv.containers.ExecCalls[0].Name)
}

// The activity event carries the tool name, the app name, and the command
// joined with spaces: the one audit exception that includes command values.
func TestMCPExec_ActivityEventIncludesCommand(t *testing.T) {
	srv := newMCPExecServer(t)
	enableExecWrites(t, srv)
	srv.containers.Result = containersvc.ExecResult{Stdout: "hi", ExitCode: 0}
	ch, cancel := srv.bus.Subscribe()
	defer cancel()
	session := execSession(t, srv.ts)

	result := callTool(t, session, "bloud_app_exec", map[string]any{
		"app":     "immich",
		"command": []string{"echo", "hello world"},
		"confirm": "immich",
	})
	require.False(t, result.IsError)

	select {
	case evt := <-ch:
		assert.Equal(t, eventbus.TypeActivity, evt.Type)
		require.NotNil(t, evt.Activity)
		assert.Equal(t, "mcp_tool", evt.Activity.Event)
		assert.Contains(t, evt.Activity.Detail, "bloud_app_exec")
		assert.Contains(t, evt.Activity.Detail, "immich")
		assert.Contains(t, evt.Activity.Detail, "echo hello world")
	case <-time.After(5 * time.Second):
		t.Fatal("no activity event published for the exec call")
	}
}
