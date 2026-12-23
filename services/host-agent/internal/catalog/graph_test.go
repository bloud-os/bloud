// SPDX-License-Identifier: AGPL-3.0-only

package catalog

import (
	"testing"
)

func TestNewGraph_BuildsDependents(t *testing.T) {
	apps := []*App{
		{
			CatalogID: "qbittorrent",
		},
		{
			CatalogID: "radarr",
			Integrations: map[string]Integration{
				"downloadClient": {
					Required: true,
					Compatible: []CompatibleApp{
						{App: "qbittorrent", Default: true},
					},
				},
			},
		},
	}

	g := NewGraph(apps)

	// Mark radarr as installed so FindDependents returns it
	g.SetInstalled([]string{"radarr"})

	// qbittorrent should have radarr as a dependent via public API
	deps := g.FindDependents("qbittorrent")
	if len(deps) != 1 {
		t.Fatalf("expected 1 dependent, got %d", len(deps))
	}
	if deps[0].Target != "radarr" {
		t.Errorf("expected radarr, got %s", deps[0].Target)
	}
	if deps[0].Integration != "downloadClient" {
		t.Errorf("expected downloadClient, got %s", deps[0].Integration)
	}
}

func TestFindDependents_OnlyReturnsInstalled(t *testing.T) {
	apps := []*App{
		{CatalogID: "qbittorrent"},
		{CatalogID: "jellyfin"},
		{
			CatalogID: "radarr",
			Integrations: map[string]Integration{
				"downloadClient": {
					Compatible: []CompatibleApp{{App: "qbittorrent"}},
				},
			},
		},
		{
			CatalogID: "jellyseerr",
			Integrations: map[string]Integration{
				"mediaServer": {
					Compatible: []CompatibleApp{{App: "jellyfin"}},
				},
			},
		},
	}

	g := NewGraph(apps)
	g.SetInstalled([]string{"radarr"}) // only radarr installed, not jellyseerr

	// qbittorrent should only show radarr as dependent (jellyseerr not installed)
	tasks := g.FindDependents("qbittorrent")
	if len(tasks) != 1 {
		t.Fatalf("expected 1 task, got %d", len(tasks))
	}
	if tasks[0].Target != "radarr" {
		t.Errorf("expected radarr, got %s", tasks[0].Target)
	}

	// jellyfin should have no dependents (jellyseerr not installed)
	tasks = g.FindDependents("jellyfin")
	if len(tasks) != 0 {
		t.Fatalf("expected 0 tasks, got %d", len(tasks))
	}
}

func TestGetCompatibleApps_SplitsByInstalled(t *testing.T) {
	apps := []*App{
		{CatalogID: "qbittorrent"},
		{CatalogID: "deluge"},
		{
			CatalogID: "radarr",
			Integrations: map[string]Integration{
				"downloadClient": {
					Compatible: []CompatibleApp{
						{App: "qbittorrent", Default: true},
						{App: "deluge"},
					},
				},
			},
		},
	}

	g := NewGraph(apps)
	g.SetInstalled([]string{"qbittorrent"}) // only qbittorrent installed

	installed, available := g.GetCompatibleApps("radarr", "downloadClient")

	if len(installed) != 1 || installed[0].App != "qbittorrent" {
		t.Errorf("expected qbittorrent installed, got %v", installed)
	}
	if len(available) != 1 || available[0].App != "deluge" {
		t.Errorf("expected deluge available, got %v", available)
	}
}

// SyncApps rebuilds both the app map and the reverse index with the same
// provider rule as NewGraph: a repeated declaration is one dependent edge, and
// a setting source is not indexed as a catalog app named "".
func TestSyncApps_RebuildsDependentsWithTheProviderRule(t *testing.T) {
	apps := []*App{
		{
			CatalogID: "radarr",
			Integrations: map[string]Integration{
				"downloadClient": {Compatible: []CompatibleApp{
					{App: "qbittorrent"},
					{App: "qbittorrent"},
				}},
				"embeddings": {Compatible: []CompatibleApp{{Source: SettingProviderSource}}},
			},
		},
	}

	g := NewGraph(nil)
	g.SetInstalled([]string{"radarr"})
	g.SyncApps(apps)

	if deps := g.FindDependents("qbittorrent"); len(deps) != 1 {
		t.Fatalf("expected one dependent edge for a repeated declaration, got %v", deps)
	}
	if deps := g.FindDependents(""); len(deps) != 0 {
		t.Fatalf("a setting source must not register a dependent on the empty app id, got %v", deps)
	}
}

// The planner uses the same deduplicated provider set as DeclaredProviders:
// two compatible entries naming one app wire that app once.
func TestPlanInstall_DeduplicatesCompatibleProviders(t *testing.T) {
	g := NewGraph([]*App{
		{CatalogID: "qbittorrent"},
		{
			CatalogID: "radarr",
			Integrations: map[string]Integration{
				"downloadClient": {
					Required:   true,
					Compatible: []CompatibleApp{{App: "qbittorrent"}, {App: "qbittorrent"}},
				},
			},
		},
	})
	g.SetInstalled([]string{"qbittorrent"})

	plan, err := g.PlanInstall("radarr")
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.AutoConfig) != 1 {
		t.Fatalf("expected one AutoConfig task, got %v", plan.AutoConfig)
	}
}
