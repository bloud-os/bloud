// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/graph"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// resetSSONodes resets every RUNNING node that depends on the host set back to
// INITIALIZING: all containers of installed native-oidc / forward-auth apps
// (their configs and SSO providers bake in host URLs) plus the Authentik
// server container (its PostStart sets the embedded outpost's browser URL).
func (o *Orchestrator) resetSSONodes() {
	if o.graph == nil || o.appStore == nil {
		return
	}
	for _, nodeID := range o.ssoDependentNodes() {
		node, err := o.graph.GetNode(nodeID)
		if err != nil || node == nil || node.ActualStatus != graph.StatusRunning {
			continue
		}
		o.logger.Info("resetting SSO-dependent node for host change", "node", nodeID)
		_ = o.graph.SetActualStatus(nodeID, graph.StatusInitializing, "")
	}
}

// reconcileProvisionedAddress compares the address the instance is reachable at
// with the address the identity provider was last provisioned with, and re-drives
// the nodes that hold it when the two differ.
//
// This is the half of an address change that the pass owns. The API writes the
// settings row and asks for a pass; nothing names the apps to restart. The diff
// names them, from the same derived list resetSSONodes reads, so the change
// reaches exactly the nodes that bake the address into a provider, an outpost, or
// a config file.
//
// The recorded value is written only after those nodes converge, see
// recordProvisionedAddress. A failed re-provision therefore leaves the diff in
// place and the next pass retries it. The intent applier this replaces ran its
// steps once with no way back.
func (o *Orchestrator) reconcileProvisionedAddress() {
	if o.settings == nil {
		return
	}
	current := o.hosts.Get().PrimaryBaseURL()
	provisioned, err := o.settings.Get(store.SettingSSOProvisionedURL)
	if err != nil {
		o.logger.Error("could not read the address the identity provider holds", "error", err)
		return
	}
	if provisioned == current {
		return
	}
	o.logger.Info("address differs from what the identity provider was provisioned with",
		"provisioned", provisioned, "current", current)
	o.resetSSONodes()
	// The dashboard's own OAuth client is not a graph node, so it is re-ensured
	// here rather than by the lifecycle the reset drives.
	if o.onHostsChanged != nil {
		o.onHostsChanged()
	}
}

// recordProvisionedAddress records the address once every node that holds it
// reports RUNNING. Until then the diff stays open and the next pass retries the
// re-provision, which is what makes a failed one self-healing rather than lost.
//
// A node parked in ERROR keeps the diff open too. That is intended: ERROR means a
// human retry is owed, and an instance whose identity provider still names the old
// address is not converged.
func (o *Orchestrator) recordProvisionedAddress() {
	if o.settings == nil || o.appStore == nil || o.graph == nil {
		return
	}
	for _, nodeID := range o.ssoDependentNodes() {
		node, err := o.graph.GetNode(nodeID)
		if err != nil || node == nil || node.ActualStatus != graph.StatusRunning {
			return
		}
	}
	current := o.hosts.Get().PrimaryBaseURL()
	provisioned, err := o.settings.Get(store.SettingSSOProvisionedURL)
	if err != nil || provisioned == current {
		return
	}
	if err := o.settings.Set(store.SettingSSOProvisionedURL, current); err != nil {
		o.logger.Error("could not record the address the identity provider holds", "error", err)
		return
	}
	o.logger.Info("identity provider now matches the address", "url", current)
}

// ssoDependentNodes lists the nodes whose config or provider bakes in the host
// set: the Authentik server container, plus every container of each installed
// app that joined the identity provider.
func (o *Orchestrator) ssoDependentNodes() []string {
	var nodes []string
	// Authentik server: PostStart re-applies the embedded outpost host URL.
	if _, err := o.appStore.GetByCatalogID("authentik"); err == nil {
		nodes = append(nodes, "apps-authentik-server")
	}
	apps, err := o.appStore.GetAll()
	if err != nil {
		return nodes
	}
	for _, app := range apps {
		nodes = append(nodes, o.ssoAppNodes(app)...)
	}
	return nodes
}

// ssoAppNodes returns the container nodes of one installed app when its SSO
// strategy makes it host-dependent, or the app's own node when it declares no
// containers of its own.
func (o *Orchestrator) ssoAppNodes(app *store.InstalledApp) []string {
	if app.IsSystem || o.catalog == nil {
		return nil
	}
	catalogApp, err := o.catalog.Get(app.CatalogID)
	if err != nil || catalogApp == nil {
		return nil
	}
	switch catalogApp.SSO.Strategy {
	case "native-oidc", "forward-auth":
	default:
		return nil
	}
	if len(catalogApp.Containers) == 0 {
		return []string{app.CatalogID}
	}
	nodes := make([]string, 0, len(catalogApp.Containers))
	for _, def := range catalogApp.Containers {
		nodes = append(nodes, def.Name)
	}
	return nodes
}
