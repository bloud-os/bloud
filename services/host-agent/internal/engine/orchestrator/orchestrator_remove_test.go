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
	"github.com/bloud-os/bloud/services/host-agent/internal/dirs"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/graph"
)

// newRemoveTestOrchestrator builds an orchestrator rooted at a temp data dir.
func newRemoveTestOrchestrator(t *testing.T, runtime containerruntime.Runtime) (*Orchestrator, *MockConfiguratorRegistry, string) {
	t.Helper()
	dataDir := t.TempDir()
	g := graph.New(graph.NewMapRepository())
	registry := new(MockConfiguratorRegistry)
	catalogCache := new(MockCatalogCache)
	orch := NewOrchestrator(
		g,
		registry,
		catalogCache,
		dataDir,
		newTestLogger(),
		OrchestratorConfig{Runtime: RuntimeConfig{Containers: runtime}},
	)
	return orch, registry, dataDir
}

// pathRemovalSpy wraps MockContainerRuntime with the runtime's optional
// PathRemover capability, recording the order in which the container removal
// and the data-directory removal happen.
type pathRemovalSpy struct {
	*MockContainerRuntime
	events []string
}

func (s *pathRemovalSpy) RemoveHostPath(_ context.Context, path string) error {
	s.events = append(s.events, "remove-host-path:"+path)
	return os.RemoveAll(path)
}

// TestRemoveMultiContainerApp_ClearData_RemovesDataAfterContainers covers the
// postgres-ownership case: the postgres image keeps its data as a non-root
// container user, leaving a mode-0700 volume directory on the host that the
// host-agent user cannot delete. The runtime removes the app data directory as
// the root of its user namespace, and it must do so only after the containers
// are gone: emptying the volumes while a container is still alive leaves the
// app free to write again as it shuts down (many images rewrite state files on
// SIGTERM), and those bytes are then unreachable to the host user.
func TestRemoveMultiContainerApp_ClearData_RemovesDataAfterContainers(t *testing.T) {
	mockRuntime := new(MockContainerRuntime)
	spy := &pathRemovalSpy{MockContainerRuntime: mockRuntime}
	orch, registry, dataDir := newRemoveTestOrchestrator(t, spy)

	pgName := "apps-affine-postgres"
	require.NoError(t, orch.graph.AddNode(pgName))
	registry.On("Get", pgName).Return(nil)

	// The app data volume, with content.
	pgData := filepath.Join(dirs.AppDataDir(dataDir, "affine"), "postgres")
	require.NoError(t, os.MkdirAll(pgData, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(pgData, "PG_VERSION"), []byte("16"), 0o600))

	mockRuntime.On("Remove", mock.Anything, pgName).
		Run(func(mock.Arguments) { spy.events = append(spy.events, "remove-container") }).
		Return(nil)

	defs := []catalog.ContainerDef{{
		Name:  pgName,
		Image: "docker.io/pgvector/pgvector:pg16",
		Volumes: []catalog.ContainerVolume{{
			Source:      "{{appDataDir}}/postgres",
			Destination: "/var/lib/postgresql/data",
		}},
	}}

	require.NoError(t, orch.removeMultiContainerApp(context.Background(), "affine", defs, true))

	require.Equal(t, []string{
		"remove-container",
		"remove-host-path:" + dirs.AppDataDir(dataDir, "affine"),
	}, spy.events, "the data directory is removed only after its containers are gone")
	_, err := os.Stat(dirs.AppDataDir(dataDir, "affine"))
	assert.True(t, os.IsNotExist(err), "app data directory should be fully removed")
	mockRuntime.AssertExpectations(t)
}

// TestRemoveMultiContainerApp_ClearData_FallsBackToHostRemoval verifies a
// runtime without the PathRemover capability still gets the host-side
// removal, which is enough for every host-owned directory.
func TestRemoveMultiContainerApp_ClearData_FallsBackToHostRemoval(t *testing.T) {
	mockRuntime := new(MockContainerRuntime)
	orch, registry, dataDir := newRemoveTestOrchestrator(t, mockRuntime)

	pgName := "apps-affine-postgres"
	require.NoError(t, orch.graph.AddNode(pgName))
	registry.On("Get", pgName).Return(nil)

	appData := dirs.AppDataDir(dataDir, "affine")
	require.NoError(t, os.MkdirAll(appData, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(appData, "config.json"), []byte("{}"), 0o600))

	mockRuntime.On("Remove", mock.Anything, pgName).Return(nil)

	defs := []catalog.ContainerDef{{Name: pgName, Image: "docker.io/pgvector/pgvector:pg16"}}

	require.NoError(t, orch.removeMultiContainerApp(context.Background(), "affine", defs, true))

	_, err := os.Stat(appData)
	assert.True(t, os.IsNotExist(err), "host-owned data should still be removed")
	mockRuntime.AssertExpectations(t)
}

// TestRemoveMultiContainerApp_KeepData_HoldsDirectory verifies clearData=false
// leaves the data directory alone.
func TestRemoveMultiContainerApp_KeepData_HoldsDirectory(t *testing.T) {
	mockRuntime := new(MockContainerRuntime)
	orch, registry, dataDir := newRemoveTestOrchestrator(t, mockRuntime)

	pgName := "apps-affine-postgres"
	require.NoError(t, orch.graph.AddNode(pgName))
	registry.On("Get", pgName).Return(nil)

	appData := dirs.AppDataDir(dataDir, "affine")
	require.NoError(t, os.MkdirAll(appData, 0o755))

	mockRuntime.On("Remove", mock.Anything, pgName).Return(nil)

	defs := []catalog.ContainerDef{{Name: pgName, Image: "docker.io/pgvector/pgvector:pg16"}}

	require.NoError(t, orch.removeMultiContainerApp(context.Background(), "affine", defs, false))

	_, err := os.Stat(appData)
	assert.NoError(t, err, "clearData=false must keep the data directory")
	mockRuntime.AssertExpectations(t)
}

// TestRemoveMultiContainerApp_ClearData_IgnoresForeignVolumes verifies
// volumes whose host source is outside the app data directory (e.g. shared
// media) are never touched: only the app data directory is removed.
func TestRemoveMultiContainerApp_ClearData_IgnoresForeignVolumes(t *testing.T) {
	mockRuntime := new(MockContainerRuntime)
	spy := &pathRemovalSpy{MockContainerRuntime: mockRuntime}
	orch, registry, dataDir := newRemoveTestOrchestrator(t, spy)

	mediaName := "apps-myapp"
	require.NoError(t, orch.graph.AddNode(mediaName))
	registry.On("Get", mediaName).Return(nil)

	mediaDir := filepath.Join(dataDir, "media", "movies")
	require.NoError(t, os.MkdirAll(mediaDir, 0o755))

	mockRuntime.On("Remove", mock.Anything, mediaName).Return(nil)

	defs := []catalog.ContainerDef{{
		Name:  mediaName,
		Image: "myapp:1.0",
		Volumes: []catalog.ContainerVolume{{
			Source:      "{{dataDir}}/media/movies",
			Destination: "/movies",
		}},
	}}

	require.NoError(t, orch.removeMultiContainerApp(context.Background(), "myapp", defs, true))

	_, err := os.Stat(mediaDir)
	assert.NoError(t, err, "foreign volume must not be deleted")
	assert.Equal(t, []string{"remove-host-path:" + dirs.AppDataDir(dataDir, "myapp")}, spy.events,
		"only the app data directory is handed to the runtime")
	mockRuntime.AssertExpectations(t)
}

// secretsSpy records the secret-scope delete into a shared event list, so a
// test can pin that the delete happens after the containers are gone. It
// implements the full AppSecretsProvider with no-ops: the removal path only
// ever calls DeleteAppSecrets.
type secretsSpy struct {
	events *[]string
}

func (s *secretsSpy) GenerateAppAdminPassword(string) (string, error) { return "", nil }
func (s *secretsSpy) GetAppSecret(string, string) string              { return "" }
func (s *secretsSpy) SetAppSecret(string, string, string) error       { return nil }
func (s *secretsSpy) SetAppContractValue(string, string, string, string) error {
	return nil
}
func (s *secretsSpy) GetAppContractValue(string, string, string) string { return "" }
func (s *secretsSpy) DeleteAppSecrets(appName string) error {
	*s.events = append(*s.events, "delete-secrets:"+appName)
	return nil
}

// newSecretsRemoveTestOrchestrator wires a secrets provider and a catalog
// cache into the removal test orchestrator.
func newSecretsRemoveTestOrchestrator(t *testing.T, runtime containerruntime.Runtime, catalogCache catalog.CacheInterface, secrets configurator.AppSecretsProvider) (*Orchestrator, *MockConfiguratorRegistry, string) {
	t.Helper()
	dataDir := t.TempDir()
	g := graph.New(graph.NewMapRepository())
	registry := new(MockConfiguratorRegistry)
	orch := NewOrchestrator(g, registry, catalogCache, dataDir, newTestLogger(),
		OrchestratorConfig{
			Runtime: RuntimeConfig{Containers: runtime},
			Stores:  StoresConfig{Secrets: secrets},
		})
	return orch, registry, dataDir
}

// TestRemoveMultiContainerApp_DeletesAppSecretsAfterRemoval pins the rule that
// the app's secret scope is dropped with the delete-data choice, only after
// its containers are gone: a credential that outlives the data that referenced
// it is a secret with nothing left to own it, and deleting it while a container
// is still shutting down races the app's own last writes. The keep-data half:
// preserved data can reference credentials the scope holds, so a keep-data
// uninstall keeps the scope, and the app stays reinstallable.
func TestRemoveMultiContainerApp_DeletesAppSecretsAfterRemoval(t *testing.T) {
	mockRuntime := new(MockContainerRuntime)
	var events []string
	catalogCache := NewFakeCatalogCache()
	orch, registry, _ := newSecretsRemoveTestOrchestrator(t, mockRuntime, catalogCache, &secretsSpy{events: &events})

	pgName := "apps-affine-postgres"
	require.NoError(t, orch.graph.AddNode(pgName))
	registry.On("Get", pgName).Return(nil)

	mockRuntime.On("Remove", mock.Anything, pgName).
		Run(func(mock.Arguments) { events = append(events, "remove-container") }).
		Return(nil)

	defs := []catalog.ContainerDef{{Name: pgName, Image: "docker.io/pgvector/pgvector:pg16"}}

	require.NoError(t, orch.removeMultiContainerApp(context.Background(), "affine", defs, true))

	assert.Equal(t, []string{"remove-container", "delete-secrets:affine"}, events,
		"the secret scope is deleted after the containers are gone")

	// The keep-data half: the same removal with clearData=false keeps the
	// scope, so a preserved install stays reinstallable.
	require.NoError(t, orch.removeMultiContainerApp(context.Background(), "affine", defs, false))
	assert.Equal(t, []string{"remove-container", "delete-secrets:affine", "remove-container"}, events,
		"a keep-data uninstall does not delete the secret scope")
	mockRuntime.AssertExpectations(t)
}

// TestRemoveMultiContainerApp_RemovesAppNetworksAndKeepsSharedNet pins the
// network rule: the app's own internal network is removed once its containers
// are gone, but the shared network (apps-net, which every routed app joins)
// and any network another catalog app also declares are kept.
func TestRemoveMultiContainerApp_RemovesAppNetworksAndKeepsSharedNet(t *testing.T) {
	mockRuntime := new(MockContainerRuntime)
	var removedNetworks []string
	mockRuntime.On("Remove", mock.Anything, mock.Anything).Return(nil)
	mockRuntime.On("RemoveNetwork", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) { removedNetworks = append(removedNetworks, args.String(1)) }).
		Return(nil)

	catalogCache := NewFakeCatalogCache()
	// Another app in the catalog declares shared-net, so it is not ours to
	// remove even though this app's container declares it too.
	catalogCache.AddApp(&catalog.App{
		CatalogID: "other", DisplayName: "Other", Version: "1.0.0",
		Containers: []catalog.ContainerDef{{Name: "apps-other", Image: "other:1.0", Networks: []string{"shared-net"}}},
	})

	orch, registry, _ := newSecretsRemoveTestOrchestrator(t, mockRuntime, catalogCache, nil)
	pgName := "apps-affine-postgres"
	require.NoError(t, orch.graph.AddNode(pgName))
	registry.On("Get", pgName).Return(nil)
	registry.On("Get", mock.Anything).Return(nil).Maybe()

	defs := []catalog.ContainerDef{
		{Name: pgName, Image: "docker.io/pgvector/pgvector:pg16", Network: "affine-internal"},
		{Name: "apps-affine", Image: "ghcr.io/toeverything/affine:1.0", Networks: []string{"affine-internal", "apps-net", "shared-net"}},
	}

	require.NoError(t, orch.removeMultiContainerApp(context.Background(), "affine", defs, false))

	assert.Equal(t, []string{"affine-internal"}, removedNetworks,
		"only the app's own network is removed; apps-net and the shared network are kept")
	mockRuntime.AssertExpectations(t)
}

// TestRemoveMultiContainerApp_InspectFailureKeepsNetwork pins the safety rule:
// a network the runtime cannot inspect is kept, and the failure defers the
// uninstall instead of being swallowed. The data directory is not touched,
// because the cleanup stops at the step that failed.
func TestRemoveMultiContainerApp_InspectFailureKeepsNetwork(t *testing.T) {
	mockRuntime := new(MockContainerRuntime)
	mockRuntime.On("Remove", mock.Anything, mock.Anything).Return(nil)
	mockRuntime.On("RemoveNetwork", mock.Anything, "affine-internal").
		Return(errors.New("inspect failed"))

	catalogCache := NewFakeCatalogCache()
	orch, registry, dataDir := newSecretsRemoveTestOrchestrator(t, mockRuntime, catalogCache, nil)
	pgName := "apps-affine-postgres"
	require.NoError(t, orch.graph.AddNode(pgName))
	registry.On("Get", pgName).Return(nil)

	appData := dirs.AppDataDir(dataDir, "affine")
	require.NoError(t, os.MkdirAll(appData, 0o755))

	defs := []catalog.ContainerDef{{Name: pgName, Image: "docker.io/pgvector/pgvector:pg16", Network: "affine-internal"}}

	err := orch.removeMultiContainerApp(context.Background(), "affine", defs, true)
	require.Error(t, err, "a network cleanup failure defers the uninstall")
	assert.Contains(t, err.Error(), "affine-internal")

	_, statErr := os.Stat(appData)
	assert.NoError(t, statErr, "the data directory is untouched when cleanup stops at the network")
	mockRuntime.AssertExpectations(t)
}
