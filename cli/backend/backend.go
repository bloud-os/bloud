// SPDX-License-Identifier: AGPL-3.0-only

// Package backend abstracts provisioning and lifecycle management of runtime
// environments (Lima VM, native box, etc.).
package backend

import (
	"context"

	"github.com/bloud-os/bloud/cli/executor"
)

// Backend provisions a runtime environment and exposes its Host once ready.
type Backend interface {
	// Create ensures the environment exists and is running.
	Create(ctx context.Context) error
	// Destroy tears the environment down.
	Destroy(ctx context.Context) error
	// Host returns the runtime host for executing commands.
	Host() executor.Host
	// SyncProject copies the host project into the guest.
	SyncProject(ctx context.Context) error
}

// cliPorts returns the two service ports the CLI itself dials. The app debug
// ports come from the catalog, not from this map.
func cliPorts() map[string]string {
	return map[string]string{
		"host-agent": "3000",
		"traefik":    "8080",
	}
}
