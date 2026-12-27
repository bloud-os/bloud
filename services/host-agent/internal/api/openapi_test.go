// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/bloud-os/bloud/services/host-agent/internal/eventbus"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRouteManifestDiffReportsBothDirections(t *testing.T) {
	manifest := []RouteSpec{{Method: http.MethodGet, Path: "/api/a"}}
	unlisted, unmatched := routeManifestDrift([]string{"GET /api/a", "POST /api/b"}, manifest)
	assert.Equal(t, []string{"POST /api/b"}, unlisted)
	assert.Empty(t, unmatched)

	unlisted, unmatched = routeManifestDrift([]string{"GET /api/a"}, []RouteSpec{
		{Method: http.MethodGet, Path: "/api/a"},
		{Method: http.MethodGet, Path: "/api/missing"},
	})
	assert.Empty(t, unlisted)
	assert.Equal(t, []string{"GET /api/missing"}, unmatched)
}

func TestRouteManifestMatchesRouter(t *testing.T) {
	server := newAuthTestServer(t, nil)
	var mounted []string
	require.NoError(t, chi.Walk(server.router, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if route == "/mcp" {
			return nil
		}
		mounted = append(mounted, routeKey(method, route))
		return nil
	}))
	unlisted, unmatched := routeManifestDrift(mounted, RouteManifest())
	assert.Empty(t, unlisted, "routes mounted without a manifest entry")
	assert.Empty(t, unmatched, "manifest entries with no mounted route")
}

func TestOpenAPIDocumentStructure(t *testing.T) {
	doc, err := OpenAPIDocument()
	require.NoError(t, err)

	var parsed map[string]any
	require.NoError(t, json.Unmarshal(doc, &parsed))
	assert.Equal(t, "3.1.0", parsed["openapi"])

	info, _ := parsed["info"].(map[string]any)
	require.NotNil(t, info)
	assert.Contains(t, info["description"], "/mcp")

	paths, _ := parsed["paths"].(map[string]any)
	require.NotNil(t, paths)
	assert.NotContains(t, paths, "/mcp")

	operations := 0
	for path, item := range paths {
		methods, ok := item.(map[string]any)
		require.True(t, ok, path)
		for method, rawOp := range methods {
			if strings.HasPrefix(method, "x-") {
				continue
			}
			operations++
			op, ok := rawOp.(map[string]any)
			require.True(t, ok, method+" "+path)
			responses, ok := op["responses"].(map[string]any)
			require.True(t, ok, "responses missing for %s %s", method, path)
			require.NotEmpty(t, responses, "responses empty for %s %s", method, path)
		}
	}
	assert.Equal(t, len(RouteManifest()), operations)

	eventsPath, ok := paths["/api/apps/events"].(map[string]any)
	require.True(t, ok)
	getEvents, ok := eventsPath["get"].(map[string]any)
	require.True(t, ok)
	events := getEvents["x-sse-events"].([]any)
	names := map[string]bool{}
	for _, raw := range events {
		names[raw.(map[string]any)["event"].(string)] = true
	}
	for _, want := range []string{"snapshot", "app-status", "element-added", "element-removed", "node", "activity", "pull"} {
		assert.True(t, names[want], "SSE event %q missing", want)
	}
	statusStream, ok := paths["/api/system/status/stream"].(map[string]any)
	require.True(t, ok)
	assert.Contains(t, statusStream, "get")
	assert.Contains(t, string(doc), string(eventbus.TypeAppsChanged))

	resolveRefs(t, parsed, doc)
}

func resolveRefs(t *testing.T, parsed map[string]any, doc []byte) {
	t.Helper()
	components, _ := parsed["components"].(map[string]any)
	schemas, _ := components["schemas"].(map[string]any)
	require.NotNil(t, schemas)
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if ref, ok := x["$ref"].(string); ok {
				name := strings.TrimPrefix(ref, "#/components/schemas/")
				require.NotEqual(t, ref, name, "unresolvable ref prefix: %s", ref)
				_, found := schemas[name]
				assert.True(t, found, "unresolved or misspelled $ref %s", ref)
			}
			for _, child := range x {
				walk(child)
			}
		case []any:
			for _, child := range x {
				walk(child)
			}
		}
	}
	walk(parsed)
	if !testing.Short() {
		_ = doc
	}
}

func TestOpenAPIDocumentMatchesCommittedFile(t *testing.T) {
	doc, err := OpenAPIDocument()
	require.NoError(t, err)
	committed, err := os.ReadFile("../../../../docs/api/openapi.json")
	require.NoError(t, err, "run ./bloud openapi --write")
	assert.Equal(t, string(committed), string(doc), "docs/api/openapi.json is stale; run ./bloud openapi --write")
}

func openAPIOperation(t *testing.T, doc map[string]any, path, method string) map[string]any {
	t.Helper()
	paths, ok := doc["paths"].(map[string]any)
	require.True(t, ok)
	item, ok := paths[path].(map[string]any)
	require.True(t, ok, "path %s missing", path)
	op, ok := item[strings.ToLower(method)].(map[string]any)
	require.True(t, ok, "operation %s %s missing", method, path)
	return op
}

func openAPIResponse(t *testing.T, op map[string]any, status string) map[string]any {
	t.Helper()
	responses, ok := op["responses"].(map[string]any)
	require.True(t, ok)
	resp, ok := responses[status].(map[string]any)
	require.True(t, ok, "status %s missing", status)
	return resp
}

func openAPIResponseSchema(t *testing.T, op map[string]any, status, mediaType string) any {
	t.Helper()
	resp := openAPIResponse(t, op, status)
	content, ok := resp["content"].(map[string]any)
	require.True(t, ok, "content missing on status %s", status)
	media, ok := content[mediaType].(map[string]any)
	require.True(t, ok, "media type %s missing on status %s", mediaType, status)
	return media["schema"]
}

func schemaRefs(t *testing.T, schema any) []string {
	t.Helper()
	m, ok := schema.(map[string]any)
	require.True(t, ok)
	if ref, ok := m["$ref"].(string); ok {
		return []string{strings.TrimPrefix(ref, "#/components/schemas/")}
	}
	if oneOf, ok := m["oneOf"].([]any); ok {
		var refs []string
		for _, raw := range oneOf {
			part, ok := raw.(map[string]any)
			require.True(t, ok)
			ref, ok := part["$ref"].(string)
			require.True(t, ok, "oneOf member is not a $ref: %v", part)
			refs = append(refs, strings.TrimPrefix(ref, "#/components/schemas/"))
		}
		return refs
	}
	return nil
}

func TestOpenAPIMiddlewareErrorsUseJSON(t *testing.T) {
	docBytes, err := OpenAPIDocument()
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(docBytes, &doc))

	for _, path := range []string{"/api/apps/events", "/api/system/status/stream"} {
		op := openAPIOperation(t, doc, path, http.MethodGet)
		assert.Equal(t, []string{"ErrorResponse"}, schemaRefs(t, openAPIResponseSchema(t, op, "401", "application/json")), path)
		content := openAPIResponse(t, op, "401")["content"].(map[string]any)
		assert.NotContains(t, content, "text/plain", path)
		assert.Equal(t, []string{"ErrorResponse"}, schemaRefs(t, openAPIResponseSchema(t, op, "500", "application/json")), path)
		assert.NotNil(t, openAPIResponseSchema(t, op, "500", "text/plain"), path)
	}

	icon := openAPIOperation(t, doc, "/api/apps/{name}/icon", http.MethodGet)
	assert.Equal(t, []string{"ErrorResponse"}, schemaRefs(t, openAPIResponseSchema(t, icon, "401", "application/json")))
	icon401 := openAPIResponse(t, icon, "401")["content"].(map[string]any)
	assert.NotContains(t, icon401, "text/plain")
	icon404 := openAPIResponse(t, icon, "404")["content"].(map[string]any)
	assert.Contains(t, icon404, "text/plain")

	admin := openAPIOperation(t, doc, "/api/settings/public-url", http.MethodGet)
	for _, status := range []string{"401", "403", "500"} {
		assert.Equal(t, []string{"ErrorResponse"}, schemaRefs(t, openAPIResponseSchema(t, admin, status, "application/json")), status)
	}

	apps := openAPIOperation(t, doc, "/api/apps", http.MethodGet)
	assert.Equal(t, []string{"ErrorResponse"}, schemaRefs(t, openAPIResponseSchema(t, apps, "500", "application/json")))
}

func TestOpenAPIBootstrapStartingResponse(t *testing.T) {
	docBytes, err := OpenAPIDocument()
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(docBytes, &doc))

	for _, path := range []string{"/health", "/api/health"} {
		op := openAPIOperation(t, doc, path, http.MethodGet)
		refs := schemaRefs(t, openAPIResponseSchema(t, op, "503", "application/json"))
		assert.ElementsMatch(t, []string{"HealthResponse", "ErrorResponse"}, refs, path)
	}

	createUser := openAPIOperation(t, doc, "/api/setup/create-user", http.MethodPost)
	refs := schemaRefs(t, openAPIResponseSchema(t, createUser, "503", "application/json"))
	assert.ElementsMatch(t, []string{"CreateUserResponse", "ErrorResponse"}, refs)

	apps := openAPIOperation(t, doc, "/api/apps", http.MethodGet)
	assert.Equal(t, []string{"ErrorResponse"}, schemaRefs(t, openAPIResponseSchema(t, apps, "503", "application/json")))

	paths := doc["paths"].(map[string]any)
	for path, rawItem := range paths {
		if path != "/health" && !strings.HasPrefix(path, "/api/") {
			continue
		}
		for method, rawOp := range rawItem.(map[string]any) {
			if strings.HasPrefix(method, "x-") {
				continue
			}
			op := rawOp.(map[string]any)
			responses := op["responses"].(map[string]any)
			assert.Contains(t, responses, "503", "%s %s missing bootstrap 503", method, path)
		}
	}
}

func TestOpenAPIUninstallRequestBodyIsOptional(t *testing.T) {
	docBytes, err := OpenAPIDocument()
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(docBytes, &doc))

	uninstall := openAPIOperation(t, doc, "/api/apps/{name}/uninstall", http.MethodPost)
	body, ok := uninstall["requestBody"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, false, body["required"])

	chat := openAPIOperation(t, doc, "/api/chat/turns", http.MethodPost)
	chatBody, ok := chat["requestBody"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, true, chatBody["required"])
}

func TestOpenAPIChatStreamsUseDefaultMessageEvents(t *testing.T) {
	docBytes, err := OpenAPIDocument()
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(docBytes, &doc))

	for _, tc := range []struct{ path, method string }{
		{"/api/chat/turns", http.MethodPost},
		{"/api/chat/runs/{run_id}/events", http.MethodGet},
	} {
		op := openAPIOperation(t, doc, tc.path, tc.method)
		events, ok := op["x-sse-events"].([]any)
		require.True(t, ok, tc.path)
		require.Len(t, events, 1, tc.path)
		ev := events[0].(map[string]any)
		assert.Equal(t, "message", ev["event"], tc.path)
		schema := ev["schema"].(map[string]any)
		assert.ElementsMatch(t, []string{
			"chatSessionEvent", "chatRunStateEvent", "chatProxyDeltaEvent",
			"chatCommentaryEvent", "chatReasoningEvent", "chatProxyToolEvent",
			"chatProxyToolEvent", "chatApprovalEvent", "chatApprovalAnsweredEvent",
			"chatProxyDoneEvent", "chatProxyErrorEvent", "chatResyncEvent",
		}, schemaRefs(t, schema), tc.path)
		disc, ok := schema["discriminator"].(map[string]any)
		require.True(t, ok, tc.path)
		assert.Equal(t, "type", disc["propertyName"])
		assert.Equal(t, map[string]any{
			"session":           "#/components/schemas/chatSessionEvent",
			"run_state":         "#/components/schemas/chatRunStateEvent",
			"delta":             "#/components/schemas/chatProxyDeltaEvent",
			"commentary":        "#/components/schemas/chatCommentaryEvent",
			"reasoning":         "#/components/schemas/chatReasoningEvent",
			"tool_started":      "#/components/schemas/chatProxyToolEvent",
			"tool_completed":    "#/components/schemas/chatProxyToolEvent",
			"approval":          "#/components/schemas/chatApprovalEvent",
			"approval_answered": "#/components/schemas/chatApprovalAnsweredEvent",
			"done":              "#/components/schemas/chatProxyDoneEvent",
			"error":             "#/components/schemas/chatProxyErrorEvent",
			"resync":            "#/components/schemas/chatResyncEvent",
		}, disc["mapping"], tc.path)
	}
}
