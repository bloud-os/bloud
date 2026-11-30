// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/graph"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/orchestrator"
	"github.com/bloud-os/bloud/services/host-agent/internal/testdb"
)

func newMinimalOrchestrator(t *testing.T) *orchestrator.Orchestrator {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	registry := configurator.NewRegistry(logger, configurator.Deps{})
	return orchestrator.NewOrchestrator(
		graph.New(graph.NewMapRepository()),
		registry,
		nil, // no catalog: minimal wiring
		t.TempDir(),
		logger,
		orchestrator.OrchestratorConfig{},
	)
}

// CheckSystemHealth must not report healthy when the orchestrator's intent
// loop has exited: every Submit answers 202 while nothing reconciles, and
// the old db.Ping()-only check was blind to it.
func TestCheckSystemHealth_SeesDeadOrchestratorLoop(t *testing.T) {
	db := testdb.SetupTestDB(t)
	orch := newMinimalOrchestrator(t)
	srv := &Server{db: db, orch: orch}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	returned := make(chan struct{})
	go func() {
		orch.Start(ctx)
		close(returned)
	}()
	<-orch.Ready()

	require.NoError(t, srv.CheckSystemHealth(), "a running loop is healthy")

	cancel()
	select {
	case <-returned:
	case <-time.After(10 * time.Second):
		t.Fatal("orchestrator loop did not exit after cancel")
	}

	err := srv.CheckSystemHealth()
	require.Error(t, err, "a dead loop must fail the health check")
	assert.Contains(t, err.Error(), "orchestrator")
}

// The shared check has to fail closed on a missing handle too: a nil database is
// not a healthy instance, and the HTTP endpoint must not answer 200 for one.
func TestCheckSystemHealth_NoDatabase(t *testing.T) {
	err := checkSystemHealth(nil, nil, nil)
	require.Error(t, err, "a server with no database is not healthy")
	assert.Contains(t, err.Error(), "no database connection")
}

// pinger is the container-runtime probe as a test double: healthy answers, and a
// failing one reports the shape of the error a missing socket produces.
type pinger struct{ err error }

func (p pinger) Ping(context.Context) error { return p.err }

// A runtime that cannot answer is the failure the health surface was blind to.
// Everything else about the process is fine: the loop is alive, the database
// answers, and nothing can be converged because there is no Podman to converge
// with. A dead intent loop was already visible; a dead socket was not.
func TestCheckSystemHealth_SeesDeadContainerRuntime(t *testing.T) {
	db := testdb.SetupTestDB(t)

	err := checkSystemHealth(nil, db, pinger{err: errors.New("dial unix /run/user/1000/podman/podman.sock: connect: no such file")})
	require.Error(t, err, "a runtime that cannot answer must fail the health check")
	assert.Contains(t, err.Error(), "container runtime unreachable")
	assert.NotContains(t, err.Error(), "no database connection", "the database is up in this case")

	require.NoError(t, checkSystemHealth(nil, db, pinger{}),
		"a runtime that answers is healthy, so the probe does not fail on its own")
}
