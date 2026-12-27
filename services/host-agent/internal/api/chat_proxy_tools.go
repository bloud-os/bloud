// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/bloud-os/bloud/pkg/mcp"
)

const bloudMCPServerName = "bloud"

type hermesToolIdentity struct {
	Name    string
	Tool    string
	App     string
	Display string
	Icon    string
	Tier    string
	Title   string
	Effect  string
	Command string
	Preview string
}

// splitHermesToolName splits Hermes' MCP tool namespace: mcp__<server>__<tool>.
func splitHermesToolName(name string) (server, tool string, ok bool) {
	if !strings.HasPrefix(name, "mcp__") {
		return "", "", false
	}
	rest := strings.TrimPrefix(name, "mcp__")
	server, tool, found := strings.Cut(rest, "__")
	if !found || server == "" || tool == "" {
		return "", "", false
	}
	return server, tool, true
}

func jsonString(m map[string]any, key string) string {
	value, ok := m[key]
	if !ok || value == nil {
		return ""
	}
	switch v := value.(type) {
	case string:
		return v
	case float64:
		return fmt.Sprintf("%v", v)
	default:
		return fmt.Sprint(v)
	}
}

func jsonBool(m map[string]any, key string) bool {
	value, ok := m[key]
	if !ok {
		return false
	}
	switch v := value.(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(strings.TrimSpace(v), "true")
	default:
		return false
	}
}

func stringValue(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	return strings.TrimSpace(jsonString(m, key))
}

func parseArguments(raw any) map[string]any {
	switch v := raw.(type) {
	case map[string]any:
		return v
	case string:
		var out map[string]any
		if json.Unmarshal([]byte(v), &out) == nil {
			return out
		}
	case json.RawMessage:
		var out map[string]any
		if json.Unmarshal(v, &out) == nil {
			return out
		}
	}
	return nil
}

func eventArguments(ev map[string]any) map[string]any {
	for _, key := range []string{"arguments", "args", "input", "tool_input"} {
		if args := parseArguments(ev[key]); args != nil {
			return args
		}
	}
	return nil
}

func (p *chatProxy) catalogProvider(server string) (string, string, bool) {
	if p.mod.catalog == nil {
		return "", "", false
	}
	if apps, err := p.mod.catalog.GetAll(); err == nil {
		for _, app := range apps {
			if app == nil {
				continue
			}
			offer, has := app.Provides["mcp"]
			if !has {
				continue
			}
			name := offer.Values["serverName"]
			if name == "" {
				name = app.CatalogID
			}
			if name == server {
				return app.CatalogID, app.DisplayName, true
			}
		}
	}
	if app, err := p.mod.catalog.Get(server); err == nil && app != nil {
		return app.CatalogID, app.DisplayName, true
	}
	return "", "", false
}

func (p *chatProxy) providerForServer(server string) (appID, display string, ok bool) {
	if appID, display, ok := p.catalogProvider(server); ok {
		return appID, display, true
	}
	if server == bloudMCPServerName {
		return "bloud-mcp", "Bloud", true
	}
	return "", "", false
}

func (p *chatProxy) appDisplayName(appID string) string {
	if appID == "" {
		return ""
	}
	if p.mod.apps != nil {
		if app, err := p.mod.apps.GetByCatalogID(appID); err == nil && app != nil && app.DisplayName != "" {
			return app.DisplayName
		}
	}
	if p.mod.catalog != nil {
		if app, err := p.mod.catalog.Get(appID); err == nil && app != nil && app.DisplayName != "" {
			return app.DisplayName
		}
	}
	return appID
}

func (p *chatProxy) resolveAppArg(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if display := p.appDisplayName(value); display != "" && display != value {
		return display
	}
	return value
}

func (p *chatProxy) enrichTool(name string, args map[string]any) hermesToolIdentity {
	id := hermesToolIdentity{Name: name, Tool: name}
	server, bare, isMCP := splitHermesToolName(name)
	if !isMCP {
		return id
	}
	id.Tool = bare
	if appID, display, ok := p.providerForServer(server); ok {
		id.App = appID
		id.Display = display
		if display == "" {
			id.Display = p.appDisplayName(appID)
		}
		if appID != "" {
			id.Icon = "/api/apps/" + appID + "/icon"
		}
	}
	if server != bloudMCPServerName {
		if id.Display != "" {
			id.Title = id.Display + " wants to run " + humanizeToolName(bare)
		}
		return id
	}
	spec, ok := mcp.ToolSpecFor(bare)
	if !ok {
		return id
	}
	id.Tier = string(spec.Tier)
	id.Effect = p.renderEffect(spec, args)
	id.Title = p.renderApprovalTitle(bare, args, spec)
	if bare == "bloud_app_exec" {
		id.Command = stringValue(args, "command")
	}
	return id
}

func humanizeToolName(name string) string {
	return strings.ReplaceAll(strings.TrimSpace(name), "_", " ")
}

var approvalTitleTemplates = map[string]string{
	"bloud_uninstall_app":    "Uninstall {{app}}",
	"bloud_install_app":      "Install {{app}}",
	"bloud_rename_app":       "Rename {{app}} to {{displayName}}",
	"bloud_refresh_catalog":  "Reload the app catalog",
	"bloud_set_app_config":   "Change {{key}} on {{app}}",
	"bloud_set_setting":      "Change the {{key}} setting",
	"bloud_create_user":      "Create user {{username}}",
	"bloud_add_external_app": "Add {{name}}",
	"bloud_delete_user":      "Delete user {{username}}",
	"bloud_app_exec":         "Run a command inside {{app}}",
}

func (p *chatProxy) renderApprovalTitle(bare string, args map[string]any, _ mcp.ToolSpec) string {
	template, ok := approvalTitleTemplates[bare]
	if !ok {
		title := strings.ReplaceAll(bare, "_", " ")
		if title == "" {
			return ""
		}
		return strings.ToUpper(title[:1]) + title[1:]
	}
	if bare == "bloud_uninstall_app" && jsonBool(args, "clearData") {
		template = "Uninstall {{app}} and delete its data"
	}
	values := map[string]string{
		"app":         stringValue(args, "app"),
		"displayName": stringValue(args, "displayName"),
		"key":         stringValue(args, "key"),
		"username":    stringValue(args, "username"),
		"name":        stringValue(args, "name"),
	}
	if values["app"] != "" {
		values["app"] = p.resolveAppArg(values["app"])
	}
	out := template
	for key, value := range values {
		if value == "" && strings.Contains(out, "{{"+key+"}}") {
			return ""
		}
		out = strings.ReplaceAll(out, "{{"+key+"}}", value)
	}
	if strings.Contains(out, "{{") {
		return ""
	}
	return out
}

func (p *chatProxy) renderEffect(spec mcp.ToolSpec, args map[string]any) string {
	template := spec.Effect
	if spec.EffectClearData != "" && jsonBool(args, "clearData") {
		template = spec.EffectClearData
	}
	values := map[string]string{
		"app":         stringValue(args, "app"),
		"displayName": stringValue(args, "displayName"),
		"key":         stringValue(args, "key"),
		"username":    stringValue(args, "username"),
		"name":        stringValue(args, "name"),
		"instance":    "this instance",
	}
	if values["app"] != "" {
		values["app"] = p.resolveAppArg(values["app"])
	}
	for key, value := range values {
		if value == "" && strings.Contains(template, "{{"+key+"}}") {
			return ""
		}
	}
	out := template
	for key, value := range values {
		out = strings.ReplaceAll(out, "{{"+key+"}}", value)
	}
	if strings.Contains(out, "{{") {
		return ""
	}
	return out
}

func previewFromArgs(args map[string]any) string {
	if len(args) == 0 {
		return ""
	}
	for _, key := range []string{"query", "text", "command", "path", "name", "username", "prompt", "code", "goal", "app"} {
		if v := stringValue(args, key); v != "" {
			return v
		}
	}
	// Never marshal arbitrary arguments: secret fields such as password and
	// secrets must not reach a preview.
	return ""
}

func truncatePreview(text string, limit int) string {
	if limit <= 0 || len(text) <= limit {
		return text
	}
	if limit <= 3 {
		return strings.Repeat(".", limit)
	}
	return text[:limit-3] + "..."
}
