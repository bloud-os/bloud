// SPDX-License-Identifier: AGPL-3.0-only

package catalog

import (
	"encoding/json"
	"fmt"
	"sort"
	"sync"
	"time"
)

// MemoryCache holds the app catalog in memory.
//
// All access goes through mu. A refresh runs while orchestrator goroutines
// read the map, and unsynchronized that races into a fatal concurrent map
// read and write.
type MemoryCache struct {
	mu   sync.RWMutex
	apps map[string]*App
	// loadedAt is when the current map started loading from disk. A metadata
	// file modified after it is newer than the catalog this cache holds, and
	// RefreshIfStale reloads on the next convergence pass.
	loadedAt time.Time
}

// NewMemoryCache creates a new in-memory catalog cache
func NewMemoryCache() *MemoryCache {
	return &MemoryCache{apps: make(map[string]*App)}
}

// Refresh loads all apps from the catalog and updates the in-memory cache.
// The new map is built off the lock and swapped in as a single write-locked
// operation: readers never observe a half-filled cache, and the disk load
// does not block them.
func (c *MemoryCache) Refresh(loader *Loader) error {
	// Read the clock before the load: a file written while LoadAll runs is
	// then newer than loadedAt, so the next pass refreshes again. The other
	// order can miss an update that lands mid-load.
	started := time.Now()
	apps, err := loader.LoadAll()
	if err != nil {
		return fmt.Errorf("failed to load apps: %w", err)
	}

	c.mu.Lock()
	c.apps = apps
	c.loadedAt = started
	c.mu.Unlock()
	return nil
}

// RefreshIfStale reloads the catalog when a metadata.yaml on disk is newer
// than the loaded catalog, and reports whether it reloaded. The catalog
// otherwise loads once at process start and changes on disk are invisible to
// the running process until a restart or an explicit refresh-catalog; an
// update that changes an app's metadata.yaml must reach the running agent, so
// every convergence pass asks this question. A load failure leaves the old
// cache in place and is returned for the caller to log. See ledger item 65.
func (c *MemoryCache) RefreshIfStale(loader *Loader) (bool, error) {
	newest, err := loader.NewestModTime()
	if err != nil {
		return false, err
	}
	c.mu.RLock()
	loaded := c.loadedAt
	c.mu.RUnlock()
	if loaded.IsZero() || !newest.After(loaded) {
		return false, nil
	}
	if err := c.Refresh(loader); err != nil {
		return false, err
	}
	return true, nil
}

// GetAll returns all apps from the cache, sorted by name
func (c *MemoryCache) GetAll() ([]*App, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	apps := make([]*App, 0, len(c.apps))
	for _, app := range c.apps {
		apps = append(apps, app)
	}
	sort.Slice(apps, func(i, j int) bool {
		return apps[i].CatalogID < apps[j].CatalogID
	})
	return apps, nil
}

// Get returns a single app from the cache by name
func (c *MemoryCache) Get(name string) (*App, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	app, ok := c.apps[name]
	if !ok {
		return nil, fmt.Errorf("app not found: %s", name)
	}
	return app, nil
}

// GetAllAsJSON returns all apps from the cache as JSON (for API responses)
func (c *MemoryCache) GetAllAsJSON() ([]byte, error) {
	apps, err := c.GetAll()
	if err != nil {
		return nil, err
	}

	return json.Marshal(map[string]any{
		"apps": apps,
	})
}

// IsSystemApp reports whether the app is Bloud's own plumbing rather than
// something a person installs. The declared `isSystem` flag is the only place
// the catalog says it, so the API and the dashboard cannot disagree.
func IsSystemApp(app *App) bool {
	return app.IsSystem
}

// GetUserApps returns only user-facing apps (excluding the apps Bloud runs for
// the whole instance)
func (c *MemoryCache) GetUserApps() ([]*App, error) {
	allApps, err := c.GetAll()
	if err != nil {
		return nil, err
	}

	var userApps []*App
	for _, app := range allApps {
		if !IsSystemApp(app) && !app.IsDerived() {
			userApps = append(userApps, app)
		}
	}

	return userApps, nil
}

// IsSystemAppByName checks if an app name corresponds to a system app
func (c *MemoryCache) IsSystemAppByName(name string) bool {
	app, err := c.Get(name)
	if err != nil {
		return false
	}
	return IsSystemApp(app)
}
