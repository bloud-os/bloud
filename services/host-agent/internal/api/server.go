// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/bloud-os/bloud/pkg/authentik"
	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	containerruntime "github.com/bloud-os/bloud/services/host-agent/internal/container"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/orchestrator"
	"github.com/bloud-os/bloud/services/host-agent/internal/eventbus"
	"github.com/bloud-os/bloud/services/host-agent/internal/hostset"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/bloud-os/bloud/services/host-agent/internal/system"
	"github.com/bloud-os/bloud/services/host-agent/internal/timezone"
	"github.com/go-chi/chi/v5"
)

// Server represents the HTTP server. Dependency initialization and route
// wiring is performed by NewRouter; Server retains the runtime state needed
// by main.go (orchestrator lifecycle, health checks).
type Server struct {
	cfg        ServerConfig
	router     *chi.Mux
	db         *sql.DB
	catalog    catalog.CacheInterface
	appStore   appStoreHelper
	orch       *orchestrator.Orchestrator
	runtime    runtimePinger
	authConfig *AuthRef
	logger     *slog.Logger
	// httpServer is the listener Shutdown drains. NewServer builds it once so
	// Shutdown always has something to close, even before Start runs, and so a
	// shutdown that races the listener start cannot leave the socket open.
	httpServer *http.Server
}

// appStoreHelper provides minimal app store access for health checks.
type appStoreHelper interface {
	getAll() ([]*appEntry, error)
}

type appEntry struct {
	CatalogID string
	Status    string
	IsSystem  bool
}

// ServerConfig holds paths and configuration for server initialization.
type ServerConfig struct {
	AppsDir           string
	DataDir           string
	TraefikDynamicDir string
	BaseDomain        string
	TraefikPort       int
	Port              int
	SSOHostSecret     string
	SSOBaseURL        string
	SSOAuthentikURL   string
	SSOIssuerURL      string
	AuthentikToken    string
	AuthentikPort     int
	// Hosts is the live address state (the public URL behind which SSO URLs are
	// derived); nil disables the address endpoints and URL resolution.
	Hosts    *hostset.Resolver
	Settings store.SettingsStoreInterface
	// Timezone is the live instance clock the address endpoints read and the
	// reconciler builds containers from; nil reports and accepts no zone.
	Timezone *timezone.Resolver
	// TrustedLocalNets lists CIDRs/IPs treated as local (loopback-equivalent)
	// for host-agent API requests (e.g. QEMU slirp NAT gateway).
	TrustedLocalNets []string
	// APIToken is the bearer credential that grants admin from a trusted
	// position (loopback or TrustedLocalNets). Position alone is never a
	// credential. An empty APIToken disables the position-based admin path
	// entirely (fail closed).
	APIToken              string
	RefreshAuthentikToken func() string
	LDAPOutput            *configurator.LDAPOutput
	Registry              configurator.RegistryInterface
	ContainerRuntime      containerruntime.Runtime
	TemplateVars          *configurator.TemplateVars
	// Secrets is the host secret store, handed to the orchestrator so
	// integration bindings can resolve a provider's published credentials.
	// Nil disables that half of a binding.
	Secrets configurator.AppSecretsProvider
	// EventsBus is the shared event bus (SSE streams + app-change
	// publishing). Nil creates one internally.
	EventsBus *eventbus.Bus

	// Orchestrator is the wired orchestrator the caller built (see
	// internal/wire). When set the router uses it as-is and never constructs
	// one, so the HTTP layer holds no orchestrator wiring knowledge.
	Orchestrator *orchestrator.Orchestrator

	// RuntimeHealth is the container runtime the health check pings. A
	// reachable runtime is not a property of the database or of the intent loop:
	// without Podman the agent can reconcile nothing, so /api/health has to say
	// so. Nil skips the probe, which is what a test with no runtime wants.
	RuntimeHealth runtimePinger

	// Gate overrides the channel that opens the bootstrap loading gate. Nil
	// means "open when the orchestrator reports ready", which is the product
	// path. A dev instance sets it to a channel that opens earlier, once the
	// system containers are already running, so a hot reload does not put
	// the dashboard behind the loading page for the length of a full
	// convergence pass. See cmd/host-agent/dev_gate.go.
	Gate <-chan struct{}

	// DevCORS enables the credentialed CORS allowlist for the Vite dev server
	// and the local e2e origins (BLOUD_DEV_CORS). Production leaves it off and
	// installs no CORS middleware at all: go-chi/cors treats an empty
	// AllowedOrigins list as "allow every origin", and a credentialed
	// cross-origin allowlist for localhost origins would let any page on the
	// machine read the API with the session cookie.
	DevCORS bool

	// DNSDiagnostics answers GET /api/system/diagnostics and is logged once at
	// startup: it compares host and container resolution of the configured
	// public host so a podman sandbox that captured stale resolver upstreams
	// shows up as a system warning instead of only as an app that cannot
	// resolve its OIDC issuer. Nil omits the endpoint.
	DNSDiagnostics *system.DNSDiagnostics

	// Authentik is the internal identity-provider client. When nil the
	// router builds one from AuthentikToken and AuthentikPort, which is the
	// path tests take.
	Authentik *authentik.Client

	// AuthRef is the live handle on the dashboard's OIDC config. main.go
	// builds it before the orchestrator so the same ref backs both the
	// host-change hook and the auth module. When nil the router builds one.
	AuthRef *AuthRef

	// The stores below are shared instances, not copies. The orchestrator and
	// the API must read and write the same rows through the same objects: the
	// catalog refresh endpoint has to refresh the cache the orchestrator
	// reads, and app-status writes have to fire the change hook the SSE
	// stream listens to. main.go builds them once and hands the same
	// pointers to both. When nil the router constructs its own, which is the
	// path tests take.
	AppStore store.AppStoreInterface
	// ExternalApps is the operator-declared external app registry. Nil
	// disables the feature (external apps are simply absent).
	ExternalApps store.ExternalAppStoreInterface
	CatalogCache catalog.CacheInterface
}

// NewServer creates a new HTTP server instance. It delegates dependency
// initialization and route wiring to NewRouter, then returns a Server
// with the necessary fields populated for main.go.
func NewServer(db *sql.DB, cfg ServerConfig, logger *slog.Logger) *Server {
	authClient := cfg.Authentik
	if authClient == nil {
		authClient = NewAuthentikClient(cfg.AuthentikPort, cfg.AuthentikToken, cfg.BaseDomain)
	}
	authRef := cfg.AuthRef
	if authRef == nil {
		authRef = NewAuthRef(authClient, store.NewSessionStore(db), cfg, logger)
	}

	router, orch := NewRouter(db, cfg, logger, func(o *routerOptions) {
		o.authConfig = authRef
		o.appStore = cfg.AppStore
		o.externalApps = cfg.ExternalApps
		o.catalog = cfg.CatalogCache
	})

	// The bootstrap gate wraps the router here, at construction, so the served
	// handler never changes after Start: Shutdown and the listener see one
	// handler for the whole life of the server.
	handler := http.Handler(router)
	gate := cfg.Gate
	if gate == nil && orch != nil {
		gate = orch.Ready()
	}
	if gate != nil {
		handler = bootstrapGate(gate, handler)
	}

	s := &Server{
		cfg:        cfg,
		router:     router,
		db:         db,
		orch:       orch,
		runtime:    cfg.RuntimeHealth,
		authConfig: authRef,
		logger:     logger,
		httpServer: &http.Server{
			Addr:        fmt.Sprintf(":%d", cfg.Port),
			Handler:     handler,
			ReadTimeout: 15 * time.Second,
			IdleTimeout: 60 * time.Second,
		},
	}

	return s
}

// Start starts the HTTP server. While the orchestrator is still converging,
// requests are answered by the bootstrap loading page (see bootstrapGate), so
// Traefik never surfaces its own 502 for the catch-all UI during startup.
//
// A clean Shutdown closes the listener and ListenAndServe returns
// http.ErrServerClosed; that is a stop, not a failure, so Start returns nil
// for it and the caller does not treat a graceful stop as a crash.
func (s *Server) Start() error {
	if s.httpServer == nil {
		return errors.New("server not constructed")
	}
	s.logger.Info("starting HTTP server", "addr", s.httpServer.Addr)
	if err := s.httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Shutdown stops the listener, waits for in-flight requests to finish, and
// returns the http.Server shutdown error. A context deadline cuts the wait
// short and the deadline error is returned, so the caller can tell a drained
// stop from one that ran out of time. New connections are refused from the
// moment Shutdown starts; requests already being served get the rest of the
// deadline to finish.
func (s *Server) Shutdown(ctx context.Context) error {
	s.logger.Info("shutting down HTTP server")
	if s.httpServer == nil {
		return nil
	}
	return s.httpServer.Shutdown(ctx)
}

// SystemAppsNotReady names the catalog system apps whose store row is missing
// or is not RUNNING, sorted. It answers the question the bootstrap gate cannot:
// the gate opens when the first convergence pass returns, and a pass that
// finished with a system app in ERROR opens it too. This is the app-level
// truth a client reads from /api/setup/status.
func (s *Server) SystemAppsNotReady() []string {
	return systemAppsNotReady(s.cfg.AppStore, s.cfg.CatalogCache)
}

// OrchestratorReady returns a channel that is closed after the first
// convergence pass completes (system apps have reached their target state).
func (s *Server) OrchestratorReady() <-chan struct{} {
	if s.orch == nil {
		ch := make(chan struct{})
		close(ch)
		return ch
	}
	return s.orch.Ready()
}

// reconcilingLoop is the slice of the orchestrator the health check needs:
// whether the intent loop is still running.
type reconcilingLoop interface {
	Stopped() bool
}

// runtimePinger reports whether the container runtime answers. It is the slice
// of podman.Client the health check needs, so a test can fail the probe without
// a socket.
type runtimePinger interface {
	Ping(ctx context.Context) error
}

// runtimePingBudget bounds the container-runtime probe. A healthy unix-socket
// round trip is about a millisecond, so this is thousands of times the expected
// cost, and it means a socket that accepts a connection and then never answers
// cannot hold the health endpoint open.
const runtimePingBudget = 2 * time.Second

// checkSystemHealth is the single implementation behind both
// Server.CheckSystemHealth and the HTTP health endpoint, so the two can never
// disagree. A dead intent loop is invisible to a DB ping: every Submit keeps
// answering 202 while nothing reconciles, so both surfaces have to look at the
// loop, not just at the database.
//
// Each check is a different way the process can be up and unable to do its job:
// the loop gone (nothing reconciles), the database gone (nothing is remembered),
// the runtime gone (nothing exists). The reason is returned for the log and
// never reaches the wire; the endpoint is public.
func checkSystemHealth(orch reconcilingLoop, db *sql.DB, runtime runtimePinger) error {
	if orch != nil && orch.Stopped() {
		return errors.New("orchestrator intent loop has exited; nothing is reconciling")
	}
	if db == nil {
		return errors.New("no database connection")
	}
	if err := db.Ping(); err != nil {
		return fmt.Errorf("database connection failed: %w", err)
	}
	if runtime != nil {
		ctx, cancel := context.WithTimeout(context.Background(), runtimePingBudget)
		defer cancel()
		if err := runtime.Ping(ctx); err != nil {
			return fmt.Errorf("container runtime unreachable: %w", err)
		}
	}
	return nil
}

// Server.CheckSystemHealth validates that the system is healthy: the database is
// reachable, the container runtime answers, and, when an orchestrator is wired,
// its intent loop has not exited. A dead loop is otherwise indistinguishable
// from an idle one: every Submit keeps answering 202 while nothing reconciles.
//
// The runtime probe is the part that used to be missing. Every pass fills in
// "reality" by calling Podman, so a socket that is gone or refusing leaves the
// control plane up, answering 200, and unable to converge anything. The pass has
// no failure to report because it has no containers to look at; the instance
// looks idle instead of broken.
func (s *Server) CheckSystemHealth() error {
	return checkSystemHealth(orchAsReconcilingLoop(s.orch), s.db, s.runtime)
}

// orchAsReconcilingLoop avoids the typed-nil trap: a nil *orchestrator.Orchestrator
// assigned straight to the interface would arrive as a non-nil interface holding
// a nil pointer, and the Stopped() call would dereference it.
func orchAsReconcilingLoop(o *orchestrator.Orchestrator) reconcilingLoop {
	if o == nil {
		return nil
	}
	return o
}

// InitAuth re-attempts auth initialization once system apps have converged.
// At construction time Authentik is usually still booting, so initAuthHelper
// returns nil and auth stays disabled; this method lets main.go re-run the
// OIDC bootstrap after OrchestratorReady so AuthReady becomes true. Safe to
// call multiple times: EnsureBloudOAuthApp is idempotent.
func (s *Server) InitAuth() {
	if s.authConfig == nil {
		return
	}
	s.authConfig.Ensure()
}

// DefaultAuthRetryInterval is how often RetryAuth asks the identity provider
// whether it is up. One GET when it is not, and the loop ends the moment it
// answers, so the cost is a non-event for the case it exists for: a first
// convergence pass that finished before Authentik did.
const DefaultAuthRetryInterval = 10 * time.Second

// AuthReady reports whether the dashboard's OIDC client is initialized, which is
// what login needs. Nil-safe: a server with no auth handle is not ready.
func (s *Server) AuthReady() bool {
	if s.authConfig == nil {
		return false
	}
	cfg := s.authConfig.Get()
	return cfg != nil && cfg.OIDCConfig != nil
}

// RetryAuth calls InitAuth until the identity provider answers, then returns.
//
// Startup used to try this once. When the first convergence pass finished
// before Authentik was up, the attempt failed and nothing asked again: the
// dashboard served, login answered 503 "Authentication not configured", and the
// only fix was a process restart. The self-healing pass brings Authentik back on
// its own, so login has to come back with it. The loop stops on the process
// context, and the interval bounds how often a down provider is asked.
func (s *Server) RetryAuth(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = DefaultAuthRetryInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if s.AuthReady() {
			return
		}
		s.InitAuth()
		if s.AuthReady() {
			s.logger.Info("authentication initialized after retry")
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
