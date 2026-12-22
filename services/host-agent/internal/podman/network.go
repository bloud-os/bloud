// SPDX-License-Identifier: AGPL-3.0-only

package podman

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// RemoveNetwork removes a user-defined network once no container is attached
// to it. The check reads the libpod network inspect body, which lists the
// containers attached to the network; a made-up endpoint is not an option,
// because `podman network inspect` does not carry them. A network that does
// not exist, or one that containers still use, is success: removal is
// idempotent, and keeping a network another container needs is the correct
// outcome, not a failure. Only a genuine inspect or remove failure is an
// error, and the caller decides what one means. Verified against podman 5.x:
// inspect answers 200 with a `containers` map (empty when nothing is
// attached) or 404, and delete answers 200, 404, or 500 "network is being
// used" while endpoints remain.
func (c *Client) RemoveNetwork(ctx context.Context, name string) error {
	if !validPodmanName(name) {
		return fmt.Errorf("invalid network name %q", name)
	}
	resp, err := c.get(ctx, "/libpod/networks/"+url.PathEscape(name))
	if err != nil {
		return fmt.Errorf("inspect network %s: %w", name, err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusNotFound:
		// Already gone: removal is idempotent.
		return nil
	case http.StatusOK:
	default:
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("inspect network %s: %s: %s", name, resp.Status, strings.TrimSpace(string(body)))
	}
	var inspect struct {
		Containers map[string]struct {
			Name string `json:"name"`
		} `json:"containers"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&inspect); err != nil {
		return fmt.Errorf("decode network %s inspect: %w", name, err)
	}
	if len(inspect.Containers) > 0 {
		// Another container still uses the network. Keep it.
		return nil
	}
	delResp, err := c.delete(ctx, "/libpod/networks/"+url.PathEscape(name))
	if err != nil {
		return fmt.Errorf("remove network %s: %w", name, err)
	}
	defer func() { _ = delResp.Body.Close() }()
	switch delResp.StatusCode {
	case http.StatusOK, http.StatusNoContent, http.StatusNotFound:
		return nil
	default:
		body, _ := io.ReadAll(io.LimitReader(delResp.Body, 4096))
		return fmt.Errorf("remove network %s: %s: %s", name, delResp.Status, strings.TrimSpace(string(body)))
	}
}
