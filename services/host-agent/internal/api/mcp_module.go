// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"crypto/subtle"
	"errors"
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
// listener. The plan (docs/plans/native-mcp-endpoint.md) puts the endpoint
// beside the API rather than in a container: the tools read the graph, the
// bindings, and the catalog from the process that already holds them. The
// tool set is the wiring picture, the control-plane reads, the lifecycle
// writes behind the mcp_write_enabled gate, and the one-shot exec tool;
// the writes submit intents through the same services the HTTP handlers use.
//
// The endpoint is direct-only on the agent port: the base Traefik config
// excludes /mcp from the public catch-all, and it serves plain http on
// host-agent's own port. The credential is the bearer the bloud-mcp app
// publishes under the `mcp` contract; a missing or wrong bearer gets 401.
type mcpModule struct {
	catalog catalog.CacheInterface
	apps    store.AppStoreInterface
	ai      *endpoints.Reader
	secrets configurator.AppSecretsProvider
	// events is the bus the activity log publishes to. Nil skips publishing;
	// a tool still answers without it.
	events *eventbus.Bus
	// The dashboard modules the control-plane tools read and write through, so
	// every tool calls the same service the HTTP handler uses and no store query
	// is duplicated here.
	appMod      *appsModule
	settingsMod *settingsModule
	systemMod   *systemModule
	externalMod *externalAppsModule
	// settingsStore is the settings KV the write gate reads. Nil fails the
	// write tools closed: the gate cannot be proven open without it.
	settingsStore store.SettingsStoreInterface
	// containers serves the exec tool: the same service the chat log tool
	// and the terminal sessions use. Nil refuses the exec tool.
	containers containersvc.Service
}

const (
	// mcpAppName is the catalog ID of the app that publishes the contract the
	// listener answers with. The bearer lives under its secrets scope.
	mcpAppName = "bloud-mcp"
	// mcpServerName is the server name the contract publishes and the name
	// the handshake reports.
	mcpServerName = "bloud"
)

// newMCPModule wires the endpoint over the stores the wiring tool reads and
// the modules the control-plane tools read through. mods must already hold
// the other modules: the MCP module is built last, from them.
func newMCPModule(deps *routerDeps, cfg ServerConfig, mods *routerModules) *mcpModule {
	return &mcpModule{
		catalog:       deps.catalogCache,
		apps:          deps.appStore,
		ai:            endpoints.New(cfg.Settings, deps.externalApps, deps.secrets),
		secrets:       deps.secrets,
		events:        deps.eventsBus,
		appMod:        mods.apps,
		settingsMod:   mods.settings,
		systemMod:     mods.system,
		externalMod:   mods.external,
		settingsStore: deps.settingsStore,
		containers:    deps.containers,
	}
}

// recordToolCall publishes one activity event per tool call, the same event
// shape the orchestrator uses. The event carries the tool name and the
// target, not the argument values, so the audit trail does not leak secrets.
// A nil bus skips publishing; the tool still answers.
func (m *mcpModule) recordToolCall(tool, target string) {
	if m.events == nil {
		return
	}
	m.events.Publish(eventbus.Event{
		Type: eventbus.TypeActivity,
		Activity: &eventbus.ActivityInfo{
			Time:   time.Now(),
			Event:  "mcp_tool",
			Detail: tool + " " + target,
		},
	})
}

// addMCPTool registers one tool and records its activity event under the
// registered name, so the descriptor and the audit trail stay in step.
func addMCPTool[In, Out any](
	server *mcp.Server,
	mod *mcpModule,
	tool *mcp.Tool,
	target func(In) string,
	handler func(context.Context, *mcp.CallToolRequest, In) (*mcp.CallToolResult, Out, error),
) {
	mcp.AddTool(server, tool, func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		t := ""
		if target != nil {
			t = target(in)
		}
		mod.recordToolCall(tool.Name, t)
		return handler(ctx, req, in)
	})
}

// NewMCPRouter mounts the /mcp endpoint on the router. The streamable-HTTP
// handler serves POST, GET, and DELETE on one path.
func NewMCPRouter(mod *mcpModule, r chi.Router) {
	server := mcp.NewServer(&mcp.Implementation{Name: mcpServerName, Version: "1"}, nil)
	registerMCPTools(server, mod)

	handler := mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return server },
		nil,
	)
	r.Handle("/mcp", mod.withBearer(handler))
}

// registerMCPTools registers the whole tool surface on the server: the
// wiring tool, the control-plane read tools, and the app lifecycle and exec
// write tools.
func registerMCPTools(server *mcp.Server, mod *mcpModule) {
	registerMCPReadTools(server, mod)
	registerMCPWriteTools(server, mod)
}

// registerMCPReadTools registers the tools that only read state.
func registerMCPReadTools(server *mcp.Server, mod *mcpModule) {
	addMCPTool(server, mod, &mcp.Tool{
		Name: "bloud_wiring",
		Description: "Report which declared integration contracts on this instance are " +
			"satisfied and which are not: for every installed app, every contract it " +
			"declares, and whether each declared provider is installed.",
	}, nil, mod.bloudWiring)
	addMCPTool(server, mod, &mcp.Tool{
		Name: "bloud_app_logs",
		Description: "Return the recent log lines of an installed app's container. " +
			"tail is the number of lines to return: default 100, minimum 1, maximum 2000.",
	}, func(in appLogsParams) string { return in.App }, mod.bloudAppLogs)
	addMCPTool(server, mod, &mcp.Tool{
		Name: "bloud_list_apps",
		Description: "List the apps installed on this instance: catalog ID, " +
			"display name, status, port, and last error.",
	}, nil, mod.bloudListApps)
	addMCPTool(server, mod, &mcp.Tool{
		Name: "bloud_app_status",
		Description: "Report one installed app and its container nodes: target " +
			"state, actual state, and error. Input: {\"app\": \"<id>\"}.",
	}, func(in appStatusInput) string { return in.App }, mod.bloudAppStatus)
	addMCPTool(server, mod, &mcp.Tool{
		Name: "bloud_get_settings",
		Description: "Report the instance address and timezone. Never returns " +
			"secrets or other settings rows.",
	}, nil, mod.bloudGetSettings)
	addMCPTool(server, mod, &mcp.Tool{
		Name: "bloud_list_users",
		Description: "List the managed users: username, email, admin flag, " +
			"and active flag.",
	}, nil, mod.bloudListUsers)
	addMCPTool(server, mod, &mcp.Tool{
		Name: "bloud_list_external_apps",
		Description: "List the external apps registered on this instance: " +
			"launchers and providers. Never returns credential values.",
	}, nil, mod.bloudListExternalApps)
	registerMCPAppConfigReadTools(server, mod)
}

// registerMCPWriteTools registers the tools that change state. Every one of
// them sits behind the mcp_write_enabled gate.
func registerMCPWriteTools(server *mcp.Server, mod *mcpModule) {
	addMCPTool(server, mod, &mcp.Tool{
		Name: "bloud_install_app",
		Description: "Install an app by catalog ID. Requires MCP writes to be " +
			"enabled (the mcp_write_enabled setting). Input: {\"app\": \"<id>\"}.",
	}, func(in installAppInput) string { return in.App }, mod.bloudInstallApp)
	addMCPTool(server, mod, &mcp.Tool{
		Name: "bloud_uninstall_app",
		Description: "Uninstall an app by catalog ID. Destructive: requires MCP " +
			"writes enabled and a confirm argument exactly equal to the app. " +
			"Input: {\"app\": \"<id>\", \"confirm\": \"<id>\", \"clearData\": false}.",
	}, func(in uninstallAppInput) string { return in.App }, mod.bloudUninstallApp)
	addMCPTool(server, mod, &mcp.Tool{
		Name: "bloud_rename_app",
		Description: "Rename an app by catalog ID. Requires MCP writes enabled. " +
			"Input: {\"app\": \"<id>\", \"displayName\": \"<new name>\"}.",
	}, func(in renameAppInput) string { return in.App }, mod.bloudRenameApp)
	addMCPTool(server, mod, &mcp.Tool{
		Name: "bloud_refresh_catalog",
		Description: "Reload the app catalog from disk. Requires MCP writes " +
			"enabled. Input: {}.",
	}, nil, mod.bloudRefreshCatalog)
	registerMCPAppConfigWriteTools(server, mod)
	registerMCPControlPlaneWriteMoreTools(server, mod)
	registerMCPExecTools(server, mod)
}

// withBearer gates the endpoint on the published bearer. An empty published
// bearer disables the endpoint entirely: the listener fails closed, the same
// rule the operator token path follows.
func (m *mcpModule) withBearer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		want := m.secrets.GetAppSecret(mcpAppName, "httpToken")
		if want == "" || !bearerMatches(r, want) {
			respondError(w, http.StatusUnauthorized, "not authorized")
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
			if contract == endpoints.ContractInference {
				_, _, ok = m.ai.ResolveInference()
			} else {
				_, _, ok = m.ai.Resolve(contract)
			}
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

// ---- Control-plane read tools ----

// mcpAppInfo is one installed app as bloud_list_apps reports it.
type mcpAppInfo struct {
	CatalogID   string `json:"catalog_id"`
	DisplayName string `json:"display_name"`
	Status      string `json:"status"`
	Port        int    `json:"port"`
	LastError   string `json:"last_error,omitempty"`
}

type mcpAppList struct {
	Apps []mcpAppInfo `json:"apps"`
}

// bloudListApps lists the installed apps through the same service the
// dashboard's installed-apps route uses.
func (m *mcpModule) bloudListApps(
	_ context.Context,
	_ *mcp.CallToolRequest,
	_ struct{},
) (*mcp.CallToolResult, mcpAppList, error) {
	installed, err := m.appMod.GetInstalled()
	if err != nil {
		return nil, mcpAppList{}, err
	}
	out := mcpAppList{Apps: make([]mcpAppInfo, 0, len(installed))}
	for _, app := range installed {
		out.Apps = append(out.Apps, mcpAppInfo{
			CatalogID:   app.CatalogID,
			DisplayName: app.DisplayName,
			Status:      string(app.Status),
			Port:        app.Port,
			LastError:   app.LastError,
		})
	}
	sort.Slice(out.Apps, func(i, j int) bool { return out.Apps[i].CatalogID < out.Apps[j].CatalogID })
	return nil, out, nil
}

// appStatusInput is the bloud_app_status argument: one catalog ID.
type appStatusInput struct {
	App string `json:"app"`
}

type appStatusDoc struct {
	App        graphNode   `json:"app"`
	Containers []graphNode `json:"containers"`
}

// bloudAppStatus reports one installed app and its container nodes through
// the same builder the developer graph uses. An unknown or uninstalled app
// is a tool error, not an empty report.
func (m *mcpModule) bloudAppStatus(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in appStatusInput,
) (*mcp.CallToolResult, appStatusDoc, error) {
	if strings.TrimSpace(in.App) == "" {
		return nil, appStatusDoc{}, errors.New("app is required")
	}
	node, containers, err := m.systemMod.AppStatus(in.App)
	if err != nil {
		return nil, appStatusDoc{}, err
	}
	return nil, appStatusDoc{App: node, Containers: containers}, nil
}

// settingsDoc is the bloud_get_settings result. It carries the two live
// settings an agent needs to place itself on the instance, and nothing else:
// no secrets and no arbitrary settings rows. The write-gate key
// (mcp_write_enabled) is an operator setting the settings API reads and
// writes; it is not part of this read.
type settingsDoc struct {
	PublicURL string `json:"public_url"`
	Timezone  string `json:"timezone"`
}

// bloudGetSettings reports the live address and the instance clock, read
// through the same resolvers the settings handlers use.
func (m *mcpModule) bloudGetSettings(
	_ context.Context,
	_ *mcp.CallToolRequest,
	_ struct{},
) (*mcp.CallToolResult, settingsDoc, error) {
	return nil, settingsDoc{
		PublicURL: m.settingsMod.CurrentAddress(),
		Timezone:  m.settingsMod.CurrentTimezone(),
	}, nil
}

// mcpUserInfo is one managed user as bloud_list_users reports it.
type mcpUserInfo struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	IsAdmin  bool   `json:"is_admin"`
	IsActive bool   `json:"is_active"`
}

type mcpUserList struct {
	Users []mcpUserInfo `json:"users"`
}

// bloudListUsers lists the managed users through the settings module. A
// missing identity provider is a tool error: "no identity provider" and "no
// users" are different answers.
func (m *mcpModule) bloudListUsers(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	_ struct{},
) (*mcp.CallToolResult, mcpUserList, error) {
	users, err := m.settingsMod.ListManagedUsers(ctx)
	if err != nil {
		return nil, mcpUserList{}, err
	}
	out := mcpUserList{Users: make([]mcpUserInfo, 0, len(users))}
	for _, u := range users {
		out.Users = append(out.Users, mcpUserInfo{
			Username: u.Username,
			Email:    u.Email,
			IsAdmin:  u.IsAdmin,
			IsActive: u.IsActive,
		})
	}
	sort.Slice(out.Users, func(i, j int) bool { return out.Users[i].Username < out.Users[j].Username })
	return nil, out, nil
}

// bloudListExternalApps lists the external apps in the same response shape
// the dashboard's external-apps route serves. Credential values are never
// returned: the response names the contracts that have a credential stored,
// never the values.
func (m *mcpModule) bloudListExternalApps(
	_ context.Context,
	_ *mcp.CallToolRequest,
	_ struct{},
) (*mcp.CallToolResult, []externalAppResponse, error) {
	apps, err := m.externalMod.ListExternalApps()
	if err != nil {
		return nil, nil, err
	}
	return nil, apps, nil
}

// ---- Control-plane write tools ----

// requireWrite is the write gate: the mcp_write_enabled settings row must hold
// "true". An absent row, any other value, a read failure, or no settings store
// at all keeps the write tools closed, and the error names the setting and how
// to enable it so the caller can act on it.
func (m *mcpModule) requireWrite(_ context.Context) error {
	if m.settingsStore == nil {
		return fmt.Errorf("MCP writes are disabled: the %s setting cannot be read right now",
			store.SettingMCPWriteEnabled)
	}
	value, err := m.settingsStore.Get(store.SettingMCPWriteEnabled)
	if err != nil {
		return fmt.Errorf("cannot read the %s setting: %w", store.SettingMCPWriteEnabled, err)
	}
	if value != "true" {
		return fmt.Errorf("MCP writes are disabled: set the %s setting to true to enable them",
			store.SettingMCPWriteEnabled)
	}
	return nil
}

// requireConfirmation is the danger-tier gate: the confirm argument must be
// present and equal to the target exactly. The error names the target, never
// the presented value, so a credential-shaped confirm is not echoed back.
func (m *mcpModule) requireConfirmation(confirm, target string) error {
	if confirm == "" || confirm != target {
		return fmt.Errorf("destructive call refused: pass confirm %q to confirm the action on %s",
			target, target)
	}
	return nil
}

// installAppInput is the bloud_install_app argument: one catalog ID.
type installAppInput struct {
	App string `json:"app"`
}

// installAppDoc is the bloud_install_app result: the intent reference and the
// app record the install intent started, status included.
type installAppDoc struct {
	IntentID string                `json:"intent_id"`
	App      *installedAppResponse `json:"app,omitempty"`
}

// bloudInstallApp installs an app through the same service the install
// handler uses: it submits an InstallAppIntent and never mutates lifecycle
// state itself. An unknown app or a setting-requirement blocker is a tool
// error, not a submitted intent.
func (m *mcpModule) bloudInstallApp(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in installAppInput,
) (*mcp.CallToolResult, installAppDoc, error) {
	if err := m.requireWrite(ctx); err != nil {
		return nil, installAppDoc{}, err
	}
	if strings.TrimSpace(in.App) == "" {
		return nil, installAppDoc{}, errors.New("app is required")
	}
	ref, app, err := m.appMod.Install(in.App)
	if err != nil {
		return nil, installAppDoc{}, err
	}
	return nil, installAppDoc{IntentID: ref.ID, App: app}, nil
}

// uninstallAppInput is the bloud_uninstall_app argument: the catalog ID, the
// exact confirmation, and whether the app's data is deleted with it.
// confirm and clearData are optional on the wire: a missing confirm is
// refused by the danger gate with an error that names the target, and
// clearData defaults to false.
type uninstallAppInput struct {
	App       string `json:"app"`
	Confirm   string `json:"confirm,omitempty"`
	ClearData bool   `json:"clearData,omitempty"`
}

// uninstallAppDoc is the bloud_uninstall_app result: the intent reference.
type uninstallAppDoc struct {
	IntentID string `json:"intent_id"`
}

// bloudUninstallApp uninstalls an app through the same service the uninstall
// handler uses. It is the danger tier: the write gate plus a confirm argument
// exactly equal to the app. An app the catalog does not know is a tool error.
func (m *mcpModule) bloudUninstallApp(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in uninstallAppInput,
) (*mcp.CallToolResult, uninstallAppDoc, error) {
	if err := m.requireWrite(ctx); err != nil {
		return nil, uninstallAppDoc{}, err
	}
	if strings.TrimSpace(in.App) == "" {
		return nil, uninstallAppDoc{}, errors.New("app is required")
	}
	if err := m.requireConfirmation(in.Confirm, in.App); err != nil {
		return nil, uninstallAppDoc{}, err
	}
	if _, err := m.catalog.Get(in.App); err != nil {
		return nil, uninstallAppDoc{}, fmt.Errorf("%w: %s", errAppNotFound, in.App)
	}
	ref, err := m.appMod.Uninstall(in.App, in.ClearData)
	if err != nil {
		return nil, uninstallAppDoc{}, err
	}
	return nil, uninstallAppDoc{IntentID: ref.ID}, nil
}

// renameAppInput is the bloud_rename_app argument: the catalog ID and the new
// display name.
type renameAppInput struct {
	App         string `json:"app"`
	DisplayName string `json:"displayName"`
}

// renameAppDoc is the bloud_rename_app result: the intent reference and the
// display name the rename intent carries. The orchestrator is the single
// writer of lifecycle state (invariant 1), so the row reports the new name
// once the pass applies the intent; bloud_list_apps reads it from there.
type renameAppDoc struct {
	IntentID    string `json:"intent_id"`
	DisplayName string `json:"display_name"`
}

// bloudRenameApp renames an app through the same service the rename handler
// uses. An app the catalog does not know is a tool error.
func (m *mcpModule) bloudRenameApp(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in renameAppInput,
) (*mcp.CallToolResult, renameAppDoc, error) {
	if err := m.requireWrite(ctx); err != nil {
		return nil, renameAppDoc{}, err
	}
	if strings.TrimSpace(in.App) == "" {
		return nil, renameAppDoc{}, errors.New("app is required")
	}
	if _, err := m.catalog.Get(in.App); err != nil {
		return nil, renameAppDoc{}, fmt.Errorf("%w: %s", errAppNotFound, in.App)
	}
	ref, err := m.appMod.Rename(in.App, in.DisplayName)
	if err != nil {
		return nil, renameAppDoc{}, err
	}
	return nil, renameAppDoc{IntentID: ref.ID, DisplayName: in.DisplayName}, nil
}

// refreshCatalogDoc is the bloud_refresh_catalog result.
type refreshCatalogDoc struct {
	Status string `json:"status"`
}

// bloudRefreshCatalog reloads the catalog from disk through the same service
// the refresh-catalog handler uses.
func (m *mcpModule) bloudRefreshCatalog(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	_ struct{},
) (*mcp.CallToolResult, refreshCatalogDoc, error) {
	if err := m.requireWrite(ctx); err != nil {
		return nil, refreshCatalogDoc{}, err
	}
	if err := m.appMod.RefreshCatalog(); err != nil {
		return nil, refreshCatalogDoc{}, err
	}
	return nil, refreshCatalogDoc{Status: "catalog refreshed"}, nil
}
