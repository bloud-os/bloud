// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

const hermesExpectedPinnedImage = "docker.io/nousresearch/hermes-agent:v0.23.6"

// hermesContractFixture is the contract snapshot extracted from the pinned
// image: its capabilities flags, its HTTP route table with methods, and the
// event names its session chat stream emits. A pin bump must refresh this
// fixture and the required constants together.
type hermesContractFixture struct {
	Image     string   `json:"image"`
	Version   string   `json:"version"`
	Features  []string `json:"features"`
	Endpoints []struct {
		Method string `json:"method"`
		Path   string `json:"path"`
	} `json:"endpoints"`
	SessionStreamEvents []string       `json:"session_stream_events"`
	ApprovalRequest     map[string]any `json:"approval_request_event"`
}

func readHermesContractFixture(t *testing.T) hermesContractFixture {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "hermes_v0.23.6_contract.json"))
	require.NoError(t, err)
	var fixture hermesContractFixture
	require.NoError(t, json.Unmarshal(raw, &fixture))
	return fixture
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
	assert.Equal(t, hermesPinnedImage, image)

	fixture := readHermesContractFixture(t)
	assert.Equal(t, image, fixture.Image)
	assert.Equal(t, hermesPinnedVersion, fixture.Version)
}

func TestHermesContractMatchesPinnedFixture(t *testing.T) {
	fixture := readHermesContractFixture(t)
	assert.Subset(t, fixture.Features, hermesRequiredCapabilities)
	assert.Subset(t, fixture.SessionStreamEvents, hermesRequiredEvents)
	for _, key := range []string{
		"event", "run_id", "command", "description", "request_id",
		"pattern_key", "pattern_keys", "choices",
	} {
		assert.Contains(t, fixture.ApprovalRequest, key, "pinned approval event is missing %s", key)
	}
	assert.NotContains(t, fixture.ApprovalRequest, "tool")
	assert.NotContains(t, fixture.ApprovalRequest, "arguments")

	endpoints := map[string]bool{}
	for _, ep := range fixture.Endpoints {
		endpoints[ep.Method+" "+ep.Path] = true
	}
	for _, ep := range hermesRequiredEndpoints {
		assert.True(t, endpoints[ep.Method+" "+ep.Path], "pinned Hermes image does not offer %s %s", ep.Method, ep.Path)
	}
}
