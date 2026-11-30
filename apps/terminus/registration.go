// SPDX-License-Identifier: AGPL-3.0-only

package terminus

import (
	"github.com/bloud-os/bloud/pkg/configurator"
)

// Two nodes of one install get configurators, and the other two do not: the
// database and the Valkey broker need nothing beyond what metadata.yaml declares.
//
// The host-agent registry instantiates each factory lazily on the first lookup of
// its node, so a configurator is only built when that container is actually being
// reconciled.
func init() {
	configurator.MustRegisterFactory(nodeName, func(deps configurator.Deps) configurator.NodeLifecycle {
		return NewConfigurator(0, deps)
	})
	configurator.MustRegisterFactory(workerNode, func(deps configurator.Deps) configurator.NodeLifecycle {
		return newWorkerConfigurator(deps)
	})
}
