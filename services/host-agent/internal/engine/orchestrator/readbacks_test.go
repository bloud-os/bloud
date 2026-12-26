// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/graph"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/bloud-os/bloud/services/host-agent/internal/testdb"
)

type readBackConfigurator struct {
	*switchableConfigurator
	contracts []string
}

func (c *readBackConfigurator) ReadBacks(_ *configurator.AppState) []string { return c.contracts }

func (h *revisionHarness) useReadBacks(t *testing.T, contracts []string) *readBackConfigurator {
	t.Helper()
	cfg := &readBackConfigurator{switchableConfigurator: h.cfg, contracts: contracts}
	registry := new(MockConfiguratorRegistry)
	registry.On("Get", mock.Anything).Return(cfg).Maybe()
	h.orch.registry = registry
	return cfg
}

func TestReadBacksStampVerifiedAtOnSuccess(t *testing.T) {
	h := newRevisionHarness(t)
	cfg := h.useReadBacks(t, []string{"pvr"})

	h.pass(t)
	rows, err := h.revs.GetByConsumer("sonarr")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.NotEmpty(t, rows[0].VerifiedAt, "a successful read-back stamps verified_at on the matching row")
	assert.False(t, rows[0].VerifyMismatch)
	assert.Empty(t, rows[0].LastError)

	prestarts, poststarts := cfg.counts()
	assert.Equal(t, 1, prestarts, "PreStart runs once in the pass")
	assert.Equal(t, 1, poststarts, "PostStart runs once in the pass")

	row := *rows[0]
	row.VerifyMismatch = true
	require.NoError(t, h.revs.Upsert(&row))

	h.pass(t)
	rows, err = h.revs.GetByConsumer("sonarr")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.NotEmpty(t, rows[0].VerifiedAt)
	assert.False(t, rows[0].VerifyMismatch, "a successful read-back clears verify_mismatch")
	prestarts, poststarts = cfg.counts()
	assert.Equal(t, 2, prestarts, "a read-back mismatch re-runs PreStart")
	assert.Equal(t, 2, poststarts, "a read-back mismatch re-runs PostStart")
}

func TestFailedPostStartLeavesVerifiedAtAlone(t *testing.T) {
	h := newRevisionHarness(t)
	h.useReadBacks(t, []string{"pvr"})

	h.pass(t)
	rows, err := h.revs.GetByConsumer("sonarr")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	verified := rows[0].VerifiedAt
	require.NotEmpty(t, verified)

	h.secrets.publish("prowlarr", "apiKey", "key-two")
	h.cfg.mu.Lock()
	h.cfg.postStartErr = errors.New("poststart failed")
	h.cfg.mu.Unlock()
	h.pass(t)

	rows, err = h.revs.GetByConsumer("sonarr")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, verified, rows[0].VerifiedAt, "a failed PostStart leaves verified_at alone")
	assert.NotEmpty(t, rows[0].LastError, "a failed PostStart records last_error")
}

func TestNodeWithoutReadBacksSetsNoVerifiedAt(t *testing.T) {
	h := newRevisionHarness(t)

	h.pass(t)
	rows, err := h.revs.GetByConsumer("sonarr")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.NotEmpty(t, rows[0].Applied)
	assert.Empty(t, rows[0].VerifiedAt, "a node without ReadBacks sets no verified_at")
}

func TestFullLifecycleStampsVerifiedAtOnSuccess(t *testing.T) {
	h := newRevisionHarness(t)
	h.useReadBacks(t, []string{"pvr"})
	require.NoError(t, h.orch.graph.SetActualStatus(resyncNode, graph.StatusInitializing, ""))

	h.pass(t)
	rows, err := h.revs.GetByConsumer("sonarr")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.NotEmpty(t, rows[0].VerifiedAt, "the full lifecycle path stamps verified_at too")
}

func TestMultiConfigNodeReadBackWaitsForAllNodes(t *testing.T) {
	const (
		goodNode = "apps-harness-server"
		badNode  = "apps-harness-worker"
	)
	g := graph.New(graph.NewMapRepository())
	require.NoError(t, g.AddNode(goodNode))
	require.NoError(t, g.AddNode(badNode))
	require.NoError(t, g.SetTargetStatus(goodNode, graph.StatusRunning))
	require.NoError(t, g.SetTargetStatus(badNode, graph.StatusRunning))

	apps := NewFakeAppStore()
	install(t, apps, "harness", nil)
	install(t, apps, "prowlarr", nil)
	consumer := consumerApp("harness", "pvr", catalog.Integration{Requires: []string{"apiKey"}}, "prowlarr")
	consumer.Containers = []catalog.ContainerDef{
		{Name: goodNode, Image: "example/server:1"},
		{Name: badNode, Image: "example/worker:1"},
	}
	provider := providerApp("prowlarr", 9696, "pvr", catalog.ContractProvides{Secrets: []string{"apiKey"}})
	cache := NewFakeCatalogCache()
	cache.AddApp(consumer)
	cache.AddApp(provider)

	secrets := newFakeSecrets()
	secrets.publish("prowlarr", "apiKey", "key-one")
	goodCfg := &readBackConfigurator{
		switchableConfigurator: &switchableConfigurator{node: goodNode},
		contracts:              []string{"pvr"},
	}
	badCfg := &switchableConfigurator{node: badNode, postStartErr: errors.New("poststart failed")}
	registry := new(MockConfiguratorRegistry)
	registry.On("Get", goodNode).Return(goodCfg)
	registry.On("Get", badNode).Return(badCfg)
	revs := store.NewRevisionStore(testdb.SetupTestDB(t))

	orch := NewOrchestrator(g, registry, cache, t.TempDir(), newTestLogger(), OrchestratorConfig{
		Tuning:  TuningConfig{HealthCheckTimeout: 100 * time.Millisecond},
		Runtime: RuntimeConfig{Containers: newLiveRuntime()},
		Stores:  StoresConfig{AppStore: apps, Secrets: secrets, Revisions: revs},
	})
	orch.registerContainerOwner(goodNode, "harness")
	orch.registerContainerOwner(badNode, "harness")

	require.NoError(t, orch.Reconcile(context.Background()))
	rows, err := revs.GetByConsumer("harness")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Empty(t, rows[0].VerifiedAt,
		"a read-back from one configurator node must not stamp verified_at while another configurator node failed")
}
