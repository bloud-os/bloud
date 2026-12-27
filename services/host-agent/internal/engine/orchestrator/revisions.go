// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"sort"
	"time"

	"github.com/bloud-os/bloud/pkg/bindings"
	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// StaleEdge names one integration edge whose desired inputs differ from the
// hash last applied, with the reason the pass recorded.
type StaleEdge struct {
	Consumer string `json:"consumer"`
	Contract string `json:"contract"`
	Provider string `json:"provider"`
	Reason   string `json:"reason"`
}

type nodeSnapshot struct {
	Bootstrap string
	PublicURL string
}

type nodeBootstrapInput struct {
	SSOEnabled bool
	LDAP       any
	OIDC       any
	Config     map[string]any
	PublicURL  string
}

type edgeHashEntry struct {
	Consumer string
	Contract string
	Provider string
	Desired  string
}

type edgeInputItem struct {
	key   store.EdgeKey
	input edgeHashInput
}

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
// self-provider and a provider missing from the catalog produce no edge.
func (o *Orchestrator) resolvedProviderKey(consumer, contract string, src providerSource) (store.EdgeKey, bool) {
	if src.isSetting() {
		if src.external == nil {
			return store.EdgeKey{}, false
		}
		return store.EdgeKey{Consumer: consumer, Contract: contract, Provider: src.external.ID}, true
	}
	if !src.isExternal() && src.id == consumer {
		return store.EdgeKey{}, false
	}
	if provider, err := o.catalog.Get(src.id); err != nil || provider == nil {
		return store.EdgeKey{}, false
	}
	return store.EdgeKey{Consumer: consumer, Contract: contract, Provider: src.id}, true
}

// refreshRevisions computes the desired hashes for every edge and node and
// records them. It keeps the applied hash until a lifecycle success path
// writes it. The skip stays off, so lifecycle still runs every pass.
func (o *Orchestrator) refreshRevisions(appMap map[string]*store.InstalledApp) {
	if o.revisions == nil || o.catalog == nil {
		return
	}
	o.revisionsMu.Lock()
	defer o.revisionsMu.Unlock()

	external := o.loadExternalRegistry()
	installed := make(map[string]bool, len(appMap))
	for id := range appMap {
		installed[id] = true
	}
	var stale []StaleEdge
	for _, appName := range sortedAppNames(appMap) {
		catalogApp, err := o.catalog.Get(appName)
		if err != nil || catalogApp == nil {
			continue
		}
		stale = append(stale, o.refreshAppRevisions(appName, catalogApp, installed, external)...)
	}
	sort.Slice(stale, func(i, j int) bool {
		if stale[i].Consumer != stale[j].Consumer {
			return stale[i].Consumer < stale[j].Consumer
		}
		if stale[i].Contract != stale[j].Contract {
			return stale[i].Contract < stale[j].Contract
		}
		return stale[i].Provider < stale[j].Provider
	})
	o.staleEdges = stale
}

func sortedAppNames(appMap map[string]*store.InstalledApp) []string {
	names := make([]string, 0, len(appMap))
	for name := range appMap {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (o *Orchestrator) refreshAppRevisions(
	appName string,
	catalogApp *catalog.App,
	installed map[string]bool,
	external externalRegistry,
) []StaleEdge {
	return o.refreshAppRevisionsWithState(appName, catalogApp, o.buildAppState(appName), installed, external)
}

// refreshAppRevisionsWithState computes and stores the desired hashes for one
// app from the given AppState. The caller holds revisionsMu.
func (o *Orchestrator) refreshAppRevisionsWithState(
	appName string,
	catalogApp *catalog.App,
	state *configurator.AppState,
	installed map[string]bool,
	external externalRegistry,
) []StaleEdge {
	if o.edgeSnapshots == nil {
		o.edgeSnapshots = make(map[store.EdgeKey]edgeSnapshot)
	}
	if o.nodeSnapshots == nil {
		o.nodeSnapshots = make(map[string]nodeSnapshot)
	}
	existing, err := o.revisions.GetByConsumer(appName)
	if err != nil {
		o.logger.Warn("failed to read integration revision rows", "consumer", appName, "error", err)
		return nil
	}
	existingByKey := make(map[store.EdgeKey]*store.IntegrationRevision, len(existing))
	for _, row := range existing {
		existingByKey[store.EdgeKey{Consumer: row.Consumer, Contract: row.Contract, Provider: row.Provider}] = row
	}

	var stale []StaleEdge
	var entries []edgeHashEntry
	for _, item := range o.edgeInputsForApp(appName, catalogApp, state.Integrations, installed, external) {
		desired := desiredEdgeHash(item.input)
		row := o.upsertEdgeRevision(item.key, desired, item.input, existingByKey[item.key])
		entries = append(entries, edgeHashEntry{
			Consumer: item.key.Consumer,
			Contract: item.key.Contract,
			Provider: item.key.Provider,
			Desired:  desired,
		})
		if row.Desired != row.Applied {
			stale = append(stale, StaleEdge{
				Consumer: row.Consumer,
				Contract: row.Contract,
				Provider: row.Provider,
				Reason:   row.Reason,
			})
		}
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Contract != entries[j].Contract {
			return entries[i].Contract < entries[j].Contract
		}
		return entries[i].Provider < entries[j].Provider
	})
	o.refreshNodeRevisions(appName, catalogApp, state, entries)
	return stale
}

func (o *Orchestrator) edgeInputsForApp(
	appName string,
	catalogApp *catalog.App,
	integrations bindings.Integrations,
	installed map[string]bool,
	external externalRegistry,
) []edgeInputItem {
	contracts := make([]string, 0, len(catalogApp.Integrations))
	for contract := range catalogApp.Integrations {
		contracts = append(contracts, contract)
	}
	sort.Strings(contracts)

	var out []edgeInputItem
	for _, contract := range contracts {
		integration := catalogApp.Integrations[contract]
		if contract == "inference" {
			for _, binding := range integrations.Inference {
				key := store.EdgeKey{Consumer: appName, Contract: contract, Provider: binding.App}
				out = append(out, edgeInputItem{key: key, input: edgeHashInput{
					Contract: contract,
					Requires: sortedStrings(integration.Requires),
					Ref:      binding.ProviderRef,
					Payload:  binding,
				}})
			}
			continue
		}
		for _, src := range resolveProviders(contract, integration, external) {
			key, ok := o.resolvedProviderKey(appName, contract, src)
			if !ok {
				continue
			}
			ref, payload := o.bindingForEdge(integrations, contract, key.Provider)
			if payload == nil {
				ref = o.fallbackProviderRef(src, installed)
			}
			out = append(out, edgeInputItem{key: key, input: edgeHashInput{
				Contract: contract,
				Requires: sortedStrings(integration.Requires),
				Ref:      ref,
				Payload:  payload,
			}})
		}
	}
	return out
}

func (o *Orchestrator) fallbackProviderRef(src providerSource, installed map[string]bool) bindings.ProviderRef {
	if src.isSetting() {
		return settingRecordProviderRef(src.external)
	}
	provider, err := o.catalog.Get(src.id)
	if err != nil || provider == nil {
		return bindings.ProviderRef{}
	}
	return o.refFor(src, provider, installed[src.id])
}

func sortedStrings(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}

func (o *Orchestrator) upsertEdgeRevision(
	key store.EdgeKey,
	desired string,
	input edgeHashInput,
	row *store.IntegrationRevision,
) *store.IntegrationRevision {
	snap := snapshotEdge(input)
	prev, hasPrev := o.edgeSnapshots[key]
	if row == nil {
		row = &store.IntegrationRevision{Consumer: key.Consumer, Contract: key.Contract, Provider: key.Provider}
	}
	if row.Desired != desired {
		row.Desired = desired
		if row.Applied == desired {
			row.Reason = ""
		} else {
			row.Reason = staleEdgeReason(prev, snap, hasPrev)
		}
	}
	if row.Applied == desired {
		row.Reason = ""
	}
	o.edgeSnapshots[key] = snap
	if err := o.revisions.Upsert(row); err != nil {
		o.logger.Warn("failed to store integration revision", "consumer", key.Consumer,
			"contract", key.Contract, "provider", key.Provider, "error", err)
	}
	return row
}

func (o *Orchestrator) refreshNodeRevisions(
	appName string,
	catalogApp *catalog.App,
	state *configurator.AppState,
	entries []edgeHashEntry,
) {
	publicURL := ""
	if state.PrimaryBaseURL != nil {
		publicURL = state.PrimaryBaseURL()
	}
	bootstrap := canonicalHash(nodeBootstrapInput{
		SSOEnabled: state.SSOEnabled,
		LDAP:       state.LDAP,
		OIDC:       state.OIDC,
		Config:     state.Config,
		PublicURL:  publicURL,
	})
	desired := nodeConfigHash(bootstrap, entries)
	snap := nodeSnapshot{Bootstrap: bootstrap, PublicURL: publicURL}
	for _, nodeID := range nodeIDsForApp(appName, catalogApp) {
		row, err := o.revisions.GetNode(nodeID)
		if err != nil {
			o.logger.Warn("failed to read node config revision", "node", nodeID, "error", err)
			continue
		}
		prev, hasPrev := o.nodeSnapshots[nodeID]
		if row == nil {
			row = &store.NodeConfigRevision{Node: nodeID}
		}
		if row.Desired != desired {
			row.Desired = desired
			if row.Applied == desired {
				row.Reason = ""
			} else {
				row.Reason = nodeStaleReason(prev, snap, hasPrev)
			}
		}
		if row.Applied == desired {
			row.Reason = ""
		}
		o.nodeSnapshots[nodeID] = snap
		if err := o.revisions.UpsertNode(row); err != nil {
			o.logger.Warn("failed to store node config revision", "node", nodeID, "error", err)
		}
	}
}

func nodeStaleReason(prev, cur nodeSnapshot, hasPrev bool) string {
	if hasPrev && prev.PublicURL != cur.PublicURL {
		return "public URL changed"
	}
	return "catalog metadata changed"
}

func nodeIDsForApp(appName string, catalogApp *catalog.App) []string {
	if catalogApp != nil && len(catalogApp.Containers) > 0 {
		ids := make([]string, 0, len(catalogApp.Containers))
		for _, def := range catalogApp.Containers {
			ids = append(ids, def.Name)
		}
		return ids
	}
	return []string{appName}
}

// refreshOwnerRevisionsLocked recomputes the owning app's desired edge and
// node hashes from the state the configurator received. Provider PostStart
// may publish credentials earlier in the same pass, so the pass-start hash
// can describe inputs older than the ones that actually landed. The caller
// holds revisionsMu.
func (o *Orchestrator) refreshOwnerRevisionsLocked(owner string, state *configurator.AppState) {
	if o.catalog == nil {
		return
	}
	catalogApp, err := o.catalog.Get(owner)
	if err != nil || catalogApp == nil {
		return
	}
	if state == nil {
		state = o.buildAppState(owner)
	}
	installed := map[string]bool{}
	if o.appStore != nil {
		apps, err := o.appStore.GetAll()
		if err != nil {
			o.logger.Warn("failed to read installed apps for revision refresh", "consumer", owner, "error", err)
		} else {
			for _, app := range apps {
				installed[app.CatalogID] = true
			}
		}
	}
	o.refreshAppRevisionsWithState(owner, catalogApp, state, installed, o.loadExternalRegistry())
}

// recordConfigApplied marks the node revision applied and, when applyEdges is
// true, records that this node completed its config phases in the pass. The
// pass applies the owner's shared edge rows only after every configuration-
// bearing node of the owner succeeds, so one node cannot clear another node's
// failed edge. A multi-container app's non-configurator node must not apply
// the shared edge rows: the configurator node has not run its phases yet.
func (o *Orchestrator) recordConfigApplied(nodeID string, applyEdges bool, state *configurator.AppState, cfg configurator.NodeLifecycle) {
	if o.revisions == nil {
		return
	}
	contracts := o.readBackContracts(nodeID, cfg, state)
	o.revisionsMu.Lock()
	defer o.revisionsMu.Unlock()
	owner := o.ownerApp(nodeID)
	o.refreshOwnerRevisionsLocked(owner, state)
	now := time.Now().UTC().Format(time.RFC3339)
	if applyEdges {
		if o.configSuccess == nil {
			o.configSuccess = make(map[string]map[string]bool)
		}
		if o.configSuccess[owner] == nil {
			o.configSuccess[owner] = make(map[string]bool)
		}
		o.configSuccess[owner][nodeID] = true
		if o.configReadBacks == nil {
			o.configReadBacks = make(map[string]map[string]bool)
		}
		if o.configReadBacks[owner] == nil {
			o.configReadBacks[owner] = make(map[string]bool)
		}
		for _, contract := range contracts {
			o.configReadBacks[owner][contract] = true
		}
	}
	rev, err := o.revisions.GetNode(nodeID)
	if err != nil || rev == nil || rev.Desired == "" || revisionAppliedNode(rev) {
		return
	}
	rev.Applied = rev.Desired
	rev.AppliedAt = now
	rev.Reason = ""
	if err := o.revisions.UpsertNode(rev); err != nil {
		o.logger.Warn("failed to record applied node revision", "node", nodeID, "error", err)
	}
}

func revisionApplied(row *store.IntegrationRevision) bool {
	return row.Applied == row.Desired && row.Reason == "" && row.AppliedAt != "" &&
		!row.VerifyMismatch && row.LastError == ""
}

func revisionAppliedNode(row *store.NodeConfigRevision) bool {
	return row.Applied == row.Desired && row.Reason == "" && row.AppliedAt != ""
}

func (o *Orchestrator) staleIntegrations() []StaleEdge {
	if o.revisions == nil {
		return nil
	}
	o.revisionsMu.Lock()
	defer o.revisionsMu.Unlock()
	if o.appStore == nil {
		return append([]StaleEdge(nil), o.staleEdges...)
	}
	apps, err := o.appStore.GetAll()
	if err != nil {
		return append([]StaleEdge(nil), o.staleEdges...)
	}
	var out []StaleEdge
	for _, app := range apps {
		rows, err := o.revisions.GetByConsumer(app.CatalogID)
		if err != nil {
			o.logger.Warn("failed to read integration revisions for status", "consumer", app.CatalogID, "error", err)
			continue
		}
		for _, row := range rows {
			if row.Desired != row.Applied {
				out = append(out, StaleEdge{
					Consumer: row.Consumer,
					Contract: row.Contract,
					Provider: row.Provider,
					Reason:   row.Reason,
				})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Consumer != out[j].Consumer {
			return out[i].Consumer < out[j].Consumer
		}
		if out[i].Contract != out[j].Contract {
			return out[i].Contract < out[j].Contract
		}
		return out[i].Provider < out[j].Provider
	})
	return out
}
