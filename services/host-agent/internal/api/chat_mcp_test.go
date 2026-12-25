// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	mcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newMCPProviderServer stands up one streamable-HTTP MCP provider behind a
// bearer gate, the shape every catalog MCP provider has: the listener rejects
// anything that does not present the published token.
func newMCPProviderServer(t *testing.T, token, toolName string) *httptest.Server {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "test-provider", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: toolName, Description: "answer a question about a photo"},
		func(_ context.Context, _ *mcp.CallToolRequest, in struct {
			Q string `json:"q"`
		}) (*mcp.CallToolResult, struct {
			A string `json:"a"`
		}, error) {
			return &mcp.CallToolResult{
					Content: []mcp.Content{&mcp.TextContent{Text: "answer: " + in.Q}},
				}, struct {
					A string `json:"a"`
				}{A: "ok"}, nil
		})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	return ts
}

// providerPort reads the port out of a test server's URL: the chat module
// composes http://localhost:<port>, so the fake catalog must carry the same
// number.
func providerPort(t *testing.T, ts *httptest.Server) int {
	t.Helper()
	u, err := url.Parse(ts.URL)
	require.NoError(t, err)
	port, err := strconv.Atoi(u.Port())
	require.NoError(t, err)
	return port
}

func chatMCPFixture(t *testing.T, appID, displayName string, port int, token string) *chatModule {
	t.Helper()
	secrets := newFakeSecrets()
	if token != "" {
		require.NoError(t, secrets.SetAppSecret(appID, "httpToken", token))
	}
	cat := NewFakeCatalogCache()
	cat.AddApp(&catalog.App{
		CatalogID: appID,
		Port:      port,
		Provides: catalog.Provides{"mcp": catalog.ContractProvides{
			Secrets: []string{"httpToken"},
			Values:  map[string]string{"path": "/mcp"},
		}},
	})
	appStore := NewFakeAppStore()
	appStore.AddApp(&store.InstalledApp{CatalogID: appID, DisplayName: displayName, Status: "running"})
	return &chatModule{
		apps:    appStore,
		catalog: cat,
		secrets: secrets,
		logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

// TestChatMCPRegistersProviderTools is the whole path over the wire: an
// installed MCP provider contributes its tools under a namespaced name, and a
// call through the registered tool reaches the provider and comes back.
func TestChatMCPRegistersProviderTools(t *testing.T) {
	ts := newMCPProviderServer(t, "tok", "get_photo")
	mod := chatMCPFixture(t, "immich-mcp", "Immich MCP", providerPort(t, ts), "tok")

	tools, meta := mod.mcpTools(context.Background())
	require.Len(t, tools, 1)
	assert.Equal(t, "immich-mcp__get_photo", tools[0].Name)
	assert.Equal(t, "answer a question about a photo", tools[0].Description)
	assert.Equal(t, mcpToolMeta{App: "immich-mcp", Display: "Immich MCP", Tool: "get_photo"},
		meta["immich-mcp__get_photo"])

	out, err := tools[0].Fn(context.Background(), json.RawMessage(`{"q":"sunset"}`))
	require.NoError(t, err)
	assert.Equal(t, "answer: sunset", out)
}

// TestChatMCPToolEventCarriesAppMetadata pins the SSE shape: a namespaced tool
// event carries the app identity the transcript renders, a built-in one does not.
func TestChatMCPToolEventCarriesAppMetadata(t *testing.T) {
	meta := map[string]mcpToolMeta{
		"immich-mcp__get_photo": {App: "immich-mcp", Display: "Immich MCP", Tool: "get_photo"},
	}
	evt := toolEvent("immich-mcp__get_photo", meta)
	require.NotNil(t, evt.App)
	assert.Equal(t, "immich-mcp", *evt.App)
	require.NotNil(t, evt.Display)
	assert.Equal(t, "Immich MCP", *evt.Display)
	require.NotNil(t, evt.Tool)
	assert.Equal(t, "get_photo", *evt.Tool)

	builtin := toolEvent("list_catalog", meta)
	assert.Nil(t, builtin.App)
}

// TestChatMCPUnpublishedBindingContributesNothing: a provider with no bearer,
// no path, or no port is an incomplete binding. The chat skips it instead of
// failing the turn.
func TestChatMCPUnpublishedBindingContributesNothing(t *testing.T) {
	ts := newMCPProviderServer(t, "tok", "get_photo")
	port := providerPort(t, ts)

	// No bearer published.
	noToken := chatMCPFixture(t, "immich-mcp", "Immich MCP", port, "")
	tools, _ := noToken.mcpTools(context.Background())
	assert.Empty(t, tools)

	// Bearer published, but the catalog declares no path and no port.
	secrets := newFakeSecrets()
	require.NoError(t, secrets.SetAppSecret("immich-mcp", "httpToken", "tok"))
	cat := NewFakeCatalogCache()
	cat.AddApp(&catalog.App{CatalogID: "immich-mcp", Provides: catalog.Provides{
		"mcp": catalog.ContractProvides{Secrets: []string{"httpToken"}},
	}})
	appStore := NewFakeAppStore()
	appStore.AddApp(&store.InstalledApp{CatalogID: "immich-mcp", DisplayName: "Immich MCP", Status: "running"})
	mod := &chatModule{apps: appStore, catalog: cat, secrets: secrets, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	tools, _ = mod.mcpTools(context.Background())
	assert.Empty(t, tools)
}

// TestChatMCPUnreachableProviderIsSkipped: a provider that refuses the dial
// costs the turn nothing but the built-in tools.
func TestChatMCPUnreachableProviderIsSkipped(t *testing.T) {
	// Port 1 on loopback refuses at once; nothing listens there.
	mod := chatMCPFixture(t, "dead-mcp", "Dead MCP", 1, "tok")
	tools, meta := mod.mcpTools(context.Background())
	assert.Empty(t, tools)
	assert.Empty(t, meta)

	// The built-in tools survive: toolSet always carries them.
	all, _ := mod.toolSet(context.Background())
	assert.Len(t, all, 3)
}

// TestMCPToolName sanitizes to the function-name charset and holds the 64
// character cap the endpoints impose.
func TestMCPToolName(t *testing.T) {
	assert.Equal(t, "immich-mcp__get_photo", mcpToolName("immich-mcp", "get_photo"))
	assert.Equal(t, "my_app__the_tool", mcpToolName("my.app", "the tool"))
	long := mcpToolName(strings.Repeat("a", 40), strings.Repeat("b", 40))
	assert.LessOrEqual(t, len(long), 64)
}

// TestChatMCPMergesToolsFromEveryProvider pins the shared metadata map: two
// installed providers contribute both tools and both identities in one turn.
func TestChatMCPMergesToolsFromEveryProvider(t *testing.T) {
	first := newMCPProviderServer(t, "tok-a", "get_photo")
	second := newMCPProviderServer(t, "tok-b", "list_albums")

	secrets := newFakeSecrets()
	require.NoError(t, secrets.SetAppSecret("immich-mcp", "httpToken", "tok-a"))
	require.NoError(t, secrets.SetAppSecret("photo-mcp", "httpToken", "tok-b"))
	cat := NewFakeCatalogCache()
	for _, p := range []struct {
		id, display string
		port        int
	}{
		{"immich-mcp", "Immich MCP", providerPort(t, first)},
		{"photo-mcp", "Photo MCP", providerPort(t, second)},
	} {
		cat.AddApp(&catalog.App{
			CatalogID: p.id,
			Port:      p.port,
			Provides: catalog.Provides{"mcp": catalog.ContractProvides{
				Secrets: []string{"httpToken"},
				Values:  map[string]string{"path": "/mcp"},
			}},
		})
	}
	appStore := NewFakeAppStore()
	appStore.AddApp(&store.InstalledApp{CatalogID: "immich-mcp", DisplayName: "Immich MCP", Status: "running"})
	appStore.AddApp(&store.InstalledApp{CatalogID: "photo-mcp", DisplayName: "Photo MCP", Status: "running"})
	mod := &chatModule{
		apps: appStore, catalog: cat, secrets: secrets,
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	tools, meta := mod.mcpTools(context.Background())
	require.Len(t, tools, 2)
	assert.Contains(t, meta, "immich-mcp__get_photo")
	assert.Contains(t, meta, "photo-mcp__list_albums")
	assert.Equal(t, "Immich MCP", meta["immich-mcp__get_photo"].Display)
	assert.Equal(t, "Photo MCP", meta["photo-mcp__list_albums"].Display)
}
