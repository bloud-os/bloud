// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"testing"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/graph"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/bloud-os/bloud/services/host-agent/internal/timezone"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTimezoneOrchestrator builds an orchestrator whose clock reads an in-memory
// settings row, plus a graph of the named nodes at the given status.
func newTimezoneOrchestrator(t *testing.T, zone string, nodes map[string]graph.NodeStatus,
) (*Orchestrator, *fakeSettings, *graph.Graph) {
	t.Helper()
	settings := newFakeSettings()
	settings.values[store.SettingTimezone] = zone
	g := graph.New(graph.NewMapRepository())
	for id, status := range nodes {
		seedRunningNode(t, g, id, status)
	}
	orch := NewOrchestrator(g, new(MockConfiguratorRegistry), NewFakeCatalogCache(), t.TempDir(),
		newTestLogger(), OrchestratorConfig{
			Runtime: RuntimeConfig{Timezone: timezone.NewResolver(settings, store.SettingTimezone, newTestLogger())},
			Stores:  StoresConfig{Settings: settings},
		})
	return orch, settings, g
}

// The clock is a read of the settings row, so a saved zone reaches a container
// spec through the ordinary spec computation. There is no reset step: the zone is
// part of the spec, the pass diffs specs, and Ensure recreates what moved.
//
// These tests therefore stop at the spec. What happens after a moved revision is
// the runtime's existing behavior, covered by the Ensure tests.

// The clock reaches every container from the platform, so an app that declares a
// zone of its own in metadata is overridden rather than honoured. No app in the
// catalog pins a zone; this pins the rule for the day one tries.
func TestComputeContainerSpec_AppliesInstanceTimezone(t *testing.T) {
	orch, _, _ := newTimezoneOrchestrator(t, "Europe/Berlin", nil)
	def := catalog.ContainerDef{
		Name:        "apps-demo",
		Image:       "alpine:3.20",
		Environment: map[string]string{"TZ": "Etc/UTC", "HOME": "/data"},
	}

	spec, err := orch.computeContainerSpec(&def, "demo")
	require.NoError(t, err)
	assert.Equal(t, "Europe/Berlin", spec.Environment[timezone.EnvVar])
	assert.Equal(t, "/data", spec.Environment["HOME"], "the app's own env is left alone")
}

// No zone means no TZ: the image keeps its own default, and the absence is
// visible in the spec instead of faked by a value nobody chose.
func TestComputeContainerSpec_NoTimezone(t *testing.T) {
	orch, _, _ := newTimezoneOrchestrator(t, "", nil)
	def := catalog.ContainerDef{Name: "apps-demo", Image: "alpine:3.20"}

	spec, err := orch.computeContainerSpec(&def, "demo")
	require.NoError(t, err)
	_, ok := spec.Environment[timezone.EnvVar]
	assert.False(t, ok, "no zone must not invent a TZ value")
}

// A container that declares no environment at all still gets the zone, so the
// rule does not depend on the app having an environment block.
func TestComputeContainerSpec_AddsEnvMapWhenAbsent(t *testing.T) {
	orch, _, _ := newTimezoneOrchestrator(t, "Asia/Tokyo", nil)
	def := catalog.ContainerDef{Name: "apps-demo", Image: "alpine:3.20"}

	spec, err := orch.computeContainerSpec(&def, "demo")
	require.NoError(t, err)
	assert.Equal(t, "Asia/Tokyo", spec.Environment[timezone.EnvVar])
}

// A saved zone moves the spec revision, and that is the whole propagation: the
// next pass sees a different revision and recreates the container. Two zones
// therefore mean two revisions, and Ensure does the rest.
func TestComputeContainerSpec_TimezoneMovesSpecRevision(t *testing.T) {
	orch, settings, _ := newTimezoneOrchestrator(t, "Etc/UTC", nil)
	def := catalog.ContainerDef{Name: "apps-demo", Image: "alpine:3.20"}

	before, err := orch.computeContainerSpec(&def, "demo")
	require.NoError(t, err)
	beforeRev, err := before.Revision()
	require.NoError(t, err)

	require.NoError(t, settings.Set(store.SettingTimezone, "Europe/Berlin"))

	after, err := orch.computeContainerSpec(&def, "demo")
	require.NoError(t, err)
	afterRev, err := after.Revision()
	require.NoError(t, err)

	assert.NotEqual(t, beforeRev, afterRev, "a zone change must move the spec revision so Ensure recreates")
}

// Clearing the zone is a change like any other: the revision moves again, and the
// container comes back on its image default.
func TestComputeContainerSpec_ClearingTheZoneMovesTheRevision(t *testing.T) {
	orch, settings, _ := newTimezoneOrchestrator(t, "Europe/Berlin", nil)
	def := catalog.ContainerDef{Name: "apps-demo", Image: "alpine:3.20"}

	before, err := orch.computeContainerSpec(&def, "demo")
	require.NoError(t, err)
	beforeRev, err := before.Revision()
	require.NoError(t, err)

	require.NoError(t, settings.Set(store.SettingTimezone, ""))

	after, err := orch.computeContainerSpec(&def, "demo")
	require.NoError(t, err)
	afterRev, err := after.Revision()
	require.NoError(t, err)

	assert.NotEqual(t, beforeRev, afterRev)
}

// A row that names a zone nothing can resolve contributes no TZ, so a bad value
// that reached the row by another route cannot put an unresolvable clock in every
// container. The API refuses such a save; this is the second line.
func TestComputeContainerSpec_UnresolvableZoneContributesNothing(t *testing.T) {
	orch, settings, _ := newTimezoneOrchestrator(t, "Etc/UTC", nil)
	require.NoError(t, settings.Set(store.SettingTimezone, "Mars/Olympus"))
	def := catalog.ContainerDef{Name: "apps-demo", Image: "alpine:3.20"}

	spec, err := orch.computeContainerSpec(&def, "demo")
	require.NoError(t, err)
	_, ok := spec.Environment[timezone.EnvVar]
	assert.False(t, ok)
}

// newTimezoneOrchestratorWithCatalog builds the same clock-backed orchestrator
// as newTimezoneOrchestrator, with a catalog so the system-app rule can be
// exercised.
func newTimezoneOrchestratorWithCatalog(t *testing.T, zone string, cat catalog.CacheInterface) *Orchestrator {
	t.Helper()
	settings := newFakeSettings()
	settings.values[store.SettingTimezone] = zone
	return NewOrchestrator(graph.New(graph.NewMapRepository()), new(MockConfiguratorRegistry), cat,
		t.TempDir(), newTestLogger(), OrchestratorConfig{
			Runtime: RuntimeConfig{Timezone: timezone.NewResolver(settings, store.SettingTimezone, newTestLogger())},
			Stores:  StoresConfig{Settings: settings},
		})
}

// The clock is for the apps the operator reads. A system app keeps the default
// its image ships with, so a zone save cannot recreate the proxy and the
// identity provider to change the timestamps in their own logs.
func TestComputeContainerSpec_SystemAppKeepsItsOwnClock(t *testing.T) {
	cat := NewFakeCatalogCache()
	cat.AddApp(&catalog.App{CatalogID: "traefik", IsSystem: true,
		Containers: []catalog.ContainerDef{{Name: "apps-traefik"}}})
	cat.AddApp(&catalog.App{CatalogID: "jellyfin",
		Containers: []catalog.ContainerDef{{Name: "apps-jellyfin"}}})

	orch := newTimezoneOrchestratorWithCatalog(t, "Europe/Berlin", cat)

	systemSpec, err := orch.computeContainerSpec(
		&catalog.ContainerDef{Name: "apps-traefik", Image: "docker.io/traefik:v3.5"}, "traefik")
	require.NoError(t, err)
	_, ok := systemSpec.Environment[timezone.EnvVar]
	assert.False(t, ok, "a system app must not carry the operator's clock")

	userSpec, err := orch.computeContainerSpec(
		&catalog.ContainerDef{Name: "apps-jellyfin", Image: "docker.io/jellyfin/jellyfin:10.10.7"}, "jellyfin")
	require.NoError(t, err)
	assert.Equal(t, "Europe/Berlin", userSpec.Environment[timezone.EnvVar],
		"a user app still gets the clock, which is the point of the setting")
}

// The revision is the mechanism: a zone save moves a user app's spec revision and
// leaves a system app's alone. If this regressed, the save would recreate
// Authentik again and take login down.
func TestComputeContainerSpec_ZoneSaveLeavesSystemRevisionAlone(t *testing.T) {
	cat := NewFakeCatalogCache()
	cat.AddApp(&catalog.App{CatalogID: "authentik", IsSystem: true,
		Containers: []catalog.ContainerDef{{Name: "apps-authentik-server"}}})
	cat.AddApp(&catalog.App{CatalogID: "radicale",
		Containers: []catalog.ContainerDef{{Name: "apps-radicale"}}})

	settings := newFakeSettings()
	settings.values[store.SettingTimezone] = "Etc/UTC"
	orch := NewOrchestrator(graph.New(graph.NewMapRepository()), new(MockConfiguratorRegistry), cat,
		t.TempDir(), newTestLogger(), OrchestratorConfig{
			Runtime: RuntimeConfig{Timezone: timezone.NewResolver(settings, store.SettingTimezone, newTestLogger())},
			Stores:  StoresConfig{Settings: settings},
		})

	revision := func(name, appID, image string) string {
		t.Helper()
		spec, err := orch.computeContainerSpec(&catalog.ContainerDef{Name: name, Image: image}, appID)
		require.NoError(t, err)
		rev, err := spec.Revision()
		require.NoError(t, err)
		return rev
	}

	systemBefore := revision("apps-authentik-server", "authentik", "ghcr.io/goauthentik/server:2025.10.4")
	userBefore := revision("apps-radicale", "radicale", "docker.io/tomsquest/docker-radicale:3.5.0.1")

	require.NoError(t, settings.Set(store.SettingTimezone, "Europe/Berlin"))

	assert.Equal(t, systemBefore,
		revision("apps-authentik-server", "authentik", "ghcr.io/goauthentik/server:2025.10.4"),
		"a zone save must not move a system app's revision")
	assert.NotEqual(t, userBefore,
		revision("apps-radicale", "radicale", "docker.io/tomsquest/docker-radicale:3.5.0.1"),
		"a zone save must reach the user apps")
}
