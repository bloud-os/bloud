// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"crypto/subtle"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/containersvc"
	"github.com/bloud-os/bloud/services/host-agent/internal/endpoints"
	"github.com/bloud-os/bloud/services/host-agent/internal/eventbus"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/go-chi/chi/v5"
	mcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// mcpModule serves the Bloud-native MCP endpoint on host-agent's own
// listener. The plan for it (docs/plans/native-mcp-endpoint.md) puts the
// endpoint beside the API rather than in a container: the tools read the
// graph, the bindings, and the catalog from the process that already holds
// them. Phase 1 is read-only; the tool set is the wiring picture.
//
// The endpoint is not on the public Traefik origin, and it is not on the
// operator middleware: the credential is the bearer the bloud-mcp app
// publishes under the `mcp` contract, the same rule every other MCP provider
// follows. A request without the published bearer, or with a wrong one, gets
// 401 and nothing else.
type mcpModule struct {
	catalog catalog.CacheInterface
	apps    store.AppStoreInterface
	ai      *endpoints.Reader
	secrets configurator.AppSecretsProvider
	// containers reads container state and logs for the log tool. Nil when
	// the podman socket is absent; the tool then refuses.
	containers containersvc.Service
	// events carries the activity entry of every tool call.
	events *eventbus.Bus
}

const (
	// mcpAppName is the catalog ID of the app that publishes the contract the
	// listener answers with. The bearer lives under its secrets scope.
	mcpAppName = "bloud-mcp"
	// mcpServerName is the server name the contract publishes and the name
	// the handshake reports.
	mcpServerName = "bloud"
)

// newMCPModule wires the endpoint over the stores the wiring tool reads.
// containers is the container service the log tool reads through; nil when the
// podman socket is absent.
func newMCPModule(deps *routerDeps, cfg ServerConfig, containers containersvc.Service) *mcpModule {
	return &mcpModule{
		catalog:    deps.catalogCache,
		apps:       deps.appStore,
		ai:         endpoints.New(cfg.Settings, deps.externalApps, deps.secrets),
		secrets:    deps.secrets,
		containers: containers,
		events:     deps.eventsBus,
	}
}

// NewMCPRouter mounts the /mcp endpoint on the router. The streamable-HTTP
// handler serves POST, GET, and DELETE on one path.
func NewMCPRouter(mod *mcpModule, r chi.Router) {
	server := mcp.NewServer(&mcp.Implementation{Name: mcpServerName, Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{
		Name: "bloud_wiring",
		Description: "Report which declared integration contracts on this instance are " +
			"satisfied and which are not: for every installed app, every contract it " +
			"declares, and whether each declared provider is installed.",
	}, mod.bloudWiring)
	mcp.AddTool(server, &mcp.Tool{
		Name: "bloud_app_logs",
		Description: "Return the recent log lines of an installed app's container. " +
			"tail is the number of lines to return: default 100, minimum 1, maximum 2000.",
	}, mod.bloudAppLogs)

	handler := mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return server },
		nil,
	)
	r.Handle("/mcp", mod.withBearer(handler))
}

// withBearer gates the endpoint on the published bearer. An empty published
// bearer disables the endpoint entirely: the listener fails closed, the same
// rule the operator token path follows.
func (m *mcpModule) withBearer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		want := m.secrets.GetAppSecret(mcpAppName, "httpToken")
		if want == "" || !bearerMatches(r, want) {
			respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "not authorized"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func bearerMatches(r *http.Request, want string) bool {
	got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// wiringDoc is the bloud_wiring result: one entry per installed app that
// declares integrations.
type wiringDoc struct {
	Apps []wiringApp `json:"apps"`
}

type wiringApp struct {
	Name      string           `json:"name"`
	Contracts []wiringContract `json:"contracts"`
}

type wiringContract struct {
	Contract  string           `json:"contract"`
	Satisfied bool             `json:"satisfied"`
	Providers []wiringProvider `json:"providers"`
}

type wiringProvider struct {
	// App is the catalog ID of a catalog-app provider; empty for a
	// setting-sourced provider.
	App string `json:"app,omitempty"`
	// Source names a non-app provider source, today only "setting".
	Source    string `json:"source,omitempty"`
	Installed bool   `json:"installed"`
}

// bloudWiring answers the question no wrapper can ask: of the contracts each
// installed app declares, which are satisfied by an installed provider and
// which are not. A catalog-app provider is installed when it is in the
// installed set; a setting-sourced provider is satisfied when the operator
// pointed the capability at an endpoint. Nothing is ever probed: the installed
// set is the answer, and a probe cannot separate "not installed" from
// "restarting".
func (m *mcpModule) bloudWiring(
	_ context.Context,
	_ *mcp.CallToolRequest,
	_ struct{},
) (*mcp.CallToolResult, wiringDoc, error) {
	installedIDs, err := m.apps.GetInstalledCatalogIDs()
	if err != nil {
		return nil, wiringDoc{}, err
	}
	installed := make(map[string]bool, len(installedIDs))
	for _, id := range installedIDs {
		installed[id] = true
	}

	apps, err := m.catalog.GetAll()
	if err != nil {
		return nil, wiringDoc{}, err
	}

	var doc wiringDoc
	for _, app := range apps {
		if !installed[app.CatalogID] || len(app.Integrations) == 0 {
			continue
		}
		entry := wiringApp{Name: app.CatalogID}
		for _, contract := range sortedIntegrationNames(app.Integrations) {
			c := wiringContract{Contract: contract}
			for _, p := range catalog.DeclaredProviders(app.Integrations[contract]) {
				c.Providers = append(c.Providers, m.wiringProvider(p, contract, installed))
				if c.Providers[len(c.Providers)-1].Installed {
					c.Satisfied = true
				}
			}
			sort.Slice(c.Providers, func(i, j int) bool {
				return c.Providers[i].App+c.Providers[i].Source < c.Providers[j].App+c.Providers[j].Source
			})
			entry.Contracts = append(entry.Contracts, c)
		}
		sort.Slice(entry.Contracts, func(i, j int) bool {
			return entry.Contracts[i].Contract < entry.Contracts[j].Contract
		})
		doc.Apps = append(doc.Apps, entry)
	}
	sort.Slice(doc.Apps, func(i, j int) bool { return doc.Apps[i].Name < doc.Apps[j].Name })
	return nil, doc, nil
}

// wiringProvider maps one declared provider onto the result: an app provider
// carries its catalog ID and installed state, a setting-sourced provider
// carries the source and whether the operator configured the capability.
func (m *mcpModule) wiringProvider(p catalog.BoundProvider, contract string, installed map[string]bool) wiringProvider {
	if p.Source != "" {
		ok := false
		if m.ai != nil {
			_, _, ok = m.ai.Resolve(contract)
		}
		return wiringProvider{Source: p.Source, Installed: ok}
	}
	return wiringProvider{App: p.App, Installed: installed[p.App]}
}

func sortedIntegrationNames(integrations map[string]catalog.Integration) []string {
	names := make([]string, 0, len(integrations))
	for name := range integrations {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// The tail bounds of bloud_app_logs: the default when the caller names none,
// and the ceiling one call may ask for.
const (
	mcpLogsDefaultTail = 100
	mcpLogsMaxTail     = 2000
)

// appLogsParams is the bloud_app_logs input: the app to read, and the optional
// tail count.
type appLogsParams struct {
	// App is the catalog ID of an installed app.
	App string `json:"app"`
	// Tail is the number of log lines to return. Zero or less means the
	// default; a value above the cap is clamped to it.
	Tail int `json:"tail,omitempty"`
}

// appLogsResult is the bloud_app_logs output: the app, the container the
// logs came from, and the log text itself.
type appLogsResult struct {
	App       string `json:"app"`
	Container string `json:"container"`
	Logs      string `json:"logs"`
}

// bloudAppLogs returns the recent log lines of one installed app's container.
// The container is resolved from the app metadata the same way the orchestrator
// resolves the primary node: one container, its declared name; several, the
// last declared one. The tool never accepts an arbitrary container name, and
// it never holds a podman client: it confirms the container exists through
// the container service and reads the tail through the same service.
func (m *mcpModule) bloudAppLogs(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in appLogsParams,
) (*mcp.CallToolResult, appLogsResult, error) {
	m.logToolActivity("bloud_app_logs", in.App)

	tail := in.Tail
	if tail < 1 {
		tail = mcpLogsDefaultTail
	}
	if tail > mcpLogsMaxTail {
		tail = mcpLogsMaxTail
	}

	if m.containers == nil {
		return nil, appLogsResult{}, fmt.Errorf("container logs are unavailable: no podman socket")
	}

	installed, err := m.apps.IsInstalled(in.App)
	if err != nil {
		return nil, appLogsResult{}, err
	}
	if !installed {
		return nil, appLogsResult{}, fmt.Errorf("app %q is not installed", in.App)
	}

	app, err := m.catalog.Get(in.App)
	if err != nil || app == nil {
		return nil, appLogsResult{}, fmt.Errorf("app %q is not in the catalog", in.App)
	}
	defs := app.ContainerDefs()
	if len(defs) == 0 {
		return nil, appLogsResult{}, fmt.Errorf("app %q declares no containers", in.App)
	}
	container := defs[len(defs)-1].Name

	containers, err := m.containers.ListContainers(ctx)
	if err != nil {
		return nil, appLogsResult{}, err
	}
	exists := false
	for _, c := range containers {
		if c.Name == container {
			exists = true
			break
		}
	}
	if !exists {
		return nil, appLogsResult{}, fmt.Errorf("container %q for app %q does not exist", container, in.App)
	}

	logs, err := m.containers.Logs(ctx, container, tail)
	if err != nil {
		return nil, appLogsResult{}, err
	}
	return nil, appLogsResult{App: in.App, Container: container, Logs: logs}, nil
}

// logToolActivity records one MCP tool call as an activity event. The event
// carries the tool name and the target, never the argument values, so the
// audit trail does not leak the log text or any other payload.
func (m *mcpModule) logToolActivity(tool, target string) {
	if m.events == nil {
		return
	}
	m.events.Publish(eventbus.Event{
		Type: eventbus.TypeActivity,
		Activity: &eventbus.ActivityInfo{
			Time:   time.Now(),
			Event:  tool,
			Detail: target,
		},
	})
}
