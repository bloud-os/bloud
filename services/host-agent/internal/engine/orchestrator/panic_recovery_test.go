// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/graph"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/bloud-os/bloud/services/host-agent/internal/testdb"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type panicConfigurator struct {
	name           string
	panicPreStart  bool
	panicPostStart bool
}

func (p panicConfigurator) Name() string { return p.name }

func (p panicConfigurator) PreStart(context.Context, *configurator.AppState) (configurator.PreStartResult, error) {
	if p.panicPreStart {
		panic("prestart boom")
	}
	return configurator.NoRestart(), nil
}

func (p panicConfigurator) PostStart(context.Context, *configurator.AppState) error {
	if p.panicPostStart {
		panic("poststart boom")
	}
	return nil
}

func newPanicTestOrchestrator(t *testing.T, log *syncBuffer) (*Orchestrator, *graph.Graph, *MockConfiguratorRegistry, *store.OperationStore) {
	t.Helper()
	db := testdb.SetupTestDB(t)
	ops := store.NewOperationStore(db)
	g := graph.New(graph.NewMapRepository())
	registry := new(MockConfiguratorRegistry)
	logger := slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: slog.LevelError}))
	orch := NewOrchestrator(
		g, registry, nil, t.TempDir(), logger,
		OrchestratorConfig{
			Tuning: TuningConfig{HealthCheckTimeout: 100 * time.Millisecond},
			Stores: StoresConfig{Operations: ops, AppStore: NewFakeAppStore()},
		},
	)
	return orch, g, registry, ops
}

func TestOrchestrator_PreStartPanic_RecordsFailureAndOtherNodeConverges(t *testing.T) {
	var log syncBuffer
	orch, g, registry, ops := newPanicTestOrchestrator(t, &log)

	require.NoError(t, g.AddNode("bad-pre"))
	require.NoError(t, g.SetTargetStatus("bad-pre", graph.StatusRunning))
	require.NoError(t, g.AddNode("good"))
	require.NoError(t, g.SetTargetStatus("good", graph.StatusRunning))

	registry.On("Get", "bad-pre").Return(panicConfigurator{name: "bad-pre", panicPreStart: true})
	registry.On("Get", "good").Return(plainConfigurator{})

	require.NoError(t, orch.Reconcile(context.Background()))

	bad, err := g.GetNode("bad-pre")
	require.NoError(t, err)
	assert.Equal(t, graph.StatusError, bad.ActualStatus)

	good, err := g.GetNode("good")
	require.NoError(t, err)
	assert.Equal(t, graph.StatusRunning, good.ActualStatus, "the other node in the pass must still converge")

	op, err := ops.Get("bad-pre")
	require.NoError(t, err)
	require.NotNil(t, op)
	assert.Equal(t, store.OpStatusFailed, op.Status)
	assert.Equal(t, store.OpPhasePrestart, op.Phase)
	assert.True(t, op.Retryable)
	assert.Contains(t, op.Cause, "PreStart")
	assert.Contains(t, op.Cause, "bad-pre")

	output := log.String()
	assert.Contains(t, output, "app=bad-pre")
	assert.Contains(t, output, "phase=PreStart")
	assert.Contains(t, output, "goroutine ")
}

func TestOrchestrator_PostStartPanic_RecordsFailure(t *testing.T) {
	var log syncBuffer
	orch, g, registry, ops := newPanicTestOrchestrator(t, &log)

	require.NoError(t, g.AddNode("bad-post"))
	require.NoError(t, g.SetTargetStatus("bad-post", graph.StatusRunning))
	registry.On("Get", "bad-post").Return(panicConfigurator{name: "bad-post", panicPostStart: true})

	require.NoError(t, orch.Reconcile(context.Background()))

	bad, err := g.GetNode("bad-post")
	require.NoError(t, err)
	assert.Equal(t, graph.StatusError, bad.ActualStatus)

	op, err := ops.Get("bad-post")
	require.NoError(t, err)
	require.NotNil(t, op)
	assert.Equal(t, store.OpStatusFailed, op.Status)
	assert.Equal(t, store.OpPhasePoststart, op.Phase)
	assert.True(t, op.Retryable)
	assert.Contains(t, op.Cause, "PostStart")
	assert.Contains(t, op.Cause, "bad-post")

	output := log.String()
	assert.Contains(t, output, "app=bad-post")
	assert.Contains(t, output, "phase=PostStart")
	assert.Contains(t, output, "goroutine ")
}

func TestOrchestrator_ResyncPreStartPanic_LeavesNodeRunning(t *testing.T) {
	var log syncBuffer
	orch, g, registry, ops := newPanicTestOrchestrator(t, &log)

	require.NoError(t, g.AddNode("running"))
	require.NoError(t, g.SetActualStatus("running", graph.StatusRunning, ""))
	require.NoError(t, g.SetTargetStatus("running", graph.StatusRunning))
	registry.On("Get", "running").Return(panicConfigurator{name: "running", panicPreStart: true})

	require.NoError(t, orch.Reconcile(context.Background()))

	node, err := g.GetNode("running")
	require.NoError(t, err)
	assert.Equal(t, graph.StatusRunning, node.ActualStatus)

	op, err := ops.Get("running")
	require.NoError(t, err)
	require.NotNil(t, op)
	assert.Equal(t, store.OpStatusFailed, op.Status)
	assert.Equal(t, store.OpPhasePrestart, op.Phase)
	assert.True(t, op.Retryable)
	assert.True(t, strings.Contains(op.Cause, "PreStart"))
	assert.Contains(t, log.String(), "goroutine ")
}

func TestOrchestrator_RemovePanic_ReturnsError(t *testing.T) {
	var log syncBuffer
	orch, g, registry, _ := newPanicTestOrchestrator(t, &log)

	require.NoError(t, g.AddNode("removable"))
	registry.On("Get", "removable").Return(panicRemover{})

	err := orch.RemoveApp(context.Background(), "removable", false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Remove")
	assert.Contains(t, err.Error(), "removable")
	assert.Contains(t, log.String(), "goroutine ")
}

type panicRemover struct{ panicConfigurator }

func (panicRemover) Remove(context.Context, *configurator.AppState, bool) error {
	panic("remove boom")
}
