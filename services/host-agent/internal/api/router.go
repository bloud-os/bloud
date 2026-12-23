// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"crypto/subtle"
	"database/sql"
	_ "embed"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/bloud-os/bloud/pkg/authentik"
	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/containersvc"
	"github.com/bloud-os/bloud/services/host-agent/internal/endpoints"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/orchestrator"
	"github.com/bloud-os/bloud/services/host-agent/internal/eventbus"
	"github.com/bloud-os/bloud/services/host-agent/internal/hostset"
	"github.com/bloud-os/bloud/services/host-agent/internal/netutil"
	"github.com/bloud-os/bloud/services/host-agent/internal/podman"
	"github.com/bloud-os/bloud/services/host-agent/internal/sso"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/bloud-os/bloud/services/host-agent/internal/system"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
)

//go:embed dev_dashboard.html
var devDashboardHTML []byte

// routerOptions are optional overrides for NewRouter, used mainly in tests.
type routerOptions struct {
	catalog       catalog.CacheInterface
	appStore      store.AppStoreInterface
	positionStore store.PositionStoreInterface
	prefsStore    store.PreferencesStoreInterface
	sessionStore  store.SessionStoreInterface
	externalApps  store.ExternalAppStoreInterface
	// containers substitutes the container service the chat log tool and the
	// terminal sessions read through. Tests hand over a fake; production
	// builds the podman-backed default.
	containers containersvc.Service
	// terminalIdleTimeout overrides the terminal session idle timeout. It
	// exists so a test can use a short duration; production keeps the
	// default.
	terminalIdleTimeout time.Duration
	orch                any // any orchestratorCaller implementation
	authConfig          *AuthRef
}

// routerDeps bundles every store, client, and collaborator that NewRouter's
// modules need. All the "use the provided override, else construct from the
// DB" defaulting lives here so NewRouter stays focused on wiring modules and
// routes.
type routerDeps struct {
	appStore      store.AppStoreInterface
	externalApps  store.ExternalAppStoreInterface
	eventsBus     *eventbus.Bus
	positionStore store.PositionStoreInterface
	prefsStore    store.PreferencesStoreInterface
	sessionStore  store.SessionStoreInterface
	catalogCache  catalog.CacheInterface
	authentik     *authentik.Client
	authRef       *AuthRef
	orchCaller    orchestratorCaller
	realOrch      *orchestrator.Orchestrator
	secrets       configurator.AppSecretsProvider
	settingsStore store.SettingsStoreInterface
	chatStore     store.ChatStoreInterface
	// containers serves the chat log tool and the terminal sessions.
	containers containersvc.Service
	// terminalIdleTimeout carries the router option of the same name into
	// the module build; zero keeps the module default.
	terminalIdleTimeout time.Duration
}

func buildRouterDeps(
	db *sql.DB,
	cfg ServerConfig,
	logger *slog.Logger,
	options *routerOptions,
) *routerDeps {
	d := &routerDeps{}
	buildStoreDeps(d, db, cfg, options, logger)
	buildAuthDeps(d, cfg, logger, options)
	// The container service is the one dependency that is not a store: it
	// comes from the router options when a test supplies it, and from the
	// podman socket otherwise. Nil when the socket is absent.
	d.containers = options.containers
	if d.containers == nil {
		d.containers = defaultContainerService()
	}
	d.terminalIdleTimeout = options.terminalIdleTimeout
	return d
}

// buildStoreDeps resolves the read-side stores the API handlers use. Each one
// comes from the router options when the caller supplied it, and from the
// database otherwise, so a test can hand over a fake and production needs
// none. The instance-scoped credential store and the settings KV come from
// config rather than being constructed here, so the API reads exactly the
// stores the orchestrator writes.
func buildStoreDeps(d *routerDeps, db *sql.DB, cfg ServerConfig, options *routerOptions, logger *slog.Logger) {
	d.appStore = options.appStore
	if d.appStore == nil {
		d.appStore = store.NewAppStore(db)
	}
	if d.chatStore == nil {
		d.chatStore = store.NewChatStore(db)
	}

	// Event bus: broadcasts app-store changes and orchestrator events to the
	// SSE stream (/api/apps/events). The bus only reads state; the
	// orchestrator remains the single writer.
	d.eventsBus = cfg.EventsBus
	if d.eventsBus == nil {
		d.eventsBus = eventbus.New()
	}
	// The store callback carries what the write did, so a status tick is a
	// delta and never a full resnapshot of the home payload.
	d.appStore.SetOnChange(d.publishAppChange)

	d.positionStore = options.positionStore
	if d.positionStore == nil {
		d.positionStore = store.NewPositionStore(db)
	}
	d.prefsStore = options.prefsStore
	if d.prefsStore == nil {
		d.prefsStore = store.NewPreferencesStore(db)
	}
	d.sessionStore = options.sessionStore
	if d.sessionStore == nil {
		d.sessionStore = store.NewSessionStore(db)
	}
	d.secrets = cfg.Secrets
	d.settingsStore = cfg.Settings

	d.externalApps = options.externalApps
	if d.externalApps == nil {
		d.externalApps = store.NewExternalAppStore(db)
	}
	// Launcher changes reshape the home payload, so a write that is not a
	// removal resnapshots the SSE stream; a removal is a delta.
	d.externalApps.SetOnChange(func(ch store.Change) {
		if ch.Kind == store.ChangeRemove {
			// A provider record has no tile, so the event matches nothing
			// for it; a consumer that really changed reports that as an
			// app-status on its next pass.
			d.eventsBus.Publish(eventbus.Event{
				Type:    eventbus.TypeElementRemoved,
				Element: &eventbus.ElementInfo{Type: "launcher", ID: ch.ID},
			})
			return
		}
		d.eventsBus.Publish(eventbus.Event{Type: eventbus.TypeAppsChanged})
	})

	d.catalogCache = options.catalog
	if d.catalogCache == nil {
		d.catalogCache = catalog.NewMemoryCache()
		refreshCatalogHelper(d.catalogCache, logger, cfg.AppsDir)
	}
}

// buildAuthDeps resolves the identity and orchestrator references. The auth
// ref exists before the orchestrator because the orchestrator's OnHostsChanged
// hook re-ensures it after a host change. The orchestrator itself is supplied
// by the caller (main.go builds it in internal/wire) or by a test through the
// router options; the API cannot construct one. If nobody hands it over there
// is none, visibly, rather than a half-wired one conjured here.
func buildAuthDeps(d *routerDeps, cfg ServerConfig, logger *slog.Logger, options *routerOptions) {
	d.authentik = cfg.Authentik
	if d.authentik == nil {
		d.authentik = NewAuthentikClient(cfg.AuthentikPort, cfg.AuthentikToken, cfg.BaseDomain)
	}

	d.authRef = options.authConfig
	if d.authRef == nil {
		d.authRef = NewAuthRef(d.authentik, d.sessionStore, cfg, logger)
	}

	if o, ok := options.orch.(orchestratorCaller); ok && o != nil {
		d.orchCaller = o
		if ro, isReal := o.(*orchestrator.Orchestrator); isReal {
			d.realOrch = ro
		}
	} else if cfg.Orchestrator != nil {
		d.realOrch = cfg.Orchestrator
		d.orchCaller = d.realOrch
	}
}

// NewRouter builds a fully wired *chi.Mux with all domain modules and
// middleware. It is the single entry point for constructing the HTTP
// routing layer.
func NewRouter(
	db *sql.DB,
	cfg ServerConfig,
	logger *slog.Logger,
	opts ...func(*routerOptions),
) (*chi.Mux, *orchestrator.Orchestrator) {
	// ---- Defaults ----
	options := &routerOptions{}
	for _, opt := range opts {
		opt(options)
	}

	// ---- Dependencies ----
	deps := buildRouterDeps(db, cfg, logger, options)
	mods := buildRouterModules(db, cfg, logger, deps)

	// ---- Wire middleware and routes ----

	r := chi.NewRouter()
	applyRouterMiddleware(r, cfg)

	// Public routes
	pub := r.With(mods.requestTimeout)
	pub.Get("/health", mods.system.HealthHandler())
	pub.Get("/auth/login", mods.auth.LoginHandler())
	pub.Get("/auth/callback", mods.auth.CallbackHandler())
	pub.Post("/auth/logout", mods.auth.LogoutHandler())
	// The per-app waiting page. It is public because Traefik's error middleware
	// fetches it on behalf of a visitor to an app whose container is down,
	// before that visitor has a Bloud session, and because the page polls it
	// again to find out when the app is serving.
	pub.Get("/bloud-loading/{name}", mods.apps.AppLoadingHandler())

	mods.registerRoutes(r)

	// The MCP endpoint is direct-only on the agent port: the base Traefik
	// config excludes /mcp from the public catch-all, so it is reachable only
	// on host-agent's own listener. It is also outside the operator middleware:
	// its credential is the bearer the bloud-mcp app publishes.
	NewMCPRouter(mods.mcp, r)

	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		respondError(w, http.StatusNotFound, "not found")
	})

	setupFrontendHelper(r.With(mods.requestTimeout), logger)
	return r, mods.realOrch
}

// routerModules is the set of domain modules the router registers, plus the
// two middleware chains they share.
type routerModules struct {
	apps     *appsModule
	auth     *authModule
	home     *homeModuleSimple
	events   *eventsModule
	settings *settingsModule
	// ai owns the endpoint pool and the four capability rows that point at it.
	// The four capabilities are four contracts, but they are one surface: the
	// operator maintains one list of servers and says which one answers which
	// route, so the surface that writes them is one module.
	ai       *aiSettingsModule
	external *externalAppsModule
	system   *systemModule
	// clientCreds serves the reveal surface for credentials a provider
	// declares under `clientAccess`. It is its own module rather than a route
	// on settings because its dependency set is the catalog plus the secret
	// store, and it is the only surface in the API whose whole job is to hand
	// out a secret under a policy.
	clientCreds *clientCredentialsModule
	// chat is the built-in assistant: a chat route that runs the agent loop
	// against the instance's inference endpoint. It is read-only in this
	// version, and it reads the endpoint pool, the app store, and the catalog.
	chat *chatModule
	// terminal is the admin-only exec session manager: one WebSocket
	// session per request against a running app container.
	terminal *terminalModule
	// mcp is the Bloud-native MCP endpoint on host-agent's own listener, gated
	// on the bearer the bloud-mcp app publishes. It serves the read tools and
	// the write tools, and the write tools refuse until the mcp_write_enabled
	// settings row is on.
	mcp *mcpModule

	requestTimeout func(http.Handler) http.Handler
	// chatTimeout bounds the chat route, which runs an agent loop that makes
	// several model calls and so outlives the default request budget.
	chatTimeout    func(http.Handler) http.Handler
	authMiddleware func(http.Handler) http.Handler
	realOrch       *orchestrator.Orchestrator
}

// imageSizer adapts the podman client to the catalog's size lookup. An error is
// reported as "not found" rather than propagated: the estimate is a convenience,
// and a container runtime that cannot answer must not fail a catalog read.
func imageSizer(c *podman.Client) func(ctx context.Context, image string) (int64, bool) {
	return func(ctx context.Context, image string) (int64, bool) {
		size, found, err := c.ImageSize(ctx, image)
		if err != nil {
			return 0, false
		}
		return size, found
	}
}

// defaultContainerService builds the container service the chat log tool
// and the terminal sessions read through. Nil when the podman socket is
// absent: the log tool then reports that logs are unavailable, and the
// terminal route reports that the container runtime is unavailable.
func defaultContainerService() containersvc.Service {
	client, err := podman.NewClient()
	if err != nil {
		return nil
	}
	return containersvc.NewPodman(client)
}

// buildRouterModules constructs every domain module from the resolved
// dependencies.
func buildRouterModules(db *sql.DB, cfg ServerConfig, logger *slog.Logger, deps *routerDeps) *routerModules {
	appsMod := NewAppsModule(deps.catalogCache, deps.appStore, deps.orchCaller, logger)
	appsMod.SetAppsDir(cfg.AppsDir)
	appsMod.SetDataDir(cfg.DataDir)
	appsMod.SetExternalAppStore(deps.externalApps)
	// The pre-flight plans read the dependency graph the orchestrator owns,
	// so the API answers against the same installed set the next install
	// will be planned against rather than a second graph that can fall
	// behind. The nil check is on the concrete pointer: assigning a nil
	// *Orchestrator to the interface field would yield a non-nil interface
	// holding a nil pointer and defeat the handler's 503 guard.
	if deps.realOrch != nil {
		appsMod.SetPlanSource(deps.realOrch)
	}
	// Catalog size fallback: resolve undeclared estimates from local images.
	if sizeClient, err := podman.NewClient(); err == nil {
		appsMod.SetImageSizeResolver(imageSizer(sizeClient))
	}

	homeMod := NewHomeModule(deps.positionStore, deps.appStore, catalogLaunchPaths(deps.catalogCache), logger)
	// The home payload marks the apps the catalog says have no UI, so the
	// dashboard can leave them off the grid without learning the catalog.
	homeMod.SetHeadlessLookup(catalogHeadlessSet(deps.catalogCache))
	// And the apps that publish a clientAccess credential, so the right-click
	// menu offers the reveal surface only for those.
	homeMod.SetClientAccessLookup(catalogClientAccessSet(deps.catalogCache))
	homeMod.SetExternalApps(deps.externalApps)

	// The developer graph renders each app's containers with their live
	// lifecycle phase, so the system module needs the real orchestrator.
	// (Typed-nil would make a non-nil interface holding a nil pointer.)
	var systemOrch orchestratorStatusCaller
	if deps.realOrch != nil {
		systemOrch = deps.realOrch
	}
	systemMod := NewSystemModule(deps.appStore, deps.catalogCache, systemOrch, logger)
	systemMod.SetStoragePaths(cfg.DataDir, system.ImageStoreDir())
	// The health endpoint answers from the same check main.go runs, so a dead
	// intent loop cannot read healthy over HTTP.
	systemMod.SetHealthCheck(func() error {
		return checkSystemHealth(orchAsReconcilingLoop(deps.realOrch), db, cfg.RuntimeHealth)
	})
	// The developer graph shows an AI endpoint only while a capability row points
	// at it, so it reads the same pool the settings module writes.
	systemMod.SetAIReader(endpoints.New(cfg.Settings, deps.externalApps, deps.secrets))
	systemMod.SetExternalApps(deps.externalApps)
	// The container DNS diagnostic compares host and container resolution of
	// the configured public host; nil omits the endpoint.
	systemMod.SetDNSDiagnostics(cfg.DNSDiagnostics)
	// The ingress node is labelled with the address the operator configured,
	// so the graph reads the same live host set the address setting writes.
	systemMod.SetHostSet(cfg.Hosts)

	mods := &routerModules{
		apps: appsMod,
		auth: NewAuthModule(deps.authentik, deps.authRef, deps.prefsStore, deps.sessionStore,
			logger, cfg.Port, cfg.Hosts),
		home: homeMod,
		// The SSE snapshot is the same payload the home route serves, so the
		// events module reads the home module rather than a second builder.
		events:   NewEventsModule(deps.eventsBus, homeMod.GetLayout, logger),
		settings: NewSettingsModule(deps.prefsStore, deps.sessionStore, deps.authentik, deps.orchCaller, deps.authRef, cfg.Hosts, cfg.Settings, cfg.Timezone, cfg.Port, deps.appStore, deps.catalogCache, logger),
		ai: &aiSettingsModule{
			ai:       endpoints.New(cfg.Settings, deps.externalApps, deps.secrets),
			secrets:  deps.secrets,
			appStore: deps.appStore,
			catalog:  deps.catalogCache,
			orch:     deps.orchCaller,
			logger:   logger,
		},
		external: newExternalAppsModule(deps, logger),
		system:   systemMod,
		chat: NewChatModule(
			endpoints.New(cfg.Settings, deps.externalApps, deps.secrets),
			deps.appStore, deps.catalogCache, deps.chatStore, deps.secrets, deps.containers, logger),
		terminal: buildTerminalModule(deps, logger),
		clientCreds: NewClientCredentialsModule(deps.catalogCache, deps.secrets,
			cfg.Settings, cfg.Hosts, deps.orchCaller, logger),
		realOrch:       deps.realOrch,
		authMiddleware: authMiddlewareFn(deps.sessionStore, logger, cfg.TrustedLocalNets, cfg.APIToken, cfg.Hosts),
		// No global request timeout on the router: SSE streams must outlive a
		// single request. Non-streaming routes opt in explicitly via With().
		requestTimeout: middleware.Timeout(60 * time.Second),
		// The chat route is the one non-streaming route that can run long: the
		// agent loop makes several model calls. Five minutes is a ceiling, not a
		// target; a healthy reply lands in seconds.
		chatTimeout: middleware.Timeout(5 * time.Minute),
	}
	// The MCP module is built last: it reads through the finished set.
	mods.mcp = newMCPModule(deps, cfg, mods)
	return mods
}

// applyRouterMiddleware installs the shared middleware stack.
//
// The credentialed CORS allowlist is a development-mode switch
// (BLOUD_DEV_CORS): the Vite dev server and the local e2e runs keep their
// localhost origins. Production installs no CORS middleware at all, because
// go-chi/cors treats an empty AllowedOrigins list as "allow every origin",
// and a credentialed allowlist for localhost origins would let any page on
// the machine read the API with the session cookie.
func applyRouterMiddleware(r *chi.Mux, cfg ServerConfig) {
	r.Use(middleware.RequestID)
	// NOTE: no middleware.RealIP. It rewrites r.RemoteAddr from client-supplied
	// True-Client-IP / X-Real-IP / X-Forwarded-For, and RemoteAddr is the input
	// to the trusted-position check in authMiddlewareFn: trusting it made admin
	// reachable by anyone who could set a header. The client address is not used
	// for anything else in host-agent.
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	if cfg.DevCORS {
		r.Use(cors.Handler(cors.Options{
			AllowedOrigins:   []string{"http://localhost:5173", "http://localhost:8080"},
			AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
			AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type"},
			ExposedHeaders:   []string{"Link"},
			AllowCredentials: true,
			MaxAge:           300,
		}))
	}
}

// registerRoutes mounts the /api subtree: the long-lived streams, the
// non-streaming public routes that first-run needs before any credential
// exists, and the authenticated and admin tiers above them.
func (m *routerModules) registerRoutes(r chi.Router) {
	r.Route("/api", func(api chi.Router) {
		// SSE streaming routes: authenticated, but exempt from the request
		// timeout: these are long-lived streams, not single requests.
		stream := api.With(m.authMiddleware)
		NewEventsRouter(m.events, stream)
		stream.Get("/system/status/stream", m.system.SystemStatusStreamHandler())

		// Non-streaming public routes. The setup pair must be reachable before
		// any credential exists: first-run has no user to authenticate as.
		// Everything else under /api is authenticated: the system info routes
		// report the host's CPU, memory, disk, and container topology, and a
		// public origin has no business serving them.
		npub := api.With(m.requestTimeout)
		npub.Get("/health", m.system.HealthHandler())
		NewSetupRouter(m.settings, npub)
		npub.Get("/auth/me", m.auth.GetCurrentUserHandler())

		// Authenticated non-streaming routes
		auth := api.With(m.requestTimeout, m.authMiddleware)

		// System info: status and storage report the host, the developer graph
		// reports container names, topology, and lifecycle phases. The UI needs
		// them for a signed-in user; an unauthenticated caller gets 401.
		auth.Get("/system/status", m.system.SystemStatusHandler())
		auth.Get("/system/storage", m.system.StorageHandler())
		auth.Get("/system/developer", m.system.DeveloperGraphHandler())

		// Operator-only diagnostics: reports resolver upstreams and container
		// names from inside the runtime.
		auth.Get("/system/diagnostics", m.system.DiagnosticsHandler())

		// User-accessible routes (registered directly)
		NewAppsRouter(m.apps, auth)
		NewHomeRouter(m.home, auth)

		// The chat route is authenticated like the user routes but is not
		// admin-only: reading instance state is something any signed-in user may
		// do. It gets its own, longer timeout because the agent loop makes
		// several model calls.
		NewChatRouter(m.chat, api.With(m.chatTimeout, m.authMiddleware))

		// Admin-only routes
		admin := auth.With(adminMiddlewareFn)
		admin.Post("/apps/refresh-catalog", m.apps.RefreshCatalogHandler())
		admin.Get("/system/rebuild/stream", rebuildStreamHandler())
		NewSettingsRouter(m.settings, admin)
		RegisterAIRoutes(m.ai, admin)
		m.external.Register(admin)

		// The terminal session is a long-lived WebSocket stream, so it sits on
		// its own chain: authenticated and admin-only, but without the request
		// timeout, the same way the SSE streams above skip it.
		term := api.With(m.authMiddleware, adminMiddlewareFn)
		m.terminal.Register(term)

		// Client credentials: reveal and rotate for credentials a provider
		// declares under `clientAccess`. Admin-only, because the reveal
		// endpoint returns a live credential, and the admin position is the
		// only thing standing between that and any authenticated user.
		m.clientCreds.Register(admin)
	})
}

// ---- Frontend ----

func setupFrontendHelper(r chi.Router, logger *slog.Logger) {
	buildDir := filepath.Join("web", "build")

	// Dev switch: serve the dashboard from a live `vite dev` server so a saved
	// file reaches the browser without a rebuild. Everything else about the
	// origin stays as it is in a real deployment, which is what keeps the OIDC
	// round trip working (see DevViteURLEnv).
	if proxy, configured, err := viteDevProxyFromEnv(logger); configured {
		if err != nil {
			logger.Error("ignoring unusable vite dev proxy target", "error", err)
			r.Get("/*", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Cache-Control", "no-store")
				http.Error(w, viteProxyErrorBody(err), http.StatusServiceUnavailable)
			})
			return
		}
		logger.Info("proxying frontend to the vite dev server", "env", DevViteURLEnv)
		r.Get("/*", proxy.ServeHTTP)
		return
	}

	if _, err := os.Stat(buildDir); os.IsNotExist(err) {
		logger.Warn("frontend build directory not found, serving fallback HTML")
		r.Get("/*", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(devDashboardHTML)
		})
		return
	}

	logger.Info("serving frontend from filesystem", "path", buildDir)
	r.Get("/*", func(w http.ResponseWriter, r *http.Request) {
		urlPath := r.URL.Path
		if urlPath == "/" {
			urlPath = "/index.html"
		}
		filePath := filepath.Join(buildDir, filepath.Clean(urlPath))

		if _, err := os.Stat(filePath); os.IsNotExist(err) {
			w.Header().Set("Cache-Control", "no-store")
			http.ServeFile(w, r, filepath.Join(buildDir, "index.html"))
			return
		}

		switch {
		case urlPath == "/index.html":
			w.Header().Set("Cache-Control", "no-store")
		case strings.HasPrefix(urlPath, "/_app/immutable/"):
			w.Header().Set("Cache-Control", "public, immutable, max-age=31536000")
		}

		http.ServeFile(w, r, filePath)
	})
}

// ---- Auth initialization ----

func initAuthHelper(
	ctx context.Context,
	authentikClient *authentik.Client,
	sessionStore store.SessionStoreInterface,
	cfg ServerConfig,
	logger *slog.Logger,
) *AuthConfig {
	if authentikClient == nil || sessionStore == nil {
		logger.Info("authentication disabled (missing Authentik client or session store)")
		return nil
	}
	// Base URLs come from the live host set when configured, so redirect
	// URIs follow host changes made in the UI. Falls back to the legacy
	// single SSO base URL env value.
	var baseURLs []string
	if cfg.Hosts != nil {
		baseURLs = cfg.Hosts.Get().AllBaseURLs()
	} else if cfg.SSOBaseURL != "" {
		baseURLs = append([]string{cfg.SSOBaseURL}, netutil.LANBaseURLs(cfg.TraefikPort)...)
	}
	if len(baseURLs) == 0 {
		logger.Info("authentication disabled (no SSO base URLs configured)")
		return nil
	}
	if !authentikClient.IsAvailable(ctx) {
		logger.Warn("Authentik not available, auth will be initialized on first request")
		return nil
	}

	clientSecret := deriveSecretHelper(cfg.SSOHostSecret, "bloud-oauth", 32)
	logger.Info("registering OAuth redirect URIs", "baseURLs", baseURLs)

	oidcConfig, err := authentikClient.EnsureBloudOAuthApp(ctx, baseURLs, clientSecret)
	if err != nil {
		logger.Error("failed to ensure Bloud OAuth app", "error", err)
		return nil
	}
	logger.Info("authentication initialized", "clientID", oidcConfig.ClientID)
	return &AuthConfig{OIDCConfig: oidcConfig}
}

// ---- Shared helpers ----

func refreshCatalogHelper(cache catalog.CacheInterface, logger *slog.Logger, appsDir string) {
	logger.Info("refreshing app catalog", "apps_dir", appsDir)
	loader := catalog.NewLoader(appsDir)
	if err := cache.Refresh(loader); err != nil {
		logger.Error("failed to refresh catalog cache", "error", err)
	}
	logger.Info("catalog refreshed successfully")
}

func deriveSecretHelper(hostSecret, appName string, keyLen int) string {
	if hostSecret == "" {
		return ""
	}
	return sso.DeriveSecret(hostSecret, "oauth-client-secret:"+appName, keyLen)
}

func rebuildStreamHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "Rebuild not supported (Nix runtime removed)", http.StatusGone)
	}
}

// ---- Middleware ----

// authMiddlewareFn authenticates a request by one of two credentials:
//
//  1. The API token, honored only from a trusted position (loopback or
//     TrustedLocalNets). This is the CLI/automation credential and yields
//     RoleAdmin.
//  2. A session cookie, which carries its own role.
//
// Position is a *scope*, never a credential. Before PR 4 the trusted position
// alone granted admin, and because the position was derived from
// client-controlled forwarding headers (chi's RealIP reads True-Client-IP,
// X-Real-IP, X-Forwarded-For) any client could claim loopback and become
// admin. Two consequences are load-bearing here:
//
//   - The token check must not short-circuit the session path. Every browser
//     request arrives through Traefik, whose backend connection is loopback,
//     so a position-first implementation would force the dashboard through
//     the token path and lock users out.
//   - An empty configured token disables the position path entirely (fail
//     closed) rather than authenticating everything.
func authMiddlewareFn(sessionStore store.SessionStoreInterface, logger *slog.Logger, trustedNets []string, apiToken string, hosts *hostset.Resolver) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if tokenGrantsAdmin(r, trustedNets, apiToken) {
				user := &store.User{Username: "_cli", Role: store.RoleAdmin}
				ctx := context.WithValue(r.Context(), userContextKey, user)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}

			cookie, err := r.Cookie(sessionCookieName)
			if err != nil || cookie.Value == "" {
				respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "Not authenticated"})
				return
			}

			session, err := sessionStore.Get(cookie.Value)
			if err != nil {
				logger.Error("failed to get session", "error", err)
				respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to validate session"})
				return
			}

			if session == nil {
				http.SetCookie(w, clearSessionCookie(hostSetServesHTTPS(hosts)))
				respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "Session expired"})
				return
			}

			if time.Now().After(session.ExpiresAt) {
				_ = sessionStore.Delete(session.ID)
				http.SetCookie(w, clearSessionCookie(hostSetServesHTTPS(hosts)))
				respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "Session expired"})
				return
			}

			if session.Role == "" {
				_ = sessionStore.Delete(session.ID)
				http.SetCookie(w, clearSessionCookie(hostSetServesHTTPS(hosts)))
				respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "Session expired"})
				return
			}

			user := &store.User{Username: session.Username, Role: session.Role}
			ctx := context.WithValue(r.Context(), userContextKey, user)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// tokenGrantsAdmin reports whether the request presents the API token from a
// trusted position. Both halves are required: the token is the credential, the
// position only bounds where the credential is accepted.
func tokenGrantsAdmin(r *http.Request, trustedNets []string, apiToken string) bool {
	if apiToken == "" || !isLocalRequest(r, trustedNets) {
		return false
	}
	presented := bearerToken(r)
	if presented == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(presented), []byte(apiToken)) == 1
}

// bearerToken extracts the credential from an "Authorization: Bearer <token>"
// header, returning "" when the header is absent or uses another scheme.
func bearerToken(r *http.Request) string {
	const prefix = "Bearer "
	header := r.Header.Get("Authorization")
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return ""
	}
	return strings.TrimSpace(header[len(prefix):])
}

func adminMiddlewareFn(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := getUserFromContext(r.Context())
		if user == nil || !user.IsAdmin() {
			respondJSON(w, http.StatusForbidden, map[string]string{"error": "Admin access required"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ---- HTTP response helpers ----

func respondJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func respondError(w http.ResponseWriter, status int, message string) {
	respondJSON(w, status, map[string]string{"error": message})
}
