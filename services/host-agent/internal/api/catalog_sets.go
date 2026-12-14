// SPDX-License-Identifier: AGPL-3.0-only

package api

import "github.com/bloud-os/bloud/services/host-agent/internal/catalog"

// The catalog lookups the home payload reads. They live apart from the router
// because they are lookups over the catalog, not routing.

// catalogLaunchPaths indexes each app's SSO launch path by catalog id, so the
// home payload can hand the dashboard the right entry URL per app.
func catalogLaunchPaths(cache catalog.CacheInterface) func() map[string]string {
	return func() map[string]string {
		paths := make(map[string]string)
		if catalogApps, err := cache.GetAll(); err == nil {
			for _, ca := range catalogApps {
				if ca.SSO.LaunchPath != "" {
					paths[ca.CatalogID] = ca.SSO.LaunchPath
				}
			}
		}
		return paths
	}
}

// catalogHeadlessSet indexes the catalog ids of apps declared headless, so the
// home payload can carry the flag without the frontend knowing where it comes
// from. A missing catalog yields an empty set: nothing is hidden.
func catalogHeadlessSet(cache catalog.CacheInterface) func() map[string]bool {
	return func() map[string]bool {
		headless := make(map[string]bool)
		if cache == nil {
			return headless
		}
		if catalogApps, err := cache.GetAll(); err == nil {
			for _, ca := range catalogApps {
				if ca.Headless {
					headless[ca.CatalogID] = true
				}
			}
		}
		return headless
	}
}

// catalogClientAccessSet indexes the catalog ids of apps that publish a
// clientAccess credential, so the home payload can carry the flag and the
// dashboard's right-click menu can offer the reveal surface only where it is
// declared. A missing catalog yields an empty set: nothing is offered.
func catalogClientAccessSet(cache catalog.CacheInterface) func() map[string]bool {
	return func() map[string]bool {
		set := make(map[string]bool)
		if cache == nil {
			return set
		}
		if catalogApps, err := cache.GetAll(); err == nil {
			for _, ca := range catalogApps {
				if ca.HasClientAccess() {
					set[ca.CatalogID] = true
				}
			}
		}
		return set
	}
}
