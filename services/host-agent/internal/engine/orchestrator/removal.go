// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"context"
	"fmt"
	"os"
	"sort"

	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	containerruntime "github.com/bloud-os/bloud/services/host-agent/internal/container"
	"github.com/bloud-os/bloud/services/host-agent/internal/dirs"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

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

// RemoveApp calls a configurator's optional Remover.Remove for the named app
// (when one is registered and implements teardown), removes containers, then
// deletes graph node(s).
// For multi-container apps, all container nodes are removed.
// The drive's terminal operation state is recorded here: the whole
// removal is one uninstall phase from the row's point of view.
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
	if r, ok := o.registry.Get(appName).(configurator.Remover); ok {
		state := o.buildAppState(appName)
		if err := r.Remove(ctx, state, clearData); err != nil {
			return fmt.Errorf("remove app %q: %w", appName, err)
		}
	}
	// A container-less app still owns a private data directory, and clearData
	// must mean the same thing here as it does for container apps, or the
	// delete-data choice would silently do nothing for a headless app.
	if clearData {
		dataDir := dirs.AppDataDir(o.dataDir, appName)
		if err := o.removeAppData(ctx, dataDir); err != nil {
			o.logger.Warn("failed to remove data directory", "app", appName, "path", dataDir, "error", err)
		}
	}
	// The secret scope is deleted with the data, and only when the operator
	// chose to delete the data: the credentials are app state, and the kept
	// data directory still needs them. Deleting the scope while the data
	// survives would leave the app unable to sign in after a reinstall: the
	// database still names the old admin, and the password that opens it is
	// gone. A second delete is a no-op, so a retry that reaches this point
	// twice is safe.
	if clearData {
		o.deleteAppSecrets(appName)
	}
	// Graph nodes are in-memory state the next pass rebuilds from the store,
	// and a node that was never created has nothing to delete: a failed delete
	// is warned about, not returned, so it cannot defer the uninstall forever.
	if err := o.graph.DeleteNode(appName); err != nil {
		o.logger.Warn("failed to delete graph node", "app", appName, "error", err)
	}
	return nil
}

// removeMultiContainerApp removes all container nodes for a multi-container app,
// running per-node configurator Remove() and container runtime Remove() for each.
// A failing step is returned, not logged and passed over: the caller keeps the
// app row "uninstalling" and the next pass retries. Deleting the row while a
// container or a configurator's teardown still owes work would orphan that
// work with no row left to repair it.
func (o *Orchestrator) removeMultiContainerApp(ctx context.Context, appName string, defs []catalog.ContainerDef, clearData bool) error {
	for _, def := range defs {
		if r, ok := o.registry.Get(def.Name).(configurator.Remover); ok {
			state := o.buildAppState(def.Name)
			if err := r.Remove(ctx, state, clearData); err != nil {
				return fmt.Errorf("remove configurator for %s: %w", def.Name, err)
			}
		}
		if o.config.Runtime.Containers != nil {
			if err := o.config.Runtime.Containers.Remove(ctx, def.Name); err != nil {
				return fmt.Errorf("remove container %s: %w", def.Name, err)
			}
		}
		delete(o.containerOwner, def.Name)
	}
	// Every container is gone. Remove the networks the app owned; a shared
	// network and a network that still has containers attached are kept, and
	// a removal the runtime refuses defers the uninstall like any other
	// failure.
	if err := o.removeAppNetworks(ctx, appName, defs); err != nil {
		return err
	}
	// The secret scope goes with the data, and only when the operator chose to
	// delete the data: the credentials are app state, and the kept data
	// directory still needs them. Deleting the scope while the data survives
	// would leave the app unable to sign in after a reinstall. The delete runs
	// after the containers are gone, because until then a credential could
	// still be read by a running container, and it is idempotent: a retry that
	// reaches this point twice is a no-op.
	if clearData {
		o.deleteAppSecrets(appName)
	}
	// Graph nodes are in-memory state the next pass rebuilds from the store.
	// A failed delete is warned about, not deferred: the row still exists
	// until this function returns nil, and the next pass re-creates the node.
	for _, def := range defs {
		if err := o.graph.DeleteNode(def.Name); err != nil {
			o.logger.Warn("failed to delete graph node", "container", def.Name, "error", err)
		}
	}
	if clearData {
		dataDir := dirs.AppDataDir(o.dataDir, appName)
		if err := o.removeAppData(ctx, dataDir); err != nil {
			o.logger.Warn("failed to remove data directory", "app", appName, "path", dataDir, "error", err)
		}
	}
	return nil
}

// removeAppNetworks removes the user-defined networks an app's containers
// declared, after its containers are gone. A network another catalog app also
// declares is shared (apps-net is the standing case: every forward-auth app
// joins it) and is never removed. "host" is a network mode, not a network
// Bloud creates, so it never reaches here. An error from the runtime, a
// network that still has containers attached or cannot be read, is returned:
// the uninstall is deferred, the network stays, and the next pass retries.
func (o *Orchestrator) removeAppNetworks(ctx context.Context, appName string, defs []catalog.ContainerDef) error {
	runtime := o.config.Runtime.Containers
	if runtime == nil {
		return nil
	}
	shared, err := o.networksOfOtherApps(appName)
	if err != nil {
		return fmt.Errorf("read the catalog for shared networks: %w", err)
	}
	for _, network := range appNetworks(defs) {
		if shared[network] {
			o.logger.Info("uninstall: kept a network another app declares", "app", appName, "network", network)
			continue
		}
		if err := runtime.RemoveNetwork(ctx, network); err != nil {
			return fmt.Errorf("remove network %s: %w", network, err)
		}
		o.logger.Info("uninstall: removed the app network", "app", appName, "network", network)
	}
	return nil
}

// appNetworks returns the user-defined networks the defs declare, deduplicated
// and in a deterministic order. "host" is excluded: it is a network mode, not
// a network Bloud creates.
func appNetworks(defs []catalog.ContainerDef) []string {
	seen := make(map[string]bool)
	var networks []string
	for _, def := range defs {
		for _, n := range append([]string{def.Network}, def.Networks...) {
			if n == "" || n == "host" || seen[n] {
				continue
			}
			seen[n] = true
			networks = append(networks, n)
		}
	}
	sort.Strings(networks)
	return networks
}

// networksOfOtherApps returns the set of networks every other catalog app
// declares. A network two apps declare is shared, and removing it on one
// app's uninstall would break the other.
func (o *Orchestrator) networksOfOtherApps(appName string) (map[string]bool, error) {
	shared := make(map[string]bool)
	if o.catalog == nil {
		return shared, nil
	}
	apps, err := o.catalog.GetAll()
	if err != nil {
		return nil, err
	}
	for _, app := range apps {
		if app == nil || app.CatalogID == appName {
			continue
		}
		for _, n := range appNetworks(app.Containers) {
			shared[n] = true
		}
	}
	return shared, nil
}

// deleteAppSecrets removes the app's secret scope. It runs after the app's
// containers are gone, because until then a credential could still be read by
// a running container. Best-effort: the delete is idempotent, so a retry that
// reaches this point again is a no-op, and a secrets store that cannot save
// must not turn a completed removal into a retry loop.
func (o *Orchestrator) deleteAppSecrets(appName string) {
	if o.secrets == nil {
		return
	}
	if err := o.secrets.DeleteAppSecrets(appName); err != nil {
		o.logger.Warn("uninstall: failed to delete app secrets", "app", appName, "error", err)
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
