// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/bloud-os/bloud/pkg/appclient"
	"github.com/bloud-os/bloud/services/host-agent/internal/api"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/db"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/graph"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/orchestrator"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStartupGateExceedsNodePhaseBudget pins the coupling that keeps a slow but
// healthy boot from being reported as a failure.
//
// Each configurator phase of a node runs under DefaultAppPhaseBudget. The
// startup gate is the wall-clock limit on reporting the whole first convergence
// pass. A trip is no longer fatal (the API stays up and reports unhealthy), but
// it still produces a false verdict if the gate sat at or below the per-node
// budget: one node spending its entire budget would make a healthy boot report
// "did not converge". The gate has to sit above the budget with room for the
// other levels that converge in the same window.
func TestStartupGateExceedsNodePhaseBudget(t *testing.T) {
	if systemConvergenceTimeout <= orchestrator.DefaultAppPhaseBudget {
		t.Fatalf(
			"startup gate %s must exceed the per-node phase budget %s: one node spending its full budget would report a healthy boot as failed",
			systemConvergenceTimeout, orchestrator.DefaultAppPhaseBudget)
	}
	// The gate is expressed in terms of MaxWaitBudget, and the phase budget is
	// now defined tighter than that (configurator.PhaseBudget). The gate only
	// has to clear the tighter of the two, so this asserts against both: the
	// library ceiling any declared wait is bounded by, and the framework
	// ceiling each phase is bounded by.
	if systemConvergenceTimeout <= appclient.MaxWaitBudget {
		t.Fatalf(
			"startup gate %s must exceed appclient.MaxWaitBudget %s, the ceiling on any single declared wait",
			systemConvergenceTimeout, appclient.MaxWaitBudget)
	}
	if orchestrator.DefaultAppPhaseBudget > appclient.MaxWaitBudget {
		t.Fatalf(
			"phase budget %s must not exceed appclient.MaxWaitBudget %s, or a declared wait could fit the phase but not the library ceiling",
			orchestrator.DefaultAppPhaseBudget, appclient.MaxWaitBudget)
	}
}

// ---- The startup verdicts ----

// systemAppMetadata is a minimal catalog entry the loader accepts; one copy is
// written as a system app and one as a user app.
const systemAppMetadata = `name: %s
displayName: %s
description: A test application
category: testing
version: 1.0.0
isSystem: %t
`

// startupTestServer builds a real api.Server over a real SQLite database so
// the convergence verdict runs against the same shapes production wires.
func startupTestServer(t *testing.T, logger *slog.Logger, ready chan struct{}, pinger runtimePingStub, systemApps []string) (*api.Server, *store.AppStore) {
	t.Helper()

	database, err := db.InitDB(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { _ = database.Close() })

	appsDir := t.TempDir()
	for i, name := range systemApps {
		dir := filepath.Join(appsDir, name)
		require.NoError(t, os.MkdirAll(dir, 0755))
		_ = i
		body := fmt.Sprintf(systemAppMetadata, name, name, true)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "metadata.yaml"), []byte(body), 0644))
	}

	cache := catalog.NewMemoryCache()
	require.NoError(t, cache.Refresh(catalog.NewLoader(appsDir)))

	appStore := store.NewAppStore(database)

	orch := orchestrator.NewOrchestrator(
		graph.New(graph.NewMapRepository()),
		nil,
		cache,
		"",
		logger,
		orchestrator.OrchestratorConfig{},
	)
	if ready != nil {
		// A started orchestrator with nothing to converge closes its ready
		// channel after the first (stub) pass; an unstarted one never does.
		go orch.Start(context.Background())
	}

	server := api.NewServer(database, api.ServerConfig{
		Gate:          ready,
		RuntimeHealth: pinger,
		AppStore:      appStore,
		CatalogCache:  cache,
		Orchestrator:  orch,
		AppsDir:       appsDir,
		DataDir:       t.TempDir(),
	}, logger)
	return server, appStore
}

// runtimePingStub is the container-runtime probe stand-in.
type runtimePingStub struct {
	err error
}

func (p runtimePingStub) Ping(_ context.Context) error { return p.err }

func infoLogger(buf *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(buf, &slog.HandlerOptions{Level: slog.LevelInfo}))
}

// A timeout reports a timeout, and never logs success: the first pass simply
// had not landed inside the window.
func TestStartupConvergence_TimeoutIsNotSuccess(t *testing.T) {
	var logBuf bytes.Buffer
	logger := infoLogger(&logBuf)

	// An unstarted orchestrator never reports ready, and a tiny window makes
	// the timeout arrive in milliseconds instead of the full startup budget.
	server, _ := startupTestServer(t, logger, nil, runtimePingStub{}, nil)

	outcome := reportSystemConvergence(context.Background(), server, logger, 50*time.Millisecond)

	assert.Equal(t, convergenceTimedOut, outcome)
	assert.Contains(t, logBuf.String(), "did not converge")
	assert.NotContains(t, logBuf.String(), "converged successfully",
		"a timeout must not log success")
}

// A first pass that landed with an unhealthy control plane reports a failure.
func TestStartupConvergence_UnhealthyReportsFailure(t *testing.T) {
	var logBuf bytes.Buffer
	logger := infoLogger(&logBuf)

	ready := make(chan struct{})
	server, _ := startupTestServer(t, logger, ready, runtimePingStub{err: fmt.Errorf("podman socket refused")}, nil)
	go func() { close(ready) }()
	waitOrReady(t, server.OrchestratorReady(), "the orchestrator ready channel")

	outcome := reportSystemConvergence(context.Background(), server, logger, 5*time.Second)

	assert.Equal(t, convergenceFailed, outcome)
	assert.NotContains(t, logBuf.String(), "converged successfully")
}

// waitOrReady fails the test instead of hanging when a signal never lands.
func waitOrReady(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

// A first pass that landed with a system app in ERROR is a failed bootstrap,
// even though the control plane itself is healthy: the log names the apps.
func TestStartupConvergence_SystemAppNotReadyReportsFailure(t *testing.T) {
	var logBuf bytes.Buffer
	logger := infoLogger(&logBuf)

	ready := make(chan struct{})
	server, appStore := startupTestServer(t, logger, ready, runtimePingStub{}, []string{"authentik", "traefik"})

	// Record the system apps and put one in ERROR, the failed-bootstrap shape.
	require.NoError(t, appStore.Install("authentik", "authentik", "1.0", nil, &store.InstallOptions{IsSystem: true}))
	require.NoError(t, appStore.UpdateStatus("authentik", store.AppStatusError))
	require.NoError(t, appStore.Install("traefik", "traefik", "1.0", nil, &store.InstallOptions{IsSystem: true}))
	require.NoError(t, appStore.UpdateStatus("traefik", store.AppStatusRunning))

	go func() { close(ready) }()
	waitOrReady(t, server.OrchestratorReady(), "the orchestrator ready channel")

	outcome := reportSystemConvergence(context.Background(), server, logger, 5*time.Second)

	assert.Equal(t, convergenceFailed, outcome)
	assert.Contains(t, logBuf.String(), "authentik", "the log must name the app that is not RUNNING")
	assert.NotContains(t, logBuf.String(), "converged successfully")
}

// The healthy converged shape reports success.
func TestStartupConvergence_AllSystemAppsRunningReportsConverged(t *testing.T) {
	var logBuf bytes.Buffer
	logger := infoLogger(&logBuf)

	ready := make(chan struct{})
	server, appStore := startupTestServer(t, logger, ready, runtimePingStub{}, []string{"authentik", "traefik"})

	for _, name := range []string{"authentik", "traefik"} {
		require.NoError(t, appStore.Install(name, name, "1.0", nil, &store.InstallOptions{IsSystem: true}))
		require.NoError(t, appStore.UpdateStatus(name, store.AppStatusRunning))
	}

	go func() { close(ready) }()
	waitOrReady(t, server.OrchestratorReady(), "the orchestrator ready channel")

	outcome := reportSystemConvergence(context.Background(), server, logger, 5*time.Second)

	assert.Equal(t, convergenceConverged, outcome)
	assert.Contains(t, logBuf.String(), "converged successfully")
}
