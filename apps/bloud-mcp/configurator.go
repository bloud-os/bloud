// SPDX-License-Identifier: AGPL-3.0-only

package bloudmcp

import (
	"context"

	"github.com/bloud-os/bloud/pkg/configurator"
)

// nodeName is the graph node this app converges under. The app declares no
// container, so the node is the catalog ID itself.
const nodeName = "bloud-mcp"

// Configurator mints the bearer the /mcp listener validates. The listener
// lives in host-agent; this app owns only the credential, and the mint is the
// same call every other MCP provider makes.
type Configurator struct {
	deps configurator.Deps
}

// NewConfigurator builds the configurator over the shared dependency bundle.
func NewConfigurator(deps configurator.Deps) *Configurator {
	return &Configurator{deps: deps}
}

// Name returns the graph node this configurator manages.
func (c *Configurator) Name() string { return nodeName }

// PreStart mints the bearer once. EnsureSecret stores the first mint and
// returns the stored value afterwards, so every pass is a read-only diff and
// a restart does not invalidate the namespace a harness registered.
func (c *Configurator) PreStart(_ context.Context, _ *configurator.AppState) (configurator.PreStartResult, error) {
	if _, _, err := configurator.EnsureSecret(c.deps.Secrets, nodeName, "httpToken", 32, "bearer"); err != nil {
		return configurator.PreStartResult{}, err
	}
	return configurator.PreStartResult{}, nil
}

// PostStart has nothing to finalize: the listener is host-agent's, not the
// app's, and it is already serving.
func (c *Configurator) PostStart(_ context.Context, _ *configurator.AppState) error {
	return nil
}
