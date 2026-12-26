// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import "github.com/bloud-os/bloud/services/host-agent/internal/store"

// reconcileIntegrationRevisions removes revision rows whose consumer is gone
// or whose provider left the resolved set. The pass owns the row set, so it
// runs after populateGraphNodes has the current installed apps.
func (o *Orchestrator) reconcileIntegrationRevisions(appMap map[string]*store.InstalledApp) {
	if o.revisions == nil || o.catalog == nil {
		return
	}
	keep := o.resolvedEdgeKeys(appMap)
	if err := o.revisions.ReconcileDelete(keep); err != nil {
		o.logger.Warn("failed to reconcile integration revision rows", "error", err)
	}
}

// resolvedEdgeKeys lists the current edge set for every installed consumer.
// It follows buildIntegrations: every declared provider of every declared
// contract, whether or not the provider is installed. A self-provider, a
// provider missing from the catalog, and a contract with no resolved provider
// produce no edge. Inference resolves to its single winning provider.
func (o *Orchestrator) resolvedEdgeKeys(appMap map[string]*store.InstalledApp) []store.EdgeKey {
	external := o.loadExternalRegistry()
	installed := make(map[string]bool, len(appMap))
	for id := range appMap {
		installed[id] = true
	}
	seen := make(map[store.EdgeKey]bool)
	var keys []store.EdgeKey
	add := func(key store.EdgeKey) {
		if seen[key] {
			return
		}
		seen[key] = true
		keys = append(keys, key)
	}
	for appName := range appMap {
		catalogApp, err := o.catalog.Get(appName)
		if err != nil || catalogApp == nil {
			continue
		}
		for contract, integration := range catalogApp.Integrations {
			if contract == "inference" {
				if binding, ok := o.resolveInference(integration, installed, appName, external); ok {
					add(store.EdgeKey{Consumer: appName, Contract: contract, Provider: binding.App})
				}
				continue
			}
			for _, src := range resolveProviders(contract, integration, external) {
				if key, ok := o.resolvedProviderKey(appName, contract, src); ok {
					add(key)
				}
			}
		}
	}
	return keys
}

// resolvedProviderKey turns one resolved provider source into its edge key. A
// self-provider and a local provider missing from the catalog produce no edge.
func (o *Orchestrator) resolvedProviderKey(consumer, contract string, src providerSource) (store.EdgeKey, bool) {
	if src.isSetting() {
		if src.external == nil {
			return store.EdgeKey{}, false
		}
		return store.EdgeKey{Consumer: consumer, Contract: contract, Provider: src.external.ID}, true
	}
	if !src.isExternal() {
		if src.id == consumer {
			return store.EdgeKey{}, false
		}
		if provider, err := o.catalog.Get(src.id); err != nil || provider == nil {
			return store.EdgeKey{}, false
		}
	}
	return store.EdgeKey{Consumer: consumer, Contract: contract, Provider: src.id}, true
}
