// SPDX-License-Identifier: AGPL-3.0-only

package tuwunel

import (
	"github.com/bloud-os/bloud/pkg/configurator"
)

// The host-agent registry builds this factory lazily on the first lookup of the
// node, so the configurator only exists when the homeserver is being reconciled.
func init() {
	configurator.MustRegisterFactory(nodeName, func(deps configurator.Deps) configurator.NodeLifecycle {
		return NewConfigurator(0, deps)
	})
}
