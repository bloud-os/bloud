// SPDX-License-Identifier: AGPL-3.0-only

package catalog

import "slices"

// excludedRelationContracts are system plumbing between every app and the
// ingress or identity provider, not something the dashboard shows as an
// integration between two apps.
var excludedRelationContracts = map[string]bool{
	"proxy": true,
	"sso":   true,
}

// relationTargets returns the apps shown for a provider. An MCP wrapper is an
// automatic tool, so its consumers link to the apps it serves instead. A
// system app and an MCP wrapper with no served app have no target.
func relationTargets(providerID string, apps map[string]*App) []string {
	app, ok := apps[providerID]
	if !ok || app.IsSystem {
		return nil
	}
	if len(app.AgentToolsFor) == 0 {
		return []string{providerID}
	}
	out := make([]string, 0, len(app.AgentToolsFor))
	for _, served := range app.AgentToolsFor {
		target, ok := apps[served]
		if !ok || target.IsSystem {
			continue
		}
		out = append(out, served)
	}
	return out
}

// resolveIntegrationRelations fills each app's UsedBy and WorksWith lists from
// the integrations its metadata declares. A relationship is kept only when
// both apps are in the catalog and neither is a system app. An MCP wrapper
// never appears: its own wiring is hidden, and a consumer of the wrapper links
// to the apps the wrapper serves. The setting source never becomes an app id.
func resolveIntegrationRelations(apps map[string]*App) {
	usedBy := make(map[string]map[string]bool, len(apps))
	worksWith := make(map[string]map[string]bool, len(apps))
	for id := range apps {
		usedBy[id] = make(map[string]bool)
		worksWith[id] = make(map[string]bool)
	}

	for id, app := range apps {
		if app.IsSystem || len(app.AgentToolsFor) > 0 {
			continue
		}
		for contract, integration := range app.Integrations {
			if excludedRelationContracts[contract] {
				continue
			}
			for _, provider := range DeclaredProviders(integration) {
				if provider.App == "" {
					continue
				}
				for _, target := range relationTargets(provider.App, apps) {
					if target == id {
						continue
					}
					worksWith[id][target] = true
					usedBy[target][id] = true
				}
			}
		}
	}

	for id, app := range apps {
		app.UsedBy = sortedRelationIDs(usedBy[id])
		app.WorksWith = sortedRelationIDs(worksWith[id])
	}
}

func sortedRelationIDs(ids map[string]bool) []string {
	out := make([]string, 0, len(ids))
	for id := range ids {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}
