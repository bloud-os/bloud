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

// resolveIntegrationRelations fills each app's UsedBy and WorksWith lists from
// the integrations its metadata declares. A relationship is kept only when
// both apps are in the catalog and neither is a system app. The setting source
// never becomes an app id.
func resolveIntegrationRelations(apps map[string]*App) {
	usedBy := make(map[string]map[string]bool, len(apps))
	worksWith := make(map[string]map[string]bool, len(apps))
	for id := range apps {
		usedBy[id] = make(map[string]bool)
		worksWith[id] = make(map[string]bool)
	}

	for id, app := range apps {
		if app.IsSystem {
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
				target, ok := apps[provider.App]
				if !ok || target.IsSystem {
					continue
				}
				worksWith[id][provider.App] = true
				usedBy[provider.App][id] = true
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
