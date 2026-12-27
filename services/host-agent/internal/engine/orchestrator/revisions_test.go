// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/pkg/bindings"
	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/graph"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/bloud-os/bloud/services/host-agent/internal/testdb"
)

func TestReconcileIntegrationRevisions_DeletesOrphanRows(t *testing.T) {
	apps := NewFakeAppStore()
	install(t, apps, "sonarr", nil)
	install(t, apps, "prowlarr", nil)

	consumer := consumerApp("sonarr", "pvr", catalog.Integration{}, "prowlarr")
	provider := providerApp("prowlarr", 9696, "pvr", catalog.ContractProvides{Secrets: []string{"apiKey"}})
	orch, _ := bindingsOrchestrator(t, apps, consumer, provider)

	revisions := store.NewRevisionStore(testdb.SetupTestDB(t))
	orch.revisions = revisions
	for _, rev := range []*store.IntegrationRevision{
		{Consumer: "sonarr", Contract: "pvr", Provider: "prowlarr", Desired: "keep"},
		{Consumer: "sonarr", Contract: "pvr", Provider: "removed-provider", Desired: "stale"},
		{Consumer: "radarr", Contract: "pvr", Provider: "prowlarr", Desired: "gone"},
	} {
		require.NoError(t, revisions.Upsert(rev))
	}

	installed, err := apps.GetAll()
	require.NoError(t, err)
	appMap := make(map[string]*store.InstalledApp, len(installed))
	for _, app := range installed {
		appMap[app.CatalogID] = app
	}
	orch.reconcileIntegrationRevisions(appMap)

	sonarr, err := revisions.GetByConsumer("sonarr")
	require.NoError(t, err)
	require.Len(t, sonarr, 1)
	assert.Equal(t, "prowlarr", sonarr[0].Provider)
	assert.Equal(t, "keep", sonarr[0].Desired)

	radarr, err := revisions.GetByConsumer("radarr")
	require.NoError(t, err)
	assert.Empty(t, radarr)
}

func TestDesiredEdgeHash_DeterministicAndInputSensitive(t *testing.T) {
	ref := bindings.ProviderRef{
		Kind: bindings.ProviderKindApp, App: "sonarr", Installed: true,
		Node: "apps-sonarr", Port: 8989,
		BaseURL: "http://apps-sonarr:8989", LocalURL: "http://localhost:8989",
	}
	base := edgeHashInput{
		Contract: "pvr",
		Requires: []string{"apiKey"},
		Ref:      ref,
		Payload:  bindings.PVRBinding{ProviderRef: ref, APIKey: "key-one"},
	}
	hash := desiredEdgeHash(base)
	args := []any{map[string]string{"alpha": "1", "beta": "2"}}
	assert.Equal(t, desiredEdgeHash(args...), desiredEdgeHash(map[string]string{"beta": "2", "alpha": "1"}),
		"map key order must not change the hash")

	secretChanged := base
	secretChanged.Payload = bindings.PVRBinding{ProviderRef: ref, APIKey: "key-two"}
	assert.NotEqual(t, hash, desiredEdgeHash(secretChanged), "a changed secret changes the hash")

	addressChanged := base
	addressChanged.Ref.BaseURL = "http://apps-sonarr:9999"
	assert.NotEqual(t, hash, desiredEdgeHash(addressChanged), "a changed address changes the hash")

	requiresChanged := base
	requiresChanged.Requires = nil
	assert.NotEqual(t, hash, desiredEdgeHash(requiresChanged), "a changed requires list changes the hash")

	assert.NotEqual(t, desiredEdgeHash(map[string]string{"path": "/one"}),
		desiredEdgeHash(map[string]string{"path": "/other"}), "a changed value changes the hash")

	installedChanged := base
	installedChanged.Ref.Installed = false
	assert.NotEqual(t, hash, desiredEdgeHash(installedChanged), "a changed Installed flag changes the hash")

	modelsA := base
	modelsA.Payload = bindings.InferenceBinding{ProviderRef: ref, Models: []string{"b", "a"}}
	modelsB := base
	modelsB.Payload = bindings.InferenceBinding{ProviderRef: ref, Models: []string{"a", "b"}}
	assert.NotEqual(t, desiredEdgeHash(modelsA), desiredEdgeHash(modelsB),
		"an ordered payload string list changes the hash")
}

type revisionHarness struct {
	orch    *Orchestrator
	apps    *FakeAppStore
	secrets *fakeSecrets
	revs    *store.RevisionStore
	cfg     *switchableConfigurator
}

func newRevisionHarness(t *testing.T) *revisionHarness {
	t.Helper()
	g := graph.New(graph.NewMapRepository())
	require.NoError(t, g.AddNode(resyncNode))
	require.NoError(t, g.SetTargetStatus(resyncNode, graph.StatusRunning))
	require.NoError(t, g.SetActualStatus(resyncNode, graph.StatusRunning, ""))

	apps := NewFakeAppStore()
	install(t, apps, "sonarr", nil)
	install(t, apps, "prowlarr", nil)

	consumer := consumerApp("sonarr", "pvr", catalog.Integration{Requires: []string{"apiKey"}}, "prowlarr")
	consumer.Containers = []catalog.ContainerDef{{Name: resyncNode, Image: "example/sonarr:1"}}
	provider := providerApp("prowlarr", 9696, "pvr", catalog.ContractProvides{Secrets: []string{"apiKey"}})
	cache := NewFakeCatalogCache()
	cache.AddApp(consumer)
	cache.AddApp(provider)

	secrets := newFakeSecrets()
	secrets.publish("prowlarr", "apiKey", "key-one")
	cfg := &switchableConfigurator{node: resyncNode}
	registry := new(MockConfiguratorRegistry)
	registry.On("Get", mock.Anything).Return(cfg).Maybe()
	revs := store.NewRevisionStore(testdb.SetupTestDB(t))
	orch := NewOrchestrator(g, registry, cache, t.TempDir(), newTestLogger(), OrchestratorConfig{
		Tuning: TuningConfig{HealthCheckTimeout: 100 * time.Millisecond},
		Stores: StoresConfig{AppStore: apps, Secrets: secrets, Revisions: revs},
	})
	orch.registerContainerOwner(resyncNode, "sonarr")
	return &revisionHarness{orch: orch, apps: apps, secrets: secrets, revs: revs, cfg: cfg}
}

func (h *revisionHarness) pass(t *testing.T) {
	t.Helper()
	require.NoError(t, h.orch.Reconcile(context.Background()))
}

func TestRevisionAppliedOnSuccessAndStaleOnRotationFailure(t *testing.T) {
	h := newRevisionHarness(t)

	h.pass(t)
	rows, err := h.revs.GetByConsumer("sonarr")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	first := *rows[0]
	require.NotEmpty(t, first.Desired)
	assert.Equal(t, first.Desired, first.Applied, "a successful resync records the desired hash as applied")
	assert.Empty(t, h.orch.Status().StaleIntegrations)

	h.secrets.publish("prowlarr", "apiKey", "key-two")
	h.cfg.postStartErr = errors.New("poststart failed")
	h.pass(t)
	rows, err = h.revs.GetByConsumer("sonarr")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, first.Applied, rows[0].Applied, "a failed PostStart leaves applied at the old hash")
	assert.NotEqual(t, rows[0].Applied, rows[0].Desired, "the row stays stale")
	assert.Equal(t, "provider credential changed", rows[0].Reason)

	stale := h.orch.Status().StaleIntegrations
	require.Len(t, stale, 1)
	assert.Equal(t, "sonarr", stale[0].Consumer)
	assert.Equal(t, "pvr", stale[0].Contract)
	assert.Equal(t, "prowlarr", stale[0].Provider)
	assert.Equal(t, "provider credential changed", stale[0].Reason)

	h.cfg.postStartErr = nil
	h.cfg.prestartErr = errors.New("prestart failed")
	h.pass(t)
	rows, err = h.revs.GetByConsumer("sonarr")
	require.NoError(t, err)
	assert.Equal(t, first.Applied, rows[0].Applied, "a failed PreStart leaves applied at the old hash")
	assert.Equal(t, "provider credential changed", rows[0].Reason)
}

func TestRevisionSettingsChangeUpdatesNodeHash(t *testing.T) {
	h := newRevisionHarness(t)
	cache := h.orch.catalog.(*FakeCatalogCache)
	consumer, err := cache.Get("sonarr")
	require.NoError(t, err)
	consumer.Config = map[string]catalog.ConfigField{
		"enabled": {Type: "bool", Default: false},
	}

	h.pass(t)
	before, err := h.revs.GetNode(resyncNode)
	require.NoError(t, err)
	require.NotNil(t, before)

	require.NoError(t, h.apps.SetAppConfig("sonarr", map[string]any{"enabled": true}))
	h.pass(t)
	after, err := h.revs.GetNode(resyncNode)
	require.NoError(t, err)
	require.NotNil(t, after)
	assert.NotEqual(t, before.Desired, after.Desired, "the pass reads the stored setting and updates the hash")
	assert.Equal(t, after.Desired, after.Applied)
}

type publishingConfigurator struct {
	node    string
	publish func()
}

func (c *publishingConfigurator) Name() string { return c.node }

func (c *publishingConfigurator) PreStart(_ context.Context, _ *configurator.AppState) (configurator.PreStartResult, error) {
	return configurator.PreStartResult{}, nil
}

func (c *publishingConfigurator) PostStart(_ context.Context, _ *configurator.AppState) error {
	c.publish()
	return nil
}

func TestRevisionAppliedHashUsesStateHandedToConfigurator(t *testing.T) {
	const (
		providerNode = "apps-prowlarr"
		consumerNode = "apps-sonarr"
	)
	g := graph.New(graph.NewMapRepository())
	require.NoError(t, g.AddNode(providerNode))
	require.NoError(t, g.AddNode(consumerNode))
	require.NoError(t, g.AddEdge(consumerNode, providerNode))
	require.NoError(t, g.SetTargetStatus(providerNode, graph.StatusRunning))
	require.NoError(t, g.SetActualStatus(providerNode, graph.StatusRunning, ""))
	require.NoError(t, g.SetTargetStatus(consumerNode, graph.StatusRunning))
	require.NoError(t, g.SetActualStatus(consumerNode, graph.StatusRunning, ""))

	apps := NewFakeAppStore()
	install(t, apps, "sonarr", nil)
	install(t, apps, "prowlarr", nil)
	consumer := consumerApp("sonarr", "pvr", catalog.Integration{Requires: []string{"apiKey"}}, "prowlarr")
	consumer.Containers = []catalog.ContainerDef{{Name: consumerNode, Image: "example/sonarr:1"}}
	provider := providerApp("prowlarr", 9696, "pvr", catalog.ContractProvides{Secrets: []string{"apiKey"}})
	cache := NewFakeCatalogCache()
	cache.AddApp(consumer)
	cache.AddApp(provider)

	secrets := newFakeSecrets()
	secrets.publish("prowlarr", "apiKey", "key-one")
	published := false
	providerCfg := &publishingConfigurator{
		node: providerNode,
		publish: func() {
			if !published {
				published = true
				secrets.publish("prowlarr", "apiKey", "key-two")
			}
		},
	}
	consumerCfg := &switchableConfigurator{node: consumerNode}
	registry := new(MockConfiguratorRegistry)
	registry.On("Get", providerNode).Return(providerCfg).Maybe()
	registry.On("Get", consumerNode).Return(consumerCfg).Maybe()
	revs := store.NewRevisionStore(testdb.SetupTestDB(t))
	orch := NewOrchestrator(g, registry, cache, t.TempDir(), newTestLogger(), OrchestratorConfig{
		Tuning: TuningConfig{HealthCheckTimeout: 100 * time.Millisecond},
		Stores: StoresConfig{AppStore: apps, Secrets: secrets, Revisions: revs},
	})
	orch.registerContainerOwner(providerNode, "prowlarr")
	orch.registerContainerOwner(consumerNode, "sonarr")

	require.NoError(t, orch.Reconcile(context.Background()))
	rows, err := revs.GetByConsumer("sonarr")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, rows[0].Desired, rows[0].Applied)
	node, err := revs.GetNode(consumerNode)
	require.NoError(t, err)
	require.NotNil(t, node)
	assert.Equal(t, node.Desired, node.Applied)

	consumerCfg.mu.Lock()
	consumerCfg.postStartErr = errors.New("fail")
	consumerCfg.mu.Unlock()
	require.NoError(t, orch.Reconcile(context.Background()))
	rows, err = revs.GetByConsumer("sonarr")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, rows[0].Desired, rows[0].Applied,
		"the first pass applied the published credential, so the next pass must not report a false stale edge")
	assert.Empty(t, orch.Status().StaleIntegrations)
	node, err = revs.GetNode(consumerNode)
	require.NoError(t, err)
	require.NotNil(t, node)
	assert.Equal(t, node.Desired, node.Applied)
}

func TestStaleEdgeReasonIsBestEffortAcrossRestart(t *testing.T) {
	h := newRevisionHarness(t)
	h.pass(t)

	h.secrets.publish("prowlarr", "apiKey", "key-two")
	h.cfg.mu.Lock()
	h.cfg.postStartErr = errors.New("fail")
	h.cfg.mu.Unlock()
	h.orch.revisionsMu.Lock()
	h.orch.edgeSnapshots = nil
	h.orch.nodeSnapshots = nil
	h.orch.revisionsMu.Unlock()
	h.pass(t)

	rows, err := h.revs.GetByConsumer("sonarr")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "catalog metadata changed", rows[0].Reason,
		"component snapshots are in memory, so the first pass after a restart reports the generic reason")
	assert.Equal(t, "catalog metadata changed", h.orch.Status().StaleIntegrations[0].Reason)
}

func TestReconcileIntegrationRevisions_DeletesExternalAppMissingFromCatalog(t *testing.T) {
	apps := NewFakeAppStore()
	install(t, apps, "affine-mcp", nil)

	orch, _ := bindingsOrchestrator(t, apps, affineMCPConsumer())
	extStore := store.NewExternalAppStore(testdb.SetupTestDB(t))
	require.NoError(t, extStore.Upsert(externalProviderRecord("ext-affine", "https://affine.example.com")))
	orch.externalApps = extStore

	revisions := store.NewRevisionStore(testdb.SetupTestDB(t))
	orch.revisions = revisions
	require.NoError(t, revisions.Upsert(&store.IntegrationRevision{
		Consumer: "affine-mcp",
		Contract: "appApi",
		Provider: "affine",
		Desired:  "stale",
	}))

	installed, err := apps.GetAll()
	require.NoError(t, err)
	appMap := make(map[string]*store.InstalledApp, len(installed))
	for _, app := range installed {
		appMap[app.CatalogID] = app
	}
	orch.reconcileIntegrationRevisions(appMap)

	got, err := revisions.GetByConsumer("affine-mcp")
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestStaleEdgeReasonVocabulary(t *testing.T) {
	base := edgeSnapshot{Installed: true, SecretHash: "secret-a", AddressHash: "address-a", PublicURLHash: "url-a"}
	cases := []struct {
		name      string
		prev, cur edgeSnapshot
		hasPrev   bool
		want      string
	}{
		{name: "no previous snapshot", cur: base, want: "catalog metadata changed"},
		{name: "provider installed", prev: base, cur: edgeSnapshot{Installed: true, SecretHash: "secret-a", AddressHash: "address-a", PublicURLHash: "url-a"}, hasPrev: true, want: "catalog metadata changed"},
		{name: "provider uninstalled", prev: base, cur: edgeSnapshot{Installed: false, SecretHash: "secret-a", AddressHash: "address-a", PublicURLHash: "url-a"}, hasPrev: true, want: "provider uninstalled"},
		{name: "provider credential changed", prev: base, cur: edgeSnapshot{Installed: true, SecretHash: "secret-b", AddressHash: "address-a", PublicURLHash: "url-a"}, hasPrev: true, want: "provider credential changed"},
		{name: "provider address changed", prev: base, cur: edgeSnapshot{Installed: true, SecretHash: "secret-a", AddressHash: "address-b", PublicURLHash: "url-a"}, hasPrev: true, want: "provider address changed"},
		{name: "public URL changed", prev: base, cur: edgeSnapshot{Installed: true, SecretHash: "secret-a", AddressHash: "address-a", PublicURLHash: "url-b"}, hasPrev: true, want: "public URL changed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, staleEdgeReason(tc.prev, tc.cur, tc.hasPrev))
		})
	}
	installed := edgeSnapshot{Installed: true, SecretHash: "s", AddressHash: "a", PublicURLHash: "u"}
	notInstalled := installed
	notInstalled.Installed = false
	assert.Equal(t, "provider installed", staleEdgeReason(notInstalled, installed, true))
}

func TestCanonicalHashHandlesValueKinds(t *testing.T) {
	type sample struct {
		Enabled bool
		Count   int
		Size    uint
		Ratio   float64
		Name    string
		Values  map[string]int
	}
	s := &sample{Enabled: true, Count: -2, Size: 3, Ratio: 1.5, Name: "x", Values: map[string]int{"b": 2, "a": 1}}
	hash := canonicalHash(s, nil, []string{"b", "a"}, []byte("bytes"), []any{true, int64(1), uint64(2), 1.25})
	assert.Len(t, hash, 64)
	assert.NotEqual(t, hash, canonicalHash(s, nil, []string{"a", "b"}, []byte("bytes"), []any{true, int64(1), uint64(2), 1.25}))
	assert.Equal(t, hash, canonicalHash(s, nil, []string{"b", "a"}, []byte("bytes"), []any{true, int64(1), uint64(2), 1.25}))
	assert.Equal(t, "public URL changed", nodeStaleReason(nodeSnapshot{PublicURL: "http://old"}, nodeSnapshot{PublicURL: "http://new"}, true))
	assert.Equal(t, "catalog metadata changed", nodeStaleReason(nodeSnapshot{PublicURL: "http://same"}, nodeSnapshot{PublicURL: "http://same"}, true))
}

func TestRevisionProviderInstalledUninstalledAndAddressReasons(t *testing.T) {
	h := newRevisionHarness(t)
	h.pass(t)

	h.cfg.postStartErr = errors.New("fail")
	require.NoError(t, h.apps.Uninstall("prowlarr"))
	h.pass(t)
	rows, err := h.revs.GetByConsumer("sonarr")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "provider uninstalled", rows[0].Reason)

	h.cfg.postStartErr = nil
	h.pass(t)
	install(t, h.apps, "prowlarr", nil)
	h.cfg.postStartErr = errors.New("fail")
	h.pass(t)
	rows, err = h.revs.GetByConsumer("sonarr")
	require.NoError(t, err)
	assert.Equal(t, "provider installed", rows[0].Reason)

	h.cfg.postStartErr = nil
	h.pass(t)
	provider, err := h.orch.catalog.Get("prowlarr")
	require.NoError(t, err)
	provider.Port = 9999
	h.cfg.postStartErr = errors.New("fail")
	h.pass(t)
	rows, err = h.revs.GetByConsumer("sonarr")
	require.NoError(t, err)
	assert.Equal(t, "provider address changed", rows[0].Reason)
}

type failingRevisionReads struct {
	*store.RevisionStore
	consumerErr error
	nodeErr     error
}

func (s *failingRevisionReads) GetByConsumer(consumer string) ([]*store.IntegrationRevision, error) {
	if s.consumerErr != nil {
		return nil, s.consumerErr
	}
	return s.RevisionStore.GetByConsumer(consumer)
}

func (s *failingRevisionReads) GetNode(node string) (*store.NodeConfigRevision, error) {
	if s.nodeErr != nil {
		return nil, s.nodeErr
	}
	return s.RevisionStore.GetNode(node)
}

func TestRevisionMultiContainerNonConfigNodeDoesNotApplyEdges(t *testing.T) {
	const (
		nonConfigNode = "apps-harness-postgres"
		configNode    = "apps-harness-server"
	)
	g := graph.New(graph.NewMapRepository())
	require.NoError(t, g.AddNode(nonConfigNode))
	require.NoError(t, g.AddNode(configNode))
	require.NoError(t, g.AddEdge(configNode, nonConfigNode))
	require.NoError(t, g.SetTargetStatus(nonConfigNode, graph.StatusRunning))
	require.NoError(t, g.SetTargetStatus(configNode, graph.StatusRunning))

	apps := NewFakeAppStore()
	install(t, apps, "harness", nil)
	install(t, apps, "prowlarr", nil)
	consumer := consumerApp("harness", "pvr", catalog.Integration{Requires: []string{"apiKey"}}, "prowlarr")
	consumer.Containers = []catalog.ContainerDef{
		{Name: nonConfigNode, Image: "example/postgres:1"},
		{Name: configNode, Image: "example/server:1"},
	}
	provider := providerApp("prowlarr", 9696, "pvr", catalog.ContractProvides{Secrets: []string{"apiKey"}})
	cache := NewFakeCatalogCache()
	cache.AddApp(consumer)
	cache.AddApp(provider)

	secrets := newFakeSecrets()
	secrets.publish("prowlarr", "apiKey", "key-one")
	cfg := &switchableConfigurator{node: configNode, postStartErr: errors.New("poststart failed")}
	registry := new(MockConfiguratorRegistry)
	registry.On("Get", nonConfigNode).Return(nil)
	registry.On("Get", configNode).Return(cfg)
	revs := store.NewRevisionStore(testdb.SetupTestDB(t))

	orch := NewOrchestrator(g, registry, cache, t.TempDir(), newTestLogger(), OrchestratorConfig{
		Tuning:  TuningConfig{HealthCheckTimeout: 100 * time.Millisecond},
		Runtime: RuntimeConfig{Containers: newLiveRuntime()},
		Stores:  StoresConfig{AppStore: apps, Secrets: secrets, Revisions: revs},
	})
	orch.registerContainerOwner(nonConfigNode, "harness")
	orch.registerContainerOwner(configNode, "harness")

	require.NoError(t, orch.Reconcile(context.Background()))
	rows, err := revs.GetByConsumer("harness")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.NotEmpty(t, rows[0].Desired)
	assert.NotEqual(t, rows[0].Desired, rows[0].Applied,
		"a non-configurator node finishing before the configurator node must not mark the shared edge applied")
	assert.NotEmpty(t, rows[0].Reason)
}

func TestRevisionMultiConfigNodeFailureLeavesEdgeStale(t *testing.T) {
	const (
		goodNode = "apps-harness-server"
		badNode  = "apps-harness-worker"
	)
	g := graph.New(graph.NewMapRepository())
	require.NoError(t, g.AddNode(goodNode))
	require.NoError(t, g.AddNode(badNode))
	require.NoError(t, g.SetTargetStatus(goodNode, graph.StatusRunning))
	require.NoError(t, g.SetTargetStatus(badNode, graph.StatusRunning))

	apps := NewFakeAppStore()
	install(t, apps, "harness", nil)
	install(t, apps, "prowlarr", nil)
	consumer := consumerApp("harness", "pvr", catalog.Integration{Requires: []string{"apiKey"}}, "prowlarr")
	consumer.Containers = []catalog.ContainerDef{
		{Name: goodNode, Image: "example/server:1"},
		{Name: badNode, Image: "example/worker:1"},
	}
	provider := providerApp("prowlarr", 9696, "pvr", catalog.ContractProvides{Secrets: []string{"apiKey"}})
	cache := NewFakeCatalogCache()
	cache.AddApp(consumer)
	cache.AddApp(provider)

	secrets := newFakeSecrets()
	secrets.publish("prowlarr", "apiKey", "key-one")
	goodCfg := &switchableConfigurator{node: goodNode}
	badCfg := &switchableConfigurator{node: badNode, postStartErr: errors.New("poststart failed")}
	registry := new(MockConfiguratorRegistry)
	registry.On("Get", goodNode).Return(goodCfg)
	registry.On("Get", badNode).Return(badCfg)
	revs := store.NewRevisionStore(testdb.SetupTestDB(t))

	orch := NewOrchestrator(g, registry, cache, t.TempDir(), newTestLogger(), OrchestratorConfig{
		Tuning:  TuningConfig{HealthCheckTimeout: 100 * time.Millisecond},
		Runtime: RuntimeConfig{Containers: newLiveRuntime()},
		Stores:  StoresConfig{AppStore: apps, Secrets: secrets, Revisions: revs},
	})
	orch.registerContainerOwner(goodNode, "harness")
	orch.registerContainerOwner(badNode, "harness")

	require.NoError(t, orch.Reconcile(context.Background()))
	rows, err := revs.GetByConsumer("harness")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.NotEmpty(t, rows[0].Desired)
	assert.NotEqual(t, rows[0].Desired, rows[0].Applied,
		"a successful configurator node must not mark the shared edge applied while another configurator node failed")
	assert.NotEmpty(t, rows[0].Reason)
}

func TestRevisionNoConfiguratorResyncMarksNodeApplied(t *testing.T) {
	const (
		node  = "apps-plain"
		appID = "plain"
	)
	g := graph.New(graph.NewMapRepository())
	require.NoError(t, g.AddNode(node))
	require.NoError(t, g.SetTargetStatus(node, graph.StatusRunning))
	require.NoError(t, g.SetActualStatus(node, graph.StatusRunning, ""))

	apps := NewFakeAppStore()
	install(t, apps, appID, nil)
	cache := NewFakeCatalogCache()
	cache.AddApp(&catalog.App{
		CatalogID:  appID,
		Containers: []catalog.ContainerDef{{Name: node, Image: "example/plain:1"}},
	})
	registry := new(MockConfiguratorRegistry)
	registry.On("Get", node).Return(nil)
	revs := store.NewRevisionStore(testdb.SetupTestDB(t))

	orch := NewOrchestrator(g, registry, cache, t.TempDir(), newTestLogger(), OrchestratorConfig{
		Stores: StoresConfig{AppStore: apps, Revisions: revs},
	})
	orch.registerContainerOwner(node, appID)

	require.NoError(t, orch.Reconcile(context.Background()))
	row, err := revs.GetNode(node)
	require.NoError(t, err)
	require.NotNil(t, row)
	assert.NotEmpty(t, row.Desired)
	assert.Equal(t, row.Desired, row.Applied, "a node with no configurator marks its revision applied on resync")
	assert.NotEmpty(t, row.AppliedAt)
}

func TestRevisionReadErrorPreservesConsumerRow(t *testing.T) {
	h := newRevisionHarness(t)
	h.pass(t)

	rows, err := h.revs.GetByConsumer("sonarr")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	before := *rows[0]
	require.Equal(t, before.Desired, before.Applied)

	h.secrets.publish("prowlarr", "apiKey", "key-two")
	h.orch.revisions = &failingRevisionReads{
		RevisionStore: h.revs,
		consumerErr:   errors.New("read failed"),
	}
	h.pass(t)

	rows, err = h.revs.GetByConsumer("sonarr")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, before.Desired, rows[0].Desired, "a failed read must not overwrite the desired hash")
	assert.Equal(t, before.Applied, rows[0].Applied, "a failed read must not clear the applied hash")
	assert.NotEmpty(t, rows[0].AppliedAt)
}

func TestRevisionReadErrorPreservesNodeRow(t *testing.T) {
	h := newRevisionHarness(t)
	consumer, err := h.orch.catalog.Get("sonarr")
	require.NoError(t, err)
	consumer.Config = map[string]catalog.ConfigField{
		"enabled": {Type: "bool", Default: false},
	}
	h.pass(t)

	before, err := h.revs.GetNode(resyncNode)
	require.NoError(t, err)
	require.NotNil(t, before)
	require.Equal(t, before.Desired, before.Applied)

	require.NoError(t, h.apps.SetAppConfig("sonarr", map[string]any{"enabled": true}))
	h.orch.revisions = &failingRevisionReads{
		RevisionStore: h.revs,
		nodeErr:       errors.New("read failed"),
	}
	h.pass(t)

	after, err := h.revs.GetNode(resyncNode)
	require.NoError(t, err)
	require.NotNil(t, after)
	assert.Equal(t, before.Desired, after.Desired, "a failed read must not overwrite the desired hash")
	assert.Equal(t, before.Applied, after.Applied, "a failed read must not clear the applied hash")
}

func TestRevisionCleanNodeStillRunsConfigPhases(t *testing.T) {
	h := newRevisionHarness(t)

	h.pass(t)
	prestarts, poststarts := h.cfg.counts()
	require.Equal(t, 1, prestarts)
	require.Equal(t, 1, poststarts)

	h.pass(t)
	prestarts, poststarts = h.cfg.counts()
	assert.Equal(t, 2, prestarts, "a clean revision does not skip PreStart while drift detection runs inside the phases")
	assert.Equal(t, 2, poststarts, "a clean revision does not skip PostStart while drift detection runs inside the phases")
}

func TestRevisionRotatedSecretStaleRerunsConfigurator(t *testing.T) {
	h := newRevisionHarness(t)

	h.pass(t)
	h.secrets.publish("prowlarr", "apiKey", "key-two")
	h.pass(t)

	prestarts, poststarts := h.cfg.counts()
	assert.Equal(t, 2, prestarts, "a rotated provider secret makes the edge stale and re-runs PreStart")
	assert.Equal(t, 2, poststarts, "a rotated provider secret makes the edge stale and re-runs PostStart")

	rows, err := h.revs.GetByConsumer("sonarr")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, rows[0].Desired, rows[0].Applied)
	assert.Empty(t, h.orch.Status().StaleIntegrations)
}

func TestRevisionCleanNodeStaysWithheldWhenDependencyErrors(t *testing.T) {
	const (
		providerNode = "apps-prowlarr"
		consumerNode = "apps-sonarr"
	)
	g := graph.New(graph.NewMapRepository())
	require.NoError(t, g.AddNode(providerNode))
	require.NoError(t, g.AddNode(consumerNode))
	require.NoError(t, g.AddEdge(consumerNode, providerNode))
	require.NoError(t, g.SetTargetStatus(providerNode, graph.StatusRunning))
	require.NoError(t, g.SetActualStatus(providerNode, graph.StatusRunning, ""))
	require.NoError(t, g.SetTargetStatus(consumerNode, graph.StatusRunning))
	require.NoError(t, g.SetActualStatus(consumerNode, graph.StatusRunning, ""))

	apps := NewFakeAppStore()
	install(t, apps, "sonarr", nil)
	install(t, apps, "prowlarr", nil)
	consumer := consumerApp("sonarr", "pvr", catalog.Integration{Requires: []string{"apiKey"}}, "prowlarr")
	consumer.Containers = []catalog.ContainerDef{{Name: consumerNode, Image: "example/sonarr:1"}}
	provider := providerApp("prowlarr", 9696, "pvr", catalog.ContractProvides{Secrets: []string{"apiKey"}})
	cache := NewFakeCatalogCache()
	cache.AddApp(consumer)
	cache.AddApp(provider)

	secrets := newFakeSecrets()
	secrets.publish("prowlarr", "apiKey", "key-one")
	providerCfg := &switchableConfigurator{node: providerNode}
	consumerCfg := &switchableConfigurator{node: consumerNode}
	registry := new(MockConfiguratorRegistry)
	registry.On("Get", providerNode).Return(providerCfg).Maybe()
	registry.On("Get", consumerNode).Return(consumerCfg).Maybe()
	revs := store.NewRevisionStore(testdb.SetupTestDB(t))
	orch := NewOrchestrator(g, registry, cache, t.TempDir(), newTestLogger(), OrchestratorConfig{
		Tuning: TuningConfig{HealthCheckTimeout: 100 * time.Millisecond},
		Stores: StoresConfig{AppStore: apps, Secrets: secrets, Revisions: revs},
	})
	orch.registerContainerOwner(providerNode, "prowlarr")
	orch.registerContainerOwner(consumerNode, "sonarr")

	require.NoError(t, orch.Reconcile(context.Background()))
	consumerBefore, consumerAfter := consumerCfg.counts()
	require.Equal(t, 1, consumerBefore)
	require.Equal(t, 1, consumerAfter)

	require.NoError(t, g.SetActualStatus(providerNode, graph.StatusError, "boom"))
	require.NoError(t, orch.Reconcile(context.Background()))
	consumerBefore, consumerAfter = consumerCfg.counts()
	assert.Equal(t, 1, consumerBefore, "a direct dependency in ERROR still withholds the resync PreStart")
	assert.Equal(t, 1, consumerAfter, "a direct dependency in ERROR still withholds the resync PostStart")
}
