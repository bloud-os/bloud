// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/graph"
)

// TestRevokeTrackerFiresExactlyOnce pins the consume-once semantics.
//
// A revoke that stayed pending would log every user out on every resync, which
// turns a one-time control into a recurring denial of service against the app's
// own users. take() removing the entry is the whole guarantee, so it is
// asserted directly rather than trusted.
func TestRevokeTrackerFiresExactlyOnce(t *testing.T) {
	tracker := newRevokeTracker()

	assert.False(t, tracker.take("hermes-webui"), "nothing requested yet")

	tracker.request("hermes-webui")
	assert.True(t, tracker.take("hermes-webui"), "the request must fire once")
	assert.False(t, tracker.take("hermes-webui"), "and only once")
}

// TestRevokeTrackerIsPerApp proves one app's revoke cannot be consumed by
// another, which would log out the wrong app's users.
func TestRevokeTrackerIsPerApp(t *testing.T) {
	tracker := newRevokeTracker()
	tracker.request("hermes-webui")

	assert.False(t, tracker.take("affine"), "a revoke for one app is not a revoke for another")
	assert.True(t, tracker.take("hermes-webui"))
}

// TestRevokeTrackerIgnoresEmptyNames keeps a malformed intent from creating an
// entry keyed on nothing.
func TestRevokeTrackerIgnoresEmptyNames(t *testing.T) {
	tracker := newRevokeTracker()
	tracker.request("")
	assert.False(t, tracker.take(""))
}

// TestRevokeTrackerNilSafe matches the nil-tolerance the rest of the engine
// assumes for optional collaborators.
func TestRevokeTrackerNilSafe(t *testing.T) {
	var tracker *revokeTracker
	require.NotPanics(t, func() {
		tracker.request("hermes-webui")
		assert.False(t, tracker.take("hermes-webui"))
	})
}

// TestApplyRevokeIntentRecordsTheRequest covers the drain-phase entry point.
func TestApplyRevokeIntentRecordsTheRequest(t *testing.T) {
	o := &Orchestrator{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	o.applyRevokeClientSessionsIntent(NewRevokeClientSessionsIntent("hermes-webui"))
	require.NotNil(t, o.sessionRevokes)
	assert.True(t, o.sessionRevokes.take("hermes-webui"))

	// An empty app name records nothing rather than a wildcard entry.
	empty := &Orchestrator{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	empty.applyRevokeClientSessionsIntent(NewRevokeClientSessionsIntent(""))
	assert.Nil(t, empty.sessionRevokes)
}

// --- the capability the client-credentials surface asks about ---

// revokingConfigurator implements NodeLifecycle and SessionRevoker, the shape
// hermes-webui and podly have: Bloud can clear their session store through the
// host.
type revokingConfigurator struct{ plainConfigurator }

func (revokingConfigurator) RevokeSessions(context.Context, *configurator.AppState) error {
	return nil
}

// TestCanRevokeClientSessionsFollowsTheConfigurator is the assertion behind
// every "every device will be logged out" sentence in the UI.
//
// The answer is derived from the registry, so an app that implements no
// SessionRevoker reports false and the surface stops promising a lockout it
// cannot perform. Hindsight is the app that made this necessary: its Control
// Plane keeps sessions inside the container, nothing in its configurator clears
// them, and a rotate used to claim every device was signed out anyway.
func TestCanRevokeClientSessionsFollowsTheConfigurator(t *testing.T) {
	t.Run("a single-container app whose configurator revokes", func(t *testing.T) {
		to := newTestOrchestrator()
		// With no catalog the app's node is its own name, which is also what
		// createGraphNodes does for an app that declares no containers.
		to.registry.On("Get", "hermes-webui").Return(revokingConfigurator{})

		assert.True(t, to.orch.CanRevokeClientSessions("hermes-webui"))
	})

	t.Run("a multi-container app whose configurator does not", func(t *testing.T) {
		// Hindsight's shape: three container nodes, one app, no revoker.
		cat := new(MockCatalogCache)
		cat.On("Get", "hindsight").Return(&catalog.App{
			CatalogID: "hindsight",
			Containers: []catalog.ContainerDef{
				{Name: "apps-hindsight-postgres", Image: "pgvector/pgvector:pg16"},
				{Name: "apps-hindsight", Image: "hindsight:1.0.0-slim"},
				{Name: "apps-hindsight-gate", Image: "nginx:1.29-alpine"},
			},
		}, nil)

		to := newTestOrchestratorWithCatalog(cat)
		for _, name := range []string{"apps-hindsight-postgres", "apps-hindsight", "apps-hindsight-gate"} {
			to.registry.On("Get", name).Return(plainConfigurator{})
		}

		assert.False(t, to.orch.CanRevokeClientSessions("hindsight"))
	})

	t.Run("the revoker sits on a secondary node", func(t *testing.T) {
		cat := new(MockCatalogCache)
		cat.On("Get", "hermes-webui").Return(&catalog.App{
			CatalogID: "hermes-webui",
			Containers: []catalog.ContainerDef{
				{Name: "apps-hermes-webui-sidecar", Image: "sidecar:1"},
				{Name: "apps-hermes-webui", Image: "hermes-webui:1"},
			},
		}, nil)

		to := newTestOrchestratorWithCatalog(cat)
		to.registry.On("Get", "apps-hermes-webui-sidecar").Return(plainConfigurator{})
		to.registry.On("Get", "apps-hermes-webui").Return(revokingConfigurator{})

		assert.True(t, to.orch.CanRevokeClientSessions("hermes-webui"),
			"a multi-container app is asked about as a whole, not node by node")
	})

	t.Run("no configurator at all", func(t *testing.T) {
		to := newTestOrchestrator()
		to.registry.On("Get", "hindsight").Return(nil)

		assert.False(t, to.orch.CanRevokeClientSessions("hindsight"))
	})

	t.Run("an app that is not installed", func(t *testing.T) {
		to := newTestOrchestrator()
		to.registry.On("Get", "hermes-webui").Return(revokingConfigurator{})
		to.registry.On("Get", "affine").Return(plainConfigurator{})

		assert.False(t, to.orch.CanRevokeClientSessions("affine"),
			"one app's revoker is not another app's")
		to.registry.AssertNotCalled(t, "Get", "hermes-webui",
			"the question must be answered from the app's own nodes")
	})
}

// newTestOrchestratorWithCatalog is newTestOrchestrator with a catalog, which is
// what decides how an app's nodes are named.
func newTestOrchestratorWithCatalog(cat catalog.CacheInterface) *testOrchestrator {
	g := graph.New(graph.NewMapRepository())
	registry := new(MockConfiguratorRegistry)
	orch := NewOrchestrator(
		g,
		registry,
		cat,
		"/tmp/bloud-test",
		newTestLogger(),
		OrchestratorConfig{Tuning: TuningConfig{HealthCheckTimeout: 100 * time.Millisecond}},
	)
	return &testOrchestrator{orch: orch, g: g, registry: registry}
}
