// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/bloud-os/bloud/services/host-agent/internal/testdb"
)

func TestReconcileIntegrationRevisions_DeletesOrphanRows(t *testing.T) {
	apps := NewFakeAppStore()
	install(t, apps, "sonarr", nil)
	install(t, apps, "prowlarr", nil)

	consumer := consumerApp("sonarr", "pvr", catalog.Integration{}, "prowlarr")
	provider := providerApp("prowlarr", 9696, "pvr", catalog.ContractProvides{Secrets: []string{"apiKey"}})
	orch, _ := bindingsOrchestrator(t, apps, consumer, provider)

	revisions := store.NewRevisionStore(testdb.SetupTestDB(t))
	orch.revisions = revisions
	for _, rev := range []*store.IntegrationRevision{
		{Consumer: "sonarr", Contract: "pvr", Provider: "prowlarr", Desired: "keep"},
		{Consumer: "sonarr", Contract: "pvr", Provider: "removed-provider", Desired: "stale"},
		{Consumer: "radarr", Contract: "pvr", Provider: "prowlarr", Desired: "gone"},
	} {
		require.NoError(t, revisions.Upsert(rev))
	}

	installed, err := apps.GetAll()
	require.NoError(t, err)
	appMap := make(map[string]*store.InstalledApp, len(installed))
	for _, app := range installed {
		appMap[app.CatalogID] = app
	}
	orch.reconcileIntegrationRevisions(appMap)

	sonarr, err := revisions.GetByConsumer("sonarr")
	require.NoError(t, err)
	require.Len(t, sonarr, 1)
	assert.Equal(t, "prowlarr", sonarr[0].Provider)
	assert.Equal(t, "keep", sonarr[0].Desired)

	radarr, err := revisions.GetByConsumer("radarr")
	require.NoError(t, err)
	assert.Empty(t, radarr)
}
