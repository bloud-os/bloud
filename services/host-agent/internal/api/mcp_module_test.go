// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/endpoints"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/go-chi/chi/v5"
	mcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testBearer = "test-bearer-DO-NOT-LEAK"

// newMCPTestServer wires the /mcp endpoint over fakes: the bearer stored in
// the secret store, the catalog and installed set the wiring tool reads.
func newMCPTestServer(t *testing.T, installed []string, apps []*catalog.App) *httptest.Server {
	t.Helper()
	return newMCPTestServerWithToken(t, testBearer, installed, apps)
}

// newMCPTestServerWithToken wires the endpoint with a chosen published
// bearer: the empty string is the "endpoint disabled" case the listener has to
// fail closed on.
func newMCPTestServerWithToken(t *testing.T, token string, installed []string, apps []*catalog.App) *httptest.Server {
	t.Helper()

	secrets := newFakeSecrets()
	require.NoError(t, secrets.SetAppSecret("bloud-mcp", "httpToken", token))

	cat := NewFakeCatalogCache()
	for _, a := range apps {
		cat.AddApp(a)
	}
	appStore := NewFakeAppStore()
	for _, id := range installed {
		appStore.AddApp(&store.InstalledApp{CatalogID: id, DisplayName: id, Status: "running"})
	}

	mod := &mcpModule{catalog: cat, apps: appStore, secrets: secrets}
	r := chi.NewRouter()
	NewMCPRouter(mod, r)
	ts := httptest.NewServer(r)
	t.Cleanup(ts.Close)
	return ts
}

func bearerClient(token string) *http.Client {
	return &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
		req.Header.Set("Authorization", "Bearer "+token)
		return http.DefaultTransport.RoundTrip(req)
	})}
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// TestMCPEndpointRejectsMissingAndWrongBearer is the credential rule: no
// bearer, or a wrong one, gets 401 and nothing else.
func TestMCPEndpointRejectsMissingAndWrongBearer(t *testing.T) {
	ts := newMCPTestServer(t, nil, nil)

	for _, token := range []string{"", "wrong"} {
		req, err := http.NewRequest(http.MethodPost, ts.URL+"/mcp", nil)
		require.NoError(t, err)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		_ = resp.Body.Close()
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode, "bearer %q", token)
	}
}

// An empty published bearer disables the endpoint entirely: the listener fails
// closed, the same rule the operator token path follows. No bearer at all, and
// not even the wrong one's 401-with-a-chance: nothing gets through.
func TestMCPEndpointEmptyPublishedBearerFailsClosed(t *testing.T) {
	ts := newMCPTestServerWithToken(t, "", nil, nil)

	for _, token := range []string{"", "wrong", testBearer} {
		req, err := http.NewRequest(http.MethodPost, ts.URL+"/mcp", nil)
		require.NoError(t, err)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		_ = resp.Body.Close()
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode, "bearer %q", token)
	}
}

// The published bearer opens the endpoint: the request reaches the MCP handler
// instead of the 401 gate. The handler answers 400 to an empty body, which is
// what separates "accepted and unanswered" from "never accepted".
func TestMCPEndpointValidBearerIsAccepted(t *testing.T) {
	ts := newMCPTestServer(t, nil, nil)

	req, err := http.NewRequest(http.MethodPost, ts.URL+"/mcp", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+testBearer)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.NotEqual(t, http.StatusUnauthorized, resp.StatusCode,
		"a valid bearer must reach the MCP handler")
}

// TestMCPBloudWiringAnswersOverTheWire drives a real MCP session against the
// endpoint and asserts the wiring tool's answer: an installed provider makes
// the contract satisfied, an unconfigured setting does not.
func TestMCPBloudWiringAnswersOverTheWire(t *testing.T) {
	hermes := &catalog.App{
		CatalogID:   "hermes",
		DisplayName: "Hermes",
		Integrations: map[string]catalog.Integration{
			"mcp":       {Compatible: []catalog.CompatibleApp{{App: "dav-mcp"}}},
			"inference": {Compatible: []catalog.CompatibleApp{{Source: catalog.SettingProviderSource}}},
		},
	}
	uninstalled := &catalog.App{
		CatalogID:   "radarr",
		DisplayName: "Radarr",
		Integrations: map[string]catalog.Integration{
			"pvr": {Compatible: []catalog.CompatibleApp{{App: "sonarr"}}},
		},
	}
	ts := newMCPTestServer(t, []string{"hermes", "dav-mcp"}, []*catalog.App{hermes, uninstalled})

	client := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:   ts.URL + "/mcp",
		HTTPClient: bearerClient(testBearer),
	}, nil)
	require.NoError(t, err)
	defer func() { _ = session.Close() }()

	tools, err := session.ListTools(context.Background(), nil)
	require.NoError(t, err)
	// The endpoint serves the wiring tool plus the control-plane read tools;
	// this test drives the wiring tool, so it only needs its own name here.
	// mcp_controlplane_read_test.go pins the full list.
	names := make([]string, 0, len(tools.Tools))
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
	}
	assert.Contains(t, names, "bloud_wiring")

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "bloud_wiring"})
	require.NoError(t, err)
	require.False(t, result.IsError)

	var doc wiringDoc
	raw, err := json.Marshal(result.StructuredContent)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &doc))

	// Only installed apps with declared integrations appear; radarr is not
	// installed and hermes is the only consumer in the set.
	require.Len(t, doc.Apps, 1)
	assert.Equal(t, "hermes", doc.Apps[0].Name)

	byContract := map[string]wiringContract{}
	for _, c := range doc.Apps[0].Contracts {
		byContract[c.Contract] = c
	}
	mcpContract, ok := byContract["mcp"]
	require.True(t, ok)
	assert.True(t, mcpContract.Satisfied, "dav-mcp is installed, so the mcp contract is satisfied")

	inferenceContract, ok := byContract["inference"]
	require.True(t, ok)
	assert.False(t, inferenceContract.Satisfied, "the setting provider is unconfigured, so inference is not satisfied")
	require.Len(t, inferenceContract.Providers, 1)
	assert.Equal(t, catalog.SettingProviderSource, inferenceContract.Providers[0].Source)
}

// The wiring tool uses the same configured-inference answer as the binding and
// the derived pass: a selection with no model source is unconfigured.
func TestMCPBloudWiringReportsConfiguredInference(t *testing.T) {
	hermes := &catalog.App{
		CatalogID:   "hermes",
		DisplayName: "Hermes",
		Integrations: map[string]catalog.Integration{
			"inference": {Compatible: []catalog.CompatibleApp{{Source: catalog.SettingProviderSource}}},
		},
	}
	_, ai := aiPoolWith(t, endpoints.Endpoint{ID: "u1", Name: "Main", BaseURL: "https://api.example.com/v1"})
	require.NoError(t, ai.SetSelection(endpoints.ContractInference, endpoints.Selection{EndpointID: "u1"}))

	secrets := newFakeSecrets()
	require.NoError(t, secrets.SetAppSecret("bloud-mcp", "httpToken", testBearer))
	cat := NewFakeCatalogCache()
	cat.AddApp(hermes)
	appStore := NewFakeAppStore()
	appStore.AddApp(&store.InstalledApp{CatalogID: "hermes", DisplayName: "Hermes", Status: "running"})

	mod := &mcpModule{catalog: cat, apps: appStore, ai: ai, secrets: secrets}
	r := chi.NewRouter()
	NewMCPRouter(mod, r)
	ts := httptest.NewServer(r)
	t.Cleanup(ts.Close)

	client := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:   ts.URL + "/mcp",
		HTTPClient: bearerClient(testBearer),
	}, nil)
	require.NoError(t, err)
	defer func() { _ = session.Close() }()

	call := func() bool {
		result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "bloud_wiring"})
		require.NoError(t, err)
		require.False(t, result.IsError)
		var doc wiringDoc
		raw, err := json.Marshal(result.StructuredContent)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(raw, &doc))
		require.Len(t, doc.Apps, 1)
		for _, c := range doc.Apps[0].Contracts {
			if c.Contract == "inference" {
				return c.Satisfied
			}
		}
		t.Fatal("inference contract missing from wiring")
		return false
	}

	assert.False(t, call(), "a selection with no model source is not configured")
	require.NoError(t, ai.SetSelection(endpoints.ContractInference,
		endpoints.Selection{EndpointID: "u1", Model: "model"}))
	assert.True(t, call())
}
