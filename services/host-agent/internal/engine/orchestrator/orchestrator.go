// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/endpoints"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/graph"
	"github.com/bloud-os/bloud/services/host-agent/internal/eventbus"
	"github.com/bloud-os/bloud/services/host-agent/internal/hostset"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/bloud-os/bloud/services/host-agent/internal/timezone"
	"github.com/bloud-os/bloud/services/host-agent/internal/traefikgen"
)

const maxOrchestratorEvents = 20

// DefaultAppPhaseBudget bounds one configurator phase -- PreStart or PostStart
// -- for one app on one pass, when the configured
// OrchestratorConfig.AppPhaseBudget is zero.
//
// It is configurator.PhaseBudget rather than a number of the orchestrator's own
// choosing so the ceiling apps compile against is the same value the framework
// enforces, and the apps/configtest harness rule that checks every declared
// wait can read it from the same place. See that constant for why the unit is
// the app and why each phase gets its own full allowance.
const DefaultAppPhaseBudget = configurator.PhaseBudget

// OrchestratorStatus is a snapshot of the orchestrator's current state for
// the developer API.
type OrchestratorStatus struct {
	QueueDepth     int             `json:"queueDepth"`
	IsConverging   bool            `json:"isConverging"`
	RecentActivity []ActivityEvent `json:"recentActivity"`
	// LoopStopped reports the intent loop has exited. A dead loop is
	// otherwise indistinguishable from an idle one: every Submit answers
	// 202 while nothing reconciles.
	LoopStopped bool `json:"loopStopped"`
	// LastConverged is when the most recent convergence pass completed
	// (zero until the first one finishes).
	LastConverged time.Time `json:"lastConverged"`
	// ResyncRestartSignals lists the nodes whose consecutive resync restarts
	// crossed the warning threshold: they keep reporting a config change that
	// never settles. The restarts still happen; this is the record that says
	// something is wrong. Empty when no node has crossed the threshold.
	ResyncRestartSignals []ResyncRestartSignal `json:"resyncRestartSignals,omitempty"`
	// ResyncCostSignals lists the nodes whose config resync keeps exceeding the
	// cost budget. Nothing is failing on those nodes, which is exactly why they
	// need a signal of their own: a no-op that costs seconds every pass is a slow
	// instance, not a broken one, and it is invisible to every other watch.
	// Empty when no node has crossed the threshold.
	ResyncCostSignals []ResyncCostSignal `json:"resyncCostSignals,omitempty"`
}

// ActivityEvent records a single orchestrator lifecycle event.
type ActivityEvent struct {
	Time   time.Time `json:"time"`
	Event  string    `json:"event"` // "intent_enqueued", "drain_complete", "converge_start", "converge_step", "converge_complete"
	Detail string    `json:"detail"`
}

// OrchestratorConfig is the complete set of tunable parameters and optional
// dependencies for the Orchestrator, grouped by subsystem. Nil/zero fields
// disable the corresponding subsystem. All fields are set at construction time
// via NewOrchestrator. The subsystem structs live in config.go.
type OrchestratorConfig struct {
	Tuning  TuningConfig
	Runtime RuntimeConfig
	Stores  StoresConfig
	SSO     SSOConfig
	Hosts   HostsConfig
	// CatalogGraph is the install/remove planner. Nil disables planning.
	CatalogGraph catalog.AppGraphInterface
	// RefreshCatalogIfStale reloads the catalog cache when the metadata files
	// on disk are newer than the loaded catalog, and reports whether it
	// reloaded. Every convergence pass asks, so an update that changes a
	// metadata.yaml reaches the running agent without a restart. Nil disables
	// the check (a hand-built orchestrator keeps the load-once behaviour).
	RefreshCatalogIfStale func() (bool, error)
}

// Orchestrator drives app nodes through their lifecycle phases in dependency
// order, processing nodes within each level concurrently.
//
// Lifecycle phases per node:
//
//	INITIALIZING → PRESTART_CONFIG → STARTING → POSTSTART_CONFIG
//
// After all nodes in a reconcile pass complete their phases, routes are
// regenerated and then nodes are promoted to RUNNING. This ensures the UI
// shows an app as "installed" only once external access (Traefik routes) is
// live.
//
// Error handling:
//   - Individual app errors set the node to ERROR and are not propagated.
//   - ERROR is terminal: a node in ERROR is skipped on all subsequent passes
//     until its status is explicitly reset. Three things reset it: an install
//     intent, the self-healing retry of a retryable failure, and a catalog
//     spec-revision change. See retryErroredNodes and resetSpecChangedNode.
//   - A node whose dependency is in ERROR is also skipped (blocked).
//
// Staleness: a node that is already RUNNING is not assumed to still match the
// catalog or its providers. Every pass re-runs its PreStart and PostStart (the
// resync), and the container is recreated only when PreStart reports the config
// actually changed. See runResync.
type Orchestrator struct {
	// Core lifecycle fields
	graph    *graph.Graph
	registry configurator.RegistryInterface
	catalog  catalog.CacheInterface
	dataDir  string
	logger   *slog.Logger
	config   OrchestratorConfig
	// secrets resolves a provider's published credentials into an integration
	// binding. Nil when no store is configured.
	secrets configurator.AppSecretsProvider

	// Intent processing fields
	queue         *IntentQueue
	events        *eventbus.Bus
	appStore      store.AppStoreInterface
	catalogGraph  catalog.AppGraphInterface
	sso           SSOProvisioner
	ssoBaseURL    string
	ssoHostSecret string
	// ssoAuthentikURL is the browser-accessible Authentik URL used for OIDC
	// discovery; ssoIssuerURL is the issuer reachable from app containers.
	ssoAuthentikURL string
	ssoIssuerURL    string
	traefikGen      traefikgen.GeneratorInterface

	// Live address state (nil = legacy single-URL mode from config).
	hosts        *hostset.Resolver
	settings     store.SettingsStoreInterface
	externalApps store.ExternalAppStoreInterface
	// positions cleans up grid layout rows when an app is uninstalled. Nil
	// leaves an uninstalled app's saved position orphaned.
	positions store.PositionStoreInterface
	// revisions stores durable integration edge revisions. Nil disables the row
	// reconcile step.
	revisions   store.RevisionStoreInterface
	revisionsMu sync.Mutex
	// edgeSnapshots names the input components that changed. They live in
	// memory only, so a change made while host-agent is stopped reports the
	// generic reason on the first pass after a restart.
	edgeSnapshots map[store.EdgeKey]edgeSnapshot
	// configSuccess tracks the nodes that completed their config phases in the
	// current pass, keyed by owner. Shared edge rows apply only after every
	// configuration-bearing node of the owner succeeds. configReadBacks holds
	// the contracts those nodes read back in the same pass, keyed by owner and
	// stamped onto the rows only with that apply.
	configSuccess   map[string]map[string]bool
	configReadBacks map[string]map[string]bool
	// ai is the endpoint pool and the capability selections that point at it. It
	// reads the two stores above and the secrets manager, so it is built here
	// rather than passed in: there is exactly one correct wiring and a second
	// argument that could disagree with the first is a chance to get it wrong.
	ai             *endpoints.Reader
	onHostsChanged func()
	// timezone is the live instance clock, read when a container spec is built.
	// Nil means Bloud states no zone, which is the same as an empty one.
	timezone *timezone.Resolver

	// sessionRevokes carries session-revoke requests from the drain phase to
	// the convergence pass that performs them. See session_revoke.go.
	sessionRevokes *revokeTracker

	// pendingStatusWrites buffers the app-row writes a graph transition asks
	// for. The graph callback runs on whichever goroutine moved the node, so
	// it only buffers; the convergence loop applies the buffer on its own
	// goroutine at the end of every pass. See flushStatusWrites.
	pendingMu           sync.Mutex
	pendingStatusWrites []statusWrite

	// Start/Stop lifecycle
	cancel  context.CancelFunc
	started chan struct{}
	ready   chan struct{}
	done    chan struct{}
	once    sync.Once

	// healWake is the one-slot mailbox the self-healing timer waits on:
	// every completed convergence pass pings it, which is how the timer
	// stays idle-based instead of running on a fixed schedule.
	healWake chan struct{}

	// containerOwner maps container node names to their owning app catalog ID.
	// Used for multi-container apps where node names differ from app catalog IDs.
	// e.g. "apps-authentik-server" → "authentik"
	containerOwner map[string]string

	// Activity log for the developer API
	activityMu  sync.Mutex
	activityBuf [maxOrchestratorEvents]ActivityEvent
	activityPos int
	converging  atomic.Bool
	// activeNodes are the nodes a goroutine is working on right now, which is
	// what lets the developer graph point at the node rather than only at the
	// pass. See markNodeActive.
	activeMu    sync.Mutex
	activeNodes map[string]bool
	// lastConverged holds the completion time of the most recent
	// convergence pass (nil until the first). Together with Stopped it
	// lets the health and developer surfaces tell a dead loop from a
	// healthy idle one.
	lastConverged atomic.Pointer[time.Time]

	// resync restart watchdog: raises a signal when one node keeps restarting
	// from the resync. It never withholds a restart. Built lazily so a
	// hand-constructed Orchestrator has a working one. See resync_watchdog.go.
	resyncWatchOnce  sync.Once
	resyncWatchValue *resyncWatch

	// resync cost watch: raises a signal when one node's resync keeps costing
	// more than the no-op bargain allows. Also observes only. See resync_cost.go.
	resyncCostOnce  sync.Once
	resyncCostValue *resyncCostWatch
}

// NewOrchestrator creates a fully-configured Orchestrator backed by the
// provided graph. All subsystem dependencies are supplied up-front via config;
// nil/zero fields disable the corresponding subsystem.
// catalogCache may be nil; when nil, SSO detection is disabled.
func NewOrchestrator(
	g *graph.Graph,
	registry configurator.RegistryInterface,
	catalogCache catalog.CacheInterface,
	dataDir string,
	logger *slog.Logger,
	config OrchestratorConfig,
) *Orchestrator {
	o := &Orchestrator{
		graph:           g,
		registry:        registry,
		catalog:         catalogCache,
		dataDir:         dataDir,
		logger:          logger,
		config:          config,
		appStore:        config.Stores.AppStore,
		secrets:         config.Stores.Secrets,
		catalogGraph:    config.CatalogGraph,
		sso:             config.SSO.SSO,
		ssoBaseURL:      config.SSO.SSOBaseURL,
		ssoHostSecret:   config.SSO.SSOHostSecret,
		ssoAuthentikURL: config.SSO.SSOAuthentikURL,
		ssoIssuerURL:    config.SSO.SSOIssuerURL,
		traefikGen:      config.Runtime.TraefikGen,
		hosts:           config.Hosts.Hosts,
		settings:        config.Stores.Settings,
		externalApps:    config.Stores.ExternalApps,
		positions:       config.Stores.Positions,
		revisions:       config.Stores.Revisions,
		ai:              endpoints.New(config.Stores.Settings, config.Stores.ExternalApps, config.Stores.Secrets),
		onHostsChanged:  config.Hosts.OnHostsChanged,
		timezone:        config.Runtime.Timezone,
		queue:           NewIntentQueue(DefaultDebounce),
		events:          config.Tuning.Events,
		started:         make(chan struct{}),
		ready:           make(chan struct{}),
		done:            make(chan struct{}),
		healWake:        make(chan struct{}, 1),
		containerOwner:  make(map[string]string),
	}
	o.setupStatusSync()
	o.setupNodeEvents()
	o.setupPullEvents()
	return o
}

// Enqueue adds an intent to the orchestrator's queue for processing.
func (o *Orchestrator) Enqueue(intent Intent) {
	o.logger.Info("intent enqueued", "type", intentTypeName(intent), "id", intent.IntentID())
	o.recordActivity("intent_enqueued", intentTypeName(intent))
	o.queue.Enqueue(intent)
}

// Submit is the handler-facing entry point: it records the intent in the
// queue and nothing else. The orchestrator loop is the only writer of
// lifecycle state (invariant 1): the drain arms of applyIntents write the
// store rows, and the status projection flushes them on the loop-owned path.
// A handler goroutine never touches a store, so an install answered with 202
// can never race the convergence pass over the same rows.
func (o *Orchestrator) Submit(intent Intent) {
	o.Enqueue(intent)
}

// Start runs an initial convergence pass and then processes intents as they
// arrive. It blocks until the context is canceled or Stop is called. Must be
// called exactly once (typically via goroutine).
func (o *Orchestrator) Start(ctx context.Context) {
	ctx, o.cancel = context.WithCancel(ctx)
	close(o.started)
	defer close(o.done)

	o.logger.Info("orchestrator started")

	// A 'running' operation row that survived a process restart means
	// the drive died mid-phase (phase writes happen before entering the
	// phase). Flip those to failed/retryable for diagnostic continuity;
	// normal convergence re-drives the work.
	if o.config.Stores.Operations != nil {
		if n, err := o.config.Stores.Operations.MarkOrphansInterrupted(); err != nil {
			o.logger.Error("operation recorder: orphan sweep failed", "error", err)
		} else if n > 0 {
			o.logger.Warn("operation recorder: flipped interrupted operations", "count", n)
		}
	}

	// Initial convergence (blocks until system apps are up).
	o.converge(ctx, nil)
	close(o.ready)

	// Arm the periodic pass after the boot pass, not before: the boot pass
	// is the activity the idle timer measures from, and arming it earlier
	// would let a tick land in the middle of bootstrap. It runs in its own
	// goroutine but submits into this same queue, so the single-writer rule
	// holds: there is still exactly one caller of converge.
	go o.startSelfHealing(ctx)

	for {
		intents, live := o.queue.WaitAndDrain(ctx)
		if !live {
			o.logger.Info("orchestrator stopped")
			return
		}
		if len(intents) == 0 {
			// A stale signal token can wake the wait with an empty queue
			// (see IntentQueue.WaitAndDrain). The loop survives; only a
			// canceled context stops it.
			continue
		}
		o.converge(ctx, intents)
	}
}

// Ready returns a channel that is closed after the first convergence pass completes.
func (o *Orchestrator) Ready() <-chan struct{} {
	return o.ready
}

// Stopped reports whether the intent loop has exited. While Start runs
// (idle or converging) it returns false; once Start has returned it
// returns true, so the health surface can see a dead loop instead of
// mistaking it for an idle one.
func (o *Orchestrator) Stopped() bool {
	select {
	case <-o.done:
		return true
	default:
		return false
	}
}

// LastConverged returns when the most recent convergence pass finished,
// or the zero time if none has.
func (o *Orchestrator) LastConverged() time.Time {
	if t := o.lastConverged.Load(); t != nil {
		return *t
	}
	return time.Time{}
}

// Stop cancels the intent processing loop and waits for it to finish.
// Safe to call multiple times.
func (o *Orchestrator) Stop() {
	o.once.Do(func() {
		<-o.started
		o.cancel()
		<-o.done
	})
}

// converge processes a batch of intents: applies them to stores, then
// converges the system state from the stores.
func (o *Orchestrator) converge(ctx context.Context, intents []Intent) {
	// Every exit from a pass counts as activity for the self-healing
	// timer, including the stub exit below: the pass either did the work or
	// had nothing to do, and either way the next one is due a full interval
	// later. Deferred first so it runs last, after the converging flag has
	// cleared.
	defer o.signalConverged()

	if o.appStore == nil {
		o.logger.Info("convergence pass complete (stub)", "intentCount", len(intents))
		return
	}

	o.converging.Store(true)
	defer o.converging.Store(false)
	o.recordActivity("converge_start", intentCount(len(intents)))

	start := time.Now()
	pendingClearData := make(map[string]bool)

	// The catalog moves on disk as well as in memory: an update replaces a
	// metadata.yaml while the process runs, and nothing else tells the engine.
	// Refresh before the planner sync so this pass plans against what is on
	// disk, then let the sync hand the refreshed definitions to the graph.
	o.refreshCatalogIfStale()

	// The planner graph is a view of the catalog, and the catalog moves
	// without telling the engine: a refresh-catalog adds apps the startup
	// build never saw. Sync the definitions from the cache before the drain
	// plans, so an install intent for a freshly added app plans against the
	// catalog the instance actually serves.
	o.syncCatalogGraph()

	if len(intents) > 0 {
		o.applyIntents(intents, pendingClearData)
		o.recordActivity("drain_complete", fmt.Sprintf("%d", len(intents)))
	}

	o.convergeFromStores(ctx, pendingClearData)
	now := time.Now()
	o.lastConverged.Store(&now)
	o.recordActivity("converge_complete", fmt.Sprintf("%s, %s", intentCount(len(intents)), time.Since(start).Round(time.Millisecond)))
}

// refreshCatalogIfStale reloads the catalog cache from disk when the loaded
// catalog is older than a metadata.yaml on disk. A load failure leaves the
// old cache in place and is logged: the pass keeps working on what it has,
// and the next pass tries again.
func (o *Orchestrator) refreshCatalogIfStale() {
	if o.config.RefreshCatalogIfStale == nil {
		return
	}
	refreshed, err := o.config.RefreshCatalogIfStale()
	if err != nil {
		o.logger.Warn("catalog refresh: failed to reload an updated catalog", "error", err)
		return
	}
	if refreshed {
		o.logger.Info("catalog refreshed: a metadata file on disk is newer than the loaded catalog")
		o.recordActivity("catalog_refresh", "metadata on disk changed")
	}
}

// syncCatalogGraph refreshes the planner graph's app definitions from the
// catalog cache. The graph is built once from disk at startup, but the cache
// is refreshed from disk on every refresh-catalog, so without this a plan
// would run against a snapshot older than the catalog the API serves, and an
// app added after startup could never be planned. A failed read leaves the
// graph as it is: the next pass syncs again.
func (o *Orchestrator) syncCatalogGraph() {
	if o.catalogGraph == nil || o.catalog == nil {
		return
	}
	apps, err := o.catalog.GetAll()
	if err != nil {
		o.logger.Warn("catalog graph sync: failed to read the catalog cache", "error", err)
		return
	}
	o.catalogGraph.SyncApps(apps)
}

// intentCount words a batch size for the activity feed. The feed is the one
// place the number is read as prose rather than scanned as a column, and "1
// intents" is the kind of detail that makes a reader distrust the rest.
func intentCount(n int) string {
	if n == 1 {
		return "1 intent"
	}
	return fmt.Sprintf("%d intents", n)
}

// Reconcile runs one full reconciliation pass over all graph nodes.
// Nodes are processed level by level (dependencies before dependents);
// nodes within the same level run concurrently.
//
// Returns an error only for infrastructure failures (e.g. corrupt graph);
// individual app lifecycle errors are recorded as ERROR status on the node.
func (o *Orchestrator) Reconcile(ctx context.Context) error {
	if o.revisions != nil {
		o.revisionsMu.Lock()
		o.configSuccess = make(map[string]map[string]bool)
		o.configReadBacks = make(map[string]map[string]bool)
		o.revisionsMu.Unlock()
	}
	if o.revisions != nil && o.appStore != nil {
		if apps, err := o.appStore.GetAll(); err == nil {
			appMap := make(map[string]*store.InstalledApp, len(apps))
			for _, app := range apps {
				appMap[app.CatalogID] = app
			}
			o.refreshRevisions(appMap)
		}
	}
	levels, err := o.graph.GetTopologicalLevels()
	if err != nil {
		return fmt.Errorf("get topological levels: %w", err)
	}

	o.logger.Info("reconcile pass started", "levels", len(levels))
	changedIDs := make(map[string]bool)

	for _, level := range levels {
		if err := o.processLevel(ctx, level, changedIDs); err != nil {
			return err
		}
	}

	o.applyPassEdges()

	// Sync routes now that all lifecycle phases are complete, so the UI never
	// shows an app as "installed" before its Traefik routes are live. A
	// generation failure blocks the promotion: an app without its route is not
	// reachable, so promoting it would advertise an app that does not answer.
	// The error ends the pass and the next pass retries the generation; the
	// unpromoted nodes re-enter the work set and are promoted only once the
	// routes exist.
	if err := o.SyncRoutes(); err != nil {
		o.logger.Error("route sync failed; changed nodes stay unpromoted until the next pass",
			"error", err)
		return fmt.Errorf("sync routes: %w", err)
	}

	for id := range changedIDs {
		o.logger.Info("marking node RUNNING after route generation", "app", id)
		_ = o.graph.SetActualStatus(id, graph.StatusRunning, "")
	}

	// The promotion events above only buffered the app-row writes; applying
	// them here is the loop-owned half of the status projection. See
	// flushStatusWrites.
	o.flushStatusWrites()

	return nil
}
