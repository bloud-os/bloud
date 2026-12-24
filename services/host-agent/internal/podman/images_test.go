// SPDX-License-Identifier: AGPL-3.0-only

package podman

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClient_ListImagesDecodesTheStore(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/libpod/images/json" || r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[
			{"Id":"aaa111","RepoTags":["docker.io/library/postgres:18"],"Digest":"sha256:1111","Size":482053299},
			{"Id":"bbb222","RepoTags":[],"Digest":"sha256:2222","Size":20836333}
		]`))
	})

	socketPath, cleanup := setupMockPodman(t, handler)
	defer cleanup()

	client, err := NewClientWithSocket(socketPath)
	require.NoError(t, err)

	images, err := client.ListImages(context.Background())
	require.NoError(t, err)
	require.Len(t, images, 2)
	assert.Equal(t, "aaa111", images[0].ID)
	assert.Equal(t, []string{"docker.io/library/postgres:18"}, images[0].RepoTags)
	assert.Equal(t, int64(482053299), images[0].Size)
	// An untagged image is listed too: the collector must see it and skip it.
	assert.Empty(t, images[1].RepoTags)
}

func TestClient_RemoveImageSendsTheReference(t *testing.T) {
	var gotQuery, gotMethod string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/libpod/images/remove" {
			http.NotFound(w, r)
			return
		}
		gotQuery = r.URL.Query().Get("images")
		gotMethod = r.Method
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"Deleted":["aaa111"],"Untagged":["docker.io/library/postgres:17"],"ExitCode":0,"Errors":[]}`))
	})

	socketPath, cleanup := setupMockPodman(t, handler)
	defer cleanup()

	client, err := NewClientWithSocket(socketPath)
	require.NoError(t, err)

	require.NoError(t, client.RemoveImage(context.Background(), "docker.io/library/postgres:17"))
	assert.Equal(t, http.MethodDelete, gotMethod)
	assert.Equal(t, "docker.io/library/postgres:17", gotQuery)
}

func TestClient_RemoveImageReportsARefusedRemoval(t *testing.T) {
	// Podman refuses an image a container still uses. The caller must see that
	// refusal, not a silent success.
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"cause":"image is in use by a container","message":"image is in use by a container","response":409}`))
	})

	socketPath, cleanup := setupMockPodman(t, handler)
	defer cleanup()

	client, err := NewClientWithSocket(socketPath)
	require.NoError(t, err)

	err = client.RemoveImage(context.Background(), "docker.io/library/postgres:16-alpine")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "image is in use by a container")
}

func TestClient_RemoveImageIgnoresAMissingImage(t *testing.T) {
	var ignore string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ignore = r.URL.Query().Get("ignore")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ExitCode":0,"Errors":[]}`))
	})
	socketPath, cleanup := setupMockPodman(t, handler)
	defer cleanup()

	client, err := NewClientWithSocket(socketPath)
	require.NoError(t, err)

	require.NoError(t, client.RemoveImage(context.Background(), "docker.io/library/missing:1"),
		"an image the store does not have is already gone")
	assert.Equal(t, "true", ignore)
}

func TestClient_RemoveImageRejectsAnUnsafeReference(t *testing.T) {
	socketPath, cleanup := setupMockPodman(t, http.NewServeMux())
	defer cleanup()

	client, err := NewClientWithSocket(socketPath)
	require.NoError(t, err)

	require.Error(t, client.RemoveImage(context.Background(), ""))
	require.Error(t, client.RemoveImage(context.Background(), "docker.io/x\nrm -rf /"))
}

func TestNormalizeReferenceMakesTheDockerHubNamespaceExplicit(t *testing.T) {
	cases := map[string]string{
		// The catalog pin and the tag podman stores for it must compare equal.
		"docker.io/traefik:v3.7":          "docker.io/library/traefik:v3.7",
		"docker.io/library/traefik:v3.7":  "docker.io/library/traefik:v3.7",
		"traefik:v3.7":                    "docker.io/library/traefik:v3.7",
		"docker.io/traefik@sha256:abc123": "docker.io/library/traefik@sha256:abc123",
		// Everything already explicit is returned as it came in.
		"ghcr.io/kozea/radicale:3.9.3":              "ghcr.io/kozea/radicale:3.9.3",
		"ghcr.io/blakeem/navidrome-mcp@sha256:fcca": "ghcr.io/blakeem/navidrome-mcp@sha256:fcca",
		"localhost:5000/team/img:tag":               "localhost:5000/team/img:tag",
		"docker.io:5000/team/img":                   "docker.io:5000/team/img",
		"":                                          "",
	}
	for in, want := range cases {
		assert.Equal(t, want, NormalizeReference(in), "input %q", in)
	}
}
