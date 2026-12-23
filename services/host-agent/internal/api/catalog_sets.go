// SPDX-License-Identifier: AGPL-3.0-only

package api

import "github.com/bloud-os/bloud/services/host-agent/internal/catalog"

// The catalog lookups the home payload and the installed-app read share. They
// live apart from the router because they are lookups over the catalog, not
// routing.

// catalogLaunchPaths wraps the launch-path index as a live lookup for the home
// module, which reads the catalog on each home payload.
func catalogLaunchPaths(cache catalog.CacheInterface) func() map[string]string {
	return func() map[string]string { return catalogLaunchPathIndex(cache) }
}

// catalogHeadlessSet wraps the headless index as a live lookup for the home
// module.
func catalogHeadlessSet(cache catalog.CacheInterface) func() map[string]bool {
	return func() map[string]bool { return catalogHeadlessIndex(cache) }
}

// catalogClientAccessSet wraps the clientAccess index as a live lookup for the
// home module.
func catalogClientAccessSet(cache catalog.CacheInterface) func() map[string]bool {
	return func() map[string]bool { return catalogClientAccessIndex(cache) }
}

// catalogLaunchPathIndex indexes each app's SSO launch path by catalog id, so
// the home payload and the installed-app read hand the dashboard the right
// entry URL per app. A nil cache or a failed read yields an empty map.
func catalogLaunchPathIndex(cache catalog.CacheInterface) map[string]string {
	paths := make(map[string]string)
	if cache == nil {
		return paths
	}
	catalogApps, err := cache.GetAll()
	if err != nil {
		return paths
	}
	for _, ca := range catalogApps {
		if ca.SSO.LaunchPath != "" {
			paths[ca.CatalogID] = ca.SSO.LaunchPath
		}
	}
	return paths
}

// catalogHeadlessIndex indexes the catalog ids of apps declared headless, so
// the home payload and the installed-app read can carry the flag without the
// frontend knowing where it comes from. A missing catalog yields an empty set:
// nothing is hidden.
func catalogHeadlessIndex(cache catalog.CacheInterface) map[string]bool {
	headless := make(map[string]bool)
	if cache == nil {
		return headless
	}
	catalogApps, err := cache.GetAll()
	if err != nil {
		return headless
	}
	for _, ca := range catalogApps {
		if ca.Headless {
			headless[ca.CatalogID] = true
		}
	}
	return headless
}

// catalogClientAccessIndex indexes the catalog ids of apps that publish a
// clientAccess credential, so the home payload and the installed-app read can
// carry the flag and the dashboard's right-click menu can offer the reveal
// surface only where it is declared. A missing catalog yields an empty set:
// nothing is offered.
func catalogClientAccessIndex(cache catalog.CacheInterface) map[string]bool {
	set := make(map[string]bool)
	if cache == nil {
		return set
	}
	catalogApps, err := cache.GetAll()
	if err != nil {
		return set
	}
	for _, ca := range catalogApps {
		if ca.HasClientAccess() {
			set[ca.CatalogID] = true
		}
	}
	return set
}
