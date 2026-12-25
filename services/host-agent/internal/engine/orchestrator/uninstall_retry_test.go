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
	containerruntime "github.com/bloud-os/bloud/services/host-agent/internal/container"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/graph"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// The uninstall used to log a container or configurator failure and delete the
// app row anyway, which orphaned whatever the failure left behind: a container
// with no row to repair it, a grid position pointing at a removed app. These
// tests pin the deferral rule: the row and the grid position survive a failed
// removal, and the next pass retries until every removal succeeds.

// retryTestRuntime is a container runtime whose Remove can be made to fail.
// Everything else is a no-op: the tests below drive convergeUninstalls
// directly, so no container is ever created or inspected.
type retryTestRuntime struct {
	removed []string
	// removeErr, when set, makes every container removal fail.
	removeErr error
}

func (r *retryTestRuntime) EnsureNetwork(context.Context, string) error { return nil }
func (r *retryTestRuntime) RemoveNetwork(context.Context, string) error { return nil }

func (r *retryTestRuntime) Ensure(context.Context, containerruntime.Spec) (containerruntime.EnsureResult, error) {
	return containerruntime.EnsureResult{}, nil
}

func (r *retryTestRuntime) Remove(_ context.Context, name string) error {
	r.removed = append(r.removed, name)
	return r.removeErr
}

func (r *retryTestRuntime) Inspect(context.Context, string) (containerruntime.State, error) {
	return containerruntime.State{}, nil
}

func (r *retryTestRuntime) ListContainers(context.Context) ([]containerruntime.ContainerInfo, error) {
	return nil, nil
}

func (r *retryTestRuntime) Exec(context.Context, string, []string) error { return nil }

// recordingPositionStore records every grid-position delete, so a test can
// tell a kept position from a deleted one.
type recordingPositionStore struct {
	deleted []string
}

func (p *recordingPositionStore) GetForUser(string) ([]store.Position, int, error) {
	return nil, 0, nil
}

func (p *recordingPositionStore) SetForUser(string, []store.Position, int) (int, error) {
	return 0, nil
}

func (p *recordingPositionStore) DeleteForElement(elementID, elementType string) error {
	p.deleted = append(p.deleted, elementID+":"+elementType)
	return nil
}

// newRetryHarness builds an orchestrator wired for convergeUninstalls: a
// one-container catalog app, a failing-capable runtime, a recording position
// store, and the in-memory app store. The optional remover, when given, is
// what the container node's configurator lookup returns; it must be registered
// before the catch-all because testify matches the first expectation that fits.
func newRetryHarness(t *testing.T, remover configurator.Configurator) (*Orchestrator, *FakeAppStore, *retryTestRuntime, *recordingPositionStore, *graph.Graph) {
	t.Helper()
	g := graph.New(graph.NewMapRepository())
	registry := new(MockConfiguratorRegistry)
	if remover != nil {
		registry.On("Get", "apps-myapp").Return(remover)
	}
	registry.On("Get", mock.Anything).Return(nil).Maybe()

	catalogCache := NewFakeCatalogCache()
	catalogCache.AddApp(&catalog.App{
		CatalogID:   "myapp",
		DisplayName: "MyApp",
		Version:     "1.0.0",
		Port:        8080,
		Containers: []catalog.ContainerDef{
			{Name: "apps-myapp", Image: "myapp:1.0"},
		},
	})

	runtime := &retryTestRuntime{}
	positions := &recordingPositionStore{}
	appStore := NewFakeAppStore()

	orch := NewOrchestrator(
		g,
		registry,
		catalogCache,
		t.TempDir(),
		newTestLogger(),
		OrchestratorConfig{
			Runtime: RuntimeConfig{Containers: runtime},
			Stores:  StoresConfig{AppStore: appStore, Positions: positions},
		},
	)
	return orch, appStore, runtime, positions, g
}

// seedUninstalling puts an app row in the store marked "uninstalling", the
// state the drain phase leaves behind when an uninstall intent arrives.
func seedUninstalling(t *testing.T, appStore *FakeAppStore, catalogID string) {
	t.Helper()
	appStore.AddApp(&store.InstalledApp{
		CatalogID:   catalogID,
		DisplayName: "MyApp",
		Version:     "1.0.0",
		Status:      store.AppStatusUninstalling,
	})
}

// runUninstalls drives one convergence pass over the store's uninstalling
// apps, the way convergeFromStores does.
func runUninstalls(t *testing.T, orch *Orchestrator, appStore *FakeAppStore) {
	t.Helper()
	runUninstallsWithPending(t, orch, appStore, map[string]bool{"myapp": true})
}

func runUninstallsWithPending(t *testing.T, orch *Orchestrator, appStore *FakeAppStore, pending map[string]bool) {
	t.Helper()
	apps, err := appStore.GetAll()
	require.NoError(t, err)
	appMap := make(map[string]*store.InstalledApp, len(apps))
	for _, app := range apps {
		appMap[app.CatalogID] = app
	}
	orch.convergeUninstalls(context.Background(), apps, appMap, pending)
}

// TestConvergeUninstalls_ContainerRemoveFailureDefersRowDeletion: a container
// removal error keeps the app row in "uninstalling" and keeps the grid
// position, so the next pass retries instead of orphaning the container.
func TestConvergeUninstalls_ContainerRemoveFailureDefersRowDeletion(t *testing.T) {
	orch, appStore, runtime, positions, g := newRetryHarness(t, nil)
	runtime.removeErr = errors.New("podman: container is locked")
	seedUninstalling(t, appStore, "myapp")
	require.NoError(t, g.AddNode("apps-myapp"))

	runUninstalls(t, orch, appStore)

	app, err := appStore.GetByCatalogID("myapp")
	require.NoError(t, err)
	require.NotNil(t, app, "a failed container removal must not delete the app row")
	assert.Equal(t, store.AppStatusUninstalling, app.Status, "the row stays in uninstalling for retry")
	require.Equal(t, []string{"apps-myapp"}, runtime.removed, "the removal was attempted")
	assert.Empty(t, positions.deleted, "the grid position must survive the failed removal")
	node, err := g.GetNode("apps-myapp")
	require.NoError(t, err)
	assert.NotNil(t, node, "the graph node survives for the retry")
}

// TestConvergeUninstalls_RemoverFailureDefersRowDeletion: a configurator
// Remover error defers the uninstall the same way a container error does.
func TestConvergeUninstalls_RemoverFailureDefersRowDeletion(t *testing.T) {
	remover := new(MockConfigurator)
	remover.On("Remove", mock.Anything, mock.Anything, mock.Anything).
		Return(errors.New("teardown refused"))
	orch, appStore, runtime, positions, g := newRetryHarness(t, remover)
	seedUninstalling(t, appStore, "myapp")
	require.NoError(t, g.AddNode("apps-myapp"))

	runUninstalls(t, orch, appStore)

	app, err := appStore.GetByCatalogID("myapp")
	require.NoError(t, err)
	require.NotNil(t, app, "a failed configurator removal must not delete the app row")
	assert.Equal(t, store.AppStatusUninstalling, app.Status, "the row stays in uninstalling for retry")
	assert.Empty(t, positions.deleted, "the grid position must survive the failed removal")
	assert.Empty(t, runtime.removed, "the container is not removed before its configurator succeeds")
}

// TestConvergeUninstalls_RetriesAfterRemoveRecovers: the deferred uninstall is
// self-healing. Once the removal succeeds, the next pass deletes the row, the
// grid position, and the graph node.
func TestConvergeUninstalls_RetriesAfterRemoveRecovers(t *testing.T) {
	orch, appStore, runtime, positions, g := newRetryHarness(t, nil)
	runtime.removeErr = errors.New("podman: container is locked")
	seedUninstalling(t, appStore, "myapp")
	require.NoError(t, g.AddNode("apps-myapp"))

	runUninstalls(t, orch, appStore)
	app, err := appStore.GetByCatalogID("myapp")
	require.NoError(t, err)
	require.NotNil(t, app, "first pass defers")

	// The failure clears; the next pass must finish the job.
	runtime.removeErr = nil
	runUninstalls(t, orch, appStore)

	app, err = appStore.GetByCatalogID("myapp")
	require.NoError(t, err)
	require.Nil(t, app, "the retry deletes the app row once removals succeed")
	require.Equal(t, []string{"myapp:" + string(store.ElementTypeApp)}, positions.deleted,
		"the grid position is deleted only after the removals succeed")
	node, err := g.GetNode("apps-myapp")
	require.NoError(t, err)
	require.Nil(t, node, "the graph node is deleted with the row")
}

// TestConvergeUninstalls_RetryKeepsClearDataChoice: the operator's delete-data
// choice is persisted on the row, so a deferred retry still deletes the app's
// state instead of degrading to keep-data on the next timer pass.
func TestConvergeUninstalls_RetryKeepsClearDataChoice(t *testing.T) {
	orch, appStore, runtime, _, _ := newRetryHarness(t, nil)
	appStore.AddApp(&store.InstalledApp{
		CatalogID:   "myapp",
		DisplayName: "MyApp",
		Version:     "1.0.0",
		Status:      store.AppStatusRunning,
		Port:        8080,
	})
	require.NoError(t, orch.appStore.SetClearData("myapp", false))
	// The operator submits delete-data. applyUninstallIntent persists the
	// choice, then a failure defers removal. The next pass carries no intent.
	orch.applyUninstallIntent(NewUninstallAppIntent("myapp", true), map[string]bool{})
	runtime.removeErr = errors.New("podman: container is locked")
	runUninstallsWithPending(t, orch, appStore, nil)

	app, err := appStore.GetByCatalogID("myapp")
	require.NoError(t, err)
	require.NotNil(t, app)
	assert.True(t, app.ClearData, "the delete-data choice survives the deferred pass")

	runtime.removeErr = nil
	runUninstallsWithPending(t, orch, appStore, nil)

	app, err = appStore.GetByCatalogID("myapp")
	require.NoError(t, err)
	require.Nil(t, app)
	_, statErr := os.Stat(filepath.Join(orch.dataDir, "apps", "myapp"))
	assert.True(t, os.IsNotExist(statErr), "the retry deletes the data directory the operator chose to remove")
}
