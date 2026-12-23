// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// spaceTestModule builds an apps module with one app that declares a 5 GB
// estimate and a stubbed free-space reader.
func spaceTestModule(t *testing.T, freeBytes uint64) (*appsModule, *FakeOrchestrator) {
	return spaceTestModuleWithEstimate(t, freeBytes, 5120)
}

// spaceTestModuleWithEstimate builds an apps module with one app that declares
// estimateMB and a stubbed free-space reader.
func spaceTestModuleWithEstimate(t *testing.T, freeBytes uint64, estimateMB int) (*appsModule, *FakeOrchestrator) {
	t.Helper()
	cache := NewFakeCatalogCache()
	addAppToCache(cache, &catalog.App{
		CatalogID:       "jellyfin",
		DisplayName:     "Jellyfin",
		EstimatedSizeMB: estimateMB,
	})
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	mod := NewAppsModule(cache, NewFakeAppStore(), orch, logger)
	mod.SetFreeBytes(func() (uint64, error) { return freeBytes, nil })
	return mod, orch
}

func TestAppsModule_Install_InsufficientSpaceRejected(t *testing.T) {
	// 2 GiB free minus the 1 GiB floor leaves 1 GiB; a 5 GB estimate must not
	// fit, and the install must not be submitted.
	mod, orch := spaceTestModule(t, 2<<30)

	_, _, err := mod.Install("jellyfin")
	require.Error(t, err)
	var space *insufficientSpaceError
	require.ErrorAs(t, err, &space, "expected an insufficient-space refusal")
	assert.Equal(t, 5120, space.estimateMB)
	assert.Equal(t, 2048, space.freeMB)
	assert.Equal(t, 0, orch.IntentCount(), "a refused install must not submit an intent")
}

func TestAppsModule_Install_SpaceEnoughProceeds(t *testing.T) {
	// 20 GiB free: the 5 GB estimate fits above the floor.
	mod, orch := spaceTestModule(t, 20<<30)

	ref, _, err := mod.Install("jellyfin")
	require.NoError(t, err)
	assert.NotEmpty(t, ref.ID)
	assert.Equal(t, 1, orch.IntentCount())
}

// The safety floor comes off the free space, not onto it. An estimate that
// fits the raw free space but not the free space minus the floor must be
// refused, so an install never drives the disk below the floor.
func TestAppsModule_Install_FloorComesOffTheFreeSpace(t *testing.T) {
	// 6 GiB free minus the 1 GiB floor leaves 5 GiB. A 5.5 GiB estimate fits
	// the raw free space but not the free space minus the floor.
	mod, orch := spaceTestModuleWithEstimate(t, 6<<30, 5632)

	_, _, err := mod.Install("jellyfin")
	var space *insufficientSpaceError
	require.ErrorAs(t, err, &space, "an estimate over free space minus the floor must be refused")
	assert.Equal(t, 5632, space.estimateMB)
	assert.Equal(t, 6144, space.freeMB)
	assert.Equal(t, 0, orch.IntentCount(), "a refused install must not submit an intent")
}

func TestAppsModule_Install_NoEstimateSkipsCheck(t *testing.T) {
	// An app with no size estimate and no local images has nothing to compare,
	// so even zero free space must not block it.
	cache := NewFakeCatalogCache()
	addAppToCache(cache, &catalog.App{CatalogID: "navidrome", DisplayName: "Navidrome"})
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	mod := NewAppsModule(cache, NewFakeAppStore(), orch, logger)
	mod.SetFreeBytes(func() (uint64, error) { return 0, nil })

	ref, _, err := mod.Install("navidrome")
	require.NoError(t, err)
	assert.NotEmpty(t, ref.ID)
}

func TestAppsModule_InstallHandler_InsufficientSpaceIs400(t *testing.T) {
	mod, _ := spaceTestModule(t, 2<<30)
	r := chi.NewRouter()
	r.Post("/apps/{name}/install", mod.InstallHandler())

	req := httptest.NewRequest(http.MethodPost, "/apps/jellyfin/install", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	require.Equal(t, http.StatusBadRequest, w.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	// The 400 must name both numbers: the estimate and the free space.
	errMsg, _ := body["error"].(string)
	assert.Contains(t, errMsg, "5120", "the error must name the estimate")
	assert.Contains(t, errMsg, "2048", "the error must name the free space")
	assert.Equal(t, float64(5120), body["estimateMB"])
	assert.Equal(t, float64(2048), body["freeMB"])
}

// The estimate resolver feeds the same check: an undeclared estimate filled
// from local images is refused the same way a declared one is.
func TestAppsModule_Install_InsufficientSpaceFromImageEstimate(t *testing.T) {
	cache := NewFakeCatalogCache()
	addAppToCache(cache, &catalog.App{
		CatalogID:   "authentik",
		DisplayName: "Authentik",
		Containers: []catalog.ContainerDef{
			{Name: "apps-authentik-server", Image: "ghcr.io/goauthentik/server:2025.10.3"},
		},
	})
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	mod := NewAppsModule(cache, NewFakeAppStore(), orch, logger)
	mod.SetImageSizeResolver(func(_ context.Context, image string) (int64, bool) {
		if image == "ghcr.io/goauthentik/server:2025.10.3" {
			return 6442450944, true // 6 GiB
		}
		return 0, false
	})
	mod.SetFreeBytes(func() (uint64, error) { return 4 << 30, nil }) // 4 GiB free

	_, _, err := mod.Install("authentik")
	var space *insufficientSpaceError
	require.ErrorAs(t, err, &space)
	assert.Equal(t, 6144, space.estimateMB)
	assert.Equal(t, 0, orch.IntentCount())
}
