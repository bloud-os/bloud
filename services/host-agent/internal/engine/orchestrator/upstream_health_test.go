// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/endpoints"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/graph"
)

func embeddingConsumer(id string) *catalog.App {
	return &catalog.App{
		CatalogID: id,
		Integrations: map[string]catalog.Integration{
			"embeddings": {Compatible: []catalog.CompatibleApp{{Source: catalog.SettingProviderSource, Default: true}}},
		},
	}
}

func TestAnnotateUpstreamFailureNamesEndpointAndCause(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer upstream.Close()

	appStore := NewFakeAppStore()
	install(t, appStore, "hindsight", nil)
	orch, _ := bindingsOrchestrator(t, appStore, embeddingConsumer("hindsight"))
	pointCapability(t, orch, endpoints.ContractEmbeddings, "embed", "Embedder", upstream.URL+"/v1", "m")

	got := orch.annotateUpstreamFailure("hindsight", errors.New("gate probe failed"))
	require.Error(t, got)
	assert.Contains(t, got.Error(), "embeddings")
	assert.Contains(t, got.Error(), "Embedder")
	assert.Contains(t, got.Error(), "500")
	assert.Contains(t, got.Error(), "gate probe failed")

	health, cause := orch.ai.Health("embed")
	assert.Equal(t, endpoints.HealthFailed, health)
	assert.Contains(t, cause, "500")
}

func TestAnnotateUpstreamFailureMarksSuspectWhenProbePasses(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer upstream.Close()

	appStore := NewFakeAppStore()
	install(t, appStore, "hindsight", nil)
	orch, _ := bindingsOrchestrator(t, appStore, embeddingConsumer("hindsight"))
	pointCapability(t, orch, endpoints.ContractEmbeddings, "embed", "Embedder", upstream.URL+"/v1", "m")

	got := orch.annotateUpstreamFailure("hindsight", errors.New("gate probe failed"))
	require.Error(t, got)
	assert.Equal(t, "gate probe failed", got.Error())

	health, cause := orch.ai.Health("embed")
	assert.Equal(t, endpoints.HealthSuspect, health)
	assert.Contains(t, cause, "hindsight")
}

func TestBlockedDependentSaysItIsWaitingOnFailedDependency(t *testing.T) {
	to := newTestOrchestrator()
	require.NoError(t, to.g.AddNode("a"))
	require.NoError(t, to.g.AddNode("b"))
	require.NoError(t, to.g.AddEdge("b", "a"))
	require.NoError(t, to.g.SetTargetStatus("a", graph.StatusRunning))
	require.NoError(t, to.g.SetTargetStatus("b", graph.StatusRunning))
	require.NoError(t, to.g.SetActualStatus("a", graph.StatusError, "upstream embeddings endpoint returned 500"))

	require.NoError(t, to.orch.Reconcile(context.Background()))

	nodeB, err := to.g.GetNode("b")
	require.NoError(t, err)
	require.NotNil(t, nodeB)
	assert.Equal(t, graph.StatusInitializing, nodeB.ActualStatus, "blocked is not a failure")
	assert.Contains(t, nodeB.Error, "waiting on failed dependency a")
}
