// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

// manifestRouteHandlers binds every manifest entry to its handler. A manifest
// key with no handler is a startup-time programming error.
func manifestRouteHandlers(mods *routerModules, logger *slog.Logger) map[string]http.HandlerFunc {
	handlers := rootAndPublicHandlers(mods, logger)
	for key, handler := range appAndSystemHandlers(mods) {
		handlers[key] = handler
	}
	for key, handler := range settingsAndAdminHandlers(mods) {
		handlers[key] = handler
	}
	return handlers
}

func rootAndPublicHandlers(mods *routerModules, logger *slog.Logger) map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		routeKey(http.MethodGet, "/health"):                 mods.system.HealthHandler(),
		routeKey(http.MethodGet, "/auth/login"):             mods.auth.LoginHandler(),
		routeKey(http.MethodGet, "/auth/callback"):          mods.auth.CallbackHandler(),
		routeKey(http.MethodPost, "/auth/logout"):           mods.auth.LogoutHandler(),
		routeKey(http.MethodGet, "/bloud-loading/{name}"):   mods.apps.AppLoadingHandler(),
		routeKey(http.MethodGet, "/*"):                      frontendHandler(logger),
		routeKey(http.MethodGet, "/api/health"):             mods.system.HealthHandler(),
		routeKey(http.MethodGet, "/api/setup/status"):       mods.settings.SetupStatusHandler(),
		routeKey(http.MethodPost, "/api/setup/create-user"): mods.settings.CreateFirstUserHandler(),
		routeKey(http.MethodGet, "/api/auth/me"):            mods.auth.GetCurrentUserHandler(),
	}
}

func appAndSystemHandlers(mods *routerModules) map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		routeKey(http.MethodGet, "/api/apps/events"):                    mods.events.StreamHandler(),
		routeKey(http.MethodGet, "/api/system/status/stream"):           mods.system.SystemStatusStreamHandler(),
		routeKey(http.MethodGet, "/api/apps"):                           mods.apps.GetCatalogHandler(),
		routeKey(http.MethodGet, "/api/apps/installed"):                 mods.apps.GetInstalledHandler(),
		routeKey(http.MethodGet, "/api/apps/{name}/metadata"):           mods.apps.AppMetadataHandler(),
		routeKey(http.MethodGet, "/api/apps/{name}/install-plan"):       mods.apps.InstallPlanHandler(),
		routeKey(http.MethodGet, "/api/apps/{name}/remove-plan"):        mods.apps.RemovePlanHandler(),
		routeKey(http.MethodGet, "/api/apps/{name}/icon"):               mods.apps.IconHandler(),
		routeKey(http.MethodPost, "/api/apps/{name}/install"):           mods.apps.InstallHandler(),
		routeKey(http.MethodPost, "/api/apps/{name}/uninstall"):         mods.apps.UninstallHandler(),
		routeKey(http.MethodPatch, "/api/apps/{name}/rename"):           mods.apps.RenameHandler(),
		routeKey(http.MethodPost, "/api/apps/refresh-catalog"):          mods.apps.RefreshCatalogHandler(),
		routeKey(http.MethodGet, "/api/apps/{name}/logs"):               mods.mcp.AppLogsHandler(),
		routeKey(http.MethodGet, "/api/user/home"):                      mods.home.GetLayoutHandler(),
		routeKey(http.MethodPut, "/api/user/layout"):                    mods.home.SetLayoutHandler(),
		routeKey(http.MethodPost, "/api/chat"):                          mods.chat.ChatHandler(),
		routeKey(http.MethodGet, "/api/chat/state"):                     mods.chat.ChatStateHandler(),
		routeKey(http.MethodPost, "/api/chat/turns"):                    mods.chat.ChatTurnHandler(),
		routeKey(http.MethodGet, "/api/chat/runs/{run_id}"):             mods.chat.ChatRunStatusHandler(),
		routeKey(http.MethodGet, "/api/chat/runs/{run_id}/events"):      mods.chat.ChatRunEventsHandler(),
		routeKey(http.MethodPost, "/api/chat/runs/{run_id}/approval"):   mods.chat.ChatRunApprovalHandler(),
		routeKey(http.MethodPost, "/api/chat/runs/{run_id}/stop"):       mods.chat.ChatRunStopHandler(),
		routeKey(http.MethodGet, "/api/chat/sessions"):                  mods.chat.ProxyListSessionsHandler(),
		routeKey(http.MethodPost, "/api/chat/sessions"):                 mods.chat.ProxyCreateSessionHandler(),
		routeKey(http.MethodGet, "/api/chat/sessions/{id}"):             mods.chat.ProxyGetSessionHandler(),
		routeKey(http.MethodPatch, "/api/chat/sessions/{id}"):           mods.chat.ProxyRenameSessionHandler(),
		routeKey(http.MethodDelete, "/api/chat/sessions/{id}"):          mods.chat.ProxyDeleteSessionHandler(),
		routeKey(http.MethodPost, "/api/chat/sessions/{id}/regenerate"): mods.chat.RegenerateHandler(),
		routeKey(http.MethodGet, "/api/system/status"):                  mods.system.SystemStatusHandler(),
		routeKey(http.MethodGet, "/api/system/storage"):                 mods.system.StorageHandler(),
		routeKey(http.MethodGet, "/api/system/developer"):               mods.system.DeveloperGraphHandler(),
		routeKey(http.MethodGet, "/api/system/diagnostics"):             mods.system.DiagnosticsHandler(),
		routeKey(http.MethodGet, "/api/system/rebuild/stream"):          rebuildStreamHandler(),
	}
}

func settingsAndAdminHandlers(mods *routerModules) map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		routeKey(http.MethodGet, "/api/settings/public-url"):                             mods.settings.GetPublicURLHandler(),
		routeKey(http.MethodPut, "/api/settings/public-url"):                             mods.settings.SetPublicURLHandler(),
		routeKey(http.MethodGet, "/api/settings/timezone"):                               mods.settings.GetTimezoneHandler(),
		routeKey(http.MethodPut, "/api/settings/timezone"):                               mods.settings.SetTimezoneHandler(),
		routeKey(http.MethodGet, "/api/settings/mcp-write-enabled"):                      mods.settings.GetMCPWriteEnabledHandler(),
		routeKey(http.MethodPut, "/api/settings/mcp-write-enabled"):                      mods.settings.SetMCPWriteEnabledHandler(),
		routeKey(http.MethodGet, "/api/admin/users"):                                     mods.settings.ListUsersHandler(),
		routeKey(http.MethodPost, "/api/admin/users"):                                    mods.settings.CreateManagedUserHandler(),
		routeKey(http.MethodDelete, "/api/admin/users/{username}"):                       mods.settings.DeleteManagedUserHandler(),
		routeKey(http.MethodPut, "/api/admin/users/{username}/role"):                     mods.settings.SetUserRoleHandler(),
		routeKey(http.MethodGet, "/api/settings/ai"):                                     mods.ai.GetAIHandler(),
		routeKey(http.MethodPost, "/api/settings/ai/endpoints"):                          mods.ai.CreateEndpointHandler(),
		routeKey(http.MethodPut, "/api/settings/ai/endpoints/{id}"):                      mods.ai.UpdateEndpointHandler(),
		routeKey(http.MethodDelete, "/api/settings/ai/endpoints/{id}"):                   mods.ai.DeleteEndpointHandler(),
		routeKey(http.MethodPost, "/api/settings/ai/discover"):                           mods.ai.DiscoverHandler(),
		routeKey(http.MethodPut, "/api/settings/ai/capabilities/{capability}"):           mods.ai.SetCapabilityHandler(),
		routeKey(http.MethodGet, "/api/external-apps"):                                   mods.external.ListHandler(),
		routeKey(http.MethodPost, "/api/external-apps"):                                  mods.external.AddHandler(),
		routeKey(http.MethodPatch, "/api/external-apps/{id}"):                            mods.external.UpdateHandler(),
		routeKey(http.MethodDelete, "/api/external-apps/{id}"):                           mods.external.DeleteHandler(),
		routeKey(http.MethodGet, "/api/external-apps/providers"):                         mods.external.ProvidersHandler(),
		routeKey(http.MethodGet, "/api/apps/{name}/client-credentials"):                  mods.clientCreds.ListHandler(),
		routeKey(http.MethodPost, "/api/apps/{name}/client-credentials/{secret}/reveal"): mods.clientCreds.revealHandler(),
		routeKey(http.MethodPost, "/api/apps/{name}/client-credentials/{secret}/rotate"): mods.clientCreds.rotateHandler(),
		routeKey(http.MethodPost, "/api/apps/{name}/client-credentials/{secret}/revoke"): mods.clientCreds.revokeHandler(),
		routeKey(http.MethodGet, "/api/apps/{name}/terminal"):                            mods.terminal.TerminalHandler(),
	}
}

func manifestMiddlewares(spec RouteSpec, mods *routerModules) []func(http.Handler) http.Handler {
	var mws []func(http.Handler) http.Handler
	if !spec.NoTimeout {
		if spec.Timeout > 0 {
			mws = append(mws, middleware.Timeout(spec.Timeout))
		} else {
			mws = append(mws, mods.requestTimeout)
		}
	}
	switch spec.Auth {
	case AuthSession:
		mws = append(mws, mods.authMiddleware)
	case AuthAdmin:
		mws = append(mws, mods.authMiddleware, adminMiddlewareFn)
	}
	return mws
}

func registerManifestRoutes(r chi.Router, mods *routerModules, logger *slog.Logger) {
	handlers := manifestRouteHandlers(mods, logger)
	entries := RouteManifest()
	register := func(parent chi.Router, spec RouteSpec, path string) {
		handler, ok := handlers[routeKey(spec.Method, spec.Path)]
		if !ok {
			panic("api manifest route has no handler: " + routeKey(spec.Method, spec.Path))
		}
		parent.With(manifestMiddlewares(spec, mods)...).Method(spec.Method, path, handler)
	}
	for _, spec := range entries {
		if !strings.HasPrefix(spec.Path, "/api/") {
			register(r, spec, spec.Path)
		}
	}
	r.Route("/api", func(api chi.Router) {
		for _, spec := range entries {
			if strings.HasPrefix(spec.Path, "/api/") {
				register(api, spec, strings.TrimPrefix(spec.Path, "/api"))
			}
		}
	})
}
