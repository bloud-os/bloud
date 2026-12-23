// SPDX-License-Identifier: AGPL-3.0-only

package podman

// Image listing and removal, the two calls the image garbage collector needs.
//
// The store grows on every catalog pin bump: replaceContainer pulls the new
// image and removes the old container, and the old tagged image stays, because
// `podman system prune` only removes dangling images. See tech-debt item 53.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Image is one entry of the local image store, as the libpod API reports it.
type Image struct {
	ID       string   `json:"Id"`
	RepoTags []string `json:"RepoTags"`
	// Digest is the image's own manifest digest, "sha256:...". A reference
	// pinned to a digest carries it too, so a wanted digest keeps the image
	// even when no tag matches.
	Digest string `json:"Digest"`
	Size   int64  `json:"Size"`
}

// NormalizeReference returns the reference form podman writes for a declared
// reference. Podman makes the Docker Hub namespace and the docker.io registry
// explicit when it stores an image: a catalog pin of "docker.io/traefik:v3.7"
// comes back as "docker.io/library/traefik:v3.7". Comparing a declared pin to
// a stored tag without this normalization misses the image the pin just
// pulled, and the collector would treat a current app image as undeclared.
//
// The rules are the ones the Docker reference grammar applies to a catalog
// pin: a single-segment repository gets the "library/" namespace, and a
// missing registry becomes "docker.io". A tag or a digest suffix is carried
// over untouched. Anything already explicit, a ghcr.io or a registry with a
// port, is returned as it came in.
func NormalizeReference(ref string) string {
	if ref == "" {
		return ref
	}

	// Split the suffix: a "@" always starts a digest, and a ":" is a tag only
	// when it sits after the last "/" (before that it is a registry port).
	suffix := ""
	head := ref
	if idx := strings.Index(head, "@"); idx >= 0 {
		suffix = head[idx:]
		head = head[:idx]
	} else if idx := strings.LastIndex(head, ":"); idx >= 0 && strings.Contains(head[:idx], "/") {
		suffix = head[idx:]
		head = head[:idx]
	}

	segments := strings.Split(head, "/")
	switch {
	case len(segments) == 1:
		// No registry and no namespace: a Docker Hub official image.
		return "docker.io/library/" + segments[0] + suffix
	case len(segments) == 2 && segments[0] == "docker.io":
		// "docker.io/name" is the same official image spelled short.
		return "docker.io/library/" + segments[1] + suffix
	default:
		return ref
	}
}

// ListImages returns every image in the local store, tagged and untagged.
func (c *Client) ListImages(ctx context.Context) ([]Image, error) {
	resp, err := c.get(ctx, "/libpod/images/json")
	if err != nil {
		return nil, fmt.Errorf("failed to list images: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("list images returned status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var images []Image
	if err := json.NewDecoder(resp.Body).Decode(&images); err != nil {
		return nil, fmt.Errorf("failed to decode image list: %w", err)
	}
	return images, nil
}

// RemoveImage deletes one image from the local store by reference. It never
// forces: podman itself refuses an image a container still references (the
// libpod API answers 409 "image is in use by a container"), and that refusal
// is the second safety layer under the collector's own in-use check. An
// image the store does not have is success: the image is already gone, which
// is the state the caller asked for.
func (c *Client) RemoveImage(ctx context.Context, reference string) error {
	if reference == "" || strings.ContainsAny(reference, "\r\n") {
		return fmt.Errorf("invalid image reference %q", reference)
	}
	// Image references contain "/" (e.g. docker.io/library/postgres:18);
	// escape each path segment individually, as ImageSize does.
	segments := make([]string, 0, 3)
	for _, part := range strings.Split(reference, "/") {
		segments = append(segments, url.PathEscape(part))
	}
	path := "/libpod/images/" + strings.Join(segments, "/")

	resp, err := c.delete(ctx, path)
	if err != nil {
		return fmt.Errorf("failed to remove image: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("remove image %s returned status %d: %s", reference, resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var result struct {
		ExitCode int      `json:"ExitCode"`
		Errors   []string `json:"Errors"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		// The status said success and the body is unreadable; treat it as
		// done rather than guessing at a failure.
		return nil
	}
	if result.ExitCode != 0 || len(result.Errors) > 0 {
		return fmt.Errorf("remove image %s: %s", reference, strings.Join(result.Errors, "; "))
	}
	return nil
}
