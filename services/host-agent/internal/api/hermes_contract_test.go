// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

const hermesExpectedPinnedImage = "docker.io/nousresearch/hermes-agent:v0.23.6"

type hermesContractSnapshot struct {
	image     string
	features  []string
	events    []string
	endpoints []string
}

// hermesContractByImage is the pinned contract. A bump must update this table
// and the required constants together.
var hermesContractByImage = map[string]hermesContractSnapshot{
	hermesPinnedImage: {
		image: hermesPinnedImage,
		features: []string{
			"run_events_sse", "run_approval_response", "session_resources",
		},
		events: []string{
			"run.started", "run.queued", "message.delta", "message.interim",
			"tool.started", "tool.completed", "reasoning.available",
			"approval.request", "approval.responded", "run.completed",
			"run.failed", "run.cancelled", "run.interrupted", "replay.truncated",
		},
		endpoints: []string{
			"GET /v1/capabilities", "POST /v1/runs", "GET /v1/runs/{run_id}",
			"GET /v1/runs/{run_id}/events", "GET /api/sessions", "POST /api/sessions",
			"GET /api/sessions/{session_id}", "PATCH /api/sessions/{session_id}",
			"DELETE /api/sessions/{session_id}", "GET /api/sessions/{session_id}/messages",
		},
	},
}

func TestHermesContractIsPinnedToMetadataImage(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "apps", "hermes", "metadata.yaml"))
	require.NoError(t, err)
	var meta struct {
		Containers []struct {
			Image string `yaml:"image"`
		} `yaml:"containers"`
	}
	require.NoError(t, yaml.Unmarshal(raw, &meta))
	require.NotEmpty(t, meta.Containers)
	image := meta.Containers[0].Image
	assert.Equal(t, hermesExpectedPinnedImage, image)
	snapshot, ok := hermesContractByImage[image]
	require.True(t, ok, "pinned image %s has no contract snapshot", image)
	assert.Subset(t, snapshot.features, hermesRequiredCapabilities)
	assert.Subset(t, snapshot.events, hermesRequiredEvents)
	var endpoints []string
	for _, ep := range hermesRequiredEndpoints {
		endpoints = append(endpoints, ep.Method+" "+ep.Path)
	}
	assert.Subset(t, snapshot.endpoints, endpoints)
}

func TestHermesContractMatchesPinnedImageSource(t *testing.T) {
	if _, err := exec.LookPath("podman"); err != nil {
		t.Skip("podman unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	check := exec.CommandContext(ctx, "podman", "image", "exists", hermesPinnedImage)
	if err := check.Run(); err != nil {
		t.Skipf("pinned image %s is not present locally", hermesPinnedImage)
	}
	read := func(path string) string {
		cmd := exec.CommandContext(ctx, "podman", "run", "--rm", "--network", "none", "--entrypoint", "cat", hermesPinnedImage, path)
		out, err := cmd.Output()
		require.NoError(t, err)
		return string(out)
	}
	api := read("/opt/hermes/gateway/platforms/api_server.py")
	runs := read("/opt/hermes/gateway/platforms/api_server_runs.py")
	source := api + "\n" + runs
	for _, feature := range hermesRequiredCapabilities {
		assert.Contains(t, source, `"`+feature+`"`)
	}
	for _, event := range hermesRequiredEvents {
		assert.Contains(t, source, `"`+event+`"`, "pinned Hermes image does not name event %s", event)
	}
	for _, ep := range hermesRequiredEndpoints {
		assert.Contains(t, source, `"`+ep.Path+`"`, "pinned Hermes image does not name endpoint %s", ep.Path)
	}
	assert.True(t, strings.Contains(api, `"session_resources": True`))
}
