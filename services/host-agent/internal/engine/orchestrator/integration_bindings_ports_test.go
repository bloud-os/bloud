// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/pkg/bindings"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	containerruntime "github.com/bloud-os/bloud/services/host-agent/internal/container"
	"github.com/bloud-os/bloud/services/host-agent/internal/hostset"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// extraPortProvider is a provider that serves one contract on a named extra
// port, the shape `agentApi` has: the UI is on `port`, and the contract is on a
// second listener that Traefik routes under its own prefix.
func extraPortProvider(id string, port int, contract string, offer catalog.ContractProvides, extra catalog.ExtraPort) *catalog.App {
	app := providerApp(id, port, contract, offer)
	app.ExtraPorts = []catalog.ExtraPort{extra}
	return app
}

func publicResolver(t *testing.T, raw string) *hostset.Resolver {
	t.Helper()
	public, err := hostset.ParsePublicURL(raw)
	require.NoError(t, err)
	return hostset.Static(hostset.New(public))
}

// The agent endpoint is composed from the instance's routed origin and the
// extra port's prefix. It is deliberately not the provider's container address:
// Hermes shares the host network namespace, so the container-DNS address cannot
// work from a consumer's network position.
func TestBuildIntegrations_AgentAPIIsRoutedOnTheExtraPort(t *testing.T) {
	consumer := consumerApp("hermes-webui", "agentApi", catalog.Integration{Requires: requires("apiKey")}, "hermes")
	hermes := extraPortProvider("hermes", 8787, "agentApi", catalog.ContractProvides{
		Port:    "gateway",
		Secrets: []string{"apiKey"},
		Values:  map[string]string{"modelName": "hermes-4-70b"},
	}, catalog.ExtraPort{Name: "gateway", Port: 9119, PathPrefix: "/v1"})

	appStore := NewFakeAppStore()
	install(t, appStore, "hermes-webui", nil)
	install(t, appStore, "hermes", nil)

	orch, secrets := bindingsOrchestratorWithHosts(t, appStore, publicResolver(t, "https://home.example.com"), consumer, hermes)
	secrets.publish("hermes", "apiKey", "agent-key")

	out := orch.buildIntegrations("hermes-webui", consumer)

	require.Len(t, out.AgentAPIs, 1)
	agent := out.AgentAPIs[0]
	assert.Equal(t, "hermes", agent.App)
	assert.Equal(t, "https://hermes.home.example.com/v1", agent.Endpoint,
		"the routed origin plus the extra port's prefix")
	assert.Equal(t, "agent-key", agent.APIKey.String())
	assert.Equal(t, "hermes-4-70b", agent.ModelName)
}

// A request manager publishes the login its API key is derived from, not the
// key itself: the consumer authenticates as that account and lets the app mint
// the key. Both fields come from the provider's own offer.
func TestBuildIntegrations_RequestManagerCarriesTheLogin(t *testing.T) {
	consumer := consumerApp("request-consumer", "requestManager", catalog.Integration{Requires: requires("password")}, "seerr")
	seerr := providerApp("seerr", 5055, "requestManager", catalog.ContractProvides{
		Secrets: []string{"password"},
		Values:  map[string]string{"username": "request-admin"},
	})

	appStore := NewFakeAppStore()
	install(t, appStore, "request-consumer", nil)
	install(t, appStore, "seerr", nil)

	orch, secrets := bindingsOrchestrator(t, appStore, consumer, seerr)
	secrets.publish("seerr", "password", "seerr-pass")

	out := orch.buildIntegrations("request-consumer", consumer)

	require.Len(t, out.RequestManagers, 1)
	manager := out.RequestManagers[0]
	assert.Equal(t, "seerr", manager.App)
	assert.Equal(t, "request-admin", manager.Username)
	assert.Equal(t, "seerr-pass", manager.Password.String())
}

// routedEndpoint is the one function that answers "where does a consumer dial
// this provider", and every branch of it is a different way a consumer gets an
// address it cannot dial.
func TestRoutedEndpoint(t *testing.T) {
	hermes := extraPortProvider("hermes", 8787, "agentApi",
		catalog.ContractProvides{Port: "gateway"},
		catalog.ExtraPort{Name: "gateway", Port: 9119, PathPrefix: "/v1"},
	)
	orch, _ := bindingsOrchestratorWithHosts(t, NewFakeAppStore(), publicResolver(t, "https://home.example.com"), hermes)

	t.Run("a named extra port appends its prefix to the routed origin", func(t *testing.T) {
		assert.Equal(t, "https://hermes.home.example.com/v1",
			orch.routedEndpoint(appSource("hermes"), catalog.ContractProvides{Port: "gateway"}))
	})

	t.Run("no port uses the routed origin alone", func(t *testing.T) {
		assert.Equal(t, "https://hermes.home.example.com",
			orch.routedEndpoint(appSource("hermes"), catalog.ContractProvides{}))
	})

	t.Run("a port the provider does not declare yields nothing", func(t *testing.T) {
		assert.Empty(t, orch.routedEndpoint(appSource("hermes"), catalog.ContractProvides{Port: "missing"}),
			"a fallback to the UI port would hand the consumer an address that speaks another protocol")
	})

	t.Run("a provider outside the catalog yields nothing", func(t *testing.T) {
		assert.Empty(t, orch.routedEndpoint(appSource("gone"), catalog.ContractProvides{}))
	})

	t.Run("a remote install composes the prefix onto the operator endpoint", func(t *testing.T) {
		remote := providerSource{
			kind:     bindings.ProviderKindExternalApp,
			id:       "hermes",
			external: &store.ExternalApp{ID: "remote-hermes", URL: "https://agent.example.net"},
		}
		assert.Equal(t, "https://agent.example.net/v1",
			orch.routedEndpoint(remote, catalog.ContractProvides{Port: "gateway"}))
	})
}

// A consumer whose contract sits on an extra port needs the provider's routed
// hostname pinned to the gateway, because that name is not a container name and
// has no DNS record under plain http. Under https the name resolves to the real
// terminator, so a pin would send the container somewhere else.
func TestApplyRoutedProviderExtraHosts(t *testing.T) {
	consumer := consumerApp("hermes-webui", "agentApi", catalog.Integration{Requires: requires("apiKey")}, "hermes")
	hermes := extraPortProvider("hermes", 8787, "agentApi",
		catalog.ContractProvides{Port: "gateway"},
		catalog.ExtraPort{Name: "gateway", Port: 9119, PathPrefix: "/v1"},
	)

	t.Run("plain http pins the routed hostname", func(t *testing.T) {
		orch, _ := bindingsOrchestratorWithHosts(t, NewFakeAppStore(),
			publicResolver(t, "http://home.example.com:8080"), consumer, hermes)

		spec := &containerruntime.Spec{}
		orch.applyRoutedProviderExtraHosts(spec, "hermes-webui")
		assert.Contains(t, spec.ExtraHosts, "hermes.home.example.com:host-gateway")

		orch.applyRoutedProviderExtraHosts(spec, "hermes-webui")
		assert.Len(t, spec.ExtraHosts, 1, "a second pass must not add the pin again")
	})

	t.Run("https adds no pin", func(t *testing.T) {
		orch, _ := bindingsOrchestratorWithHosts(t, NewFakeAppStore(),
			publicResolver(t, "https://home.example.com"), consumer, hermes)

		spec := &containerruntime.Spec{}
		orch.applyRoutedProviderExtraHosts(spec, "hermes-webui")
		assert.Empty(t, spec.ExtraHosts,
			"the container resolves the real terminator, which is not this box")
	})

	t.Run("a contract on the UI port adds no pin", func(t *testing.T) {
		uiConsumer := consumerApp("prowlarr", "pvr", catalog.Integration{Requires: requires("apiKey")}, "sonarr")
		orch, _ := bindingsOrchestratorWithHosts(t, NewFakeAppStore(),
			publicResolver(t, "http://home.example.com:8080"),
			uiConsumer, providerApp("sonarr", 8989, "pvr", catalog.ContractProvides{Secrets: []string{"apiKey"}}))

		spec := &containerruntime.Spec{}
		orch.applyRoutedProviderExtraHosts(spec, "prowlarr")
		assert.Empty(t, spec.ExtraHosts)
	})

	t.Run("a zero-container provider pins the host gateway", func(t *testing.T) {
		mcpConsumer := consumerApp("hermes", "mcp", catalog.Integration{Requires: requires("httpToken")}, "bloud-mcp")
		bloudMCP := &catalog.App{
			CatalogID: "bloud-mcp",
			Provides: catalog.Provides{
				"mcp": catalog.ContractProvides{
					Secrets: []string{"httpToken"},
					Values:  map[string]string{"path": "/mcp", "serverName": "bloud"},
				},
			},
		}
		orch, _ := bindingsOrchestratorWithHosts(t, NewFakeAppStore(),
			publicResolver(t, "http://home.example.com:8080"),
			mcpConsumer, bloudMCP)

		spec := &containerruntime.Spec{}
		orch.applyRoutedProviderExtraHosts(spec, "hermes")
		assert.Contains(t, spec.ExtraHosts, "host.docker.internal:host-gateway")

		orch.applyRoutedProviderExtraHosts(spec, "hermes")
		assert.Len(t, spec.ExtraHosts, 1, "a second pass must not add the pin again")
	})
}
