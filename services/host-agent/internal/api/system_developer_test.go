// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/orchestrator"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// The system info routes are behind the session middleware: the developer
// graph reports container names, topology, and lifecycle phases, and status
// and storage report the host. A public caller gets 401; a signed-in user
// gets what the UI renders.
func TestSystemHTTP_RequiresSession(t *testing.T) {
	server := newAuthTestServer(t, nil)
	const public = "203.0.113.9:5555"
	routes := []string{"/api/system/developer", "/api/system/status", "/api/system/storage"}

	for _, path := range routes {
		w := do(t, server, http.MethodGet, path, public, nil)
		require.Equal(t, http.StatusUnauthorized, w.Code, "%s without a session", path)
	}

	cookie := newSession(t, server, "alice", store.RoleMember)
	for _, path := range routes {
		w := do(t, server, http.MethodGet, path, public, nil, cookie)
		require.Equal(t, http.StatusOK, w.Code, "%s with a valid session", path)
	}
}

// containerGraph puts a multi-container app in the store and its catalog entry
// in the cache, then hands back the graph built from the given node states.
func containerGraph(t *testing.T, states map[string]orchestrator.NodeState) developerGraph {
	t.Helper()
	mod := newSystemModule(t, systemModuleOpts{})
	mod.appStore.(*FakeAppStore).AddApp(&store.InstalledApp{
		CatalogID: "immich", DisplayName: "Immich", Status: "running",
	})
	mod.catalog.(*FakeCatalogCache).AddApp(&catalog.App{
		CatalogID:   "immich",
		DisplayName: "Immich",
		Containers: []catalog.ContainerDef{
			{Name: "apps-immich-postgres"},
			{Name: "apps-immich-server", DependsOn: []string{"apps-immich-postgres"}},
		},
	})
	mod.orch.(*fakeSystemOrchestrator).states = states
	return fetchDeveloperGraph(t, mod)
}

func graphNodeByName(nodes []graphNode, name string) (graphNode, bool) {
	for _, n := range nodes {
		if n.ID == name {
			return n, true
		}
	}
	return graphNode{}, false
}

// The app is not a node the engine drives, so its phase is whichever container
// is furthest behind: an app with one container still starting is starting, and
// saying "running" because the other one is up would be the graph claiming a
// convergence that has not happened.
func TestSystemHTTP_DeveloperGraph_AppNodeRollsUpItsContainers(t *testing.T) {
	resp := containerGraph(t, map[string]orchestrator.NodeState{
		"apps-immich-postgres": {Phase: "running", Target: "running"},
		"apps-immich-server":   {Phase: "starting", Target: "running", InFlight: true},
	})

	app, ok := graphNodeByName(resp.Nodes, "immich")
	require.True(t, ok)
	assert.Equal(t, "starting", app.Phase)
	assert.True(t, app.InFlight, "the app is in flight while any container is")
	assert.Empty(t, app.Reason)
}

// A failed container wins the rollup even when another is further along, and
// its reason travels with it: that text is the only answer to "why is this
// stuck" that does not require reading the log.
func TestSystemHTTP_DeveloperGraph_AppNodeRollsUpTheFailure(t *testing.T) {
	resp := containerGraph(t, map[string]orchestrator.NodeState{
		"apps-immich-postgres": {Phase: "failed", Reason: "image pull: dial tcp: i/o timeout"},
		"apps-immich-server":   {Phase: "starting"},
	})

	app, ok := graphNodeByName(resp.Nodes, "immich")
	require.True(t, ok)
	assert.Equal(t, "failed", app.Phase)
	assert.Equal(t, "image pull: dial tcp: i/o timeout", app.Reason)
	assert.False(t, app.InFlight, "an errored node is stalled, not being worked on")
}

// With every container at its target the app is done: nothing is in flight, and
// the steady-state picture has to be distinguishable from a pass in progress.
func TestSystemHTTP_DeveloperGraph_AppNodeSettledWhenContainersAre(t *testing.T) {
	resp := containerGraph(t, map[string]orchestrator.NodeState{
		"apps-immich-postgres": {Phase: "running", Target: "running"},
		"apps-immich-server":   {Phase: "running", Target: "running"},
	})

	app, ok := graphNodeByName(resp.Nodes, "immich")
	require.True(t, ok)
	assert.Equal(t, "running", app.Phase)
	assert.False(t, app.InFlight)
}

// A container node carries the live phase, the reason it stopped, and whether
// the engine has it in hand, which is what lets the graph light up the current
// node instead of the whole canvas at once.
func TestSystemHTTP_DeveloperGraph_ContainerNodesCarryLiveState(t *testing.T) {
	resp := containerGraph(t, map[string]orchestrator.NodeState{
		"apps-immich-postgres": {Phase: "running", Target: "running"},
		"apps-immich-server": {
			Phase: "configuring", Target: "running",
			Reason: "postgres not reachable", InFlight: true,
		},
	})

	server, ok := graphNodeByName(resp.Nodes, "apps-immich-server")
	require.True(t, ok)
	assert.Equal(t, "configuring", server.Phase)
	assert.Equal(t, "postgres not reachable", server.Reason)
	assert.True(t, server.InFlight)

	postgres, ok := graphNodeByName(resp.Nodes, "apps-immich-postgres")
	require.True(t, ok)
	assert.Equal(t, "running", postgres.Phase)
	assert.False(t, postgres.InFlight)
}

// With no engine wired the nodes keep their stored status and claim no phase of
// their own, so the display falls back rather than inventing a lifecycle.
func TestSystemHTTP_DeveloperGraph_NodesWithoutAnEngineReportNoPhase(t *testing.T) {
	mod := newSystemModule(t, systemModuleOpts{})
	mod.orch = nil
	mod.appStore.(*FakeAppStore).AddApp(&store.InstalledApp{
		CatalogID: "immich", DisplayName: "Immich", Status: "running",
	})

	resp := fetchDeveloperGraph(t, mod)

	node, ok := graphNodeByName(resp.Nodes, "immich")
	require.True(t, ok)
	assert.Equal(t, "running", node.Status)
	assert.Empty(t, node.Phase)
	assert.False(t, node.InFlight)
}

// fakeEdgeRevisions is the narrow revision read the developer graph needs.
type fakeEdgeRevisions struct {
	rows []*store.IntegrationRevision
	err  error
}

func (f *fakeEdgeRevisions) GetByConsumer(consumer string) ([]*store.IntegrationRevision, error) {
	if f.err != nil {
		return nil, f.err
	}
	var out []*store.IntegrationRevision
	for _, row := range f.rows {
		if row.Consumer == consumer {
			out = append(out, row)
		}
	}
	return out, nil
}

func graphEdgeBetween(edges []graphEdge, source, target string) (graphEdge, bool) {
	for _, edge := range edges {
		if edge.Source == source && edge.Target == target {
			return edge, true
		}
	}
	return graphEdge{}, false
}

// ssoConsumerWithProvider installs one app that consumes sso from another
// installed app, the shape the edge-state tests seed a revision row for.
func ssoConsumerWithProvider(mod *systemModule) {
	mod.appStore.(*FakeAppStore).AddApp(&store.InstalledApp{
		CatalogID: "jellyfin", DisplayName: "Jellyfin", Status: "running",
	})
	mod.appStore.(*FakeAppStore).AddApp(&store.InstalledApp{
		CatalogID: "authentik", DisplayName: "Authentik", Status: "running",
	})
	mod.catalog.(*FakeCatalogCache).AddApp(&catalog.App{
		CatalogID:   "jellyfin",
		DisplayName: "Jellyfin",
		Integrations: map[string]catalog.Integration{
			"sso": {Compatible: []catalog.CompatibleApp{{App: "authentik"}}},
		},
	})
}

func TestSystemHTTP_DeveloperGraph_EdgeCarriesSeededRevisionState(t *testing.T) {
	now := time.Now().UTC()
	appliedAt := now.Add(-2 * time.Minute).Format(time.RFC3339)
	verifiedAt := now.Add(-time.Minute).Format(time.RFC3339)
	mod := newSystemModule(t, systemModuleOpts{
		revisions: &fakeEdgeRevisions{rows: []*store.IntegrationRevision{{
			Consumer: "jellyfin", Contract: "sso", Provider: "authentik",
			Desired: "hash-a", Applied: "hash-a",
			AppliedAt: appliedAt, VerifiedAt: verifiedAt,
		}}},
	})
	ssoConsumerWithProvider(mod)

	resp := fetchDeveloperGraph(t, mod)

	edge, ok := graphEdgeBetween(resp.Edges, "jellyfin", "authentik")
	require.True(t, ok)
	assert.Equal(t, "verified", edge.State)
	assert.Equal(t, appliedAt, edge.AppliedAt)
	assert.Equal(t, verifiedAt, edge.VerifiedAt)
}

func TestSystemHTTP_DeveloperGraph_FailedEdgeExposesLastErrorAsReason(t *testing.T) {
	now := time.Now().UTC()
	mod := newSystemModule(t, systemModuleOpts{
		revisions: &fakeEdgeRevisions{rows: []*store.IntegrationRevision{{
			Consumer: "jellyfin", Contract: "sso", Provider: "authentik",
			Desired: "hash-a", Applied: "hash-a",
			AppliedAt: now.Add(-time.Minute).Format(time.RFC3339),
			LastError: "connection refused",
		}}},
	})
	ssoConsumerWithProvider(mod)

	resp := fetchDeveloperGraph(t, mod)

	edge, ok := graphEdgeBetween(resp.Edges, "jellyfin", "authentik")
	require.True(t, ok)
	assert.Equal(t, "failed", edge.State)
	assert.Equal(t, "connection refused", edge.Reason)
}

func TestSystemHTTP_DeveloperGraph_EdgeWithoutRevisionRowIsUnknown(t *testing.T) {
	mod := newSystemModule(t, systemModuleOpts{})
	ssoConsumerWithProvider(mod)

	resp := fetchDeveloperGraph(t, mod)

	edge, ok := graphEdgeBetween(resp.Edges, "jellyfin", "authentik")
	require.True(t, ok)
	assert.Equal(t, "unknown", edge.State)
	assert.Empty(t, edge.AppliedAt)
	assert.Empty(t, edge.VerifiedAt)
}

func TestSystemHTTP_DeveloperGraph_EmptyVerifiedAtNeverReadsVerified(t *testing.T) {
	now := time.Now().UTC()
	mod := newSystemModule(t, systemModuleOpts{
		revisions: &fakeEdgeRevisions{rows: []*store.IntegrationRevision{{
			Consumer: "jellyfin", Contract: "sso", Provider: "authentik",
			Desired: "hash-a", Applied: "hash-a",
			AppliedAt: now.Add(-time.Minute).Format(time.RFC3339),
		}}},
	})
	ssoConsumerWithProvider(mod)

	resp := fetchDeveloperGraph(t, mod)

	edge, ok := graphEdgeBetween(resp.Edges, "jellyfin", "authentik")
	require.True(t, ok)
	assert.Equal(t, "unknown", edge.State)
	assert.NotEqual(t, "verified", edge.State)
}

func TestSystemHTTP_DeveloperGraph_InferenceSettingEdgeReadsItsRevision(t *testing.T) {
	now := time.Now().UTC()
	registry, ai := aiPoolServingChat(t, "u1", "Main", "https://api.example.com/v1")
	mod := newSystemModule(t, systemModuleOpts{
		externalApps: registry,
		ai:           ai,
		revisions: &fakeEdgeRevisions{rows: []*store.IntegrationRevision{{
			Consumer: "hermes", Contract: "inference", Provider: catalog.SettingProviderSource,
			Desired: "hash-a", Applied: "hash-a",
			AppliedAt:  now.Add(-time.Minute).Format(time.RFC3339),
			VerifiedAt: now.Add(-time.Minute).Format(time.RFC3339),
		}}},
	})
	installInferenceConsumer(mod)

	resp := fetchDeveloperGraph(t, mod)

	edge, ok := graphEdgeBetween(resp.Edges, "hermes", externalNodeID("u1"))
	require.True(t, ok)
	assert.Equal(t, "verified", edge.State)
}

func TestSystemHTTP_DeveloperGraph_ProxyEdgeKeepsStateOfOriginalEdge(t *testing.T) {
	now := time.Now().UTC()
	mod := newSystemModule(t, systemModuleOpts{
		revisions: &fakeEdgeRevisions{rows: []*store.IntegrationRevision{{
			Consumer: "affine", Contract: "proxy", Provider: "traefik",
			Desired: "hash-a", Applied: "hash-a",
			AppliedAt:  now.Add(-time.Minute).Format(time.RFC3339),
			VerifiedAt: now.Add(-time.Minute).Format(time.RFC3339),
		}}},
	})
	mod.appStore.(*FakeAppStore).AddApp(&store.InstalledApp{
		CatalogID: "affine", DisplayName: "AFFiNE", Status: "running",
	})
	mod.appStore.(*FakeAppStore).AddApp(&store.InstalledApp{
		CatalogID: "traefik", DisplayName: "Traefik", Status: "running",
	})
	mod.catalog.(*FakeCatalogCache).AddApp(&catalog.App{
		CatalogID:   "affine",
		DisplayName: "AFFiNE",
		Integrations: map[string]catalog.Integration{
			"proxy": {Compatible: []catalog.CompatibleApp{{App: "traefik"}}},
		},
	})

	resp := fetchDeveloperGraph(t, mod)

	edge, ok := graphEdgeBetween(resp.Edges, "traefik", "affine")
	require.True(t, ok)
	assert.Equal(t, "proxy", edge.Label)
	assert.Equal(t, "verified", edge.State)
}
