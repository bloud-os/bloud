// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"context"
	"fmt"
	"os"

	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	containerruntime "github.com/bloud-os/bloud/services/host-agent/internal/container"
	"github.com/bloud-os/bloud/services/host-agent/internal/dirs"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// sharedAppNetwork is the network every routed app joins so Traefik can
// reach it. It outlives every app on it, so uninstall never removes it.
const sharedAppNetwork = "apps-net"

// deprovisionAppSSO removes the identity-provider objects Bloud created for
// an app on install: its application and, for the strategies that own one,
// the OAuth2/proxy provider behind it.
//
// The strategy is read from the store rather than the catalog. The catalog
// entry can be refreshed or gone by the time an uninstall converges (a Bloud
// upgrade between install and uninstall is the normal case), while the stored
// strategy is the record of what was actually provisioned. It is the same
// value reconcileSSOStrategy maintains for the strategy-change path.
//
// An app that never provisioned anything (no strategy recorded, "none", or no
// SSO configured at all) is a no-op, so this is safe on every uninstall.
func (o *Orchestrator) deprovisionAppSSO(ctx context.Context, app *store.InstalledApp) error {
	if o.sso == nil || o.appStore == nil {
		return nil
	}
	stored, err := o.appStore.GetSSOStrategy(app.CatalogID)
	if err != nil {
		return fmt.Errorf("reading stored SSO strategy: %w", err)
	}
	if stored == "" || stored == "none" {
		return nil
	}
	// The provider's name embeds the display name the app was provisioned
	// with, so prefer the catalog's, which is the value ensureSSO passed, and
	// fall back to the store's when the catalog entry is gone. This only feeds
	// the name-based fallback in DeleteAppSSO: the primary lookup there is by
	// application slug, which is why a renamed app cannot strand a provider.
	displayName := app.DisplayName
	if o.catalog != nil {
		if cat, cerr := o.catalog.Get(app.CatalogID); cerr == nil && cat != nil {
			displayName = cat.DisplayName
		}
	}
	if err := o.sso.Deprovision(ctx, app.CatalogID, displayName, stored); err != nil {
		return fmt.Errorf("deprovisioning %s SSO: %w", stored, err)
	}
	o.logger.Info("uninstall: deprovisioned app SSO", "app", app.CatalogID, "strategy", stored)
	return nil
}

// RemoveApp removes one app: configurator teardown, containers, networks,
// graph nodes, and on clearData the secret scope and data directory.
//
// A configurator, container, network, or secret-scope failure is returned,
// so the caller keeps the row in "uninstalling" and retries. Graph-node and
// data-directory failures only warn, so a completed uninstall does not
// become a retry.
func (o *Orchestrator) RemoveApp(ctx context.Context, appName string, clearData bool) error {
	// Guarantee a drive row: the Submit-created uninstall row is
	// continued when present; otherwise the removal is recorded as a
	// fresh drive so a failed removal never goes untracked.
	o.ensureOpDrive(appName, appName)
	if err := o.removeApp(ctx, appName, clearData); err != nil {
		o.recordOpFail(appName, appName, store.OpPhaseTopology, err)
		return err
	}
	o.recordOpComplete(appName, appName)
	return nil
}

func (o *Orchestrator) removeApp(ctx context.Context, appName string, clearData bool) error {
	o.logger.Info("removing app", "app", appName, "clear_data", clearData)

	// Multi-container apps: remove each container node individually.
	if o.catalog != nil {
		if catalogApp, err := o.catalog.Get(appName); err == nil && catalogApp != nil {
			if len(catalogApp.Containers) > 0 {
				return o.removeMultiContainerApp(ctx, appName, catalogApp.ContainerDefs(), clearData)
			}
		}
	}

	// Single-container (or system) app. Only a configurator that owns teardown
	// gets a Remove call; container and data removal are the orchestrator's.
	if r, ok := o.getConfigurator(appName).(configurator.Remover); ok {
		state := o.buildAppState(appName)
		if err := o.guardAppCall(appName, "Remove", func() error {
			return r.Remove(ctx, state, clearData)
		}); err != nil {
			return fmt.Errorf("remove app %q: %w", appName, err)
		}
	}
	// The data directory belongs to the app, not to its containers: a
	// container-less app that declared a data directory gets the same
	// clearData behaviour, after its teardown ran.
	//
	// The secret scope is part of that state and travels with the same
	// choice. An app's preserved data can reference credentials the scope
	// holds (Jellyfin authenticates with a password minted into it), so a
	// keep-data uninstall that dropped the scope would leave a preserved
	// install no later pass could authenticate against. delete-data reclaims
	// the whole state; keep-data reclaims none of it.
	if clearData {
		if err := o.deleteAppState(ctx, appName); err != nil {
			return err
		}
	}
	o.deleteGraphNode(appName)
	return nil
}

// deleteGraphNode removes a graph node when it exists. A node that is
// already gone is success, not a failure: a deferred pass may have removed it
// already, and a row whose node was never created still has to finish its
// uninstall. A real delete failure is a warn, never a deferral: the graph is
// an in-memory projection of the store, and the row is the source of truth.
func (o *Orchestrator) deleteGraphNode(nodeID string) {
	node, err := o.graph.GetNode(nodeID)
	if err != nil || node == nil {
		return
	}
	if err := o.graph.DeleteNode(nodeID); err != nil {
		o.logger.Warn("failed to delete graph node", "node", nodeID, "error", err)
	}
}

// removeMultiContainerApp removes all container nodes for a multi-container app,
// running per-node configurator Remove() and container runtime Remove() for each.
//
// The order is fixed: every container is gone before its networks are touched,
// its secret scope is dropped, and its data directory is removed. A failure at
// any of those steps is returned so the caller defers the uninstall and the
// next pass retries; only the graph-node delete and the data-directory delete
// are best-effort warns, because a leftover node or an undeletable file must
// not turn a completed removal into a retry.
func (o *Orchestrator) removeMultiContainerApp(ctx context.Context, appName string, defs []catalog.ContainerDef, clearData bool) error {
	for _, def := range defs {
		if r, ok := o.getConfigurator(def.Name).(configurator.Remover); ok {
			state := o.buildAppState(def.Name)
			if err := o.guardAppCall(def.Name, "Remove", func() error {
				return r.Remove(ctx, state, clearData)
			}); err != nil {
				return fmt.Errorf("configurator remove %s: %w", def.Name, err)
			}
		}
		if o.config.Runtime.Containers != nil {
			if err := o.config.Runtime.Containers.Remove(ctx, def.Name); err != nil {
				return fmt.Errorf("remove container %s: %w", def.Name, err)
			}
		}
		o.deleteGraphNode(def.Name)
		delete(o.containerOwner, def.Name)
	}
	// The containers are gone, which is the moment the app's networks stop
	// being in use by them. The secret scope follows the clearData choice for
	// the same reason the data directory does: preserved data can reference
	// credentials the scope holds, so keep-data keeps both and delete-data
	// reclaims both. See removeApp.
	if err := o.removeAppNetworks(ctx, appName, defs); err != nil {
		return err
	}
	if clearData {
		if err := o.deleteAppState(ctx, appName); err != nil {
			return err
		}
	}
	return nil
}

// removeAppNetworks removes the internal networks the app declared, after its
// containers are gone. The shared network and any network another catalog app
// declares are never touched, and the runtime keeps a network that still has
// containers attached (it reports that as success). A network the runtime
// cannot inspect or remove is an error, and the caller defers the uninstall:
// an orphaned network is exactly what this cleanup exists to prevent, and a
// deferred uninstall is visible and self-healing.
func (o *Orchestrator) removeAppNetworks(ctx context.Context, appName string, defs []catalog.ContainerDef) error {
	if o.config.Runtime.Containers == nil {
		return nil
	}
	for _, network := range o.appOwnedNetworks(appName, defs) {
		if err := o.config.Runtime.Containers.RemoveNetwork(ctx, network); err != nil {
			return fmt.Errorf("remove network %q for app %q: %w", network, appName, err)
		}
	}
	return nil
}

// appOwnedNetworks returns the unique networks the app's containers declared,
// minus the shared network and minus any network another app in the catalog
// also declares, so a network two apps share is never taken from under the
// one that stays. The order of declaration is preserved, which keeps the
// removal deterministic.
func (o *Orchestrator) appOwnedNetworks(appName string, defs []catalog.ContainerDef) []string {
	declared := declaredNetworks(defs)
	if len(declared) == 0 || o.catalog == nil {
		return declared
	}
	return o.withoutForeignNetworks(appName, declared)
}

// declaredNetworks returns the unique networks the app's containers declared,
// minus the shared network, in declaration order.
func declaredNetworks(defs []catalog.ContainerDef) []string {
	var order []string
	seen := map[string]bool{}
	for _, def := range defs {
		for _, network := range containerNetworks(def) {
			if network == "" || network == sharedAppNetwork || seen[network] {
				continue
			}
			seen[network] = true
			order = append(order, network)
		}
	}
	return order
}

// withoutForeignNetworks drops every network another catalog app declares.
// A catalog read failure keeps everything: the runtime's own
// attached-container check is the backstop, and guessing a deletion wrong
// destroys a network another app still needs.
func (o *Orchestrator) withoutForeignNetworks(appName string, declared []string) []string {
	apps, err := o.catalog.GetAll()
	if err != nil {
		return declared
	}
	foreign := foreignNetworks(appName, apps)
	owned := make([]string, 0, len(declared))
	for _, network := range declared {
		if !foreign[network] {
			owned = append(owned, network)
		}
	}
	return owned
}

// foreignNetworks collects every network the other apps in the catalog
// declare, keyed by name.
func foreignNetworks(appName string, apps []*catalog.App) map[string]bool {
	foreign := map[string]bool{}
	for _, app := range apps {
		if app == nil || app.CatalogID == appName {
			continue
		}
		for _, network := range declaredNetworks(app.Containers) {
			foreign[network] = true
		}
	}
	return foreign
}

// deleteAppState reclaims the app's secret scope and data directory after its
// containers are gone. Both belong to the same clearData choice: preserved
// data can reference credentials the scope holds. A scope failure defers the
// uninstall; a data-directory failure only warns.
func (o *Orchestrator) deleteAppState(ctx context.Context, appName string) error {
	if err := o.deleteAppSecretScope(appName); err != nil {
		return err
	}
	o.removeAppDataBestEffort(ctx, appName)
	return nil
}

// deleteAppSecretScope drops the app's scope from secrets.json once its
// containers are gone and the operator chose to delete the app's state, so no
// credential outlives the data that referenced it. The orchestrator holds the
// narrow AppSecretsProvider, so the delete capability is asserted here, the
// same pattern external apps use. A provider without the capability is a
// no-op, and deleting a scope that is already gone is a no-op in the manager,
// so a retried uninstall stays safe.
func (o *Orchestrator) deleteAppSecretScope(appName string) error {
	if o.secrets == nil {
		return nil
	}
	cleaner, ok := o.secrets.(externalSecretCleaner)
	if !ok {
		return nil
	}
	if err := cleaner.DeleteAppSecrets(appName); err != nil {
		return fmt.Errorf("delete secrets for app %q: %w", appName, err)
	}
	o.logger.Info("uninstall: deleted app secret scope", "app", appName)
	return nil
}

// removeAppDataBestEffort removes an app's data directory and only warns on
// failure: the app itself is already removed at this point, and a directory
// the host cannot delete (a container wrote as a mapped uid) must not turn a
// completed uninstall into a retry.
func (o *Orchestrator) removeAppDataBestEffort(ctx context.Context, appName string) {
	dataDir := dirs.AppDataDir(o.dataDir, appName)
	if err := o.removeAppData(ctx, dataDir); err != nil {
		o.logger.Warn("failed to remove data directory", "app", appName, "path", dataDir, "error", err)
	}
}

// removeAppData deletes an app's data directory now that its containers are
// gone. Containers that write as a non-root user leave files owned, on the
// host, by a mapped uid the host-agent user cannot delete, so os.RemoveAll
// alone fails on them (e.g. the pgvector postgres user). The runtime can
// remove the path as the root of its user namespace; when it can, that is the
// only removal attempted, because it also covers every host-owned file. A
// runtime without the capability falls back to the host-side removal.
//
// This runs after the containers are removed on purpose. Emptying the volumes
// from inside a live container leaves the door open for the app to write again
// while it shuts down (many images rewrite state files on SIGTERM), and those
// bytes are then unreachable to the host user.
func (o *Orchestrator) removeAppData(ctx context.Context, path string) error {
	if o.config.Runtime.Containers != nil {
		if remover, ok := o.config.Runtime.Containers.(containerruntime.PathRemover); ok {
			return remover.RemoveHostPath(ctx, path)
		}
	}
	return os.RemoveAll(path)
}
