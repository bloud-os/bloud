// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"fmt"

	"github.com/bloud-os/bloud/pkg/bindings"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
)

// providerRef resolves where a provider is reachable: its node on the app
// network, its published port, and the two URLs a consumer needs (what its app
// stores, and what its configurator calls).
//
// A zero-container provider serves from host-agent's own listener, so it has
// no container name or port. Its LocalURL is the host loopback for a host-networked
// consumer, and its BaseURL is the host-gateway form for a bridge consumer.
func (o *Orchestrator) providerRef(appID string, provider *catalog.App, installed bool) bindings.ProviderRef {
	node := o.primaryContainerNode(appID)
	ref := bindings.ProviderRef{
		Kind:      bindings.ProviderKindApp,
		App:       appID,
		Installed: installed,
		Node:      node,
		Port:      provider.Port,
	}
	if provider.Port > 0 {
		ref.BaseURL = fmt.Sprintf("http://%s:%d", node, provider.Port)
		ref.LocalURL = fmt.Sprintf("http://localhost:%d", provider.Port)
		return ref
	}
	if len(provider.Containers) == 0 {
		// A zero-container provider is host-agent itself, and every consumer
		// of its binding is on this machine. The address is therefore the
		// host-agent listener, never the public origin: on a deployment that
		// fronts Traefik with a proxy, the public origin leaves the machine
		// and comes back through that proxy, which rewrites the request
		// headers (the bearer included) on the way. The public address stays
		// the right one for an agent that is not on this machine; that agent
		// reads the published endpoint, not this binding.
		port := o.config.Runtime.AgentPort
		if port <= 0 {
			port = defaultAgentPort
		}
		ref.Port = port
		ref.BaseURL = fmt.Sprintf("http://%s:%d", hostGatewayHost, port)
		ref.LocalURL = fmt.Sprintf("http://localhost:%d", port)
	}
	return ref
}
