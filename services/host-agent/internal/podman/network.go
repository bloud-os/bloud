// SPDX-License-Identifier: AGPL-3.0-only

package podman

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// EnsureNetwork creates a network if it does not already exist.
func (c *Client) EnsureNetwork(ctx context.Context, name string) error {
	if !validPodmanName(name) {
		return fmt.Errorf("invalid network name %q", name)
	}
	if c.runner == nil {
		c.runner = execRunner{}
	}
	if _, err := c.runner.Run(ctx, "podman", "network", "exists", name); err == nil {
		return nil
	}
	if output, err := c.runner.Run(ctx, "podman", "network", "create", name); err != nil {
		if _, existsErr := c.runner.Run(ctx, "podman", "network", "exists", name); existsErr == nil {
			return nil
		}
		return fmt.Errorf("podman network create %s failed: %w: %s", name, err, strings.TrimSpace(string(output)))
	}
	return nil
}

// RemoveNetwork deletes a user-defined network. A network that is already
// gone is success, so an uninstall retry that reaches this point twice is a
// no-op. Podman refuses a network that still has containers attached (it
// answers 500 "network is being used"); that error reaches the caller, which
// keeps the network and retries on the next pass.
func (c *Client) RemoveNetwork(ctx context.Context, name string) error {
	if !validPodmanName(name) {
		return fmt.Errorf("invalid network name %q", name)
	}
	resp, err := c.delete(ctx, fmt.Sprintf("/libpod/networks/%s", url.PathEscape(name)))
	if err != nil {
		return fmt.Errorf("failed to remove network: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("remove network %s returned status %d: %s", name, resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	return nil
}

func validPodmanName(name string) bool {
	if name == "" {
		return false
	}
	for _, char := range name {
		switch {
		case char >= 'a' && char <= 'z':
		case char >= 'A' && char <= 'Z':
		case char >= '0' && char <= '9':
		case char == '-', char == '_', char == '.':
		default:
			return false
		}
	}
	return true
}
