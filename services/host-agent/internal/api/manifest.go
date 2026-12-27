// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"net/http"
	"time"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/eventbus"
	"github.com/bloud-os/bloud/services/host-agent/internal/system"
)

// AuthTier is the middleware tier one route runs behind.
type AuthTier string

const (
	AuthPublic  AuthTier = "public"
	AuthSession AuthTier = "session"
	AuthAdmin   AuthTier = "admin"
)

// SSEEventVariant is one payload shape of a default SSE message event. Its
// Discriminator value is the JSON "type" field that selects this shape.
type SSEEventVariant struct {
	Discriminator string
	Type          any
}

// SSEEventSpec describes one event on a server-sent-events stream. Variants
// describes one default "message" event whose payload is a discriminated
// oneOf over several shapes.
type SSEEventSpec struct {
	Name     string
	Type     any
	Variants []SSEEventVariant
}

// RouteSpec is one entry in the HTTP API manifest. Request, Response, and
// ErrorResponses carry typed nil pointers to the Go payload types.
type RouteSpec struct {
	Method  string
	Path    string
	Auth    AuthTier
	Request any
	// OptionalRequest marks a route that accepts a request body but does not
	// require one.
	OptionalRequest bool
	SuccessStatus   int
	Response        any
	ErrorStatuses   []int
	// ErrorResponses overrides the shared ErrorResponse for the named statuses.
	ErrorResponses map[int]any
	// Events lists the named SSE events a stream route emits.
	Events []SSEEventSpec
	// ContentType names the success body type. Empty means no body.
	ContentType string
	// ErrorContentType names the error body type; empty means application/json.
	ErrorContentType string
	// NoTimeout exempts a long-lived stream from the request timeout.
	NoTimeout bool
	// Timeout overrides the default request timeout when non-zero.
	Timeout time.Duration
}

var errResp = (*ErrorResponse)(nil)

// RouteManifest is the single route table for the host-agent HTTP API.
func RouteManifest() []RouteSpec {
	var routes []RouteSpec
	routes = append(routes, publicRoutes()...)
	routes = append(routes, streamRoutes()...)
	routes = append(routes, appRoutes()...)
	routes = append(routes, chatRoutes()...)
	routes = append(routes, systemRoutes()...)
	routes = append(routes, adminAndSettingsRoutes()...)
	routes = append(routes, userAdminAndAIRoutes()...)
	routes = append(routes, externalAndCredentialRoutes()...)
	return routes
}

func publicRoutes() []RouteSpec {
	return []RouteSpec{
		{Method: http.MethodGet, Path: "/health", Auth: AuthPublic, SuccessStatus: http.StatusOK, Response: (*HealthResponse)(nil), ErrorStatuses: []int{http.StatusServiceUnavailable}, ErrorResponses: map[int]any{http.StatusServiceUnavailable: (*HealthResponse)(nil)}, ContentType: "application/json"},
		{Method: http.MethodGet, Path: "/auth/login", Auth: AuthPublic, SuccessStatus: http.StatusFound, ErrorStatuses: []int{http.StatusBadRequest, http.StatusInternalServerError, http.StatusServiceUnavailable}, ErrorContentType: "text/plain"},
		{Method: http.MethodGet, Path: "/auth/callback", Auth: AuthPublic, SuccessStatus: http.StatusFound, ErrorStatuses: []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusInternalServerError, http.StatusServiceUnavailable}, ErrorContentType: "text/plain"},
		{Method: http.MethodPost, Path: "/auth/logout", Auth: AuthPublic, SuccessStatus: http.StatusFound},
		{Method: http.MethodGet, Path: "/bloud-loading/{name}", Auth: AuthPublic, SuccessStatus: http.StatusServiceUnavailable, ContentType: "text/html", ErrorStatuses: []int{http.StatusNotFound, http.StatusInternalServerError}, ErrorContentType: "text/plain"},
		{Method: http.MethodGet, Path: "/*", Auth: AuthPublic, SuccessStatus: http.StatusOK, ContentType: "text/html"},
		{Method: http.MethodGet, Path: "/api/health", Auth: AuthPublic, SuccessStatus: http.StatusOK, Response: (*HealthResponse)(nil), ErrorStatuses: []int{http.StatusServiceUnavailable}, ErrorResponses: map[int]any{http.StatusServiceUnavailable: (*HealthResponse)(nil)}, ContentType: "application/json"},
		{Method: http.MethodGet, Path: "/api/setup/status", Auth: AuthPublic, SuccessStatus: http.StatusOK, Response: (*SetupStatusResponse)(nil), ErrorStatuses: []int{http.StatusInternalServerError}, ErrorResponses: map[int]any{http.StatusInternalServerError: (*SetupStatusResponse)(nil)}, ContentType: "application/json"},
		{Method: http.MethodPost, Path: "/api/setup/create-user", Auth: AuthPublic, Request: (*CreateUserRequest)(nil), SuccessStatus: http.StatusOK, Response: (*CreateUserResponse)(nil), ErrorStatuses: []int{http.StatusBadRequest, http.StatusConflict, http.StatusInternalServerError, http.StatusServiceUnavailable}, ErrorResponses: map[int]any{http.StatusBadRequest: (*CreateUserResponse)(nil), http.StatusConflict: (*CreateUserResponse)(nil), http.StatusInternalServerError: (*CreateUserResponse)(nil), http.StatusServiceUnavailable: (*CreateUserResponse)(nil)}, ContentType: "application/json"},
		{Method: http.MethodGet, Path: "/api/auth/me", Auth: AuthPublic, SuccessStatus: http.StatusOK, Response: (*CurrentUserResponse)(nil), ErrorStatuses: []int{http.StatusUnauthorized}, ContentType: "application/json"},
	}
}

func streamRoutes() []RouteSpec {
	return []RouteSpec{
		{Method: http.MethodGet, Path: "/api/apps/events", Auth: AuthSession, SuccessStatus: http.StatusOK, ContentType: "text/event-stream", NoTimeout: true, ErrorStatuses: []int{http.StatusInternalServerError}, ErrorContentType: "text/plain", Events: []SSEEventSpec{
			{Name: "snapshot", Type: (*homeResponse)(nil)},
			{Name: string(eventbus.TypeAppStatus), Type: (*eventbus.AppStatusInfo)(nil)},
			{Name: string(eventbus.TypeElementAdded), Type: (*eventbus.ElementInfo)(nil)},
			{Name: string(eventbus.TypeElementRemoved), Type: (*eventbus.ElementInfo)(nil)},
			{Name: string(eventbus.TypeNode), Type: (*eventbus.NodeInfo)(nil)},
			{Name: string(eventbus.TypeActivity), Type: (*eventbus.ActivityInfo)(nil)},
			{Name: string(eventbus.TypePull), Type: (*eventbus.PullInfo)(nil)},
		}},
		{Method: http.MethodGet, Path: "/api/system/status/stream", Auth: AuthSession, SuccessStatus: http.StatusOK, ContentType: "text/event-stream", NoTimeout: true, ErrorStatuses: []int{http.StatusInternalServerError}, ErrorContentType: "text/plain", Events: []SSEEventSpec{{Name: "message", Type: (*system.Stats)(nil)}}},
	}
}

func appRoutes() []RouteSpec {
	return []RouteSpec{
		{Method: http.MethodGet, Path: "/api/apps", Auth: AuthSession, SuccessStatus: http.StatusOK, Response: (*CatalogResponse)(nil), ErrorStatuses: []int{http.StatusInternalServerError}, ContentType: "application/json"},
		{Method: http.MethodGet, Path: "/api/apps/installed", Auth: AuthSession, SuccessStatus: http.StatusOK, Response: (*InstalledAppsResponse)(nil), ErrorStatuses: []int{http.StatusInternalServerError}, ContentType: "application/json"},
		{Method: http.MethodGet, Path: "/api/apps/{name}/metadata", Auth: AuthSession, SuccessStatus: http.StatusOK, Response: (*catalog.App)(nil), ErrorStatuses: []int{http.StatusNotFound}, ContentType: "application/json"},
		{Method: http.MethodGet, Path: "/api/apps/{name}/install-plan", Auth: AuthSession, SuccessStatus: http.StatusOK, Response: (*catalog.InstallPlan)(nil), ErrorStatuses: []int{http.StatusNotFound, http.StatusInternalServerError, http.StatusServiceUnavailable}, ContentType: "application/json"},
		{Method: http.MethodGet, Path: "/api/apps/{name}/remove-plan", Auth: AuthSession, SuccessStatus: http.StatusOK, Response: (*catalog.RemovePlan)(nil), ErrorStatuses: []int{http.StatusNotFound, http.StatusInternalServerError, http.StatusServiceUnavailable}, ContentType: "application/json"},
		{Method: http.MethodGet, Path: "/api/apps/{name}/icon", Auth: AuthSession, SuccessStatus: http.StatusOK, ContentType: "image/png", ErrorStatuses: []int{http.StatusNotFound}, ErrorContentType: "text/plain"},
		{Method: http.MethodPost, Path: "/api/apps/{name}/install", Auth: AuthSession, SuccessStatus: http.StatusAccepted, Response: (*InstallResponse)(nil), ErrorStatuses: []int{http.StatusBadRequest, http.StatusNotFound, http.StatusConflict, http.StatusServiceUnavailable}, ErrorResponses: map[int]any{http.StatusBadRequest: (*InsufficientSpaceResponse)(nil), http.StatusConflict: (*InstallBlockedResponse)(nil)}, ContentType: "application/json"},
		{Method: http.MethodPost, Path: "/api/apps/{name}/uninstall", Auth: AuthSession, Request: (*UninstallRequest)(nil), OptionalRequest: true, SuccessStatus: http.StatusAccepted, Response: (*IntentAcceptedResponse)(nil), ErrorStatuses: []int{http.StatusBadRequest, http.StatusConflict, http.StatusServiceUnavailable}, ContentType: "application/json"},
		{Method: http.MethodPatch, Path: "/api/apps/{name}/rename", Auth: AuthSession, Request: (*RenameAppRequest)(nil), SuccessStatus: http.StatusAccepted, Response: (*IntentAcceptedResponse)(nil), ErrorStatuses: []int{http.StatusBadRequest, http.StatusServiceUnavailable}, ContentType: "application/json"},
		{Method: http.MethodGet, Path: "/api/user/home", Auth: AuthSession, SuccessStatus: http.StatusOK, Response: (*homeResponse)(nil), ErrorStatuses: []int{http.StatusInternalServerError}, ContentType: "application/json"},
		{Method: http.MethodPut, Path: "/api/user/layout", Auth: AuthSession, Request: (*SetLayoutRequest)(nil), SuccessStatus: http.StatusOK, Response: (*SetLayoutResponse)(nil), ErrorStatuses: []int{http.StatusBadRequest, http.StatusConflict, http.StatusInternalServerError}, ErrorResponses: map[int]any{http.StatusConflict: (*LayoutConflictResponse)(nil)}, ContentType: "application/json"},
	}
}

func chatRoutes() []RouteSpec {
	return []RouteSpec{
		{Method: http.MethodPost, Path: "/api/chat", Auth: AuthSession, Request: (*chatRequest)(nil), SuccessStatus: http.StatusOK, ContentType: "text/event-stream", Timeout: 5 * time.Minute, ErrorStatuses: []int{http.StatusBadRequest, http.StatusInternalServerError}, Events: chatEvents()},
		{Method: http.MethodGet, Path: "/api/chat/state", Auth: AuthSession, SuccessStatus: http.StatusOK, Response: (*chatStateResponse)(nil), ErrorStatuses: []int{http.StatusInternalServerError}, ContentType: "application/json", Timeout: 5 * time.Minute},
		{Method: http.MethodPost, Path: "/api/chat/turns", Auth: AuthSession, Request: (*chatTurnRequest)(nil), SuccessStatus: http.StatusOK, ContentType: "text/event-stream", Timeout: 5 * time.Minute, ErrorStatuses: []int{http.StatusBadRequest, http.StatusConflict, http.StatusServiceUnavailable, http.StatusBadGateway, http.StatusInternalServerError}, Events: chatProxyEvents()},
		{Method: http.MethodGet, Path: "/api/chat/runs/{run_id}", Auth: AuthSession, SuccessStatus: http.StatusOK, Response: (*map[string]any)(nil), ErrorStatuses: []int{http.StatusConflict, http.StatusNotFound, http.StatusServiceUnavailable, http.StatusBadGateway, http.StatusInternalServerError}, ContentType: "application/json", Timeout: 5 * time.Minute},
		{Method: http.MethodGet, Path: "/api/chat/runs/{run_id}/events", Auth: AuthSession, SuccessStatus: http.StatusOK, ContentType: "text/event-stream", Timeout: 5 * time.Minute, ErrorStatuses: []int{http.StatusConflict, http.StatusNotFound, http.StatusServiceUnavailable, http.StatusBadGateway, http.StatusInternalServerError}, Events: chatProxyEvents()},
		{Method: http.MethodPost, Path: "/api/chat/runs/{run_id}/approval", Auth: AuthSession, Request: (*chatApprovalChoiceRequest)(nil), SuccessStatus: http.StatusOK, Response: (*chatApprovalAnswerResponse)(nil), ErrorStatuses: []int{http.StatusBadRequest, http.StatusConflict, http.StatusServiceUnavailable, http.StatusBadGateway, http.StatusInternalServerError}, ContentType: "application/json", Timeout: 5 * time.Minute},
		{Method: http.MethodPost, Path: "/api/chat/runs/{run_id}/stop", Auth: AuthSession, SuccessStatus: http.StatusOK, Response: (*map[string]any)(nil), ErrorStatuses: []int{http.StatusConflict, http.StatusServiceUnavailable, http.StatusBadGateway, http.StatusInternalServerError}, ContentType: "application/json", Timeout: 5 * time.Minute},
		{Method: http.MethodGet, Path: "/api/chat/sessions", Auth: AuthSession, SuccessStatus: http.StatusOK, Response: (*[]ChatSession)(nil), ErrorStatuses: []int{http.StatusServiceUnavailable, http.StatusBadGateway, http.StatusInternalServerError}, ContentType: "application/json", Timeout: 5 * time.Minute},
		{Method: http.MethodPost, Path: "/api/chat/sessions", Auth: AuthSession, SuccessStatus: http.StatusOK, Response: (*chatSessionResponse)(nil), ErrorStatuses: []int{http.StatusServiceUnavailable, http.StatusBadGateway, http.StatusInternalServerError}, ContentType: "application/json", Timeout: 5 * time.Minute},
		{Method: http.MethodGet, Path: "/api/chat/sessions/{id}", Auth: AuthSession, SuccessStatus: http.StatusOK, Response: (*chatSessionResponse)(nil), ErrorStatuses: []int{http.StatusNotFound, http.StatusServiceUnavailable, http.StatusBadGateway, http.StatusInternalServerError}, ContentType: "application/json", Timeout: 5 * time.Minute},
		{Method: http.MethodPatch, Path: "/api/chat/sessions/{id}", Auth: AuthSession, Request: (*chatSessionRenameRequest)(nil), SuccessStatus: http.StatusOK, Response: (*chatSessionResponse)(nil), ErrorStatuses: []int{http.StatusBadRequest, http.StatusNotFound, http.StatusServiceUnavailable, http.StatusBadGateway, http.StatusInternalServerError}, ContentType: "application/json", Timeout: 5 * time.Minute},
		{Method: http.MethodDelete, Path: "/api/chat/sessions/{id}", Auth: AuthSession, SuccessStatus: http.StatusOK, Response: (*StatusResponse)(nil), ErrorStatuses: []int{http.StatusNotFound, http.StatusServiceUnavailable, http.StatusBadGateway, http.StatusInternalServerError}, ContentType: "application/json", Timeout: 5 * time.Minute},
		{Method: http.MethodPost, Path: "/api/chat/sessions/{id}/regenerate", Auth: AuthSession, SuccessStatus: http.StatusOK, ContentType: "text/event-stream", Timeout: 5 * time.Minute, ErrorStatuses: []int{http.StatusNotFound, http.StatusConflict, http.StatusInternalServerError}, Events: chatEvents()},
	}
}

func systemRoutes() []RouteSpec {
	return []RouteSpec{
		{Method: http.MethodGet, Path: "/api/system/status", Auth: AuthSession, SuccessStatus: http.StatusOK, Response: (*systemStatusResponse)(nil), ErrorStatuses: []int{http.StatusInternalServerError}, ContentType: "application/json"},
		{Method: http.MethodGet, Path: "/api/system/storage", Auth: AuthSession, SuccessStatus: http.StatusOK, Response: (*system.StorageStats)(nil), ErrorStatuses: []int{http.StatusInternalServerError}, ContentType: "application/json"},
		{Method: http.MethodGet, Path: "/api/system/developer", Auth: AuthSession, SuccessStatus: http.StatusOK, Response: (*developerGraph)(nil), ErrorStatuses: []int{http.StatusInternalServerError}, ContentType: "application/json"},
		{Method: http.MethodGet, Path: "/api/system/diagnostics", Auth: AuthSession, SuccessStatus: http.StatusOK, Response: (*system.DNSDiagnostic)(nil), ErrorStatuses: []int{http.StatusServiceUnavailable}, ContentType: "application/json"},
	}
}

func adminAndSettingsRoutes() []RouteSpec {
	return []RouteSpec{
		{Method: http.MethodPost, Path: "/api/apps/refresh-catalog", Auth: AuthAdmin, SuccessStatus: http.StatusOK, Response: (*StatusResponse)(nil), ErrorStatuses: []int{http.StatusInternalServerError}, ContentType: "application/json"},
		{Method: http.MethodGet, Path: "/api/apps/{name}/logs", Auth: AuthAdmin, SuccessStatus: http.StatusOK, Response: (*[]appLogLine)(nil), ErrorStatuses: []int{http.StatusBadRequest, http.StatusNotFound, http.StatusConflict, http.StatusInternalServerError, http.StatusServiceUnavailable}, ContentType: "application/json"},
		{Method: http.MethodGet, Path: "/api/system/rebuild/stream", Auth: AuthAdmin, SuccessStatus: http.StatusGone, ContentType: "text/plain"},
		{Method: http.MethodGet, Path: "/api/settings/public-url", Auth: AuthAdmin, SuccessStatus: http.StatusOK, Response: (*publicURLResponse)(nil), ContentType: "application/json"},
		{Method: http.MethodPut, Path: "/api/settings/public-url", Auth: AuthAdmin, Request: (*setPublicURLRequest)(nil), SuccessStatus: http.StatusOK, Response: (*publicURLResponse)(nil), ErrorStatuses: []int{http.StatusBadRequest, http.StatusInternalServerError, http.StatusServiceUnavailable}, ContentType: "application/json"},
		{Method: http.MethodGet, Path: "/api/settings/timezone", Auth: AuthAdmin, SuccessStatus: http.StatusOK, Response: (*timezoneResponse)(nil), ContentType: "application/json"},
		{Method: http.MethodPut, Path: "/api/settings/timezone", Auth: AuthAdmin, Request: (*setTimezoneRequest)(nil), SuccessStatus: http.StatusOK, Response: (*timezoneResponse)(nil), ErrorStatuses: []int{http.StatusBadRequest, http.StatusInternalServerError, http.StatusServiceUnavailable}, ContentType: "application/json"},
		{Method: http.MethodGet, Path: "/api/settings/mcp-write-enabled", Auth: AuthAdmin, SuccessStatus: http.StatusOK, Response: (*mcpWriteEnabledResponse)(nil), ContentType: "application/json"},
		{Method: http.MethodPut, Path: "/api/settings/mcp-write-enabled", Auth: AuthAdmin, Request: (*MCPWriteEnabledRequest)(nil), SuccessStatus: http.StatusOK, Response: (*mcpWriteEnabledResponse)(nil), ErrorStatuses: []int{http.StatusBadRequest, http.StatusInternalServerError, http.StatusServiceUnavailable}, ContentType: "application/json"},
	}
}

func userAdminAndAIRoutes() []RouteSpec {
	return []RouteSpec{
		{Method: http.MethodGet, Path: "/api/admin/users", Auth: AuthAdmin, SuccessStatus: http.StatusOK, Response: (*UsersResponse)(nil), ErrorStatuses: []int{http.StatusInternalServerError, http.StatusServiceUnavailable}, ContentType: "application/json"},
		{Method: http.MethodPost, Path: "/api/admin/users", Auth: AuthAdmin, Request: (*createUserRequest)(nil), SuccessStatus: http.StatusCreated, Response: (*createdUser)(nil), ErrorStatuses: []int{http.StatusBadRequest, http.StatusConflict, http.StatusInternalServerError, http.StatusServiceUnavailable}, ContentType: "application/json"},
		{Method: http.MethodDelete, Path: "/api/admin/users/{username}", Auth: AuthAdmin, SuccessStatus: http.StatusOK, Response: (*StatusResponse)(nil), ErrorStatuses: []int{http.StatusBadRequest, http.StatusInternalServerError, http.StatusServiceUnavailable}, ContentType: "application/json"},
		{Method: http.MethodPut, Path: "/api/admin/users/{username}/role", Auth: AuthAdmin, Request: (*setUserRoleRequest)(nil), SuccessStatus: http.StatusOK, Response: (*SetUserRoleResponse)(nil), ErrorStatuses: []int{http.StatusBadRequest, http.StatusNotFound, http.StatusInternalServerError, http.StatusServiceUnavailable}, ContentType: "application/json"},
		{Method: http.MethodGet, Path: "/api/settings/ai", Auth: AuthAdmin, SuccessStatus: http.StatusOK, Response: (*aiSettingsResponse)(nil), ErrorStatuses: []int{http.StatusInternalServerError}, ContentType: "application/json"},
		{Method: http.MethodPost, Path: "/api/settings/ai/endpoints", Auth: AuthAdmin, Request: (*endpointWriteRequest)(nil), SuccessStatus: http.StatusOK, Response: (*aiEndpointResponse)(nil), ErrorStatuses: []int{http.StatusBadRequest, http.StatusInternalServerError}, ContentType: "application/json"},
		{Method: http.MethodPut, Path: "/api/settings/ai/endpoints/{id}", Auth: AuthAdmin, Request: (*endpointWriteRequest)(nil), SuccessStatus: http.StatusOK, Response: (*aiEndpointResponse)(nil), ErrorStatuses: []int{http.StatusBadRequest, http.StatusNotFound, http.StatusInternalServerError}, ContentType: "application/json"},
		{Method: http.MethodDelete, Path: "/api/settings/ai/endpoints/{id}", Auth: AuthAdmin, SuccessStatus: http.StatusOK, Response: (*RemovedResponse)(nil), ErrorStatuses: []int{http.StatusNotFound, http.StatusInternalServerError}, ContentType: "application/json"},
		{Method: http.MethodPost, Path: "/api/settings/ai/discover", Auth: AuthAdmin, SuccessStatus: http.StatusNoContent, ErrorStatuses: []int{http.StatusInternalServerError}, ErrorContentType: "application/json"},
		{Method: http.MethodPut, Path: "/api/settings/ai/capabilities/{capability}", Auth: AuthAdmin, Request: (*capabilityWriteRequest)(nil), SuccessStatus: http.StatusOK, Response: (*AICapabilityWriteResponse)(nil), ErrorStatuses: []int{http.StatusBadRequest, http.StatusNotFound, http.StatusInternalServerError}, ContentType: "application/json"},
	}
}

func externalAndCredentialRoutes() []RouteSpec {
	return []RouteSpec{
		{Method: http.MethodGet, Path: "/api/external-apps", Auth: AuthAdmin, SuccessStatus: http.StatusOK, Response: (*[]externalAppResponse)(nil), ErrorStatuses: []int{http.StatusInternalServerError}, ContentType: "application/json"},
		{Method: http.MethodPost, Path: "/api/external-apps", Auth: AuthAdmin, Request: (*setExternalAppRequest)(nil), SuccessStatus: http.StatusAccepted, Response: (*ExternalAppAcceptedResponse)(nil), ErrorStatuses: []int{http.StatusBadRequest, http.StatusInternalServerError, http.StatusServiceUnavailable}, ContentType: "application/json"},
		{Method: http.MethodPatch, Path: "/api/external-apps/{id}", Auth: AuthAdmin, Request: (*setExternalAppRequest)(nil), SuccessStatus: http.StatusAccepted, Response: (*ExternalAppIntentAcceptedResponse)(nil), ErrorStatuses: []int{http.StatusBadRequest, http.StatusNotFound, http.StatusInternalServerError, http.StatusServiceUnavailable}, ContentType: "application/json"},
		{Method: http.MethodDelete, Path: "/api/external-apps/{id}", Auth: AuthAdmin, SuccessStatus: http.StatusAccepted, Response: (*ExternalAppIntentAcceptedResponse)(nil), ErrorStatuses: []int{http.StatusServiceUnavailable}, ContentType: "application/json"},
		{Method: http.MethodGet, Path: "/api/external-apps/providers", Auth: AuthAdmin, SuccessStatus: http.StatusOK, Response: (*[]externalProviderOption)(nil), ErrorStatuses: []int{http.StatusInternalServerError}, ContentType: "application/json"},
		{Method: http.MethodGet, Path: "/api/apps/{name}/client-credentials", Auth: AuthAdmin, SuccessStatus: http.StatusOK, Response: (*CredentialsResponse)(nil), ErrorStatuses: []int{http.StatusNotFound, http.StatusServiceUnavailable}, ContentType: "application/json"},
		{Method: http.MethodPost, Path: "/api/apps/{name}/client-credentials/{secret}/reveal", Auth: AuthAdmin, SuccessStatus: http.StatusOK, Response: (*CredentialRevealResponse)(nil), ErrorStatuses: []int{http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusInternalServerError, http.StatusServiceUnavailable}, ContentType: "application/json"},
		{Method: http.MethodPost, Path: "/api/apps/{name}/client-credentials/{secret}/rotate", Auth: AuthAdmin, SuccessStatus: http.StatusOK, Response: (*CredentialRotateResponse)(nil), ErrorStatuses: []int{http.StatusForbidden, http.StatusNotFound, http.StatusInternalServerError, http.StatusServiceUnavailable}, ContentType: "application/json"},
		{Method: http.MethodPost, Path: "/api/apps/{name}/client-credentials/{secret}/revoke", Auth: AuthAdmin, SuccessStatus: http.StatusAccepted, Response: (*CredentialRevokeResponse)(nil), ErrorStatuses: []int{http.StatusNotFound, http.StatusConflict, http.StatusServiceUnavailable}, ContentType: "application/json"},
		{Method: http.MethodGet, Path: "/api/apps/{name}/terminal", Auth: AuthAdmin, SuccessStatus: http.StatusSwitchingProtocols, NoTimeout: true, ErrorStatuses: []int{http.StatusBadRequest, http.StatusNotFound, http.StatusConflict, http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusServiceUnavailable}, ErrorContentType: "application/json"},
	}
}

func chatEvents() []SSEEventSpec {
	return []SSEEventSpec{{
		Name: "message",
		Variants: []SSEEventVariant{
			{Discriminator: "session", Type: (*chatSessionEvent)(nil)},
			{Discriminator: "tool", Type: (*chatToolEvent)(nil)},
			{Discriminator: "delta", Type: (*chatDeltaEvent)(nil)},
			{Discriminator: "done", Type: (*chatDoneEvent)(nil)},
			{Discriminator: "error", Type: (*chatErrorEvent)(nil)},
		},
	}}
}

func chatProxyEvents() []SSEEventSpec {
	return []SSEEventSpec{{
		Name: "message",
		Variants: []SSEEventVariant{
			{Discriminator: "session", Type: (*chatSessionEvent)(nil)},
			{Discriminator: "run_state", Type: (*chatRunStateEvent)(nil)},
			{Discriminator: "delta", Type: (*chatProxyDeltaEvent)(nil)},
			{Discriminator: "commentary", Type: (*chatCommentaryEvent)(nil)},
			{Discriminator: "reasoning", Type: (*chatReasoningEvent)(nil)},
			{Discriminator: "tool_started", Type: (*chatProxyToolEvent)(nil)},
			{Discriminator: "tool_completed", Type: (*chatProxyToolEvent)(nil)},
			{Discriminator: "approval", Type: (*chatApprovalEvent)(nil)},
			{Discriminator: "approval_answered", Type: (*chatApprovalAnsweredEvent)(nil)},
			{Discriminator: "done", Type: (*chatProxyDoneEvent)(nil)},
			{Discriminator: "error", Type: (*chatProxyErrorEvent)(nil)},
			{Discriminator: "resync", Type: (*chatResyncEvent)(nil)},
		},
	}}
}

// routeKey identifies one manifest entry by method and full path.
func routeKey(method, path string) string { return method + " " + path }

// routeErrorResponse returns the payload type for one error status.
func routeErrorResponse(spec RouteSpec, status int) any {
	if shape, ok := spec.ErrorResponses[status]; ok {
		return shape
	}
	if spec.ErrorContentType == "text/plain" {
		return nil
	}
	return errResp
}
