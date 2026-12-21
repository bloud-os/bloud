// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// shutdownPinger blocks the runtime probe until the test releases it, so a
// request is demonstrably in flight while the shutdown runs. The probe budget
// bounds it: a pinger that ignores its context cannot hold the test open.
type shutdownPinger struct {
	release chan struct{}
}

func (p shutdownPinger) Ping(ctx context.Context) error {
	select {
	case <-p.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// freeTestPort reserves a port the kernel will not hand to another test.
func freeTestPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := l.Addr().(*net.TCPAddr).Port
	require.NoError(t, l.Close())
	return port
}

// waitForListener polls until the server accepts connections.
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

func newShutdownTestServer(t *testing.T, pinger shutdownPinger) (*Server, int) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "shutdown.db")
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, initTestDB(db))

	port := freeTestPort(t)
	cfg := ServerConfig{
		Port:          port,
		AppsDir:       t.TempDir(),
		DataDir:       t.TempDir(),
		RuntimeHealth: pinger,
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	srv := NewServer(db, cfg, logger)
	go func() { _ = srv.Start() }()
	waitForListener(t, port)
	return srv, port
}

// A shutdown drains the in-flight request and then refuses new connections.
func TestServerShutdownStopsListenerAndDrainsRequest(t *testing.T) {
	release := make(chan struct{})
	srv, port := newShutdownTestServer(t, shutdownPinger{release: release})

	// The request is in flight: /api/health blocks in the runtime probe.
	type outcome struct {
		code int
		err  error
	}
	resCh := make(chan outcome, 1)
	go func() {
		resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/api/health", port))
		if err != nil {
			resCh <- outcome{err: err}
			return
		}
		defer func() { _ = resp.Body.Close() }()
		resCh <- outcome{code: resp.StatusCode}
	}()

	// Let the request land in flight, then shut down. The shutdown must wait
	// for it; release the probe shortly after the shutdown starts.
	time.Sleep(100 * time.Millisecond)
	go func() {
		time.Sleep(200 * time.Millisecond)
		close(release)
	}()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, srv.Shutdown(shutdownCtx))

	// The in-flight request completed during the drain.
	select {
	case res := <-resCh:
		require.NoError(t, res.err)
		assert.Equal(t, http.StatusOK, res.code)
	case <-time.After(time.Second):
		t.Fatal("the in-flight request never completed")
	}

	// After the shutdown a new connection is refused.
	_, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/api/health", port))
	require.Error(t, err, "a new connection must be refused after shutdown")
}

// A shutdown that runs out of time returns the deadline error instead of
// waiting forever.
func TestServerShutdownHonorsDeadline(t *testing.T) {
	release := make(chan struct{}) // never released before the deadline fires
	srv, port := newShutdownTestServer(t, shutdownPinger{release: release})

	resCh := make(chan struct{}, 1)
	go func() {
		resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/api/health", port))
		if err == nil {
			_ = resp.Body.Close()
		}
		resCh <- struct{}{}
	}()

	time.Sleep(100 * time.Millisecond)

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	err := srv.Shutdown(shutdownCtx)
	require.ErrorIs(t, err, context.DeadlineExceeded)

	// The in-flight request is still bounded by the probe budget, not by the
	// shutdown deadline; release it so the goroutine cannot outlive the test.
	close(release)
	select {
	case <-resCh:
	case <-time.After(5 * time.Second):
		t.Fatal("the in-flight request never completed after release")
	}
}
