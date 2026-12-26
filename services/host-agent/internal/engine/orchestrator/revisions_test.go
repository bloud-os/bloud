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

func TestReconcileIntegrationRevisions_DeletesExternalAppMissingFromCatalog(t *testing.T) {
	apps := NewFakeAppStore()
	install(t, apps, "affine-mcp", nil)

	orch, _ := bindingsOrchestrator(t, apps, affineMCPConsumer())
	extStore := store.NewExternalAppStore(testdb.SetupTestDB(t))
	require.NoError(t, extStore.Upsert(externalProviderRecord("ext-affine", "https://affine.example.com")))
	orch.externalApps = extStore

	revisions := store.NewRevisionStore(testdb.SetupTestDB(t))
	orch.revisions = revisions
	require.NoError(t, revisions.Upsert(&store.IntegrationRevision{
		Consumer: "affine-mcp",
		Contract: "appApi",
		Provider: "affine",
		Desired:  "stale",
	}))

	installed, err := apps.GetAll()
	require.NoError(t, err)
	appMap := make(map[string]*store.InstalledApp, len(installed))
	for _, app := range installed {
		appMap[app.CatalogID] = app
	}
	orch.reconcileIntegrationRevisions(appMap)

	got, err := revisions.GetByConsumer("affine-mcp")
	require.NoError(t, err)
	assert.Empty(t, got)
}
