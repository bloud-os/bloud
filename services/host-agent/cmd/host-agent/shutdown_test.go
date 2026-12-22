// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/bloud-os/bloud/services/host-agent/internal/api"
	"github.com/bloud-os/bloud/services/host-agent/internal/db"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/graph"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/orchestrator"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// shutdownOrderTracker records the stop order and whether the database was
// still open at each step, which is how the sequence is witnessed.
type shutdownOrderTracker struct {
	mu     sync.Mutex
	steps  []string
	dbOpen []bool
}

func (tr *shutdownOrderTracker) record(step string, database *sql.DB) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.steps = append(tr.steps, step)
	err := database.Ping()
	tr.dbOpen = append(tr.dbOpen, err == nil)
}

// recordingDrainer and recordingStopper stand in for the real collaborators
// so the order test records calls instead of running them.
type recordingDrainer struct {
	tr       *shutdownOrderTracker
	database *sql.DB
}

func (d recordingDrainer) Shutdown(_ context.Context) error {
	d.tr.record("http", d.database)
	return nil
}

type recordingStopper struct {
	tr       *shutdownOrderTracker
	database *sql.DB
}

func (s recordingStopper) Stop() {
	s.tr.record("pass", s.database)
}

// The stop order is fixed: HTTP drains first, then the intent loop stops and
// waits for the active pass, and the database closes last.
func TestShutdownAgentServerStopsInOrder(t *testing.T) {
	database, err := db.InitDB(t.TempDir())
	require.NoError(t, err)

	tr := &shutdownOrderTracker{}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	shutdownAgentServer(recordingDrainer{tr: tr, database: database}, recordingStopper{tr: tr, database: database}, database, logger)

	assert.Equal(t, []string{"http", "pass"}, tr.steps,
		"the HTTP server drains before the intent loop stops")
	for i, open := range tr.dbOpen {
		assert.True(t, open, "the database must still be open while step %q runs", tr.steps[i])
	}
	err = database.Ping()
	assert.Error(t, err, "the database closes after the server stop and the pass")
}

// blockingPinger holds the health probe until released, so a request is in
// flight while the real shutdown runs.
type blockingPinger struct {
	release chan struct{}
}

func (p blockingPinger) Ping(ctx context.Context) error {
	select {
	case <-p.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func freeTestPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := l.Addr().(*net.TCPAddr).Port
	require.NoError(t, l.Close())
	return port
}

func waitForListener(t *testing.T, port int) {
	t.Helper()
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	deadline := time.Now().Add(2 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", addr, 50*time.Millisecond)
		if err == nil {
			require.NoError(t, conn.Close())
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("server never listened on %s", addr)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// The real sequence: an in-flight request completes during the drain, the
// listener refuses new connections afterwards, the intent loop has stopped
// (its active pass waited for), and the database is closed.
func TestShutdownAgentServerRealSequence(t *testing.T) {
	database, err := db.InitDB(t.TempDir())
	require.NoError(t, err)

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	orch := orchestrator.NewOrchestrator(
		graph.New(graph.NewMapRepository()),
		nil,
		nil,
		"",
		logger,
		orchestrator.OrchestratorConfig{},
	)
	go orch.Start(context.Background())

	release := make(chan struct{})
	port := freeTestPort(t)
	server := api.NewServer(database, api.ServerConfig{
		Port:          port,
		AppsDir:       t.TempDir(),
		DataDir:       t.TempDir(),
		RuntimeHealth: blockingPinger{release: release},
		Orchestrator:  orch,
	}, logger)
	go func() { _ = server.Start() }()
	waitForListener(t, port)

	// In-flight request: /api/health blocks in the runtime probe.
	resCh := make(chan int, 1)
	go func() {
		resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/api/health", port))
		if err != nil {
			resCh <- 0
			return
		}
		defer func() { _ = resp.Body.Close() }()
		resCh <- resp.StatusCode
	}()

	time.Sleep(100 * time.Millisecond)
	go func() {
		time.Sleep(200 * time.Millisecond)
		close(release)
	}()

	shutdownAgentServer(server, orch, database, logger)

	// The in-flight request completed during the drain.
	select {
	case code := <-resCh:
		assert.Equal(t, http.StatusOK, code)
	case <-time.After(time.Second):
		t.Fatal("the in-flight request never completed")
	}

	// New connections are refused after the shutdown.
	_, err = http.Get(fmt.Sprintf("http://127.0.0.1:%d/api/health", port))
	require.Error(t, err, "a new connection must be refused after shutdown")

	// The intent loop stopped, which means its active pass finished, and the
	// database closed after that.
	assert.True(t, orch.Stopped(), "the intent loop must have stopped")
	err = database.Ping()
	assert.Error(t, err, "the database must be closed after the stop sequence")
}
