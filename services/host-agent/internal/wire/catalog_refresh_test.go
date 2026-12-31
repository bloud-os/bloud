// SPDX-License-Identifier: AGPL-3.0-only

package wire

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
)

// TestBuild_WiresTheStaleCatalogRefresh pins the wire half of ledger item 65:
// an app catalog that loads at process start cannot see a metadata.yaml an
// update replaces afterwards unless the convergence pass asks the cache to
// reload when disk is newer. Build must wire that question to the real cache
// and loader.
func TestBuild_WiresTheStaleCatalogRefresh(t *testing.T) {
	in := baseInput(t)
	cache, ok := in.CatalogCache.(*catalog.MemoryCache)
	require.True(t, ok)
	// main loads the catalog before Build, so the cache has a load time.
	require.NoError(t, cache.Refresh(catalog.NewLoader(in.AppsDir)))

	out, err := Build(in)
	require.NoError(t, err)
	require.NotNil(t, out.Config.RefreshCatalogIfStale, "Build must wire the stale-catalog refresh")

	// An update lands a new app's metadata after the catalog was loaded.
	appDir := filepath.Join(in.AppsDir, "newapp")
	require.NoError(t, os.MkdirAll(appDir, 0o755))
	meta := filepath.Join(appDir, "metadata.yaml")
	content := "name: newapp\ndisplayName: New App\ndescription: added after start\ncategory: media\nport: 8082\n"
	require.NoError(t, os.WriteFile(meta, []byte(content), 0o644))
	future := time.Now().Add(2 * time.Second)
	require.NoError(t, os.Chtimes(meta, future, future))

	refreshed, err := out.Config.RefreshCatalogIfStale()
	require.NoError(t, err)
	require.True(t, refreshed)

	app, err := cache.Get("newapp")
	require.NoError(t, err)
	require.Equal(t, "New App", app.DisplayName)
}
