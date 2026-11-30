// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/pkg/bindings"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/endpoints"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/graph"
)

// The resolution tests cover what a binding says. These cover what a settings
// change does to a node that is already RUNNING.
//
// There is no settings intent, so there is no reset list. The API writes the row
// and asks for a pass; the pass re-runs the consumer's PreStart, because a config
// resync touches every RUNNING node, and PreStart reads the binding fresh. The
// propagation is therefore a read, and the property that keeps it working is that
// nothing caches the row between the write and that read.

// propagationHarness wires a consumer with one container node parked in RUNNING,
// which is the state a live install sits in.
func propagationHarness(t *testing.T) (*Orchestrator, *fakeSettings) {
	t.Helper()

	appStore := NewFakeAppStore()
	install(t, appStore, "hermes", nil)

	consumer := inferenceConsumer("hermes", instanceSrc)
	consumer.Containers = []catalog.ContainerDef{{Name: "apps-hermes", Image: "example/hermes"}}

	orch, _ := bindingsOrchestrator(t, appStore, consumer)
	require.NoError(t, orch.graph.AddNode("apps-hermes"))
	require.NoError(t, orch.graph.SetActualStatus("apps-hermes", graph.StatusRunning, ""))
	return orch, orch.settings.(*fakeSettings)
}

func mustNode(t *testing.T, orch *Orchestrator, id string) *graph.Node {
	t.Helper()
	n, err := orch.graph.GetNode(id)
	require.NoError(t, err)
	require.NotNil(t, n)
	return n
}

// A saved upstream reaches the consumer's next binding read, and the node is not
// reset on the way. The resync re-runs PreStart where the node already is, so a
// settings save costs the app a config rewrite rather than a container restart.
func TestInferenceChange_ReachesARunningConsumerWithoutAReset(t *testing.T) {
	orch, _ := propagationHarness(t)
	configureInstance(t, orch, "http://one.example.test/v1", "model-a")

	require.Len(t, orch.buildIntegrations("hermes", inferenceConsumer("hermes", instanceSrc)).Inference, 1)

	// The save: the same two rows the API writes, changed in place.
	require.NoError(t, orch.ai.Save(endpoints.Endpoint{ID: "default", Name: "Primary", BaseURL: "http://two.example.test/v1"}))
	require.NoError(t, orch.ai.SetSelection(endpoints.ContractInference, endpoints.Selection{EndpointID: "default", Model: "model-b"}))

	out := orch.buildIntegrations("hermes", inferenceConsumer("hermes", instanceSrc))

	require.Len(t, out.Inference, 1)
	assert.Equal(t, "http://two.example.test/v1", out.Inference[0].Endpoint)
	assert.Equal(t, "model-b", out.Inference[0].DefaultModel)
	assert.Equal(t, graph.StatusRunning, mustNode(t, orch, "apps-hermes").ActualStatus,
		"a settings save must not restart a healthy consumer")
}

// Clearing the configuration is a change, not a missing read: the binding goes
// away, and the consumer's PreStart is the thing that strips the wiring it wrote.
func TestInferenceChange_ClearingRemovesTheBinding(t *testing.T) {
	orch, _ := propagationHarness(t)
	configureInstance(t, orch, "http://four.example.test/v1", "model-d")
	require.NotEmpty(t, orch.buildIntegrations("hermes", inferenceConsumer("hermes", instanceSrc)).Inference)

	require.NoError(t, orch.ai.Remove("default"))

	assert.Empty(t, orch.buildIntegrations("hermes", inferenceConsumer("hermes", instanceSrc)).Inference)
}

// A consumer that is not RUNNING is left alone. This is deliberate: forcing a
// failing app back to INITIALIZING fights whatever is broken, and the self-healing
// pass owns that case. The assertion documents the contract rather than blessing
// it silently.
func TestInferenceChange_LeavesNonRunningConsumerAlone(t *testing.T) {
	orch, _ := propagationHarness(t)
	require.NoError(t, orch.graph.SetActualStatus("apps-hermes", graph.StatusError, "boom"))
	configureInstance(t, orch, "http://three.example.test/v1", "model-c")

	out := orch.buildIntegrations("hermes", inferenceConsumer("hermes", instanceSrc))

	require.Len(t, out.Inference, 1)
	assert.Equal(t, bindings.ProviderKindSetting, out.Inference[0].Kind)
	assert.Equal(t, graph.StatusError, mustNode(t, orch, "apps-hermes").ActualStatus,
		"a failed consumer is not forced; the self-healing pass owns that case")
}
