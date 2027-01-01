// SPDX-License-Identifier: AGPL-3.0-only

package bloopfeed

import (
	"github.com/bloud-os/bloud/pkg/configurator"
)

// The host-agent registry instantiates this factory lazily on the first lookup
// of the node.
func init() {
	configurator.MustRegisterFactory(nodeName, func(deps configurator.Deps) configurator.NodeLifecycle {
		return NewConfigurator(0, deps)
	})
}
