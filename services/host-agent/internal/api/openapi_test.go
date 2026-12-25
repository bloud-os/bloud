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
