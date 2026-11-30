// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/graph"
	"github.com/bloud-os/bloud/services/host-agent/internal/hostset"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// The address is a settings row now, so a pass has to notice it moved.
//
// These two functions are that notice. `reconcileProvisionedAddress` runs before
// the lifecycle drive and names the nodes that hold the address;
// `recordProvisionedAddress` runs after it and closes the diff. Together they
// replace an intent that carried the change and its reset list with it, and the
// property that matters is the one an intent could not have: a re-provision that
// fails stays open and is retried, because nothing is recorded until the nodes
// that hold the address report RUNNING.

// addressHarness is an orchestrator with an installed SSO app, a settings row,
// and a counter for the dashboard OAuth re-ensure.
type addressHarness struct {
	orch     *Orchestrator
	g        *graph.Graph
	settings *fakeSettings
	apps     *FakeAppStore
	ensured  *int
}

func newAddressHarness(t *testing.T, currentURL, provisionedURL string) *addressHarness {
	t.Helper()

	public, err := hostset.ParsePublicURL(currentURL)
	require.NoError(t, err)

	g := graph.New(graph.NewMapRepository())
	apps := NewFakeAppStore()
	settings := newFakeSettings()
	require.NoError(t, settings.Set(store.SettingSSOProvisionedURL, provisionedURL))

	cats := NewFakeCatalogCache()
	cats.AddApp(&catalog.App{
		CatalogID:   "navidrome",
		DisplayName: "Navidrome",
		SSO:         catalog.SSO{Strategy: "forward-auth"},
		Containers:  []catalog.ContainerDef{{Name: "apps-navidrome"}},
	})
	require.NoError(t, apps.Install("navidrome", "Navidrome", "1", nil, nil))
	require.NoError(t, g.AddNode("apps-navidrome"))
	require.NoError(t, g.SetActualStatus("apps-navidrome", graph.StatusRunning, ""))

	// Authentik is installed on every real instance, and its server container is
	// the node that holds the provider's own addresses.
	require.NoError(t, apps.Install("authentik", "Authentik", "1", nil, nil))
	require.NoError(t, g.AddNode("apps-authentik-server"))
	require.NoError(t, g.SetActualStatus("apps-authentik-server", graph.StatusRunning, ""))

	ensured := 0
	orch := NewOrchestrator(
		g,
		new(MockConfiguratorRegistry),
		cats,
		"/tmp/bloud-test",
		newTestLogger(),
		OrchestratorConfig{
			Hosts:  HostsConfig{Hosts: hostset.Static(hostset.New(public)), OnHostsChanged: func() { ensured++ }},
			Stores: StoresConfig{AppStore: apps, Settings: settings},
		},
	)
	return &addressHarness{orch: orch, g: g, settings: settings, apps: apps, ensured: &ensured}
}

func (h *addressHarness) status(t *testing.T, node string) graph.NodeStatus {
	t.Helper()
	n, err := h.g.GetNode(node)
	require.NoError(t, err)
	return n.ActualStatus
}

func (h *addressHarness) provisioned(t *testing.T) string {
	t.Helper()
	value, err := h.settings.Get(store.SettingSSOProvisionedURL)
	require.NoError(t, err)
	return value
}

// converge parks every SSO-dependent node back at RUNNING, which is what a pass
// that finished does.
func (h *addressHarness) converge(t *testing.T) {
	t.Helper()
	for _, node := range h.orch.ssoDependentNodes() {
		require.NoError(t, h.g.SetActualStatus(node, graph.StatusRunning, ""))
	}
}

// A moved address drops every SSO-dependent node back to INITIALIZING and asks
// for the dashboard client to be re-ensured. Nothing is recorded yet.
func TestReconcileProvisionedAddress_ResetsTheNodesThatHoldTheAddress(t *testing.T) {
	h := newAddressHarness(t, "https://bloud.example.com", "http://localhost:8080")

	h.orch.reconcileProvisionedAddress()

	assert.Equal(t, graph.StatusInitializing, h.status(t, "apps-navidrome"))
	assert.Equal(t, 1, *h.ensured, "the dashboard OAuth client is not a graph node, so it is re-ensured here")
	assert.Equal(t, "http://localhost:8080", h.provisioned(t),
		"the diff stays open until the nodes converge")
}

// The same address is not a change: no reset, no re-ensure, no write. A pass runs
// every minute, so this comparison is what keeps an idle instance idle.
func TestReconcileProvisionedAddress_WhenNothingMoved(t *testing.T) {
	h := newAddressHarness(t, "https://bloud.example.com", "https://bloud.example.com")

	h.orch.reconcileProvisionedAddress()

	assert.Equal(t, graph.StatusRunning, h.status(t, "apps-navidrome"))
	assert.Equal(t, 0, *h.ensured)
}

// An app that does not delegate its login holds no address, so a move leaves it
// alone. Resetting it would restart a healthy app for nothing.
func TestReconcileProvisionedAddress_LeavesNonSsoAppsAlone(t *testing.T) {
	h := newAddressHarness(t, "https://bloud.example.com", "http://localhost:8080")
	h.apps.mu.Lock()
	delete(h.apps.apps, "navidrome")
	h.apps.mu.Unlock()

	h.orch.reconcileProvisionedAddress()

	assert.Equal(t, graph.StatusRunning, h.status(t, "apps-navidrome"))
	assert.Equal(t, 1, *h.ensured, "the dashboard client still holds the address")
}

// Recording closes the diff once every node that holds the address is RUNNING.
func TestRecordProvisionedAddress_OnceTheNodesConverge(t *testing.T) {
	h := newAddressHarness(t, "https://bloud.example.com", "http://localhost:8080")

	h.orch.recordProvisionedAddress()

	assert.Equal(t, "https://bloud.example.com", h.provisioned(t))
}

// A node that did not come back keeps the diff open. The next pass resets it
// again, which is the whole reason the record is a separate step.
func TestRecordProvisionedAddress_WaitsForANodeThatDidNotConverge(t *testing.T) {
	h := newAddressHarness(t, "https://bloud.example.com", "http://localhost:8080")
	require.NoError(t, h.g.SetActualStatus("apps-navidrome", graph.StatusError, "health check failed"))

	h.orch.recordProvisionedAddress()

	assert.Equal(t, "http://localhost:8080", h.provisioned(t),
		"an identity provider that still names the old address is not converged")
}

// The full round trip: a move resets, a convergence records, and the pass after
// that finds nothing to do.
func TestAddressChangeReconcilesOnceAndStops(t *testing.T) {
	h := newAddressHarness(t, "https://bloud.example.com", "http://localhost:8080")

	h.orch.reconcileProvisionedAddress()
	require.Equal(t, graph.StatusInitializing, h.status(t, "apps-navidrome"))
	h.converge(t)
	h.orch.recordProvisionedAddress()

	*h.ensured = 0
	h.orch.reconcileProvisionedAddress()

	assert.Equal(t, graph.StatusRunning, h.status(t, "apps-navidrome"))
	assert.Equal(t, 0, *h.ensured, "a settled address must not re-provision on every pass")
}
