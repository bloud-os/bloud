// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/orchestrator"
	mcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// ---- Per-app config tools ----

// managedAppConfigKeys names the property names Bloud owns in an app's
// metadata. A config write to one of these is refused with an error that
// names the key: the property is not a knob the operator turns through this
// tool, it is what the catalog says the app is.
var managedAppConfigKeys = []string{
	"port", "ports", "volumes", "volume",
	"sso", "sso_strategy", "route", "routes",
	"host", "public_url", "image",
	"network", "networks", "command", "entrypoint",
	"environment", "env", "mount", "mounts",
}

// registerMCPAppConfigReadTools registers the two per-app config read tools.
func registerMCPAppConfigReadTools(server *mcp.Server, mod *mcpModule) {
	addMCPTool(server, mod, &mcp.Tool{
		Name: "bloud_get_app_config_schema",
		Description: "Return the declared config schema of an app: the `config:` " +
			"block from its catalog metadata. An app with no config block returns " +
			"an empty schema. Input: {\"app\": \"<id>\"}.",
	}, func(in appStatusInput) string { return in.App }, mod.bloudGetAppConfigSchema)
	addMCPTool(server, mod, &mcp.Tool{
		Name: "bloud_get_app_config",
		Description: "Return the effective config values of an installed app: the " +
			"declared defaults overlaid with the stored operator values. Input: " +
			"{\"app\": \"<id>\"}.",
	}, func(in appStatusInput) string { return in.App }, mod.bloudGetAppConfig)
}

// registerMCPAppConfigWriteTools registers the per-app config write tool,
// behind the mcp_write_enabled gate.
func registerMCPAppConfigWriteTools(server *mcp.Server, mod *mcpModule) {
	addMCPTool(server, mod, &mcp.Tool{
		Name: "bloud_set_app_config",
		Description: "Set one declared config value of an installed app. Requires " +
			"MCP writes enabled. The key must be declared by the app; Bloud-managed " +
			"properties are refused. Input: {\"app\": \"<id>\", \"key\": \"<key>\", " +
			"\"value\": <bool|string|int>}.",
	}, func(in setAppConfigInput) string { return in.App }, mod.bloudSetAppConfig)
}

// appConfigSchemaDoc is the bloud_get_app_config_schema result: the app and
// its declared config block.
type appConfigSchemaDoc struct {
	App    string                         `json:"app"`
	Schema map[string]catalog.ConfigField `json:"schema"`
}

// bloudGetAppConfigSchema reports the catalog's declared config block for one
// app. An unknown catalog app is a tool error, and an app that declares no
// config answers with an empty schema rather than an error: "no knobs" is an
// answer about the app, not a failure to read it.
func (m *mcpModule) bloudGetAppConfigSchema(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in appStatusInput,
) (*mcp.CallToolResult, appConfigSchemaDoc, error) {
	if strings.TrimSpace(in.App) == "" {
		return nil, appConfigSchemaDoc{}, errors.New("app is required")
	}
	app, err := m.catalog.Get(in.App)
	if err != nil || app == nil {
		return nil, appConfigSchemaDoc{}, fmt.Errorf("%w: %s", errAppNotFound, in.App)
	}
	schema := app.Config
	if schema == nil {
		schema = map[string]catalog.ConfigField{}
	}
	return nil, appConfigSchemaDoc{App: in.App, Schema: schema}, nil
}

// appConfigValuesDoc is the bloud_get_app_config and bloud_set_app_config
// result: the app and its effective config values.
type appConfigValuesDoc struct {
	App    string         `json:"app"`
	Values map[string]any `json:"values"`
}

// installedCatalogApp resolves an installed app and its catalog entry with
// the refusal errors every app tool reports.
func (m *mcpModule) installedCatalogApp(appID string) (*catalog.App, error) {
	installed, err := m.apps.IsInstalled(appID)
	if err != nil {
		return nil, err
	}
	if !installed {
		return nil, fmt.Errorf("app %q is not installed", appID)
	}
	app, err := m.catalog.Get(appID)
	if err != nil || app == nil {
		return nil, fmt.Errorf("%w: %s", errAppNotFound, appID)
	}
	return app, nil
}

// bloudGetAppConfig reports the effective config values through the same rule
// the orchestrator applies: declared defaults overlaid with the stored
// operator values. An unknown or uninstalled app is a tool error: there are no
// effective values for an app that is not on the instance.
func (m *mcpModule) bloudGetAppConfig(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in appStatusInput,
) (*mcp.CallToolResult, appConfigValuesDoc, error) {
	if strings.TrimSpace(in.App) == "" {
		return nil, appConfigValuesDoc{}, errors.New("app is required")
	}
	app, err := m.installedCatalogApp(in.App)
	if err != nil {
		return nil, appConfigValuesDoc{}, err
	}
	stored, err := m.apps.GetAppConfig(in.App)
	if err != nil {
		return nil, appConfigValuesDoc{}, err
	}
	return nil, appConfigValuesDoc{App: in.App, Values: orchestrator.BuildAppConfig(app, stored)}, nil
}

// setAppConfigInput is the bloud_set_app_config argument: the app, the declared
// key, and the value. The value arrives as JSON, so an int key carries a
// float64 until mcpConfigValue normalizes it.
type setAppConfigInput struct {
	App   string `json:"app"`
	Key   string `json:"key"`
	Value any    `json:"value"`
}

// bloudSetAppConfig stores one declared config value and submits a reconcile
// intent: the write goes through AppStore.SetAppConfig and the orchestrator is
// the only writer of what the value changes (invariant 1). The activity event
// carries the tool name and the app target only, never the value.
func (m *mcpModule) bloudSetAppConfig(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in setAppConfigInput,
) (*mcp.CallToolResult, appConfigValuesDoc, error) {
	if err := m.requireWrite(ctx); err != nil {
		return nil, appConfigValuesDoc{}, err
	}
	if strings.TrimSpace(in.App) == "" {
		return nil, appConfigValuesDoc{}, errors.New("app is required")
	}
	if strings.TrimSpace(in.Key) == "" {
		return nil, appConfigValuesDoc{}, errors.New("key is required")
	}
	app, err := m.installedCatalogApp(in.App)
	if err != nil {
		return nil, appConfigValuesDoc{}, err
	}
	if m.appMod == nil || m.appMod.orch == nil {
		return nil, appConfigValuesDoc{}, errors.New("orchestrator not available")
	}
	field, declared := app.Config[in.Key]
	if !declared {
		return nil, appConfigValuesDoc{}, m.appConfigKeyError(in.App, app, in.Key)
	}
	value, err := mcpConfigValue(in.Key, field, in.Value)
	if err != nil {
		return nil, appConfigValuesDoc{}, err
	}

	stored, err := m.apps.GetAppConfig(in.App)
	if err != nil {
		return nil, appConfigValuesDoc{}, err
	}
	next := make(map[string]any, len(stored)+1)
	for k, v := range stored {
		next[k] = v
	}
	next[in.Key] = value
	if err := m.apps.SetAppConfig(in.App, next); err != nil {
		return nil, appConfigValuesDoc{}, err
	}
	m.appMod.orch.Submit(orchestrator.NewReconcileIntent())
	return nil, appConfigValuesDoc{App: in.App, Values: orchestrator.BuildAppConfig(app, next)}, nil
}

// appConfigKeyError answers a key the app does not declare. A Bloud-managed
// property name gets an error that names the key and says where Bloud manages
// it; any other unknown key gets the declared keys so the caller can pick one.
func (m *mcpModule) appConfigKeyError(appID string, app *catalog.App, key string) error {
	if slices.Contains(managedAppConfigKeys, key) {
		return fmt.Errorf("key %q is a Bloud-managed property: Bloud manages it in the app's catalog metadata", key)
	}
	if len(app.Config) == 0 {
		return fmt.Errorf("app %q declares no config; key %q is unknown", appID, key)
	}
	keys := make([]string, 0, len(app.Config))
	for k := range app.Config {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return fmt.Errorf("key %q is not declared; app %q declares: %s", key, appID, strings.Join(keys, ", "))
}

// mcpConfigValue validates one tool argument against the declared field type
// and returns the value in the form the field carries. An int field accepts a
// JSON number only when it is whole: a fractional value never matches the int
// type, the same rule the stored-value rule follows.
func mcpConfigValue(key string, field catalog.ConfigField, value any) (any, error) {
	switch field.Type {
	case "bool":
		b, ok := value.(bool)
		if !ok {
			return nil, fmt.Errorf("value for key %q must be a bool", key)
		}
		return b, nil
	case "string":
		s, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("value for key %q must be a string", key)
		}
		if len(field.Enum) > 0 && !slices.Contains(field.Enum, s) {
			return nil, fmt.Errorf("value %q for key %q is not one of: %s",
				s, key, strings.Join(field.Enum, ", "))
		}
		return s, nil
	case "int":
		switch n := value.(type) {
		case int:
			return n, nil
		case int64:
			return int(n), nil
		case float64:
			if n == math.Trunc(n) {
				return int(n), nil
			}
			return nil, fmt.Errorf("value for key %q must be an int", key)
		}
		return nil, fmt.Errorf("value for key %q must be an int", key)
	default:
		return nil, fmt.Errorf("key %q declares an unknown type %q", key, field.Type)
	}
}
