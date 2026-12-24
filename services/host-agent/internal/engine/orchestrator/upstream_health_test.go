// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/pkg/appclient"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/endpoints"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/graph"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/bloud-os/bloud/services/host-agent/internal/testdb"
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

func TestAnnotateUpstreamFailureProbesEmbeddingsRoute(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/embeddings" {
			if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer sk-test" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			var body struct {
				Model string `json:"model"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Model != "m" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer upstream.Close()

	appStore := NewFakeAppStore()
	install(t, appStore, "hindsight", nil)
	orch, _ := bindingsOrchestrator(t, appStore, embeddingConsumer("hindsight"))
	pointCapability(t, orch, endpoints.ContractEmbeddings, "embed", "Embedder", upstream.URL+"/v1", "m")
	require.NoError(t, orch.ai.SaveAPIKey("embed", "sk-test"))

	got := orch.annotateUpstreamFailure("hindsight", errors.New("gate probe failed"))
	require.Error(t, got)
	assert.Contains(t, got.Error(), "embeddings")
	assert.Contains(t, got.Error(), "Embedder")
	assert.Contains(t, got.Error(), upstream.URL+"/v1")
	assert.Contains(t, got.Error(), "500")
	assert.Contains(t, got.Error(), "gate probe failed")

	health, cause := orch.ai.Health("embed")
	assert.Equal(t, endpoints.HealthFailed, health)
	assert.Contains(t, cause, "500")
}

func TestAnnotateUpstreamFailureClassifiesConsumerEndpointError(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer upstream.Close()

	appStore := NewFakeAppStore()
	install(t, appStore, "hindsight", nil)
	orch, _ := bindingsOrchestrator(t, appStore, embeddingConsumer("hindsight"))
	pointCapability(t, orch, endpoints.ContractEmbeddings, "embed", "Embedder", upstream.URL+"/v1", "m")

	got := orch.annotateUpstreamFailure("hindsight", &appclient.HTTPError{
		Name:   "hindsight",
		Method: http.MethodPost,
		URL:    upstream.URL + "/v1/embeddings",
		Status: http.StatusInternalServerError,
		Body:   []byte("upstream exploded"),
	})
	require.Error(t, got)
	assert.Contains(t, got.Error(), "Embedder")
	assert.Contains(t, got.Error(), "500")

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
	assert.Contains(t, got.Error(), "embeddings")
	assert.Contains(t, got.Error(), "Embedder")
	assert.Contains(t, got.Error(), upstream.URL+"/v1")
	assert.Contains(t, got.Error(), "consumer hindsight failed: gate probe failed")
	assert.Contains(t, got.Error(), "suspect")

	health, cause := orch.ai.Health("embed")
	assert.Equal(t, endpoints.HealthSuspect, health)
	assert.Contains(t, cause, "hindsight")
}

func TestUpstreamHealthRecoversAfterConsumerSucceeds(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer upstream.Close()

	appStore := NewFakeAppStore()
	install(t, appStore, "hindsight", nil)
	g := graph.New(graph.NewMapRepository())
	require.NoError(t, g.AddNode("hindsight"))
	require.NoError(t, g.SetTargetStatus("hindsight", graph.StatusRunning))
	require.NoError(t, g.SetActualStatus("hindsight", graph.StatusInitializing, ""))

	cache := NewFakeCatalogCache()
	cache.AddApp(embeddingConsumer("hindsight"))
	secrets := newFakeSecrets()
	extStore := store.NewExternalAppStore(testdb.SetupTestDB(t))
	cfg := &switchableConfigurator{node: "hindsight"}
	registry := new(MockConfiguratorRegistry)
	registry.On("Get", mock.Anything).Return(cfg).Maybe()
	orch := NewOrchestrator(g, registry, cache, t.TempDir(), newTestLogger(), OrchestratorConfig{
		Tuning: TuningConfig{HealthCheckTimeout: 100 * time.Millisecond},
		Stores: StoresConfig{AppStore: appStore, Secrets: secrets, ExternalApps: extStore},
	})
	orch.settings = newFakeSettings()
	orch.ai = endpoints.New(orch.settings, extStore, secrets)
	pointCapability(t, orch, endpoints.ContractEmbeddings, "embed", "Embedder", upstream.URL+"/v1", "m")

	require.NoError(t, orch.ai.SetHealth("embed", endpoints.HealthFailed, "HTTP 500"))
	require.NoError(t, orch.Reconcile(context.Background()))
	health, cause := orch.ai.Health("embed")
	assert.Equal(t, endpoints.HealthHealthy, health, "a successful full lifecycle clears the failure")
	assert.Empty(t, cause)

	require.NoError(t, orch.ai.MarkSuspect("embed", "consumer hindsight failed"))
	require.NoError(t, orch.Reconcile(context.Background()))
	health, cause = orch.ai.Health("embed")
	assert.Equal(t, endpoints.HealthHealthy, health, "a successful resync clears the suspect signal")
	assert.Empty(t, cause)
}

func TestUpstreamHealthStaysFailedWhenRecoveryProbeFails(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer upstream.Close()

	appStore := NewFakeAppStore()
	install(t, appStore, "hindsight", nil)
	g := graph.New(graph.NewMapRepository())
	require.NoError(t, g.AddNode("hindsight"))
	require.NoError(t, g.SetTargetStatus("hindsight", graph.StatusRunning))
	require.NoError(t, g.SetActualStatus("hindsight", graph.StatusInitializing, ""))

	cache := NewFakeCatalogCache()
	cache.AddApp(embeddingConsumer("hindsight"))
	secrets := newFakeSecrets()
	extStore := store.NewExternalAppStore(testdb.SetupTestDB(t))
	cfg := &switchableConfigurator{node: "hindsight"}
	registry := new(MockConfiguratorRegistry)
	registry.On("Get", mock.Anything).Return(cfg).Maybe()
	orch := NewOrchestrator(g, registry, cache, t.TempDir(), newTestLogger(), OrchestratorConfig{
		Tuning: TuningConfig{HealthCheckTimeout: 100 * time.Millisecond},
		Stores: StoresConfig{AppStore: appStore, Secrets: secrets, ExternalApps: extStore},
	})
	orch.settings = newFakeSettings()
	orch.ai = endpoints.New(orch.settings, extStore, secrets)
	pointCapability(t, orch, endpoints.ContractEmbeddings, "embed", "Embedder", upstream.URL+"/v1", "m")

	require.NoError(t, orch.ai.SetHealth("embed", endpoints.HealthFailed, "HTTP 500"))
	require.NoError(t, orch.Reconcile(context.Background()))
	health, cause := orch.ai.Health("embed")
	assert.Equal(t, endpoints.HealthFailed, health, "a consumer success must not clear a still-failing endpoint")
	assert.Contains(t, cause, "500")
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

func TestRecheckUpstreamHealthProbesEverySelectedCapability(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/embeddings":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[]}`))
		}
	}))
	defer upstream.Close()

	appStore := NewFakeAppStore()
	install(t, appStore, "hermes", nil)
	orch, _ := bindingsOrchestrator(t, appStore, inferenceConsumer("hermes", instanceSrc))
	pointCapability(t, orch, endpoints.ContractInference, "shared", "Shared", upstream.URL+"/v1", "chat")
	require.NoError(t, orch.ai.SetSelection(endpoints.ContractEmbeddings, endpoints.Selection{EndpointID: "shared", Model: "embed"}))
	require.NoError(t, orch.ai.SetHealth("shared", endpoints.HealthFailed, "HTTP 500"))

	orch.recheckUpstreamHealth("hermes")

	health, cause := orch.ai.Health("shared")
	assert.Equal(t, endpoints.HealthFailed, health, "an inference success must not hide a failing embeddings selection")
	assert.Contains(t, cause, "500")
}
