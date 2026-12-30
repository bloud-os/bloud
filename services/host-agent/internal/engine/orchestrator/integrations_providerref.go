// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/bloud-os/bloud/pkg/bindings"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
)

// frontDoorProviderRef resolves a zero-container provider on the instance front
// door: Hermes runs in the host network namespace and dials loopback; a bridge
// container dials the host gateway at the same port.
func (o *Orchestrator) frontDoorProviderRef() (bindings.ProviderRef, bool) {
	origin, ok := o.frontDoorOrigin()
	if !ok {
		return bindings.ProviderRef{}, false
	}
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" {
		return bindings.ProviderRef{}, false
	}
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	ref := bindings.ProviderRef{Kind: bindings.ProviderKindApp}
	if n, err := strconv.Atoi(port); err == nil {
		ref.Port = n
	}
	ref.LocalURL = origin
	ref.BaseURL = origin
	if u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1") {
		ref.BaseURL = "http://" + hostGatewayHost + ":" + port
	}
	return ref, true
}

// frontDoorOrigin is the instance origin an operator and an agent dial: the
// resolved public URL, without a trailing slash.
func (o *Orchestrator) frontDoorOrigin() (string, bool) {
	if o.hosts == nil {
		return "", false
	}
	base := strings.TrimSuffix(strings.TrimSpace(o.hosts.Get().PrimaryBaseURL()), "/")
	if base == "" {
		return "", false
	}
	return base, true
}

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
		if front, ok := o.frontDoorProviderRef(); ok {
			// The front door replaces the address, not the identity: the
			// consumer still needs to know which app serves the binding and
			// whether it is installed, or the entry reads as unusable and is
			// never wired.
			front.App = appID
			front.Installed = installed
			front.Node = node
			return front
		}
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
