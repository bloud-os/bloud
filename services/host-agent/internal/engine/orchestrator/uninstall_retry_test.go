// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/dirs"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/graph"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// The uninstall tests here pin the deferral rule: a removal that fails keeps
// the app row in "uninstalling", keeps the grid position, and retries on the
// next pass. The row is the only anchor a retry can hang off; deleting it on
// a failed removal orphans whatever the pass could not take down, which is
// the leak this rule exists to prevent.

const (
	retryApp      = "testapp"
	retryNodeName = "apps-testapp-server"
)

// newRetryFixture wires an orchestrator for convergeUninstalls tests: one
// multi-container app in "uninstalling", a position store holding its grid
// row, and a container runtime the test programs per pass. The registry is
// passed in so a test can give a node a configurator with a failing Remove.
type retryFixture struct {
	orch      *Orchestrator
	apps      *FakeAppStore
	positions *FakePositionStore
	g         *graph.Graph
	runtime   *MockContainerRuntime
}

func newRetryFixture(t *testing.T, registry *MockConfiguratorRegistry) *retryFixture {
	t.Helper()

	apps := NewFakeAppStore()
	apps.AddApp(&store.InstalledApp{
		CatalogID:   retryApp,
		DisplayName: "Test App",
		Status:      store.AppStatusUninstalling,
	})

	cat := NewFakeCatalogCache()
	cat.AddApp(&catalog.App{
		CatalogID:   retryApp,
		DisplayName: "Test App",
		Containers: []catalog.ContainerDef{
			{Name: retryNodeName, Image: "test:1.0"},
		},
	})

	g := graph.New(graph.NewMapRepository())
	require.NoError(t, g.AddNode(retryNodeName))

	positions := NewFakePositionStore()
	positions.Seed(store.Position{ElementID: retryApp, ElementType: store.ElementTypeApp, W: 2, H: 2})

	runtime := new(MockContainerRuntime)

	orch := NewOrchestrator(
		g,
		registry,
		cat,
		t.TempDir(),
		newTestLogger(),
		OrchestratorConfig{
			Runtime: RuntimeConfig{Containers: runtime},
			Stores:  StoresConfig{AppStore: apps, Positions: positions},
		},
	)

	return &retryFixture{orch: orch, apps: apps, positions: positions, g: g, runtime: runtime}
}

// nilRegistry is the registry fixture tests that need no configurator: every
// node asks for it and gets nothing, so removal is the orchestrator's alone.
func nilRegistry(t *testing.T) *MockConfiguratorRegistry {
	t.Helper()
	registry := new(MockConfiguratorRegistry)
	registry.On("Get", mock.Anything).Return(nil).Maybe()
	return registry
}

// convergeUninstallOnce runs one convergence pass over the fixture's current
// store rows, the way convergeFromStores drives the uninstall step.
func (f *retryFixture) convergeUninstallOnce(t *testing.T) {
	t.Helper()
	appList, err := f.apps.GetAll()
	require.NoError(t, err)
	appMap := make(map[string]*store.InstalledApp, len(appList))
	for _, app := range appList {
		appMap[app.CatalogID] = app
	}
	f.orch.convergeUninstalls(context.Background(), appList, appMap)
}

// assertRowDeferred asserts the uninstall did not complete: the row is still
// there, still "uninstalling", the grid position is untouched, and the graph
// node survives so the retry starts from the same state.
func (f *retryFixture) assertRowDeferred(t *testing.T) {
	t.Helper()
	app, err := f.apps.GetByCatalogID(retryApp)
	require.NoError(t, err)
	require.NotNil(t, app, "the store row survives so the next pass can retry")
	assert.Equal(t, store.AppStatusUninstalling, app.Status)
	assert.Empty(t, f.positions.Deletes(), "no grid position is deleted before the removals succeed")
	rows, err := f.positions.GetForUser("anyone")
	require.NoError(t, err)
	assert.Len(t, rows, 1, "the grid position is kept for the retry")
	node, err := f.g.GetNode(retryNodeName)
	require.NoError(t, err)
	assert.NotNil(t, node, "the graph node is untouched: nothing was torn down halfway")
}

func TestConvergeUninstalls_ContainerRemoveFailureDefersRowDeletion(t *testing.T) {
	f := newRetryFixture(t, nilRegistry(t))
	f.runtime.On("Remove", mock.Anything, retryNodeName).Return(errors.New("podman socket down"))

	f.convergeUninstallOnce(t)

	f.assertRowDeferred(t)
	f.runtime.AssertExpectations(t)
}

func TestConvergeUninstalls_RemoverFailureDefersRowDeletion(t *testing.T) {
	// The specific expectation goes first: testify matches in insertion order,
	// and the catch-all below would otherwise swallow the node's call.
	registry := new(MockConfiguratorRegistry)
	remover := new(MockConfigurator)
	remover.On("Remove", mock.Anything, mock.Anything, mock.Anything).
		Return(errors.New("teardown script failed"))
	registry.On("Get", retryNodeName).Return(configurator.Configurator(remover))
	registry.On("Get", mock.Anything).Return(nil).Maybe()

	f := newRetryFixture(t, registry)
	f.runtime.On("Remove", mock.Anything, mock.Anything).Return(nil)

	f.convergeUninstallOnce(t)

	f.assertRowDeferred(t)
	// The container runtime is never reached: the configurator's teardown is
	// the first step of a node's removal.
	f.runtime.AssertNotCalled(t, "Remove", mock.Anything, mock.Anything)
}

func TestConvergeUninstalls_RetriesAfterRemoveRecovers(t *testing.T) {
	f := newRetryFixture(t, nilRegistry(t))
	f.runtime.On("Remove", mock.Anything, retryNodeName).
		Return(errors.New("podman socket down")).Once()
	f.runtime.On("Remove", mock.Anything, retryNodeName).Return(nil)

	f.convergeUninstallOnce(t)
	f.assertRowDeferred(t)

	// The next pass retries the same removal, and this time it lands.
	f.convergeUninstallOnce(t)

	app, err := f.apps.GetByCatalogID(retryApp)
	require.NoError(t, err)
	assert.Nil(t, app, "the row is deleted once the removal succeeds")
	assert.Equal(t, []string{store.ElementTypeApp + ":" + retryApp}, f.positions.Deletes(),
		"the grid position is deleted with the row")
	node, err := f.g.GetNode(retryNodeName)
	require.NoError(t, err)
	assert.Nil(t, node, "the graph node is removed with the app")
	f.runtime.AssertNumberOfCalls(t, "Remove", 2)
}

// The data-deletion choice survives the gap between two passes: the first
// attempt fails, the second reads the recorded choice back, and the retry
// still removes the data directory the operator asked to remove. This is the
// reason the choice lives in the settings table instead of in the pass that
// recorded it.
func TestConvergeUninstalls_ClearDataChoiceSurvivesTheRetry(t *testing.T) {
	dataDir := t.TempDir()
	appData := dirs.AppDataDir(dataDir, retryApp)
	require.NoError(t, os.MkdirAll(appData, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(appData, "state.json"), []byte("{}"), 0o600))

	apps := NewFakeAppStore()
	apps.AddApp(&store.InstalledApp{CatalogID: retryApp, DisplayName: "Test App", Status: store.AppStatusRunning})

	cat := NewFakeCatalogCache()
	cat.AddApp(&catalog.App{
		CatalogID:   retryApp,
		DisplayName: "Test App",
		Containers:  []catalog.ContainerDef{{Name: retryNodeName, Image: "test:1.0"}},
	})
	g := graph.New(graph.NewMapRepository())
	require.NoError(t, g.AddNode(retryNodeName))
	settings := NewFakeSettingsStore()
	runtime := new(MockContainerRuntime)

	orch := NewOrchestrator(g, nilRegistry(t), cat, dataDir, newTestLogger(), OrchestratorConfig{
		Runtime: RuntimeConfig{Containers: runtime},
		Stores:  StoresConfig{AppStore: apps, Settings: settings},
	})

	// Pass 1: the drain records the operator's clear-data choice, and the
	// removal fails, so the row stays "uninstalling".
	runtime.On("Remove", mock.Anything, retryNodeName).Return(errors.New("podman socket down")).Once()
	orch.applyIntents([]Intent{NewUninstallAppIntent(retryApp, true)})

	appList, err := apps.GetAll()
	require.NoError(t, err)
	orch.convergeUninstalls(context.Background(), appList, map[string]*store.InstalledApp{retryApp: appList[0]})

	app, err := apps.GetByCatalogID(retryApp)
	require.NoError(t, err)
	require.NotNil(t, app)
	assert.Equal(t, store.AppStatusUninstalling, app.Status, "the failed removal defers the uninstall")
	choice, err := settings.Get(store.UninstallClearDataPrefix + retryApp)
	require.NoError(t, err)
	assert.Equal(t, "true", choice, "the drain recorded the operator's choice")
	_, err = os.Stat(appData)
	assert.NoError(t, err, "the data directory survives the deferred pass")

	// Pass 2: the retry reads the choice back and removes the data directory.
	runtime.On("Remove", mock.Anything, retryNodeName).Return(nil)
	appList, err = apps.GetAll()
	require.NoError(t, err)
	orch.convergeUninstalls(context.Background(), appList, map[string]*store.InstalledApp{retryApp: appList[0]})

	_, err = os.Stat(appData)
	assert.True(t, os.IsNotExist(err), "the retried uninstall honors the recorded clear-data choice")
	choice, err = settings.Get(store.UninstallClearDataPrefix + retryApp)
	require.NoError(t, err)
	assert.Empty(t, choice, "the recorded choice is cleared when the uninstall completes")
}