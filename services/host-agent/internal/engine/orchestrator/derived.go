// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"slices"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// desiredDerivedApps returns the catalog IDs Bloud should derive from the
// inference setting and the installed app set. With inference unconfigured the
// set is empty. A runtime app is desired while inference resolves; a tools
// wrapper is desired while inference resolves and one of its targets is
// installed.
func desiredDerivedApps(apps []*catalog.App, installed map[string]bool, inference bool) []string {
	if !inference {
		return nil
	}
	var out []string
	for _, app := range apps {
		if app == nil || !app.IsDerived() {
			continue
		}
		if app.AgentRuntime {
			out = append(out, app.CatalogID)
			continue
		}
		for _, target := range app.AgentToolsFor {
			if installed[target] {
				out = append(out, app.CatalogID)
				break
			}
		}
	}
	slices.Sort(out)
	return out
}

// managedDerivedApps indexes the catalog apps that declare a derived condition.
func managedDerivedApps(catalogApps []*catalog.App) (map[string]*catalog.App, []string) {
	managed := make(map[string]*catalog.App)
	var ids []string
	for _, app := range catalogApps {
		if app == nil || !app.IsDerived() {
			continue
		}
		managed[app.CatalogID] = app
		ids = append(ids, app.CatalogID)
	}
	slices.Sort(ids)
	return managed, ids
}

// adoptDerivedApps marks installed managed apps derived, including manuals
// installed before this change.
func (o *Orchestrator) adoptDerivedApps(byID map[string]*store.InstalledApp, ids []string) {
	for _, id := range ids {
		row := byID[id]
		if row == nil || row.Derived {
			continue
		}
		if err := o.appStore.SetDerived(id, true); err != nil {
			o.logger.Warn("derived apps: failed to adopt app", "app", id, "error", err)
			continue
		}
		row.Derived = true
	}
}

// requestMissingDerived submits a derived install intent for each desired app
// that has no installed row.
func (o *Orchestrator) requestMissingDerived(desiredList []string, byID map[string]*store.InstalledApp) {
	for _, id := range desiredList {
		if byID[id] != nil {
			continue
		}
		o.logger.Info("derived apps: requesting install", "app", id)
		o.Submit(NewDerivedInstallAppIntent(id))
	}
}

// requiredByInstalledApp reports whether another installed app requires this
// provider and has no other installed provider for that integration.
func requiredByInstalledApp(candidate string, apps []*catalog.App, byID map[string]*store.InstalledApp) bool {
	for _, app := range apps {
		if app == nil || app.CatalogID == candidate {
			continue
		}
		row := byID[app.CatalogID]
		if row == nil || row.Status == store.AppStatusUninstalling {
			continue
		}
		for _, integration := range app.Integrations {
			if !integration.Required {
				continue
			}
			provides, alternative := false, false
			for _, provider := range catalog.DeclaredProviders(integration) {
				if provider.App == "" {
					continue
				}
				if provider.App == candidate {
					provides = true
					continue
				}
				if byID[provider.App] != nil {
					alternative = true
				}
			}
			if provides && !alternative {
				return true
			}
		}
	}
	return false
}

// requestUndesiredRemovals submits keep-data uninstalls for derived apps the
// condition no longer wants.
func (o *Orchestrator) requestUndesiredRemovals(managedIDs []string, desired map[string]bool, byID map[string]*store.InstalledApp, catalogApps []*catalog.App) {
	for _, id := range managedIDs {
		if desired[id] {
			continue
		}
		row := byID[id]
		if row == nil || !row.Derived || row.Status == store.AppStatusUninstalling {
			continue
		}
		if requiredByInstalledApp(id, catalogApps, byID) {
			o.logger.Info("derived apps: keeping app required by an installed app", "app", id)
			continue
		}
		o.logger.Info("derived apps: requesting keep-data uninstall", "app", id)
		o.Submit(NewUninstallAppIntent(id, false))
	}
}

// reconcileDerivedApps adopts installed derived apps, submits installs for the
// desired but missing ones, and submits keep-data uninstalls for derived apps
// the condition no longer wants. It runs inside the convergence pass, so the
// orchestrator remains the only writer of lifecycle state.
func (o *Orchestrator) reconcileDerivedApps(appMap map[string]*store.InstalledApp) {
	if o.catalog == nil || o.appStore == nil {
		return
	}
	catalogApps, err := o.catalog.GetAll()
	if err != nil {
		o.logger.Warn("derived apps: cannot read the catalog", "error", err)
		return
	}
	installed := make(map[string]bool, len(appMap))
	byID := make(map[string]*store.InstalledApp, len(appMap))
	for _, app := range appMap {
		installed[app.CatalogID] = true
		byID[app.CatalogID] = app
	}

	_, managedIDs := managedDerivedApps(catalogApps)
	o.adoptDerivedApps(byID, managedIDs)

	desiredList := desiredDerivedApps(catalogApps, installed, o.inferenceConfigured())
	desired := make(map[string]bool, len(desiredList))
	for _, id := range desiredList {
		desired[id] = true
	}
	o.requestMissingDerived(desiredList, byID)
	o.requestUndesiredRemovals(managedIDs, desired, byID, catalogApps)
}
