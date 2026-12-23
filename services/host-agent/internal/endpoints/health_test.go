// SPDX-License-Identifier: AGPL-3.0-only

package endpoints

import (
	"context"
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

func TestMarkSuspectDoesNotDowngradeFailure(t *testing.T) {
	r, _ := newReader(t)
	require.NoError(t, r.Save(Endpoint{ID: "ep", Name: "One", BaseURL: "https://one.example.com/v1"}))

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
