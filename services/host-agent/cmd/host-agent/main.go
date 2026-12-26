// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/bloud-os/bloud/pkg/appclient"
	"github.com/bloud-os/bloud/pkg/authentik"
	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/services/host-agent/internal/api"
	"github.com/bloud-os/bloud/services/host-agent/internal/appconfig"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/config"
	containerruntime "github.com/bloud-os/bloud/services/host-agent/internal/container"
	"github.com/bloud-os/bloud/services/host-agent/internal/containersvc"
	"github.com/bloud-os/bloud/services/host-agent/internal/db"
	"github.com/bloud-os/bloud/services/host-agent/internal/endpoints"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/orchestrator"
	"github.com/bloud-os/bloud/services/host-agent/internal/eventbus"
	"github.com/bloud-os/bloud/services/host-agent/internal/hostset"
	"github.com/bloud-os/bloud/services/host-agent/internal/inference"
	"github.com/bloud-os/bloud/services/host-agent/internal/netutil"
	"github.com/bloud-os/bloud/services/host-agent/internal/podman"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/bloud-os/bloud/services/host-agent/internal/system"
	"github.com/bloud-os/bloud/services/host-agent/internal/timezone"
	"github.com/bloud-os/bloud/services/host-agent/internal/wire"
)

// systemConvergenceTimeout bounds how long the control plane waits for the
// first convergence pass before giving up on startup.
//
// It is derived from the per-node PostStart budget rather than picked
// independently, because the two are coupled: the budget is
// appclient.MaxWaitBudget, so a gate set at or below it would let a single
// node spending its full budget trip the startup timeout and take the whole
// control plane down. That is a worse failure than the per-node ERROR the
// budget exists to produce. The margin is for the other levels that have to
// converge in the same window.
const systemConvergenceTimeout = appclient.MaxWaitBudget + 5*time.Minute

func main() {
	// Check for subcommands
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "init-secrets":
			os.Exit(runInitSecrets(os.Args[2:]))
		}
	}

	// Default: run the server
	runServer()
}

func runServer() {
	logger := setupLogging()
	logger.Info("starting Bloud host agent")

	// The rootless network backend decides whether container network
	// calls are reliable. A buggy pasta surfaces as mystery timeouts
	// months after install, so say so at startup instead.
	netutil.CheckRootlessNetwork(logger)

	// The signal context is created before the first convergence pass is waited
	// on: a Ctrl-C during a slow boot has to stop the wait instead of being
	// swallowed until it ends, and the auth retry below is cancelled with
	// everything else.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	stack := buildAgentStack(logger)

	fastGated := stack.applyDevFastGate()

	// The intent loop runs under its own cancellable context. shutdownAgentServer
	// below stops it deliberately and waits for the active pass; there is no
	// deferred database close here, because the database must stay open until
	// the loop that writes to it has stopped.
	orchCtx, stopOrchestrator := context.WithCancel(context.Background())
	defer stopOrchestrator()
	go stack.orch.Start(orchCtx)

	server := api.NewServer(stack.database, stack.serverCfg, logger)
	startAgentListener(server, logger)

	// The listener is open and the intent loop is running. The first
	// convergence pass is reported, not waited on: the bootstrap gate already
	// holds the API until that pass lands, and blocking here bought nothing
	// once a failed pass stopped ending the process. Everything below this point
	// is useful before the system is up, and the two things that are only useful
	// after it (the convergence report and the container DNS check) run in the
	// goroutine below when the pass lands.
	go func() {
		if fastGated {
			watchConvergenceBehindFastGate(server, logger)
		} else {
			waitForSystemConvergence(ctx, server, logger)
		}
		logDNSDiagnostic(stack, logger)
	}()

	// Login has to come back on its own if the identity provider was late. The
	// loop ends as soon as the dashboard's OIDC client is initialized.
	go server.RetryAuth(ctx, api.DefaultAuthRetryInterval)

	startBackgroundCollectors(ctx, stack.database, logger)

	<-ctx.Done()
	logger.Info("shutdown signal received")
	shutdownAgentServer(server, stack.orch, stack.database, logger)
}

// httpDrainer stops the listener and drains in-flight requests. It is the
// slice of *api.Server the shutdown sequence needs, so the stop order can be
// tested with a recording double.
type httpDrainer interface {
	Shutdown(ctx context.Context) error
}

// passStopper stops the intent loop and waits for the active convergence
// pass. It is the slice of *orchestrator.Orchestrator the shutdown sequence
// needs.
type passStopper interface {
	Stop()
}

// shutdownBudget bounds the HTTP drain. In-flight requests get this long to
// finish; past it the shutdown reports the deadline and moves on, because a
// stuck request is no reason to hold the process open forever.
const shutdownBudget = 10 * time.Second

// shutdownAgentServer runs the shutdown sequence in a fixed order:
//
//  1. stop the HTTP listener and drain in-flight requests, so no client is
//     left waiting on a connection the process is about to close;
//  2. stop the intent loop and wait for the active convergence pass, so no
//     pass is mid-write when the database goes away;
//  3. close the database, last, because both steps above still read it.
//
// Every step logs its own failure and the sequence continues: a step that
// failed cannot be repaired by skipping the ones after it.
func shutdownAgentServer(server httpDrainer, orch passStopper, database *sql.DB, logger *slog.Logger) {
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownBudget)
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
	} else {
		logger.Info("http server drained")
	}

	if orch != nil {
		orch.Stop()
	}

	if err := database.Close(); err != nil {
		logger.Error("failed to close the database", "error", err)
	}
	logger.Info("agent stopped")
}

// agentStack is everything startup builds once. The same store pointers go to
// both the orchestrator and the API: the catalog refresh endpoint has to
// refresh the cache the orchestrator reads, and app-status writes have to fire
// the change hook the SSE stream listens to.
type agentStack struct {
	cfg          *config.Config
	database     *sql.DB
	client       *podman.Client
	runtime      containerruntime.Runtime
	hosts        *hostset.Resolver
	settings     *store.SettingsStore
	timezone     *timezone.Resolver
	vars         *configurator.TemplateVars
	registry     *configurator.Registry
	eventsBus    *eventbus.Bus
	app          *store.AppStore
	externalApps *store.ExternalAppStore
	catalog      *catalog.MemoryCache
	authClient   *authentik.Client
	authRef      *api.AuthRef
	orch         *orchestrator.Orchestrator
	serverCfg    api.ServerConfig
}

// buildAgentStack brings up every long-lived piece of the agent: config,
// database, container runtime, host state, configurator registry, stores, the
// auth handle, and the orchestrator.
func buildAgentStack(logger *slog.Logger) *agentStack {
	st := &agentStack{
		cfg:       loadAgentConfig(logger),
		eventsBus: eventbus.New(),
	}
	st.database = openAgentDatabase(st.cfg, logger)

	// Podman client and runtime: the client is shared by the runtime, the
	// container service, the configurator deps, and the warm-stack check the
	// dev fast gate runs.
	st.client = newAgentPodmanClient(logger)
	st.runtime = containerruntime.NewPodmanRuntime(st.client)

	// The address and the clock are settings, so the settings rows are their only
	// copy. Both resolvers read those rows on demand and are shared between the
	// configurators, the orchestrator, and the API, so a save in Settings takes
	// effect on the next pass with nothing to keep in step.
	settingsStore := store.NewSettingsStore(st.database)
	st.settings = settingsStore
	st.hosts = newAddressResolver(settingsStore, st.cfg, logger)
	st.timezone = timezone.NewResolver(settingsStore, store.SettingTimezone, logger)

	// One template-var store, handed to both the orchestrator and the authentik
	// configurator, so the LDAP token PostStart records is visible to the
	// orchestrator without either of them holding a mutable map.
	st.vars = buildTemplateVars(st.cfg)
	// The operator's login name is the principal for per-user state an app has
	// to create on their behalf (Radicale's synced calendar collections). The
	// first-run setup row is the operator: setup creates it before any other
	// user can exist. Read fresh on each pass so a user created after startup
	// is seen without a restart.
	prefs := store.NewPreferencesStore(st.database)
	operatorUsername := func() string {
		username, err := prefs.FirstUser()
		if err != nil {
			logger.Warn("could not read the first-run user", "error", err)
			return ""
		}
		return username
	}
	st.registry = buildConfiguratorRegistry(st.cfg, logger, st.hosts, st.client, st.vars, operatorUsername)

	openAgentStoresInto(st, logger)

	// The auth ref exists before the orchestrator because the orchestrator's
	// host-change hook re-ensures the dashboard OAuth app. The hook crosses
	// into the builder as a plain func(), so wire never imports the API
	// package.
	st.authClient = api.NewAuthentikClient(st.cfg.AuthentikPort, st.cfg.AuthentikToken, st.cfg.BaseDomain)
	st.serverCfg = agentServerConfig(st)
	st.authRef = api.NewAuthRef(st.authClient, store.NewSessionStore(st.database), st.serverCfg, logger)
	st.serverCfg.Authentik = st.authClient
	st.serverCfg.AuthRef = st.authRef

	// One builder owns the orchestrator wiring. Nothing else constructs one.
	out, err := wire.Build(st.wireInput())
	if err != nil {
		logger.Error("failed to build the orchestrator", "error", err)
		os.Exit(1)
	}
	st.orch = out.Orchestrator
	st.serverCfg.Orchestrator = out.Orchestrator
	return st
}

// openAgentStoresInto builds the four shared stores and loads the catalog.
func openAgentStoresInto(st *agentStack, logger *slog.Logger) {
	st.app = store.NewAppStore(st.database)
	st.externalApps = store.NewExternalAppStore(st.database)
	// AI upstreams used to live in the settings KV with one instance-scoped key.
	// They are external provider records now, and the move happens before the
	// orchestrator builds because that is the first thing to read the new
	// location.
	if err := inference.MigrateUpstreamsToExternal(
		store.NewSettingsStore(st.database), st.externalApps, st.cfg.Secrets, logger,
	); err != nil {
		logger.Error("failed to migrate AI upstreams into the external provider registry", "error", err)
		os.Exit(1)
	}
	// The second AI move: the per-contract endpoint records and the instance
	// default model become pool endpoints and capability selections. Same reason,
	// same place: the orchestrator must never resolve half a migration.
	if _, _, err := endpoints.Migrate(
		endpoints.New(store.NewSettingsStore(st.database), st.externalApps, st.cfg.Secrets), logger,
	); err != nil {
		logger.Error("failed to migrate AI settings into the endpoint pool", "error", err)
		os.Exit(1)
	}
	st.catalog = catalog.NewMemoryCache()
	if err := st.catalog.Refresh(catalog.NewLoader(st.cfg.AppsDir)); err != nil {
		logger.Error("failed to load the app catalog", "apps_dir", st.cfg.AppsDir, "error", err)
		os.Exit(1)
	}
}

// setupLogging installs the JSON logger the whole process writes through.
func setupLogging() *slog.Logger {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	slog.SetDefault(logger)
	return logger
}

// loadAgentConfig loads configuration, or ends the process. There is no
// fallback configuration: a missing required value is a startup failure, not a
// silently defaulted one.
func loadAgentConfig(logger *slog.Logger) *config.Config {
	cfg, err := config.Load()
	if err != nil {
		logger.Error("failed to load configuration", "error", err)
		os.Exit(1)
	}
	logger.Info("loaded configuration",
		"port", cfg.Port,
		"data_dir", cfg.DataDir,
		"apps_dir", cfg.AppsDir,
	)
	return cfg
}

// openAgentDatabase creates the data directory and opens SQLite. The database
// is instant to bring up: there is no postgres dependency at this layer.
func openAgentDatabase(cfg *config.Config, logger *slog.Logger) *sql.DB {
	if err := os.MkdirAll(cfg.DataDir, 0755); err != nil {
		logger.Error("failed to create data directory", "error", err)
		os.Exit(1)
	}
	database, err := db.InitDB(cfg.DataDir)
	if err != nil {
		logger.Error("failed to initialize database", "error", err)
		os.Exit(1)
	}
	logger.Info("database initialized successfully")
	return database
}

// newAgentPodmanClient opens the podman connection the runtime, the
// configurator deps, and the warm-stack check all share.
func newAgentPodmanClient(logger *slog.Logger) *podman.Client {
	client, err := podman.NewClient()
	if err != nil {
		logger.Error("failed to create podman client", "error", err)
		os.Exit(1)
	}
	return client
}

// buildConfiguratorRegistry wires the app configurator dependencies. System
// configurators are registered eagerly; app configurators self-register
// factories (apps/<name>/registration.go) and are instantiated lazily on
// first lookup.
//
// vars is the same store the orchestrator renders container specs from, not a
// fresh one. The authentik configurator writes the LDAP outpost token into it
// during PostStart and the orchestrator reads {{authentikLdapToken}} when it
// builds the outpost's container spec two seconds later; a second store would
// take the write and the read to different objects, leave the placeholder
// unresolved, and the outpost would come up permanently unable to fetch its
// configuration. See the note on configurator.TemplateVars.
//
// restartContainer forces a running container to stop and start again, so its
// process re-execs and re-reads on-disk config. Configurators use this where
// the app's own in-app restart is unreliable under a container init (Home
// Assistant). Stop grace lets the app shut down cleanly before SIGKILL.
func buildConfiguratorRegistry(cfg *config.Config, logger *slog.Logger, hosts *hostset.Resolver, client *podman.Client, vars *configurator.TemplateVars, operatorUsername func() string) *configurator.Registry {
	restartContainer := func(ctx context.Context, name string) error {
		if err := client.StopContainer(ctx, name, 30); err != nil {
			return err
		}
		return client.StartContainer(ctx, name)
	}
	// containerRunning lets a configurator tell a stopped container from a
	// running one when a read depends on the container being up (Hermes' config
	// that only the container can read). A missing container is not running.
	containerRunning := func(ctx context.Context, name string) (bool, error) {
		details, err := client.InspectContainer(ctx, name)
		if err != nil {
			return false, err
		}
		return details != nil && details.State == "running", nil
	}
	registry := configurator.NewRegistry(logger,
		appconfig.AppDeps(cfg, logger, hosts, restartContainer, client.ExecWithEnv, containerRunning, operatorUsername))
	appconfig.RegisterSystem(cfg, containerruntime.NewPodmanRuntime(client), vars)
	return registry
}

// agentServerConfig assembles the API server config from the stack.
func agentServerConfig(st *agentStack) api.ServerConfig {
	cfg := st.cfg
	return api.ServerConfig{
		RefreshAuthentikToken: func() string { return cfg.ReadAuthentikToken(slog.Default()) },
		AppsDir:               cfg.AppsDir,
		DataDir:               cfg.DataDir,
		TraefikDynamicDir:     cfg.TraefikDynamicDir,
		BaseDomain:            cfg.BaseDomain,
		TraefikPort:           cfg.TraefikPort,
		Port:                  cfg.Port,
		SSOHostSecret:         cfg.SSOHostSecret,
		SSOBaseURL:            cfg.SSOBaseURL,
		SSOAuthentikURL:       cfg.SSOAuthentikURL,
		SSOIssuerURL:          cfg.SSOIssuerURL,
		AuthentikToken:        cfg.AuthentikToken,
		AuthentikPort:         cfg.AuthentikPort,
		TrustedLocalNets:      cfg.TrustedLocalNets,
		APIToken:              cfg.APIToken,
		DevCORS:               cfg.DevCORS,
		Hosts:                 st.hosts,
		Timezone:              st.timezone,
		DNSDiagnostics:        system.NewDNSDiagnostics(st.client, func() string { return st.hosts.Get().PrimaryBaseURL() }),
		EventsBus:             st.eventsBus,
		Settings:              st.settings,
		RuntimeHealth:         st.client,
		LDAPOutput:            cfg.LDAPOutput(),
		Registry:              st.registry,
		TemplateVars:          st.vars,
		Secrets:               cfg.Secrets,
		AppStore:              st.app,
		ExternalApps:          st.externalApps,
		CatalogCache:          st.catalog,
	}
}

// wireInput maps the stack onto the orchestrator builder's input.
func (st *agentStack) wireInput() wire.Input {
	cfg := st.cfg
	sso := orchestrator.SSOConfig{
		LDAPOutput:      cfg.LDAPOutput(),
		SSOBaseURL:      cfg.SSOBaseURL,
		SSOHostSecret:   cfg.SSOHostSecret,
		SSOAuthentikURL: cfg.SSOAuthentikURL,
		SSOIssuerURL:    cfg.SSOIssuerURL,
	}
	if st.authClient != nil {
		sso.SSO = st.authClient
	}
	return wire.Input{
		Logger:            slog.Default(),
		DB:                st.database,
		CatalogCache:      st.catalog,
		Registry:          st.registry,
		AppsDir:           cfg.AppsDir,
		DataDir:           cfg.DataDir,
		TraefikDynamicDir: cfg.TraefikDynamicDir,
		Tuning: orchestrator.TuningConfig{
			SelfHealInterval: cfg.ReconcileInterval,
			ImageGCGrace:     cfg.ImageGCGrace,
			Events:           st.eventsBus,
		},
		Runtime: orchestrator.RuntimeConfig{
			Containers:       st.runtime,
			ContainerService: containersvc.NewPodman(st.client),
			TemplateVars:     st.vars,
			TraefikPort:      cfg.TraefikPort,
			AgentPort:        cfg.Port,
			Timezone:         st.timezone,
		},
		Stores: orchestrator.StoresConfig{
			AppStore:     st.app,
			Settings:     st.settings,
			Secrets:      cfg.Secrets,
			ExternalApps: st.externalApps,
		},
		SSO: sso,
		Hosts: orchestrator.HostsConfig{
			Hosts:          st.hosts,
			OnHostsChanged: st.authRef.Ensure,
		},
	}
}

// applyDevFastGate decides whether the API opens before the first convergence
// pass. On a stack that is already up, it opens now instead of behind a full
// convergence pass. It falls back to the ordinary wait whenever the conditions
// are not met, so a cold boot is unchanged. See DevFastGateEnv for what this
// trades away and why it is opt-in.
func (st *agentStack) applyDevFastGate() bool {
	logger := slog.Default()
	if !devFastGateEnabled(os.Getenv) {
		return false
	}
	apps, catalogErr := st.catalog.GetAll()
	report, warmErr := checkWarmStack(context.Background(), st.client, systemContainerNames(apps))
	if catalogErr != nil {
		warmErr = catalogErr
	}
	decision := decideDevFastGate(report, warmErr, authReady(st.authRef))
	if !decision.Open {
		logger.Info("dev fast gate: not opening early, waiting for full convergence", "why", decision.Reason)
		return false
	}
	st.serverCfg.Gate = closedGate()
	logger.Info("dev fast gate: opening the API now, first convergence pass runs in the background", "why", decision.Reason)
	return true
}

// startAgentListener opens the listener before convergence. Until the
// orchestrator reports ready the server answers with a static loading page
// (and 503 for /api), so a browser hitting Traefik during bootstrap sees the
// page instead of Traefik's 502.
func startAgentListener(server *api.Server, logger *slog.Logger) {
	go func() {
		if err := server.Start(); err != nil {
			logger.Error("server failed", "error", err)
			os.Exit(1)
		}
	}()
}

// startBackgroundCollectors runs the periodic housekeeping that has no owner
// in the request path.
func startBackgroundCollectors(ctx context.Context, database *sql.DB, logger *slog.Logger) {
	// Background system stats collector.
	system.StartStatsCollector(ctx)
	// Background purge of expired sessions (SQLite has no TTL).
	store.StartSessionPurger(ctx, store.NewSessionStore(database), logger)
}

// logDNSDiagnostic runs the container DNS check once at startup. A podman
// sandbox that captured stale resolver upstreams at boot is otherwise visible
// only as an app that cannot resolve its OIDC issuer; this makes it a system
// warning with the observed sandbox upstreams attached.
func logDNSDiagnostic(st *agentStack, logger *slog.Logger) {
	if st.serverCfg.DNSDiagnostics == nil {
		return
	}
	diag := st.serverCfg.DNSDiagnostics.Check(context.Background())
	switch {
	case diag.Diverged:
		logger.Warn("container DNS resolver diverges from the host",
			"host", diag.Host,
			"container", diag.Container,
			"container_nameservers", diag.ContainerNameservers,
			"detail", diag.Detail)
	case diag.Skipped:
		logger.Debug("container DNS check skipped", "host", diag.Host, "detail", diag.Detail)
	}
}

// convergenceOutcome is what the startup wait concluded. The three reported
// outcomes are distinct on purpose: a timeout is not a failure (the first pass
// simply had not landed), and a failure is not a success even when the first
// pass returned.
type convergenceOutcome int

const (
	// convergenceInterrupted is not a verdict: the shutdown signal arrived
	// while the wait was running.
	convergenceInterrupted convergenceOutcome = iota
	convergenceConverged
	convergenceTimedOut
	convergenceFailed
)

// waitForSystemConvergence reports the first convergence pass and its result,
// bounded by systemConvergenceTimeout so a pass that never lands still
// produces a verdict.
//
// A failure or a timeout is logged and nothing more. It used to call
// os.Exit(1), which under a restart policy became a crash loop with no
// diagnosable state: every restart served a fresh bootstrap page, and the only
// evidence was in the previous run's log. A live process reports the same
// failure through GET /api/health, keeps the dashboard reachable so an operator
// can see which app is in ERROR, and lets the self-healing pass retry until the
// cause is gone. Nothing in this process is better off dead.
//
// The outcome is returned for the caller and the tests; in the process the
// return value is only the log record.
func waitForSystemConvergence(ctx context.Context, server *api.Server, logger *slog.Logger) convergenceOutcome {
	return reportSystemConvergence(ctx, server, logger, systemConvergenceTimeout)
}

// reportSystemConvergence is waitForSystemConvergence with the window as a
// parameter, so a test can drive the timeout path without waiting for it.
func reportSystemConvergence(ctx context.Context, server *api.Server, logger *slog.Logger, window time.Duration) convergenceOutcome {
	logger.Info("waiting for system apps to converge")
	readyCtx, cancel := context.WithTimeout(ctx, window)
	defer cancel()
	select {
	case <-server.OrchestratorReady():
		server.InitAuth()
		if err := server.CheckSystemHealth(); err != nil {
			logger.Error("system apps are not healthy after the first convergence pass; "+
				"the API stays up and reports unhealthy, and the self-healing pass keeps retrying",
				"error", err)
			return convergenceFailed
		}
		// The health check is control-plane liveness: loop, database, runtime.
		// A healthy control plane can still have finished its first pass with a
		// system app in ERROR, so the startup log names them instead of
		// reporting success over a broken bootstrap.
		if notReady := server.SystemAppsNotReady(); len(notReady) > 0 {
			logger.Error("the first convergence pass finished but system apps are not RUNNING; "+
				"the API stays up and /api/setup/status reports them",
				"apps", notReady)
			return convergenceFailed
		}
		logger.Info("system apps converged successfully")
		return convergenceConverged
	case <-readyCtx.Done():
		if ctx.Err() != nil {
			logger.Info("shutdown signal received while waiting for the first convergence pass")
			return convergenceInterrupted
		}
		logger.Error("system apps did not converge within the startup window; "+
			"the API stays up and reports unhealthy, and the self-healing pass keeps retrying",
			"window", window.String())
		return convergenceTimedOut
	}
}

// newAddressResolver builds the address resolver: the stored public URL plus
// the legacy env fallbacks, read on demand. It logs the address it resolves at
// boot, and the proxy layers that disagree, so "SSO does not work behind my
// proxy" is a one-line answer instead of three candidates. Resolution failures
// degrade to the built-in default rather than aborting boot; the instance must
// still come up reachable on localhost.
func newAddressResolver(settingsStore *store.SettingsStore, cfg *config.Config, logger *slog.Logger) *hostset.Resolver {
	env := hostset.Input{
		BaseDomain:   cfg.BaseDomain,
		SSOBaseURL:   cfg.SSOBaseURL,
		PublicScheme: cfg.PublicScheme,
		ServedPort:   cfg.TraefikPort,
	}
	r := hostset.NewResolver(settingsStore, store.SettingPublicURL, env, logger)
	hostSet := r.Get()
	logger.Info("address resolved",
		"url", hostSet.PrimaryBaseURL(),
		"issuer", hostSet.IssuerBaseURL())

	// tlsAtTraefik is false because Bloud ships no certificate resolver at
	// Traefik; when a deployment does terminate there, this is the call site
	// that changes.
	//
	// The trust set is the effective one, not the raw config: an empty
	// BLOUD_TRUSTED_PROXY_NETS selects the private-range default, which is what
	// Traefik actually trusts. Passing the raw config reported a broken login
	// flow on every https install whose terminator the default already covers.
	for _, issue := range hostSet.ProxyConsistency(appconfig.EffectiveTrustedProxyNets(cfg.TrustedProxyNets), false) {
		logger.Warn("address configuration issue",
			"code", issue.Code,
			"issuer", hostSet.IssuerBaseURL(),
			"detail", issue.Message)
	}
	return r
}

// buildTemplateVars builds the template-variable store shared by the
// orchestrator and the authentik configurator. The LDAP outpost token is not
// in the static set: it is issued at runtime and recorded through the store's
// named setter, which is what keeps that one mutable value guarded.
func buildTemplateVars(cfg *config.Config) *configurator.TemplateVars {
	return configurator.NewTemplateVars(map[string]string{
		"postgresPassword":        cfg.PostgresPassword,
		"authentikSecretKey":      cfg.Secrets.GetAuthentikSecretKey(),
		"authentikBootstrapToken": cfg.Secrets.GetAuthentikBootstrapToken(),
		"authentikAdminPassword":  cfg.AuthentikAdminPassword,
		"authentikAdminEmail":     cfg.AuthentikAdminEmail,
	})
}

// authReady reports whether the dashboard's OIDC client is initialized. The
// fast gate requires it: opening the API without a working login would trade
// one kind of broken dashboard for another.
func authReady(ref *api.AuthRef) bool {
	cfg := ref.Get()
	return cfg != nil && cfg.OIDCConfig != nil
}

// watchConvergenceBehindFastGate reports the first convergence pass after the
// dev fast gate has already opened the API. The API is live; this only waits for
// the pass to land so it can report the result.
//
// It runs in the caller's goroutine (runServer starts one) and never ends the
// process: a background pass that finished badly is a dashboard problem, and
// killing the editor loop the fast gate exists to keep fast would be worse.
func watchConvergenceBehindFastGate(server *api.Server, logger *slog.Logger) {
	<-server.OrchestratorReady()
	server.InitAuth()
	if err := server.CheckSystemHealth(); err != nil {
		logger.Warn("dev fast gate: background convergence finished with an unhealthy system", "error", err)
		return
	}
	logger.Info("dev fast gate: background convergence finished cleanly")
}
