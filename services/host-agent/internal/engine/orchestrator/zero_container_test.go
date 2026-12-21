// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/services/host-agent/internal/dirs"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/graph"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// The bloud-mcp app serves MCP from host-agent's own listener and declares no
// container. The plan for it (docs/plans/native-mcp-endpoint.md) gates the
// endpoint on verifying that a container-less user app converges, reports
// status, and removes cleanly. The orchestrator tolerates it in two functions
// (primaryContainerNode, allContainersRunning), but install, status, and
// removal were written with containers in mind, so the whole drive is asserted
// here rather than assumed.

// TestZeroContainerApp_InstallConvergesToRunning drives a container-less app
// through install and asserts the graph node reaches RUNNING and the store row
// follows it.
func TestZeroContainerApp_InstallConvergesToRunning(t *testing.T) {
	h := newConvergeHarness(t)
	h.addCatalogApp("bloud-mcp", "Bloud MCP", 0)

	h.orch.converge(context.Background(), []Intent{NewInstallAppIntent("bloud-mcp")})

	node, err := h.g.GetNode("bloud-mcp")
	require.NoError(t, err)
	require.NotNil(t, node, "a container-less app still gets a graph node under its own name")
	assert.Equal(t, graph.StatusRunning, node.ActualStatus,
		"a container-less app converges without a container phase")

	app, err := h.appStore.GetByCatalogID("bloud-mcp")
	require.NoError(t, err)
	require.NotNil(t, app)
	assert.Equal(t, store.AppStatusRunning, app.Status,
		"the store row follows the graph node to RUNNING")
}

// TestZeroContainerApp_Lifecycle_ConvergesThenRemoves drives the full user
// path: install converges to RUNNING, then uninstall removes the store row and
// the graph node.
func TestZeroContainerApp_Lifecycle_ConvergesThenRemoves(t *testing.T) {
	h := newConvergeHarness(t)
	h.addCatalogApp("bloud-mcp", "Bloud MCP", 0)

	h.orch.converge(context.Background(), []Intent{NewInstallAppIntent("bloud-mcp")})

	app, err := h.appStore.GetByCatalogID("bloud-mcp")
	require.NoError(t, err)
	require.NotNil(t, app)
	require.Equal(t, store.AppStatusRunning, app.Status)

	h.orch.converge(context.Background(), []Intent{NewUninstallAppIntent("bloud-mcp", true)})

	app, err = h.appStore.GetByCatalogID("bloud-mcp")
	require.NoError(t, err)
	assert.Nil(t, app, "the store row is removed")

	node, err := h.g.GetNode("bloud-mcp")
	require.NoError(t, err)
	assert.Nil(t, node, "the graph node is removed")
}

// seedAppData creates the app's private data directory with content, the state
// an app's own tree leaves behind. A container-less app never gets an
// ensureMountDirs call, so the test plants the directory the way an earlier
// run (or the app itself) would have.
func seedAppData(t *testing.T, dataDir, app string) string {
	t.Helper()
	appData := dirs.AppDataDir(dataDir, app)
	require.NoError(t, os.MkdirAll(appData, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(appData, "state.json"), []byte("{}"), 0o600))
	return appData
}

// TestZeroContainerApp_ClearData_RemovesDataDirectory pins that clearData
// means the same thing for a container-less app as for a container app: the
// delete-data choice removes $BLOUD_DATA_DIR/apps/<id>, not only the
// directories a container spec mounted.
func TestZeroContainerApp_ClearData_RemovesDataDirectory(t *testing.T) {
	dataDir := t.TempDir()
	h := newConvergeHarnessIn(t, dataDir)
	h.addCatalogApp("bloud-mcp", "Bloud MCP", 0)
	appData := seedAppData(t, dataDir, "bloud-mcp")

	h.orch.converge(context.Background(), []Intent{NewInstallAppIntent("bloud-mcp")})
	h.orch.converge(context.Background(), []Intent{NewUninstallAppIntent("bloud-mcp", true)})

	_, err := os.Stat(appData)
	assert.True(t, os.IsNotExist(err), "clear-data deletes the directory of a container-less app too")
}

// TestZeroContainerApp_KeepData_HoldsDataDirectory is the other half: the
// keep-data choice leaves the directory alone for a container-less app too.
func TestZeroContainerApp_KeepData_HoldsDataDirectory(t *testing.T) {
	dataDir := t.TempDir()
	h := newConvergeHarnessIn(t, dataDir)
	h.addCatalogApp("bloud-mcp", "Bloud MCP", 0)
	appData := seedAppData(t, dataDir, "bloud-mcp")

	h.orch.converge(context.Background(), []Intent{NewInstallAppIntent("bloud-mcp")})
	h.orch.converge(context.Background(), []Intent{NewUninstallAppIntent("bloud-mcp", false)})

	_, err := os.Stat(appData)
	assert.NoError(t, err, "keep-data holds the directory of a container-less app too")
}
