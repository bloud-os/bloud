// SPDX-License-Identifier: AGPL-3.0-only

package podman

import (
	"context"
	"fmt"

	nettypes "github.com/containers/common/libnetwork/types"
	"github.com/containers/podman/v5/pkg/bindings/network"
)

// EnsureNetwork creates a network if it does not already exist. DNSEnabled
// matches `podman network create`, which turns on container name resolution on
// the new bridge network.
func (c *Client) EnsureNetwork(ctx context.Context, name string) error {
	if !validPodmanName(name) {
		return fmt.Errorf("invalid network name %q", name)
	}
	connCtx, err := c.connect(ctx)
	if err != nil {
		return fmt.Errorf("inspect network %s: %w", name, err)
	}
	_, err = network.Inspect(connCtx, name, nil)
	if err == nil {
		return nil
	}
	if !isNotFound(err) {
		return fmt.Errorf("inspect network %s: %w", name, err)
	}
	_, err = network.Create(connCtx, &nettypes.Network{Name: name, Driver: "bridge", DNSEnabled: true})
	if err != nil {
		// A concurrent create can win the race; a network that exists now is
		// the state the caller asked for.
		if _, inspectErr := network.Inspect(connCtx, name, nil); inspectErr == nil {
			return nil
		}
		return fmt.Errorf("podman network create %s failed: %w", name, err)
	}
	return nil
}

// RemoveNetwork removes a user-defined network once no container is attached
// to it. The check reads the network inspect report, which lists the containers
// attached to the network. A network that does not exist, or one that
// containers still use, is success: removal is idempotent, and keeping a
// network another container needs is the correct outcome, not a failure. Only
// a genuine inspect or remove failure is an error, and the caller decides what
// one means.
func (c *Client) RemoveNetwork(ctx context.Context, name string) error {
	if !validPodmanName(name) {
		return fmt.Errorf("invalid network name %q", name)
	}
	connCtx, err := c.connect(ctx)
	if err != nil {
		return fmt.Errorf("inspect network %s: %w", name, err)
	}
	inspect, err := network.Inspect(connCtx, name, nil)
	if err != nil {
		if isNotFound(err) {
			// Already gone: removal is idempotent.
			return nil
		}
		return fmt.Errorf("inspect network %s: %w", name, err)
	}
	if len(inspect.Containers) > 0 {
		// Another container still uses the network. Keep it.
		return nil
	}
	if _, err := network.Remove(connCtx, name, nil); err != nil {
		if isNotFound(err) {
			return nil
		}
		return fmt.Errorf("remove network %s: %w", name, err)
	}
	return nil
}
