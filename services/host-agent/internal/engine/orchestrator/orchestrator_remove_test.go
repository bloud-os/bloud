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
	// The uninstall path reads the catalog to tell an app-owned network from
	// a shared one; an empty catalog means nothing is shared.
	catalogCache.On("GetAll").Return([]*catalog.App{}, nil).Maybe()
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

// orderedRuntimeSpy records each container removal in a shared event list, so
// a test can pin that a later cleanup step ran only after the containers were
// gone.
type orderedRuntimeSpy struct {
	*MockContainerRuntime
	events *[]string
}

func (s *orderedRuntimeSpy) Remove(ctx context.Context, name string) error {
	*s.events = append(*s.events, "remove-container:"+name)
	return s.MockContainerRuntime.Remove(ctx, name)
}

// orderedSecretsSpy records each secret-scope deletion in the same shared
// event list the runtime spy writes to.
type orderedSecretsSpy struct {
	*fakeSecrets
	events *[]string
}

func (s *orderedSecretsSpy) DeleteAppSecrets(appName string) error {
	*s.events = append(*s.events, "delete-secrets:"+appName)
	return s.fakeSecrets.DeleteAppSecrets(appName)
}

// newSecretsTestOrchestrator builds an orchestrator rooted at a temp data dir
// with a secrets store wired, for the tests that assert what happens to the
// app's secret scope on removal.
func newSecretsTestOrchestrator(t *testing.T, runtime containerruntime.Runtime, secrets configurator.AppSecretsProvider) (*Orchestrator, *MockConfiguratorRegistry, string) {
	t.Helper()
	dataDir := t.TempDir()
	g := graph.New(graph.NewMapRepository())
	registry := new(MockConfiguratorRegistry)
	registry.On("Get", mock.Anything).Return(nil).Maybe()
	orch := NewOrchestrator(
		g,
		registry,
		NewFakeCatalogCache(),
		dataDir,
		newTestLogger(),
		OrchestratorConfig{
			Runtime: RuntimeConfig{Containers: runtime},
			Stores:  StoresConfig{Secrets: secrets},
		},
	)
	return orch, registry, dataDir
}

// TestRemoveMultiContainerApp_DeletesAppSecretsAfterRemoval covers the leak:
// a removed app's credentials sat in the secrets file with nothing left to
// own them. The scope is deleted once the containers are gone, because until
// then a credential could still be read by a running container.
func TestRemoveMultiContainerApp_DeletesAppSecretsAfterRemoval(t *testing.T) {
	var events []string
	mockRuntime := new(MockContainerRuntime)
	mockRuntime.On("Remove", mock.Anything, "apps-affine-server").Return(nil)
	runtimeSpy := &orderedRuntimeSpy{MockContainerRuntime: mockRuntime, events: &events}

	secrets := &orderedSecretsSpy{fakeSecrets: newFakeSecrets(), events: &events}
	secrets.publish("affine", "oauthClientSecret", "s3cret")

	orch, _, _ := newSecretsTestOrchestrator(t, runtimeSpy, secrets)
	require.NoError(t, orch.graph.AddNode("apps-affine-server"))

	defs := []catalog.ContainerDef{{Name: "apps-affine-server", Image: "docker.io/authentik/authentik:2024.10"}}

	require.NoError(t, orch.removeMultiContainerApp(context.Background(), "affine", defs, false))

	assert.Equal(t, []string{"remove-container:apps-affine-server", "delete-secrets:affine"}, events,
		"the secret scope is deleted only after its containers are gone")
	assert.Empty(t, secrets.GetAppSecret("affine", "oauthClientSecret"), "the scope is gone")
	mockRuntime.AssertExpectations(t)
}

// TestRemoveMultiContainerApp_RemovesAppNetworksAndKeepsSharedNet covers the
// network half of the reclaim: an app-owned internal network goes with the
// app, and a network another catalog app also declares (apps-net is the
// standing case) is kept.
func TestRemoveMultiContainerApp_RemovesAppNetworksAndKeepsSharedNet(t *testing.T) {
	mockRuntime := new(MockContainerRuntime)
	mockRuntime.On("Remove", mock.Anything, "apps-affine-server").Return(nil)
	mockRuntime.On("RemoveNetwork", mock.Anything, "affine-internal").Return(nil)
	mockRuntime.On("RemoveNetwork", mock.Anything, "apps-net").Return(nil)

	cat := NewFakeCatalogCache()
	// Another catalog app declares apps-net, which makes it shared: removing
	// it on this app's uninstall would break that app.
	cat.AddApp(&catalog.App{
		CatalogID: "jellyfin",
		Containers: []catalog.ContainerDef{
			{Name: "apps-jellyfin", Image: "lscr.io/linuxserver/jellyfin:10.10", Network: "apps-net"},
		},
	})

	orch, _, _ := newSecretsTestOrchestrator(t, mockRuntime, nil)
	orch.catalog = cat
	require.NoError(t, orch.graph.AddNode("apps-affine-server"))

	defs := []catalog.ContainerDef{{
		Name:     "apps-affine-server",
		Image:    "docker.io/authentik/authentik:2024.10",
		Network:  "apps-net",
		Networks: []string{"affine-internal"},
	}}

	require.NoError(t, orch.removeMultiContainerApp(context.Background(), "affine", defs, false))

	mockRuntime.AssertCalled(t, "RemoveNetwork", mock.Anything, "affine-internal")
	mockRuntime.AssertNotCalled(t, "RemoveNetwork", mock.Anything, "apps-net")
}

// TestRemoveMultiContainerApp_NetworkRemoveFailureKeepsNetwork covers the
// runtime's refusal: a network that still has containers attached (or that
// cannot be read) is not removed, and the failed step defers the uninstall
// instead of being logged and passed over. Nothing later in the removal runs:
// the data directory survives the failed pass.
func TestRemoveMultiContainerApp_NetworkRemoveFailureKeepsNetwork(t *testing.T) {
	mockRuntime := new(MockContainerRuntime)
	mockRuntime.On("Remove", mock.Anything, "apps-affine-server").Return(nil)
	mockRuntime.On("RemoveNetwork", mock.Anything, "affine-internal").
		Return(errors.New("network is being used"))

	orch, _, dataDir := newSecretsTestOrchestrator(t, mockRuntime, nil)
	require.NoError(t, orch.graph.AddNode("apps-affine-server"))

	appData := dirs.AppDataDir(dataDir, "affine")
	require.NoError(t, os.MkdirAll(appData, 0o755))

	defs := []catalog.ContainerDef{{
		Name:    "apps-affine-server",
		Image:   "docker.io/authentik/authentik:2024.10",
		Network: "affine-internal",
	}}

	err := orch.removeMultiContainerApp(context.Background(), "affine", defs, true)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "affine-internal", "the failure names the network it could not remove")
	_, statErr := os.Stat(appData)
	assert.NoError(t, statErr, "the data directory is untouched when the network step fails")
}
