// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/graph"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

func newSubmitTestOrchestrator(t *testing.T) (*Orchestrator, *FakeAppStore, *FakeCatalogCache) {
	t.Helper()
	g := graph.New(graph.NewMapRepository())
	fakeStore := NewFakeAppStore()
	fakeCatalog := NewFakeCatalogCache()
	orch := NewOrchestrator(
		g,
		new(MockConfiguratorRegistry),
		fakeCatalog,
		"/tmp/bloud-test",
		newTestLogger(),
		OrchestratorConfig{Stores: StoresConfig{AppStore: fakeStore}},
	)
	return orch, fakeStore, fakeCatalog
}

// Submit records nothing: the handler goroutine only enqueues, and the drain
// arms of the loop write the rows. This is the single-writer rule (invariant
// 1) at the handler boundary.
func TestOrchestrator_SubmitInstall_DoesNotWriteStore(t *testing.T) {
	orch, fakeStore, fakeCatalog := newSubmitTestOrchestrator(t)
	fakeCatalog.apps["jellyfin"] = &catalog.App{
		CatalogID:   "jellyfin",
		DisplayName: "Jellyfin",
		Version:     "10.11.11",
		Port:        8096,
	}

	orch.Submit(NewInstallAppIntent("jellyfin"))

	apps, err := fakeStore.GetAll()
	require.NoError(t, err)
	assert.Empty(t, apps, "Submit must not write the app row; the drain records it")
	assert.Equal(t, 1, orch.queue.PendingCount())
}

// The drain arm records the row the Submit refused to write: the app exists
// with the catalog's fields once the loop applies the intent.
func TestConverge_InstallIntent_RecordsRowInDrain(t *testing.T) {
	h := newConvergeHarness(t)
	h.addCatalogApp("jellyfin", "Jellyfin", 8096)

	h.orch.converge(context.Background(), []Intent{NewInstallAppIntent("jellyfin")})

	app, err := h.appStore.GetByCatalogID("jellyfin")
	require.NoError(t, err)
	require.NotNil(t, app, "the drain records the install row")
	assert.Equal(t, "Jellyfin", app.DisplayName)
	assert.Equal(t, "1.0.0", app.Version)
	assert.Equal(t, 8096, app.Port)
	// The pass drives the node to RUNNING and the status projection flushes
	// the transition, so the row ends the pass at running.
	assert.Equal(t, store.AppStatusRunning, app.Status)
	assert.Equal(t, graph.StatusRunning, h.graphTarget("jellyfin"))
}

// A reinstall of a failed install upserts, never duplicates, and clears the
// stored failure. It is asserted through the drain because Submit writes
// nothing: the upsert belongs to the drain arm.
func TestConverge_InstallIntent_ReinstallIsIdempotent(t *testing.T) {
	h := newConvergeHarness(t)
	h.addCatalogApp("jellyfin", "Jellyfin", 8096)

	// A previously failed install: the row exists with a stored error.
	h.appStore.AddApp(&store.InstalledApp{
		CatalogID: "jellyfin", DisplayName: "Jellyfin", Status: "error", LastError: "boom",
	})

	h.orch.converge(context.Background(), []Intent{NewInstallAppIntent("jellyfin")})

	all, err := h.appStore.GetAll()
	require.NoError(t, err)
	require.Len(t, all, 1, "re-submit upserts, never duplicates")
	assert.Empty(t, all[0].LastError, "reinstall clears last_error")
}

// A running app is never downgraded: the drain's skip check recognizes the
// intent as a no-op, and the row keeps its status.
func TestConverge_InstallIntent_RunningAppNotDowngraded(t *testing.T) {
	h := newConvergeHarness(t)
	h.addCatalogApp("jellyfin", "Jellyfin", 8096)
	h.appStore.AddApp(&store.InstalledApp{CatalogID: "jellyfin", DisplayName: "Jellyfin", Status: "running"})

	h.orch.converge(context.Background(), []Intent{NewInstallAppIntent("jellyfin")})

	app, err := h.appStore.GetByCatalogID("jellyfin")
	require.NoError(t, err)
	require.NotNil(t, app)
	assert.Equal(t, store.AppStatusRunning, app.Status)
}

func TestOrchestrator_SubmitNonInstall_DoesNotWriteStore(t *testing.T) {
	orch, fakeStore, _ := newSubmitTestOrchestrator(t)

	orch.Submit(NewUninstallAppIntent("jellyfin", false))

	apps, err := fakeStore.GetAll()
	require.NoError(t, err)
	assert.Empty(t, apps)
	assert.Equal(t, 1, orch.queue.PendingCount())
}

func TestOrchestrator_SubmitInstall_AppNotInCatalog_StillEnqueues(t *testing.T) {
	orch, fakeStore, _ := newSubmitTestOrchestrator(t)

	// Defensive path: the API validates catalog membership before calling,
	// but Submit must not fail the enqueue if it can't find the app.
	orch.Submit(NewInstallAppIntent("ghost"))

	apps, err := fakeStore.GetAll()
	require.NoError(t, err)
	assert.Empty(t, apps)
	assert.Equal(t, 1, orch.queue.PendingCount())
}

// ---- External apps: the same single-writer rule ----

func newSubmitTestOrchestratorWithExternal(t *testing.T) (*Orchestrator, *FakeAppStore, *FakeCatalogCache, *FakeExternalAppStore) {
	t.Helper()
	g := graph.New(graph.NewMapRepository())
	fakeStore := NewFakeAppStore()
	fakeCatalog := NewFakeCatalogCache()
	extStore := NewFakeExternalAppStore()
	orch := NewOrchestrator(
		g,
		new(MockConfiguratorRegistry),
		fakeCatalog,
		"/tmp/bloud-test",
		newTestLogger(),
		OrchestratorConfig{Stores: StoresConfig{AppStore: fakeStore, ExternalApps: extStore}},
	)
	return orch, fakeStore, fakeCatalog, extStore
}

func TestOrchestrator_SubmitExternalApp_DoesNotWriteStore(t *testing.T) {
	orch, _, _, extStore := newSubmitTestOrchestratorWithExternal(t)

	spec := ExternalAppSpec{ID: "ext-1", Kind: "app", Source: "app:radarr", Name: "Radarr", URL: "http://radarr.local"}
	orch.Submit(NewAddExternalAppIntent(spec))

	apps, err := extStore.GetAll()
	require.NoError(t, err)
	assert.Empty(t, apps, "Submit must not write the external row; the drain records it")
	assert.Equal(t, 1, orch.queue.PendingCount())
}

func TestConverge_AddExternalAppIntent_RecordsRowInDrain(t *testing.T) {
	orch, _, _, extStore := newSubmitTestOrchestratorWithExternal(t)

	spec := ExternalAppSpec{
		ID:     "ext-1",
		Kind:   "app",
		Source: "app:radarr",
		Name:   "Radarr",
		URL:    "http://radarr.local",
	}
	orch.converge(context.Background(), []Intent{NewAddExternalAppIntent(spec)})

	app, err := extStore.Get("ext-1")
	require.NoError(t, err)
	require.NotNil(t, app, "the drain records the external app row")
	assert.Equal(t, "Radarr", app.Name)
	assert.Equal(t, "http://radarr.local", app.URL)
}

// TestConverge_InstallIntent_AppAddedAfterStartup_RecordsRow is the
// regression test for the planner graph going stale. The planner's AppGraph
// is built once from disk at startup, while the catalog cache is refreshed by
// refresh-catalog, so an app added after startup lives in the cache and not in
// the graph. The drain is the only row writer now, so it has to plan against
// the cache: otherwise an install intent for a catalog entry added after
// startup is dropped silently and the app never leaves "installing". The
// integration tier caught this (TestCatalogUpdate_* timed out on a fixture
// installed after the process had started).
func TestConverge_InstallIntent_AppAddedAfterStartup_RecordsRow(t *testing.T) {
	g := graph.New(graph.NewMapRepository())
	appStore := NewFakeAppStore()
	catalogCache := NewFakeCatalogCache()

	// The real planner graph, built from the startup catalog. "latecomer"
	// is not in it: it arrives later through the catalog refresh.
	planGraph := catalog.NewGraph([]*catalog.App{
		{CatalogID: "early", DisplayName: "Early", Version: "1.0.0", Port: 8095},
	})

	registry := new(MockConfiguratorRegistry)
	registry.On("Get", mock.Anything).Return(nil).Maybe()

	orch := NewOrchestrator(
		g,
		registry,
		catalogCache,
		"/tmp/bloud-test",
		newTestLogger(),
		OrchestratorConfig{Stores: StoresConfig{AppStore: appStore}, CatalogGraph: planGraph},
	)

	// The refresh-catalog landing after startup: the cache now holds an app
	// the planner graph has never seen.
	catalogCache.AddApp(&catalog.App{CatalogID: "latecomer", DisplayName: "Latecomer", Version: "1.0.0", Port: 8096})

	orch.converge(context.Background(), []Intent{NewInstallAppIntent("latecomer")})

	app, err := appStore.GetByCatalogID("latecomer")
	require.NoError(t, err)
	require.NotNil(t, app, "the drain records the row for an app the startup graph never saw")
	assert.Equal(t, "Latecomer", app.DisplayName)
	assert.Equal(t, store.AppStatusRunning, app.Status, "the pass drives the node and the projection flushes it")
}

// ---- The race test: submissions during a running pass ----

// blockingConfigurator holds its node in PreStart until the test releases it,
// so a convergence pass is demonstrably mid-flight while a handler submits.
type blockingConfigurator struct {
	release chan struct{}
}

func (c *blockingConfigurator) Name() string { return "slow" }

func (c *blockingConfigurator) PreStart(ctx context.Context, _ *configurator.AppState) (configurator.PreStartResult, error) {
	select {
	case <-c.release:
		return configurator.PreStartResult{}, nil
	case <-ctx.Done():
		return configurator.PreStartResult{}, ctx.Err()
	}
}

func (c *blockingConfigurator) PostStart(_ context.Context, _ *configurator.AppState) error {
	return nil
}

// TestOrchestrator_SubmitDuringPass_DoesNotWriteStore submits installs and
// external-app changes while a convergence pass is blocked mid-flight, and
// proves the handler goroutines wrote no store row: the rows appear only when
// the loop drains the intents. Run under -race: a handler write would race the
// pass over the same stores.
func TestOrchestrator_SubmitDuringPass_DoesNotWriteStore(t *testing.T) {
	// Built here rather than on the shared harness: the registry must return
	// the blocking configurator for "slow", and testify matches expectations
	// in registration order, so the specific expectation has to come first.
	g := graph.New(graph.NewMapRepository())

	appStore := NewFakeAppStore()
	catalogCache := NewFakeCatalogCache()
	catalogCache.AddApp(&catalog.App{CatalogID: "slow", DisplayName: "Slow", Version: "1.0.0", Port: 8096})
	catalogCache.AddApp(&catalog.App{CatalogID: "jellyfin", DisplayName: "Jellyfin", Version: "1.0.0", Port: 8096})

	release := make(chan struct{})
	registry := new(MockConfiguratorRegistry)
	registry.On("Get", "slow").Return(&blockingConfigurator{release: release})
	registry.On("Get", mock.Anything).Return(nil).Maybe()

	extStore := NewFakeExternalAppStore()
	orch := NewOrchestrator(
		g,
		registry,
		catalogCache,
		"/tmp/bloud-test",
		newTestLogger(),
		OrchestratorConfig{
			Stores:       StoresConfig{AppStore: appStore, ExternalApps: extStore},
			CatalogGraph: NewFakeAppGraph(),
		},
	)

	done := make(chan struct{})
	go func() {
		defer close(done)
		orch.converge(context.Background(), []Intent{NewInstallAppIntent("slow")})
	}()

	// Wait until the pass is mid-flight: the drain recorded the "slow" row and
	// the node is sitting in the blocking PreStart.
	require.Eventually(t, func() bool {
		app, err := appStore.GetByCatalogID("slow")
		return err == nil && app != nil && app.Status == store.AppStatusInstalling
	}, 2*time.Second, 5*time.Millisecond, "the pass never reached its blocking phase")

	// Handler-goroutine submissions while the pass runs.
	orch.Submit(NewInstallAppIntent("jellyfin"))
	orch.Submit(NewAddExternalAppIntent(ExternalAppSpec{
		ID: "ext-1", Kind: "app", Source: "app:radarr", Name: "Radarr", URL: "http://radarr.local",
	}))

	apps, err := appStore.GetAll()
	require.NoError(t, err)
	for _, app := range apps {
		assert.NotEqual(t, "jellyfin", app.CatalogID, "Submit wrote an app row from the handler goroutine")
	}
	extApps, err := extStore.GetAll()
	require.NoError(t, err)
	assert.Empty(t, extApps, "Submit wrote an external row from the handler goroutine")

	// Release the pass; the loop must finish the blocked pass and then drain
	// the submitted intents.
	close(release)
	<-done

	// A second converge drains the queue the submissions filled.
	pending := orch.queue.Drain()
	require.NotEmpty(t, pending)
	orch.converge(context.Background(), pending)

	jellyfin, err := appStore.GetByCatalogID("jellyfin")
	require.NoError(t, err)
	require.NotNil(t, jellyfin, "the drain recorded the install the handler submitted")
	extApp, err := extStore.Get("ext-1")
	require.NoError(t, err)
	require.NotNil(t, extApp, "the drain recorded the external app the handler submitted")
}

// FakeExternalAppStore is an in-memory external app store for the
// single-writer tests.
type FakeExternalAppStore struct {
	mu   sync.Mutex
	apps map[string]*store.ExternalApp
}

func NewFakeExternalAppStore() *FakeExternalAppStore {
	return &FakeExternalAppStore{apps: make(map[string]*store.ExternalApp)}
}

func (f *FakeExternalAppStore) GetAll() ([]*store.ExternalApp, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var apps []*store.ExternalApp
	for _, app := range f.apps {
		apps = append(apps, app)
	}
	return apps, nil
}

func (f *FakeExternalAppStore) Get(id string) (*store.ExternalApp, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.apps[id], nil
}

func (f *FakeExternalAppStore) FindBySource(_ string) (*store.ExternalApp, error) {
	return nil, nil
}

func (f *FakeExternalAppStore) FindAllBySource(_ string) ([]*store.ExternalApp, error) {
	return nil, nil
}

func (f *FakeExternalAppStore) Upsert(app *store.ExternalApp) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.apps[app.ID] = app
	return nil
}

func (f *FakeExternalAppStore) Delete(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.apps, id)
	return nil
}

func (f *FakeExternalAppStore) SetOnChange(func(store.Change)) {}
