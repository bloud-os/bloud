// SPDX-License-Identifier: AGPL-3.0-only

package terminus

import (
	"context"
	"log/slog"

	"github.com/bloud-os/bloud/pkg/configurator"
)

// workerConfigurator owns the Sidekiq node, and its whole job is the env file.
//
// The worker needs no account work and no config of its own: it reads the same
// two values the web container reads, and the graph orders it after that node, so
// the file is already there. It still needs its own configurator, because the
// recreate decision is per node. When the instance address changes, the web node
// can only ask for its own container to be replaced; without a stamp of its own
// the worker would keep running with the signing key and the API address it was
// created with, and a worker that disagrees with the web process mints tokens the
// web process will not accept.
type workerConfigurator struct {
	logger *slog.Logger
}

func newWorkerConfigurator(deps configurator.Deps) *workerConfigurator {
	return &workerConfigurator{logger: configurator.AppLogger(deps.Logger, appName)}
}

func (c *workerConfigurator) Name() string { return workerNode }

// PreStart guarantees the shared env file exists before this node's container is
// created, and reports a recreate when this node's container was created from
// other bytes.
func (c *workerConfigurator) PreStart(_ context.Context, state *configurator.AppState) (configurator.PreStartResult, error) {
	if err := ensureWritableDirs(state); err != nil {
		return configurator.NoRestart(), err
	}
	return writeEnvFile(workerNode, state, c.logger)
}

// PostStart has nothing to verify. Sidekiq opens no port and answers no probe, and
// the node's health check already says the process is alive.
func (c *workerConfigurator) PostStart(context.Context, *configurator.AppState) error { return nil }
