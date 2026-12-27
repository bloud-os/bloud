// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	containerruntime "github.com/bloud-os/bloud/services/host-agent/internal/container"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/graph"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// gcFakeRuntime is a container runtime that doubles as the ImageStore
// capability: the tests set the image store and the container set, and record
// every removal.
type gcFakeRuntime struct {
	images     []containerruntime.ImageInfo
	containers []containerruntime.ContainerInfo
	listErr    error
	removeErr  error
	removed    []string
}

func (f *gcFakeRuntime) EnsureNetwork(context.Context, string) error { return nil }
func (f *gcFakeRuntime) Ensure(context.Context, containerruntime.Spec) (containerruntime.EnsureResult, error) {
	return containerruntime.EnsureResult{}, nil
}
func (f *gcFakeRuntime) Remove(context.Context, string) error        { return nil }
func (f *gcFakeRuntime) RemoveNetwork(context.Context, string) error { return nil }
func (f *gcFakeRuntime) Inspect(context.Context, string) (containerruntime.State, error) {
	return containerruntime.State{}, nil
}
func (f *gcFakeRuntime) Exec(context.Context, string, []string) error { return nil }

func (f *gcFakeRuntime) ListContainers(context.Context) ([]containerruntime.ContainerInfo, error) {
	return f.containers, nil
}

func (f *gcFakeRuntime) ListImages(context.Context) ([]containerruntime.ImageInfo, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.images, nil
}

func (f *gcFakeRuntime) RemoveImage(_ context.Context, reference string) error {
	if f.removeErr != nil {
		return f.removeErr
	}
	f.removed = append(f.removed, reference)
	return nil
}

// newGCOrchestrator builds an orchestrator with the image collector wired:
// one installed app ("demo") whose catalog entry declares one image, a
// runtime that carries an image store, and a temp data dir for the state
// file.
func newGCOrchestrator(t *testing.T, grace time.Duration) (*Orchestrator, *gcFakeRuntime, string) {
	t.Helper()
	dataDir := t.TempDir()

	appStore := NewFakeAppStore()
	require.NoError(t, appStore.Install("demo", "Demo", "1.0", nil, nil))

	catalogCache := NewFakeCatalogCache()
	catalogCache.AddApp(&catalog.App{
		CatalogID:   "demo",
		DisplayName: "Demo",
		Containers: []catalog.ContainerDef{
			{Name: "apps-demo", Image: "docker.io/library/demo:2.0"},
		},
	})

	runtime := &gcFakeRuntime{}
	orch := NewOrchestrator(
		graph.New(graph.NewMapRepository()),
		nil,
		catalogCache,
		dataDir,
		newTestLogger(),
		OrchestratorConfig{
			Tuning:  TuningConfig{ImageGCGrace: grace},
			Runtime: RuntimeConfig{Containers: runtime},
			Stores:  StoresConfig{AppStore: appStore},
		},
	)
	return orch, runtime, dataDir
}

// seedGCState writes a collector state file directly, so a test can age a
// candidate or set the tracked references without waiting for a pass.
func seedGCState(t *testing.T, dataDir string, firstSeen map[string]time.Time, tracked []string) {
	t.Helper()
	state := imageGCState{FirstSeen: firstSeen, Tracked: make(map[string]bool)}
	for _, ref := range tracked {
		state.Tracked[ref] = true
	}
	writeGCState(t, dataDir, state)
}

func writeGCState(t *testing.T, dataDir string, state imageGCState) {
	t.Helper()
	raw, err := json.Marshal(state)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dataDir, "image-gc.json"), raw, 0o644))
}

func gcStateFile(t *testing.T, dataDir string) imageGCState {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dataDir, "image-gc.json"))
	require.NoError(t, err)
	var state imageGCState
	require.NoError(t, json.Unmarshal(raw, &state))
	return state
}

// TestImageGCKeepsDeclaredAndRemovesOldCatalogOwned is the definition-of-done
// test: every image an installed app declares stays, and an old catalog-owned
// tagged image that no installed app declares is removed.
func TestImageGCKeepsDeclaredAndRemovesOldCatalogOwned(t *testing.T) {
	orch, runtime, dataDir := newGCOrchestrator(t, time.Hour)
	runtime.images = []containerruntime.ImageInfo{
		{ID: "id-demo2", Tags: []string{"docker.io/library/demo:2.0"}, Size: 200},
		{ID: "id-demo1", Tags: []string{"docker.io/library/demo:1.0"}, Size: 100},
	}
	// The old pin was tracked by an earlier pass and was a candidate an hour
	// ago: past the grace.
	seedGCState(t, dataDir, map[string]time.Time{"id-demo1": time.Now().Add(-time.Hour)},
		[]string{"docker.io/library/demo:1.0"})

	orch.runImageGC(context.Background())

	assert.Equal(t, []string{"docker.io/library/demo:1.0"}, runtime.removed,
		"only the catalog image no installed app declares is removed")

	state := gcStateFile(t, dataDir)
	assert.Empty(t, state.FirstSeen, "the removed candidate leaves no first-seen entry")
	assert.Equal(t, map[string]bool{"docker.io/library/demo:2.0": true}, state.Tracked,
		"only the catalog reference stays tracked")
}

// TestImageGCKeepsEveryDeclaredImage pins the never clause: a declared image
// is kept whatever its age, including a shared image and a digest-pinned one.
func TestImageGCKeepsEveryDeclaredImage(t *testing.T) {
	orch, runtime, dataDir := newGCOrchestrator(t, time.Nanosecond)
	runtime.images = []containerruntime.ImageInfo{
		{ID: "id-demo2", Tags: []string{"docker.io/library/demo:2.0"}, Size: 200},
		// Declared, old, in use: kept three times over.
		{ID: "id-shared", Tags: []string{"docker.io/library/demo:2.0"}, Digest: "sha256:aaaa"},
	}
	runtime.containers = []containerruntime.ContainerInfo{
		{Name: "apps-demo", Image: "docker.io/library/demo:2.0", ImageID: "id-demo2"},
	}
	seedGCState(t, dataDir, map[string]time.Time{
		"id-demo2":  time.Now().Add(-100 * time.Hour),
		"id-shared": time.Now().Add(-100 * time.Hour),
	}, []string{"docker.io/library/demo:2.0"})

	orch.runImageGC(context.Background())

	assert.Empty(t, runtime.removed)
}

// TestImageGCKeepsImagesAContainerUses pins the other never clause: an image
// no app declares but a live container references stays, whether the match is
// by tag or by image ID.
func TestImageGCKeepsImagesAContainerUses(t *testing.T) {
	orch, runtime, dataDir := newGCOrchestrator(t, time.Nanosecond)
	runtime.images = []containerruntime.ImageInfo{
		{ID: "id-by-tag", Tags: []string{"docker.io/library/manual:1"}, Size: 10},
		{ID: "id-by-id", Tags: []string{"docker.io/library/other:2"}, Size: 20},
		{ID: "id-free", Tags: []string{"docker.io/library/free:3"}, Size: 30},
	}
	runtime.containers = []containerruntime.ContainerInfo{
		{Name: "apps-demo", Image: "docker.io/library/manual:1", ImageID: "other-id"},
		{Name: "apps-extra", Image: "some-name", ImageID: "id-by-id"},
	}
	seedGCState(t, dataDir, map[string]time.Time{
		"id-by-tag": time.Now().Add(-100 * time.Hour),
		"id-by-id":  time.Now().Add(-100 * time.Hour),
		"id-free":   time.Now().Add(-100 * time.Hour),
	}, []string{
		"docker.io/library/manual:1",
		"docker.io/library/other:2",
		"docker.io/library/free:3",
	})

	orch.runImageGC(context.Background())

	assert.Equal(t, []string{"docker.io/library/free:3"}, runtime.removed,
		"only the image no container references is removed")
}

// TestImageGCGraceDelaysTheRemoval pins the grace: a candidate is reported on
// its first observation and removed only once the grace has run.
func TestImageGCGraceDelaysTheRemoval(t *testing.T) {
	orch, runtime, dataDir := newGCOrchestrator(t, time.Hour)
	runtime.images = []containerruntime.ImageInfo{
		{ID: "id-demo1", Tags: []string{"docker.io/library/demo:1.0"}, Size: 100},
	}
	seedGCState(t, dataDir, map[string]time.Time{}, []string{"docker.io/library/demo:1.0"})

	// First pass: the candidate is seen and reported, never removed.
	orch.runImageGC(context.Background())
	assert.Empty(t, runtime.removed)
	state := gcStateFile(t, dataDir)
	require.Len(t, state.FirstSeen, 1)
	assert.WithinDuration(t, time.Now(), state.FirstSeen["id-demo1"], time.Minute)

	// Second pass inside the grace: still kept.
	orch.runImageGC(context.Background())
	assert.Empty(t, runtime.removed)

	// Age the candidate past the grace: the next pass removes it.
	seedGCState(t, dataDir, map[string]time.Time{"id-demo1": time.Now().Add(-2 * time.Hour)},
		[]string{"docker.io/library/demo:1.0"})
	orch.runImageGC(context.Background())
	assert.Equal(t, []string{"docker.io/library/demo:1.0"}, runtime.removed)
}

// TestImageGCNeverTouchesUntaggedImages: a digest-pinned or intermediate
// image has no tag to check, so the collector leaves it alone.
func TestImageGCNeverTouchesUntaggedImages(t *testing.T) {
	orch, runtime, dataDir := newGCOrchestrator(t, time.Nanosecond)
	runtime.images = []containerruntime.ImageInfo{
		{ID: "id-untagged", Tags: []string{}, Digest: "sha256:bbbb", Size: 50},
	}
	seedGCState(t, dataDir, map[string]time.Time{"id-untagged": time.Now().Add(-100 * time.Hour)}, nil)

	orch.runImageGC(context.Background())

	assert.Empty(t, runtime.removed)
}

// TestImageGCFollowsADeclaredDigest keeps a digest-pinned image through its
// digest even when the tag set does not match. The image fails every other
// check: no installed app declares its tag, and its tracked tag is past the
// grace, so only the digest match keeps it.
func TestImageGCFollowsADeclaredDigest(t *testing.T) {
	dataDir := t.TempDir()
	appStore := NewFakeAppStore()
	require.NoError(t, appStore.Install("pinner", "Pinner", "1.0", nil, nil))
	catalogCache := NewFakeCatalogCache()
	catalogCache.AddApp(&catalog.App{
		CatalogID: "pinner",
		Containers: []catalog.ContainerDef{
			{Name: "apps-pinner", Image: "ghcr.io/example/tool@sha256:cccc"},
		},
	})
	runtime := &gcFakeRuntime{}
	orch := NewOrchestrator(graph.New(graph.NewMapRepository()), nil, catalogCache, dataDir, newTestLogger(),
		OrchestratorConfig{
			Tuning:  TuningConfig{ImageGCGrace: time.Nanosecond},
			Runtime: RuntimeConfig{Containers: runtime},
			Stores:  StoresConfig{AppStore: appStore},
		})

	// The same image under a tag no app declares. The tag is tracked and past
	// the grace, so the digest match is the only reason it stays.
	runtime.images = []containerruntime.ImageInfo{
		{ID: "id-pinned", Tags: []string{"ghcr.io/example/tool:old"}, Digest: "sha256:cccc", Size: 60},
	}
	seedGCState(t, dataDir, map[string]time.Time{"id-pinned": time.Now().Add(-100 * time.Hour)},
		[]string{"ghcr.io/example/tool:old"})

	orch.runImageGC(context.Background())

	assert.Empty(t, runtime.removed)
}

// TestImageGCIsBestEffort: a failed list or a failed removal is logged and
// the pass moves on, and the state entry survives a failed removal so the
// next pass retries.
func TestImageGCIsBestEffort(t *testing.T) {
	orch, runtime, dataDir := newGCOrchestrator(t, time.Nanosecond)
	runtime.images = []containerruntime.ImageInfo{
		{ID: "id-demo1", Tags: []string{"docker.io/library/demo:1.0"}, Size: 100},
	}

	runtime.listErr = os.ErrNotExist
	orch.runImageGC(context.Background())
	assert.Empty(t, runtime.removed)
	runtime.listErr = nil

	seedGCState(t, dataDir, map[string]time.Time{"id-demo1": time.Now().Add(-100 * time.Hour)},
		[]string{"docker.io/library/demo:1.0"})
	runtime.removeErr = errors.New("image is in use by a container")
	orch.runImageGC(context.Background())
	assert.Empty(t, runtime.removed)

	// The entry survived the failure, so the next pass retries the removal.
	state := gcStateFile(t, dataDir)
	assert.Contains(t, state.FirstSeen, "id-demo1")

	runtime.removeErr = nil
	orch.runImageGC(context.Background())
	assert.Equal(t, []string{"docker.io/library/demo:1.0"}, runtime.removed)
}

// TestImageGCDisabledByNegativeGrace: "off" means no collector at all.
func TestImageGCDisabledByNegativeGrace(t *testing.T) {
	orch, runtime, dataDir := newGCOrchestrator(t, -1)
	runtime.images = []containerruntime.ImageInfo{
		{ID: "id-demo1", Tags: []string{"docker.io/library/demo:1.0"}, Size: 100},
	}
	seedGCState(t, dataDir, map[string]time.Time{"id-demo1": time.Now().Add(-100 * time.Hour)},
		[]string{"docker.io/library/demo:1.0"})

	orch.runImageGC(context.Background())

	assert.Empty(t, runtime.removed)
	_, err := os.Stat(filepath.Join(dataDir, "image-gc.json"))
	assert.NoError(t, err, "the disabled collector does not touch the state file")
}

// TestImageGCWantsOnlyInstalledApps: an image an uninstalled app left behind
// is a candidate, and an image only a catalog app that is not installed
// declares is also a candidate. The wanted set is the installed set.
func TestImageGCWantsOnlyInstalledApps(t *testing.T) {
	dataDir := t.TempDir()
	appStore := NewFakeAppStore()
	require.NoError(t, appStore.Install("demo", "Demo", "1.0", nil, nil))
	// "gone" was installed once and is no longer in the store.
	catalogCache := NewFakeCatalogCache()
	catalogCache.AddApp(&catalog.App{
		CatalogID: "demo",
		Containers: []catalog.ContainerDef{
			{Name: "apps-demo", Image: "docker.io/library/demo:2.0"},
		},
	})
	catalogCache.AddApp(&catalog.App{
		CatalogID: "gone",
		Containers: []catalog.ContainerDef{
			{Name: "apps-gone", Image: "docker.io/library/gone:1.0"},
		},
	})
	runtime := &gcFakeRuntime{}
	orch := NewOrchestrator(graph.New(graph.NewMapRepository()), nil, catalogCache, dataDir, newTestLogger(),
		OrchestratorConfig{
			Tuning:  TuningConfig{ImageGCGrace: time.Nanosecond},
			Runtime: RuntimeConfig{Containers: runtime},
			Stores:  StoresConfig{AppStore: appStore},
		})
	runtime.images = []containerruntime.ImageInfo{
		{ID: "id-demo2", Tags: []string{"docker.io/library/demo:2.0"}, Size: 10},
		{ID: "id-gone", Tags: []string{"docker.io/library/gone:1.0"}, Size: 20},
	}
	seedGCState(t, dataDir, map[string]time.Time{"id-gone": time.Now().Add(-100 * time.Hour)},
		[]string{"docker.io/library/gone:1.0"})

	orch.runImageGC(context.Background())

	assert.Equal(t, []string{"docker.io/library/gone:1.0"}, runtime.removed)
}

// TestImageGCMatchesTheNormalizedPin pins the form the live store takes: a
// catalog pin of "docker.io/traefik:v3.7" is stored by podman as
// "docker.io/library/traefik:v3.7". The declared pin and the stored tag are
// the same image, so the collector keeps it.
func TestImageGCMatchesTheNormalizedPin(t *testing.T) {
	dataDir := t.TempDir()
	appStore := NewFakeAppStore()
	require.NoError(t, appStore.Install("traefik", "Traefik", "1.0", nil, nil))
	catalogCache := NewFakeCatalogCache()
	catalogCache.AddApp(&catalog.App{
		CatalogID: "traefik",
		Containers: []catalog.ContainerDef{
			{Name: "apps-traefik", Image: "docker.io/traefik:v3.7"},
		},
	})
	runtime := &gcFakeRuntime{}
	orch := NewOrchestrator(graph.New(graph.NewMapRepository()), nil, catalogCache, dataDir, newTestLogger(),
		OrchestratorConfig{
			Tuning:  TuningConfig{ImageGCGrace: time.Nanosecond},
			Runtime: RuntimeConfig{Containers: runtime},
			Stores:  StoresConfig{AppStore: appStore},
		})

	// The stored tag carries the library namespace the pin does not spell.
	runtime.images = []containerruntime.ImageInfo{
		{ID: "id-traefik", Tags: []string{"docker.io/library/traefik:v3.7"}, Size: 100},
	}
	seedGCState(t, dataDir, map[string]time.Time{"id-traefik": time.Now().Add(-100 * time.Hour)},
		[]string{"docker.io/library/traefik:v3.7"})

	orch.runImageGC(context.Background())

	assert.Empty(t, runtime.removed)
}

// TestImageGCLeavesOperatorImages pins the ownership rule: an image the
// catalog never declared is the operator's, so it stays even past the grace.
func TestImageGCLeavesOperatorImages(t *testing.T) {
	orch, runtime, dataDir := newGCOrchestrator(t, time.Nanosecond)
	runtime.images = []containerruntime.ImageInfo{
		{ID: "id-operator", Tags: []string{"localhost/operator:local"}, Size: 100},
	}
	// Even a first-seen entry from an earlier pass is not ownership.
	seedGCState(t, dataDir, map[string]time.Time{
		"id-operator": time.Now().Add(-100 * time.Hour),
	}, nil)

	orch.runImageGC(context.Background())

	assert.Empty(t, runtime.removed, "an operator image is never removed")
	state := gcStateFile(t, dataDir)
	assert.NotContains(t, state.FirstSeen, "id-operator")
	assert.Equal(t, map[string]bool{"docker.io/library/demo:2.0": true}, state.Tracked)
}

// TestImageGCPreservesAnUntrackedOperatorTag: when a catalog-owned image also
// carries a tag the catalog never declared, the collector removes only the
// tracked tag and leaves the operator's tag reference alone.
func TestImageGCPreservesAnUntrackedOperatorTag(t *testing.T) {
	orch, runtime, dataDir := newGCOrchestrator(t, time.Hour)
	runtime.images = []containerruntime.ImageInfo{
		{ID: "id-mixed", Tags: []string{"docker.io/library/demo:1.0", "localhost/operator:local"}, Size: 100},
	}
	seedGCState(t, dataDir, map[string]time.Time{"id-mixed": time.Now().Add(-2 * time.Hour)},
		[]string{"docker.io/library/demo:1.0"})

	orch.runImageGC(context.Background())

	assert.Equal(t, []string{"docker.io/library/demo:1.0"}, runtime.removed,
		"only the tracked catalog tag is removed; the operator tag stays")
	state := gcStateFile(t, dataDir)
	assert.Empty(t, state.FirstSeen, "the removed candidate leaves no first-seen entry")
	assert.Equal(t, map[string]bool{"docker.io/library/demo:2.0": true}, state.Tracked,
		"only the tracked catalog reference stays")
}

// TestImageGCKeepsATagDigestPinByItsTag pins the wanted tag-only form of a
// tag@digest pin: the local image carries the pin's tag but not its digest,
// and the tag is tracked past the grace, so only the wanted tag keeps it.
func TestImageGCKeepsATagDigestPinByItsTag(t *testing.T) {
	dataDir := t.TempDir()
	appStore := NewFakeAppStore()
	require.NoError(t, appStore.Install("tool", "Tool", "1.0", nil, nil))
	catalogCache := NewFakeCatalogCache()
	catalogCache.AddApp(&catalog.App{
		CatalogID: "tool",
		Containers: []catalog.ContainerDef{
			{Name: "apps-tool", Image: "docker.io/x/tool:1.0@sha256:aaaa"},
		},
	})
	runtime := &gcFakeRuntime{}
	orch := NewOrchestrator(graph.New(graph.NewMapRepository()), nil, catalogCache, dataDir, newTestLogger(),
		OrchestratorConfig{
			Tuning:  TuningConfig{ImageGCGrace: time.Nanosecond},
			Runtime: RuntimeConfig{Containers: runtime},
			Stores:  StoresConfig{AppStore: appStore},
		})

	// Podman reports the tag, not the pin, and the local digest is not the one
	// the pin names, so the wanted tag-only form is the only reason it stays.
	runtime.images = []containerruntime.ImageInfo{
		{ID: "id-tool", Tags: []string{"docker.io/x/tool:1.0"}, Digest: "sha256:bbbb", Size: 80},
	}
	seedGCState(t, dataDir, map[string]time.Time{"id-tool": time.Now().Add(-100 * time.Hour)},
		[]string{"docker.io/x/tool:1.0"})

	orch.runImageGC(context.Background())

	assert.Empty(t, runtime.removed,
		"the tag-only form of an installed tag@digest pin keeps the image")
	state := gcStateFile(t, dataDir)
	assert.Empty(t, state.FirstSeen, "a wanted image is no longer a candidate")
	assert.Contains(t, state.Tracked, "docker.io/x/tool:1.0")
}

// TestImageGCReclaimsATagDigestPin pins the "repo:tag@sha256:..." form the
// catalog uses for several apps: the collector tracks the normalized tag-only
// form podman reports in RepoTags, in addition to the full reference.
func TestImageGCReclaimsATagDigestPin(t *testing.T) {
	dataDir := t.TempDir()
	appStore := NewFakeAppStore()
	catalogCache := NewFakeCatalogCache()
	catalogCache.AddApp(&catalog.App{
		CatalogID: "pinned",
		Containers: []catalog.ContainerDef{
			{Name: "apps-pinned", Image: "docker.io/pimsync:1.0.12@sha256:dddd"},
		},
	})
	runtime := &gcFakeRuntime{}
	orch := NewOrchestrator(graph.New(graph.NewMapRepository()), nil, catalogCache, dataDir, newTestLogger(),
		OrchestratorConfig{
			Tuning:  TuningConfig{ImageGCGrace: time.Hour},
			Runtime: RuntimeConfig{Containers: runtime},
			Stores:  StoresConfig{AppStore: appStore},
		})
	runtime.images = []containerruntime.ImageInfo{
		{ID: "id-pinned", Tags: []string{"docker.io/library/pimsync:1.0.12"}, Size: 70},
	}

	// First pass: the catalog declares the pin, so the pass tracks both forms
	// and starts the candidate clock.
	orch.runImageGC(context.Background())
	assert.Empty(t, runtime.removed)
	state := gcStateFile(t, dataDir)
	assert.Contains(t, state.Tracked, "docker.io/library/pimsync:1.0.12",
		"the tag-only form of a tag@digest pin is tracked, normalized")
	assert.Contains(t, state.Tracked, "docker.io/library/pimsync:1.0.12@sha256:dddd",
		"the full pin stays tracked too")

	// The catalog drops the pin, and the grace has run.
	catalogCache.AddApp(&catalog.App{
		CatalogID: "pinned",
		Containers: []catalog.ContainerDef{
			{Name: "apps-pinned", Image: "docker.io/library/pimsync:2.0"},
		},
	})
	state.FirstSeen["id-pinned"] = time.Now().Add(-2 * time.Hour)
	writeGCState(t, dataDir, state)

	orch.runImageGC(context.Background())

	assert.Equal(t, []string{"docker.io/library/pimsync:1.0.12"}, runtime.removed,
		"the tracked tag-only form is reclaimed after the catalog drops the pin")
}

// TestImageGCReclaimsAPinRemovedFromTheCatalog: an old pin stays tracked
// after the catalog drops it, so it is reclaimed once the grace has run.
func TestImageGCReclaimsAPinRemovedFromTheCatalog(t *testing.T) {
	orch, runtime, dataDir := newGCOrchestrator(t, time.Hour)
	catalogCache := orch.catalog.(*FakeCatalogCache)
	catalogCache.AddApp(&catalog.App{
		CatalogID: "oldpin",
		Containers: []catalog.ContainerDef{
			{Name: "apps-oldpin", Image: "docker.io/library/demo:1.0"},
		},
	})
	runtime.images = []containerruntime.ImageInfo{
		{ID: "id-demo2", Tags: []string{"docker.io/library/demo:2.0"}, Size: 200},
		{ID: "id-demo1", Tags: []string{"docker.io/library/demo:1.0"}, Size: 100},
	}

	// First pass: the catalog declares the old pin, so the pass tracks it.
	orch.runImageGC(context.Background())
	assert.Empty(t, runtime.removed)
	state := gcStateFile(t, dataDir)
	require.Contains(t, state.Tracked, "docker.io/library/demo:1.0")
	require.Contains(t, state.FirstSeen, "id-demo1")

	// The catalog drops the old pin, and the grace has run.
	catalogCache.AddApp(&catalog.App{
		CatalogID: "oldpin",
		Containers: []catalog.ContainerDef{
			{Name: "apps-oldpin", Image: "docker.io/library/demo:2.0"},
		},
	})
	state.FirstSeen["id-demo1"] = time.Now().Add(-2 * time.Hour)
	writeGCState(t, dataDir, state)

	orch.runImageGC(context.Background())

	assert.Equal(t, []string{"docker.io/library/demo:1.0"}, runtime.removed,
		"the old pin stays owned by Bloud after the catalog drops it")
}

// TestImageGCMissingStateNeverRemovesAnUnknownImage: no state history, or an
// old state file with no tracked set, never makes an unknown image owned.
func TestImageGCMissingStateNeverRemovesAnUnknownImage(t *testing.T) {
	orch, runtime, dataDir := newGCOrchestrator(t, time.Nanosecond)
	runtime.images = []containerruntime.ImageInfo{
		{ID: "id-unknown", Tags: []string{"docker.io/library/unknown:1.0"}, Size: 100},
	}

	// No state file at all: repeated passes remove nothing.
	orch.runImageGC(context.Background())
	orch.runImageGC(context.Background())
	assert.Empty(t, runtime.removed, "missing history never owns an unknown image")

	// An old state file with only firstSeen also removes nothing.
	raw, err := json.Marshal(map[string]any{
		"firstSeen": map[string]time.Time{"id-unknown": time.Now().Add(-100 * time.Hour)},
	})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dataDir, "image-gc.json"), raw, 0o644))

	orch.runImageGC(context.Background())
	assert.Empty(t, runtime.removed, "an old state file does not own an unknown image")
	state := gcStateFile(t, dataDir)
	assert.NotContains(t, state.FirstSeen, "id-unknown")
}
