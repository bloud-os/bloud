// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/services/host-agent/internal/engine/graph"
)

type readBackConfigurator struct {
	*switchableConfigurator
	contracts []string
}

func (c *readBackConfigurator) ReadBacks() []string { return c.contracts }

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
