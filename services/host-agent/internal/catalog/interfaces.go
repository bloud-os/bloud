// SPDX-License-Identifier: AGPL-3.0-only

package catalog

// CacheInterface defines the interface for app catalog caching.
// This interface enables mocking for testing.
type CacheInterface interface {
	// Get returns a single app from the cache by name
	Get(name string) (*App, error)

	// GetAll returns all apps from the cache
	GetAll() ([]*App, error)

	// GetUserApps returns only user-facing apps (excluding infrastructure)
	GetUserApps() ([]*App, error)

	// IsSystemAppByName checks if an app name corresponds to a system app
	IsSystemAppByName(name string) bool

	// Refresh loads all apps from the catalog and updates the cache
	Refresh(loader *Loader) error
}

// Compile-time assertion that MemoryCache implements CacheInterface
var _ CacheInterface = (*MemoryCache)(nil)

// StaleRefresher is the optional cache capability the orchestrator asks on
// every convergence pass: reload the catalog when the metadata files on disk
// are newer than the loaded one. A cache that does not implement it keeps the
// load-once behaviour and is refreshed only through the API.
type StaleRefresher interface {
	// RefreshIfStale reloads the catalog when disk is newer than the loaded
	// catalog and reports whether it reloaded.
	RefreshIfStale(loader *Loader) (bool, error)
}

// Compile-time assertion that MemoryCache implements StaleRefresher
var _ StaleRefresher = (*MemoryCache)(nil)

// AppGraphInterface defines the interface for app dependency graph operations.
// This interface enables mocking for testing.
type AppGraphInterface interface {
	// PlanInstall returns an install plan for an app
	PlanInstall(appName string) (*InstallPlan, error)

	// PlanRemove returns a remove plan for an app
	PlanRemove(appName string) (*RemovePlan, error)

	// SetInstalled updates which apps are installed
	SetInstalled(installed []string)

	// SetConfiguredContracts updates which contracts a Settings row satisfies,
	// so a plan can tell a requirement an app can install from one the operator
	// has not filled in yet.
	SetConfiguredContracts(contracts []string)

	// IsInstalled checks if an app is installed
	IsInstalled(appName string) bool

	// FindDependents returns installed apps that integrate with the given app
	FindDependents(appName string) []ConfigTask

	// GetCompatibleApps returns compatible apps for an integration, split by installed status
	GetCompatibleApps(appName string, integrationName string) (installed []CompatibleApp, available []CompatibleApp)

	// GetApps returns all app definitions
	GetApps() map[string]*App

	// SyncApps replaces the app definitions with a fresh set, so a plan never
	// runs against a catalog snapshot older than the cache the orchestrator
	// reads. The catalog is refreshed from disk on refresh-catalog, and the
	// graph is built once at startup, so every convergence pass syncs the two.
	SyncApps(apps []*App)
}

// Compile-time assertion that AppGraph implements AppGraphInterface
var _ AppGraphInterface = (*AppGraph)(nil)
