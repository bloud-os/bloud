// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"log/slog"
	"net/http"
	"sort"

	"github.com/bloud-os/bloud/pkg/authentik"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/hostset"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/bloud-os/bloud/services/host-agent/internal/timezone"
	"github.com/go-chi/chi/v5"
)

// AuthentikUserManagerInterface abstracts the subset of Authentik Client
// methods needed for user management (separate from OIDC client methods).
type AuthentikUserManagerInterface interface {
	CreateUser(ctx context.Context, username, password string) (int, error)
	SetUserPassword(ctx context.Context, userID int, password string) error
	SetUserEmail(ctx context.Context, userID int, email string) error
	ManagedUserEmail(username string) string
	ListUsers(ctx context.Context) ([]authentik.ManagedUserInfo, error)
	DeleteUser(ctx context.Context, username string) error
	AddUserToGroup(ctx context.Context, userID int, groupName string) error
	RemoveUserFromGroup(ctx context.Context, userID int, groupName string) error
	FindUserID(ctx context.Context, username string) (int, error)
}

// SettingsModule encapsulates all settings operations: host (domain)
// configuration, the initial setup wizard, and user administration.
type settingsModule struct {
	prefsStore      store.PreferencesStoreInterface
	sessionStore    store.SessionStoreInterface
	authentikClient AuthentikUserManagerInterface
	orch            orchestratorCaller
	authConfig      *AuthRef
	hostState       *hostset.Resolver
	settingsStore   store.SettingsStoreInterface
	// timezone is the live instance clock, the same state the reconciler builds
	// container specs from. Nil reports no zone.
	timezone *timezone.Resolver
	// selfPort is host-agent's own bind port. First-run adoption needs it to
	// tell a browser origin apart from an automation origin; see
	// adoptFirstRunHost.
	selfPort int
	// appStore and catalog answer the system-app readiness question behind
	// GET /api/setup/status: which catalog system apps are not RUNNING yet.
	// Both are the same shared instances the orchestrator writes. appStore
	// also tells the Immich key validator whether Immich is installed.
	appStore store.AppStoreInterface
	catalog  catalog.CacheInterface
	// validateImmichKey replaces the default Immich key check, so a test does
	// not need a live HTTP server. Nil uses the default, which reads the
	// installed Immich through appStore.
	validateImmichKey func(ctx context.Context, key string) error
	logger            *slog.Logger
}

func NewSettingsModule(
	prefsStore store.PreferencesStoreInterface,
	sessionStore store.SessionStoreInterface,
	authClient AuthentikUserManagerInterface,
	orch orchestratorCaller,
	authConfig *AuthRef,
	hostState *hostset.Resolver,
	settingsStore store.SettingsStoreInterface,
	timezoneState *timezone.Resolver,
	selfPort int,
	appStore store.AppStoreInterface,
	catalogCache catalog.CacheInterface,
	logger *slog.Logger,
) *settingsModule {
	return &settingsModule{
		prefsStore:      prefsStore,
		sessionStore:    sessionStore,
		authentikClient: authClient,
		orch:            orch,
		authConfig:      authConfig,
		hostState:       hostState,
		settingsStore:   settingsStore,
		timezone:        timezoneState,
		selfPort:        selfPort,
		appStore:        appStore,
		catalog:         catalogCache,
		logger:          logger,
	}
}

// systemAppsNotReady names the catalog system apps whose store row is missing
// or is not RUNNING, sorted for a stable response. An unknown row counts as
// not ready: a system app the first pass never recorded has not converged.
// With no store or no catalog the question has no subject, and the answer is
// an empty list.
func systemAppsNotReady(appStore store.AppStoreInterface, cat catalog.CacheInterface) []string {
	if appStore == nil || cat == nil {
		return nil
	}
	all, err := cat.GetAll()
	if err != nil {
		return nil
	}
	var notReady []string
	for _, app := range all {
		if app == nil || !app.IsSystem {
			continue
		}
		row, err := appStore.GetByCatalogID(app.CatalogID)
		if err != nil || row == nil || row.Status != store.AppStatusRunning {
			notReady = append(notReady, app.CatalogID)
		}
	}
	sort.Strings(notReady)
	return notReady
}

// ---- Setup ----

// SetupStatusHandler returns whether initial setup is required.
func (m *settingsModule) SetupStatusHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		hasUsers, err := m.prefsStore.HasUsers()
		if err != nil {
			m.logger.Error("failed to check users", "error", err)
			respondJSON(w, http.StatusInternalServerError, SetupStatusResponse{
				SetupRequired:  false,
				AuthentikReady: false,
			})
			return
		}

		authentikReady := m.authentikClientIsAvailable(r.Context(), m.authentikClient)

		notReady := systemAppsNotReady(m.appStore, m.catalog)
		respondJSON(w, http.StatusOK, SetupStatusResponse{
			SetupRequired:      !hasUsers,
			AuthentikReady:     authentikReady,
			AuthReady:          m.authConfig.Get() != nil,
			SystemReady:        len(notReady) == 0,
			SystemAppsNotReady: notReady,
		})
	}
}

// authentikClientIsAvailable checks whether the Authentik client is ready.
func (m *settingsModule) authentikClientIsAvailable(ctx context.Context, client AuthentikUserManagerInterface) bool {
	if client == nil {
		return false
	}
	// A nil *authentik.Client stored in this interface is not a nil interface,
	// so the assertion below would succeed and call a nil receiver. Public
	// handlers reach this path before setup completes, where no Authentik client
	// exists yet: return false instead of panicking.
	if c, ok := client.(*authentik.Client); ok && c == nil {
		return false
	}
	if ac, ok := client.(interface{ IsAvailable(context.Context) bool }); ok {
		return ac.IsAvailable(ctx)
	}
	return false
}

// NewSetupRouter registers the first-run bootstrap routes. They MUST be public:
// before setup completes there is no user, so no admin can exist to authorize
// them. They are self-limiting instead: CreateFirstUserHandler refuses once any
// user exists (409), which is what makes unauthenticated registration safe.
func NewSetupRouter(mod *settingsModule, r chi.Router) {
	r.Get("/setup/status", mod.SetupStatusHandler())
	r.Post("/setup/create-user", mod.CreateFirstUserHandler())
}

// NewSettingsRouter registers the admin-only settings surface. Bootstrap routes
// deliberately live in NewSetupRouter (public) rather than here: registering the
// same pattern on two routers leaves the effective middleware up to chi's
// last-registration-wins order.
func NewSettingsRouter(mod *settingsModule, r chi.Router) {
	r.Get("/settings/public-url", mod.GetPublicURLHandler())
	r.Put("/settings/public-url", mod.SetPublicURLHandler())

	r.Get("/settings/immich-api-key", mod.GetImmichAPIKeyHandler())
	r.Put("/settings/immich-api-key", mod.SetImmichAPIKeyHandler())
	r.Delete("/settings/immich-api-key", mod.ClearImmichAPIKeyHandler())

	r.Get("/settings/timezone", mod.GetTimezoneHandler())
	r.Put("/settings/timezone", mod.SetTimezoneHandler())

	r.Get("/settings/mcp-write-enabled", mod.GetMCPWriteEnabledHandler())
	r.Put("/settings/mcp-write-enabled", mod.SetMCPWriteEnabledHandler())

	r.Get("/admin/users", mod.ListUsersHandler())
	r.Post("/admin/users", mod.CreateManagedUserHandler())
	r.Delete("/admin/users/{username}", mod.DeleteManagedUserHandler())
	r.Put("/admin/users/{username}/role", mod.SetUserRoleHandler())
}

// SetupStatusResponse represents the response for GET /api/setup/status.
type SetupStatusResponse struct {
	SetupRequired  bool `json:"setupRequired"`
	AuthentikReady bool `json:"authentikReady"`
	AuthReady      bool `json:"authReady"`
	// SystemReady reports that every catalog system app is RUNNING. The
	// bootstrap gate opens when the first convergence pass returns, which is
	// not the same fact: a pass that finished with a system app in ERROR opens
	// the gate too. This field carries the app-level truth, so a client can
	// tell a live control plane from a failed bootstrap.
	SystemReady bool `json:"systemReady"`
	// SystemAppsNotReady names the system apps that are not RUNNING. Empty
	// when SystemReady is true.
	SystemAppsNotReady []string `json:"systemAppsNotReady,omitempty"`
}
