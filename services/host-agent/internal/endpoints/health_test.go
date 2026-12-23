// SPDX-License-Identifier: AGPL-3.0-only

package endpoints

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProbeRecordsHTTPFailure(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer upstream.Close()

	r, _ := newReader(t)
	require.NoError(t, r.Save(Endpoint{ID: "embed", Name: "Embedder", BaseURL: upstream.URL + "/v1"}))

	health, cause := r.Probe(context.Background(), "embed")
	assert.Equal(t, HealthFailed, health)
	assert.Contains(t, cause, "500")

	got, ok := r.Find("embed")
	require.True(t, ok)
	assert.Equal(t, HealthFailed, got.Health)
	assert.Contains(t, got.HealthError, "500")
}

func TestProbeRecordsConnectionFailure(t *testing.T) {
	r, _ := newReader(t)
	require.NoError(t, r.Save(Endpoint{ID: "down", Name: "Down", BaseURL: "http://127.0.0.1:1/v1"}))

	health, cause := r.Probe(context.Background(), "down")
	assert.Equal(t, HealthFailed, health)
	assert.Contains(t, cause, "connection failure")
}

func TestProbeRecordsTimeout(t *testing.T) {
	block := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-block
	}))
	defer func() {
		close(block)
		upstream.Close()
	}()

	r, _ := newReader(t)
	require.NoError(t, r.Save(Endpoint{ID: "slow", Name: "Slow", BaseURL: upstream.URL + "/v1"}))

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	health, cause := r.Probe(ctx, "slow")
	assert.Equal(t, HealthFailed, health)
	assert.Contains(t, cause, "timeout")
}

func TestProbeRecordsBodyTimeout(t *testing.T) {
	block := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-block
	}))
	defer func() {
		close(block)
		upstream.Close()
	}()

	r, _ := newReader(t)
	require.NoError(t, r.Save(Endpoint{ID: "stall", Name: "Stall", BaseURL: upstream.URL + "/v1"}))

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	health, cause := r.Probe(ctx, "stall")
	assert.Equal(t, HealthFailed, health)
	assert.Contains(t, cause, "timeout")

	got, ok := r.Find("stall")
	require.True(t, ok)
	assert.Equal(t, HealthFailed, got.Health)
	assert.Contains(t, got.HealthError, "timeout")
}

func TestProbeCapabilityChecksEmbeddingsRoute(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[]}`))
		case "/v1/embeddings":
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			var body struct {
				Model string `json:"model"`
				Input string `json:"input"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Model != "m" || body.Input == "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()

	r, _ := newReader(t)
	require.NoError(t, r.Save(Endpoint{ID: "embed", Name: "Embedder", BaseURL: upstream.URL + "/v1"}))
	require.NoError(t, r.SaveAPIKey("embed", "sk-test"))

	health, cause := r.ProbeCapability(context.Background(), "embed", ContractEmbeddings, "m")
	assert.Equal(t, HealthFailed, health)
	assert.Contains(t, cause, "500")

	got, ok := r.Find("embed")
	require.True(t, ok)
	assert.Equal(t, HealthFailed, got.Health)
	assert.Contains(t, got.HealthError, "500")
}

func TestMarkSuspectDoesNotDowngradeFailure(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer upstream.Close()

	r, _ := newReader(t)
	require.NoError(t, r.Save(Endpoint{ID: "ep", Name: "One", BaseURL: upstream.URL + "/v1"}))

	require.NoError(t, r.SetHealth("ep", HealthFailed, "HTTP 500"))
	require.NoError(t, r.MarkSuspect("ep", "consumer failed"))
	got, _ := r.Health("ep")
	assert.Equal(t, HealthFailed, got)

	require.NoError(t, r.SetHealth("ep", HealthHealthy, ""))
	require.NoError(t, r.MarkSuspect("ep", "consumer failed"))
	got, cause := r.Health("ep")
	assert.Equal(t, HealthSuspect, got)
	assert.Contains(t, cause, "consumer failed")

	require.NoError(t, r.SetDiscovery("ep", []string{"m"}, ""))
	got, cause = r.Health("ep")
	assert.Equal(t, HealthHealthy, got)
	assert.Empty(t, cause)
}

func TestSetDiscoveryKeepsFailedCapabilityYetUnhealthy(t *testing.T) {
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

	r, _ := newReader(t)
	require.NoError(t, r.Save(Endpoint{ID: "embed", Name: "Embedder", BaseURL: upstream.URL + "/v1"}))
	require.NoError(t, r.SetSelection(ContractEmbeddings, Selection{EndpointID: "embed", Model: "m"}))
	require.NoError(t, r.SetHealth("embed", HealthFailed, "HTTP 500"))

	require.NoError(t, r.SetDiscovery("embed", []string{"m"}, ""))

	health, cause := r.Health("embed")
	assert.Equal(t, HealthFailed, health, "a model list success must not clear a failed capability probe")
	assert.Contains(t, cause, "500")
}

func TestSetDiscoveryProbesSelectedCapabilityBeforeHealthy(t *testing.T) {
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

	r, _ := newReader(t)
	require.NoError(t, r.Save(Endpoint{ID: "embed", Name: "Embedder", BaseURL: upstream.URL + "/v1"}))
	require.NoError(t, r.SetSelection(ContractEmbeddings, Selection{EndpointID: "embed", Model: "m"}))
	require.NoError(t, r.SetHealth("embed", HealthSuspect, "consumer failed"))

	require.NoError(t, r.SetDiscovery("embed", []string{"m"}, ""))

	health, cause := r.Health("embed")
	assert.Equal(t, HealthFailed, health, "a model list success must probe selected capabilities")
	assert.Contains(t, cause, "500")
}

// failingSettingsStore is a settings store whose reads fail, so a probe sees a
// selection read error the way a transient database failure produces one.
type failingSettingsStore struct{}

func (failingSettingsStore) Get(string) (string, error) {
	return "", errors.New("settings unavailable")
}

func (failingSettingsStore) Set(string, string) error {
	return errors.New("settings unavailable")
}

func TestProbeSelectionsKeepsExistingHealthOnSelectionReadError(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer upstream.Close()

	r, _ := newReader(t)
	require.NoError(t, r.Save(Endpoint{ID: "embed", Name: "Embedder", BaseURL: upstream.URL + "/v1"}))
	require.NoError(t, r.SetSelection(ContractEmbeddings, Selection{EndpointID: "embed", Model: "m"}))
	require.NoError(t, r.SetHealth("embed", HealthFailed, "HTTP 500"))
	r.settings = failingSettingsStore{}

	health, cause := r.ProbeSelections(context.Background(), "embed")
	assert.NotEqual(t, HealthHealthy, health, "a selection read error must not record healthy")

	got, gotCause := r.Health("embed")
	assert.Equal(t, HealthFailed, got, "a selection read error must preserve an existing failure")
	assert.Equal(t, "HTTP 500", gotCause)
	assert.Equal(t, got, health)
	assert.Equal(t, gotCause, cause)
}

func TestProbeSelectionsDoesNotRecordFailureWhenParentContextCanceled(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer upstream.Close()

	r, _ := newReader(t)
	require.NoError(t, r.Save(Endpoint{ID: "embed", Name: "Embedder", BaseURL: upstream.URL + "/v1"}))
	require.NoError(t, r.SetHealth("embed", HealthHealthy, ""))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	health, _ := r.ProbeSelections(ctx, "embed")
	assert.NotEqual(t, HealthFailed, health, "a canceled parent context is not an endpoint failure")

	got, cause := r.Health("embed")
	assert.Equal(t, HealthHealthy, got)
	assert.Empty(t, cause)
}

func TestProbeSelectionsDoesNotRecordHealthyBeforeFinalProbe(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/embeddings":
			close(started)
			<-release
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[]}`))
		}
	}))
	defer upstream.Close()

	r, _ := newReader(t)
	require.NoError(t, r.Save(Endpoint{ID: "embed", Name: "Embedder", BaseURL: upstream.URL + "/v1"}))
	require.NoError(t, r.SetSelection(ContractEmbeddings, Selection{EndpointID: "embed", Model: "m"}))
	require.NoError(t, r.SetHealth("embed", HealthFailed, "HTTP 500"))

	result := make(chan string, 1)
	go func() {
		health, _ := r.ProbeSelections(context.Background(), "embed")
		result <- health
	}()

	<-started
	health, _ := r.Health("embed")
	assert.NotEqual(t, HealthHealthy, health, "a multi-probe sequence must not settle on success before the last probe")

	close(release)
	assert.Equal(t, HealthFailed, <-result)
}

func TestProbeSelectionsPreservesExistingHealthWhenCanceledDuringCapabilityProbe(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/embeddings":
			close(started)
			<-release
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[]}`))
		}
	}))
	defer upstream.Close()

	r, _ := newReader(t)
	require.NoError(t, r.Save(Endpoint{ID: "embed", Name: "Embedder", BaseURL: upstream.URL + "/v1"}))
	require.NoError(t, r.SetSelection(ContractEmbeddings, Selection{EndpointID: "embed", Model: "m"}))
	require.NoError(t, r.SetHealth("embed", HealthFailed, "HTTP 500"))

	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan string, 1)
	go func() {
		health, _ := r.ProbeSelections(ctx, "embed")
		result <- health
	}()

	<-started
	cancel()
	health := <-result
	close(release)
	assert.NotEqual(t, HealthHealthy, health, "a canceled capability probe must not record healthy")

	got, cause := r.Health("embed")
	assert.Equal(t, HealthFailed, got, "a canceled capability probe must preserve existing health")
	assert.Equal(t, "HTTP 500", cause)
}
