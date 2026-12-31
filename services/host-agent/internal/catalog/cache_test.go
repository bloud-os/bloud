// SPDX-License-Identifier: AGPL-3.0-only

package catalog

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func writeCacheApp(t *testing.T, root, name string) {
	t.Helper()
	dir := filepath.Join(root, name)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	meta := fmt.Sprintf("name: %s\ndisplayName: %s\ndescription: race-test app\ncategory: media\nport: 8080\n", name, name)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "metadata.yaml"), []byte(meta), 0o644))
}

// Refresh mutates the cache map while orchestrator goroutines read it from
// graph event handlers and the API serves catalog requests. Without
// synchronization the Go runtime raises the unrecoverable
// "fatal error: concurrent map read and map write"; under -race the same
// interleaving is a hard failure. Run in the race tier
// (validation.yaml: go-host-agent-race covers ./internal/catalog/...).
func TestMemoryCache_ConcurrentRefreshAndReads(t *testing.T) {
	root := t.TempDir()
	writeCacheApp(t, root, "alpha")
	writeCacheApp(t, root, "beta")
	loader := NewLoader(root)

	c := NewMemoryCache()
	require.NoError(t, c.Refresh(loader))

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 500; j++ {
				_, _ = c.Get("alpha")
				_, _ = c.GetAll()
				_, _ = c.GetUserApps()
				_ = c.IsSystemAppByName("beta")
			}
		}()
	}
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			require.NoError(t, c.Refresh(loader))
		}()
	}
	wg.Wait()

	// Every writer completed, so the cache ends on one whole refresh:
	// never a torn or half-filled map.
	apps, err := c.GetAll()
	require.NoError(t, err)
	require.Len(t, apps, 2)
}

// TestMemoryCache_RefreshIfStaleReloadsNewerMetadata pins the stale-catalog
// repair (ledger item 65): the catalog loads once at process start, so an
// update that lands a changed metadata.yaml on disk after start is invisible
// to the running agent unless the pass notices the file is newer. Metadata
// equal to or older than the loaded catalog must not trigger a reload.
func TestMemoryCache_RefreshIfStaleReloadsNewerMetadata(t *testing.T) {
	root := t.TempDir()
	writeCacheApp(t, root, "alpha")
	loader := NewLoader(root)
	c := NewMemoryCache()
	require.NoError(t, c.Refresh(loader))

	refreshed, err := c.RefreshIfStale(loader)
	require.NoError(t, err)
	require.False(t, refreshed, "a freshly loaded catalog is not stale")

	// An update rewrites alpha's metadata and adds beta after the load.
	future := time.Now().Add(2 * time.Second)
	alphaMeta := filepath.Join(root, "alpha", "metadata.yaml")
	updated := "name: alpha\ndisplayName: Alpha Updated\ndescription: changed\ncategory: media\nport: 8081\n"
	require.NoError(t, os.WriteFile(alphaMeta, []byte(updated), 0o644))
	require.NoError(t, os.Chtimes(alphaMeta, future, future))
	writeCacheApp(t, root, "beta")
	betaMeta := filepath.Join(root, "beta", "metadata.yaml")
	require.NoError(t, os.Chtimes(betaMeta, future, future))

	refreshed, err = c.RefreshIfStale(loader)
	require.NoError(t, err)
	require.True(t, refreshed, "metadata newer than the loaded catalog must reload it")

	alpha, err := c.Get("alpha")
	require.NoError(t, err)
	require.Equal(t, "Alpha Updated", alpha.DisplayName)
	_, err = c.Get("beta")
	require.NoError(t, err, "the added app must be in the refreshed cache")

	// A cache loaded while disk is unchanged sees it as current.
	past := time.Now().Add(-time.Hour)
	require.NoError(t, os.Chtimes(alphaMeta, past, past))
	require.NoError(t, os.Chtimes(betaMeta, past, past))
	fresh := NewMemoryCache()
	require.NoError(t, fresh.Refresh(loader))
	refreshed, err = fresh.RefreshIfStale(loader)
	require.NoError(t, err)
	require.False(t, refreshed)
}
