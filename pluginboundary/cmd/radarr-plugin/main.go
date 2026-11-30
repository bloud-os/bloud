// SPDX-License-Identifier: AGPL-3.0-only

// Command radarr-plugin serves the Radarr configurator as a separate process.
//
// It is the shipping artifact the plan calls a family bundle, cut down to one
// app so the boundary can be exercised end to end. Radarr is the cheapest
// honest choice: its configurator is thirty lines of data over pkg/servarr, so
// the binary is about 5 MB and the behaviour under test is real.
package main

import (
	"github.com/bloud-os/bloud/apps/radarr"
	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/pluginboundary"
)

func main() {
	pluginboundary.Serve(pluginboundary.ServeConfig{
		Node: "apps-radarr",
		App:  "radarr",
		New: func(deps configurator.Deps) configurator.NodeLifecycle {
			return radarr.NewConfigurator(0, deps)
		},
	})
}
