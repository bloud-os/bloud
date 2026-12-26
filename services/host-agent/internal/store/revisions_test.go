// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/services/host-agent/internal/testdb"
)

func TestRevisionStore_UpsertAndGetByConsumer(t *testing.T) {
	db := testdb.SetupTestDB(t)
	s := NewRevisionStore(db)

	rev := &IntegrationRevision{
		Consumer:       "sonarr",
		Contract:       "pvr",
		Provider:       "prowlarr",
		Desired:        "desired-1",
		Applied:        "applied-1",
		Reason:         "provider credential changed",
		AppliedAt:      "2026-01-02T03:04:05Z",
		VerifiedAt:     "2026-01-02T03:05:00Z",
		VerifyMismatch: true,
		LastError:      "read-back mismatch",
	}
	require.NoError(t, s.Upsert(rev))

	got, err := s.GetByConsumer("sonarr")
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "sonarr", got[0].Consumer)
	assert.Equal(t, "pvr", got[0].Contract)
	assert.Equal(t, "prowlarr", got[0].Provider)
	assert.Equal(t, "desired-1", got[0].Desired)
	assert.Equal(t, "applied-1", got[0].Applied)
	assert.Equal(t, "provider credential changed", got[0].Reason)
	assert.Equal(t, "2026-01-02T03:04:05Z", got[0].AppliedAt)
	assert.Equal(t, "2026-01-02T03:05:00Z", got[0].VerifiedAt)
	assert.True(t, got[0].VerifyMismatch)
	assert.Equal(t, "read-back mismatch", got[0].LastError)
	assert.NotEmpty(t, got[0].UpdatedAt)

	rev.Desired = "desired-2"
	rev.Applied = ""
	rev.Reason = ""
	rev.VerifyMismatch = false
	rev.LastError = ""
	require.NoError(t, s.Upsert(rev))

	got, err = s.GetByConsumer("sonarr")
	require.NoError(t, err)
	require.Len(t, got, 1, "upsert updates the existing edge row")
	assert.Equal(t, "desired-2", got[0].Desired)
	assert.Empty(t, got[0].Applied)
	assert.False(t, got[0].VerifyMismatch)
	assert.Empty(t, got[0].LastError)

	require.NoError(t, s.Upsert(&IntegrationRevision{
		Consumer: "radarr", Contract: "pvr", Provider: "prowlarr", Desired: "d",
	}))
	got, err = s.GetByConsumer("sonarr")
	require.NoError(t, err)
	assert.Len(t, got, 1, "get by consumer returns only that consumer's rows")
	empty, err := s.GetByConsumer("ghost")
	require.NoError(t, err)
	assert.Empty(t, empty)
}

func TestRevisionStore_ReconcileDelete(t *testing.T) {
	db := testdb.SetupTestDB(t)
	s := NewRevisionStore(db)

	for _, rev := range []*IntegrationRevision{
		{Consumer: "sonarr", Contract: "pvr", Provider: "prowlarr", Desired: "keep"},
		{Consumer: "sonarr", Contract: "downloadClient", Provider: "qbittorrent", Desired: "gone-provider"},
		{Consumer: "radarr", Contract: "pvr", Provider: "prowlarr", Desired: "gone-consumer"},
	} {
		require.NoError(t, s.Upsert(rev))
	}

	keep := []EdgeKey{{Consumer: "sonarr", Contract: "pvr", Provider: "prowlarr"}}
	require.NoError(t, s.ReconcileDelete(keep))

	sonarr, err := s.GetByConsumer("sonarr")
	require.NoError(t, err)
	require.Len(t, sonarr, 1)
	assert.Equal(t, "pvr", sonarr[0].Contract)
	assert.Equal(t, "prowlarr", sonarr[0].Provider)
	assert.Equal(t, "keep", sonarr[0].Desired)

	radarr, err := s.GetByConsumer("radarr")
	require.NoError(t, err)
	assert.Empty(t, radarr)

	// A second reconcile with the same keep set is a no-op.
	require.NoError(t, s.ReconcileDelete(keep))
	sonarr, err = s.GetByConsumer("sonarr")
	require.NoError(t, err)
	assert.Len(t, sonarr, 1)
}

func TestRevisionStore_NodeConfig(t *testing.T) {
	db := testdb.SetupTestDB(t)
	s := NewRevisionStore(db)

	missing, err := s.GetNode("apps-sonarr")
	require.NoError(t, err)
	assert.Nil(t, missing)

	rev := &NodeConfigRevision{
		Node:      "apps-sonarr",
		Desired:   "desired-1",
		Applied:   "applied-1",
		Reason:    "public URL changed",
		AppliedAt: "2026-01-02T03:04:05Z",
	}
	require.NoError(t, s.UpsertNode(rev))

	got, err := s.GetNode("apps-sonarr")
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "apps-sonarr", got.Node)
	assert.Equal(t, "desired-1", got.Desired)
	assert.Equal(t, "applied-1", got.Applied)
	assert.Equal(t, "public URL changed", got.Reason)
	assert.Equal(t, "2026-01-02T03:04:05Z", got.AppliedAt)
	assert.NotEmpty(t, got.UpdatedAt)

	rev.Desired = "desired-2"
	rev.Applied = ""
	require.NoError(t, s.UpsertNode(rev))
	got, err = s.GetNode("apps-sonarr")
	require.NoError(t, err)
	assert.Equal(t, "desired-2", got.Desired)
	assert.Empty(t, got.Applied)
}
