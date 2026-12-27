// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/orchestrator"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---- Test helpers ----

// addAppToCache is a test helper to add an app to the existing FakeCatalogCache
func addAppToCache(cache *FakeCatalogCache, app *catalog.App) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	cache.apps[app.CatalogID] = app
}

// FakeOrchestrator collects submitted intents for testing.
//
// Submit only records the intent: the real orchestrator writes no store row
// at submit time, and the handler synthesizes the 202 response's app record
// from the catalog, so the fake must not emulate a write either.
type FakeOrchestrator struct {
	mu      sync.Mutex
	intents []orchestrator.Intent
	readyCh chan struct{}
}

func newFakeOrchestrator() *FakeOrchestrator {
	return &FakeOrchestrator{readyCh: make(chan struct{})}
}

func (f *FakeOrchestrator) Submit(intent orchestrator.Intent) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.intents = append(f.intents, intent)
}

func (f *FakeOrchestrator) Start(ctx context.Context) {
	close(f.readyCh)
}

// CanRevokeClientSessions reports true: the apps-module tests install and
// uninstall, and none of them assert a client-credential lockout.
func (f *FakeOrchestrator) CanRevokeClientSessions(string) bool { return true }

func (f *FakeOrchestrator) Ready() <-chan struct{} {
	return f.readyCh
}

func (f *FakeOrchestrator) Stop() {}

func (f *FakeOrchestrator) Status() orchestrator.OrchestratorStatus {
	return orchestrator.OrchestratorStatus{}
}

func (f *FakeOrchestrator) LastIntent() orchestrator.Intent {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.intents) == 0 {
		return nil
	}
	return f.intents[len(f.intents)-1]
}

func (f *FakeOrchestrator) IntentCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.intents)
}

// ---- AppsModule unit tests ----

func TestAppsModule_Install_EnqueuesIntent(t *testing.T) {
	cache := NewFakeCatalogCache()
	addAppToCache(cache, &catalog.App{CatalogID: "jellyfin", DisplayName: "Jellyfin"})
	appStore := NewFakeAppStore()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	mod := NewAppsModule(cache, appStore, orch, logger)

	ref, app, err := mod.Install("jellyfin")
	require.NoError(t, err)
	assert.NotEmpty(t, ref.ID)
	assert.Equal(t, 1, orch.IntentCount())

	intent, ok := orch.LastIntent().(orchestrator.InstallAppIntent)
	assert.True(t, ok, "expected InstallAppIntent")
	assert.Equal(t, "jellyfin", intent.AppName)

	// The app record is synthesized from the catalog and returned alongside
	// the intent ref: no store row exists yet, because Submit writes nothing.
	require.NotNil(t, app)
	assert.Equal(t, "jellyfin", app.CatalogID)
	assert.Equal(t, store.AppStatusInstalling, app.Status)
}

func TestAppsModule_Install_NotFound(t *testing.T) {
	cache := NewFakeCatalogCache()
	appStore := NewFakeAppStore()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	mod := NewAppsModule(cache, appStore, orch, logger)

	_, _, err := mod.Install("nonexistent")
	assert.Error(t, err)
	assert.Equal(t, 0, orch.IntentCount())
}

func TestAppsModule_Uninstall_DefaultsClearDataFalse(t *testing.T) {
	cache := NewFakeCatalogCache()
	appStore := NewFakeAppStore()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	mod := NewAppsModule(cache, appStore, orch, logger)

	ref, err := mod.Uninstall("jellyfin", false)
	require.NoError(t, err)

	intent, ok := orch.LastIntent().(orchestrator.UninstallAppIntent)
	assert.True(t, ok)
	assert.Equal(t, "jellyfin", intent.AppName)
	assert.False(t, intent.ClearData)
	assert.NotEmpty(t, ref.ID)
}

func TestAppsModule_Uninstall_ClearData(t *testing.T) {
	cache := NewFakeCatalogCache()
	appStore := NewFakeAppStore()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	mod := NewAppsModule(cache, appStore, orch, logger)

	ref, err := mod.Uninstall("jellyfin", true)
	require.NoError(t, err)

	intent, ok := orch.LastIntent().(orchestrator.UninstallAppIntent)
	assert.True(t, ok)
	assert.True(t, intent.ClearData)
	assert.NotEmpty(t, ref.ID)
}

func TestAppsModule_Rename_EnqueuesIntent(t *testing.T) {
	cache := NewFakeCatalogCache()
	appStore := NewFakeAppStore()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	mod := NewAppsModule(cache, appStore, orch, logger)

	ref, err := mod.Rename("jellyfin", "My Jellyfin")
	require.NoError(t, err)

	intent, ok := orch.LastIntent().(orchestrator.RenameAppIntent)
	assert.True(t, ok)
	assert.Equal(t, "jellyfin", intent.AppName)
	assert.Equal(t, "My Jellyfin", intent.DisplayName)
	assert.NotEmpty(t, ref.ID)
}

func TestAppsModule_GetCatalog(t *testing.T) {
	cache := NewFakeCatalogCache()
	addAppToCache(cache, &catalog.App{CatalogID: "jellyfin", DisplayName: "Jellyfin"})
	addAppToCache(cache, &catalog.App{CatalogID: "navidrome", DisplayName: "Navidrome"})
	appStore := NewFakeAppStore()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	mod := NewAppsModule(cache, appStore, orch, logger)

	apps, err := mod.GetCatalog(context.Background())
	require.NoError(t, err)
	assert.Len(t, apps, 2)
}

func TestAppsModule_GetCatalog_FillsSizeFromLocalImages(t *testing.T) {
	cache := NewFakeCatalogCache()
	// Declared estimate wins; shared images counted once; missing images skipped.
	addAppToCache(cache, &catalog.App{
		CatalogID:       "jellyfin",
		DisplayName:     "Jellyfin",
		EstimatedSizeMB: 1150,
		Containers: []catalog.ContainerDef{
			{Name: "apps-jellyfin", Image: "docker.io/jellyfin/jellyfin:10.11.11"},
		},
	})
	addAppToCache(cache, &catalog.App{
		CatalogID:   "authentik",
		DisplayName: "Authentik",
		Containers: []catalog.ContainerDef{
			{Name: "apps-authentik-server", Image: "ghcr.io/goauthentik/server:2025.10.3"},
			{Name: "apps-authentik-worker", Image: "ghcr.io/goauthentik/server:2025.10.3"}, // shared
			{Name: "apps-authentik-postgres", Image: "docker.io/postgres:16-alpine"},
			{Name: "apps-authentik-redis", Image: "docker.io/redis:7-alpine"}, // not local
		},
	})
	appStore := NewFakeAppStore()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	mod := NewAppsModule(cache, appStore, orch, logger)
	mod.SetImageSizeResolver(func(_ context.Context, image string) (int64, bool) {
		switch image {
		case "ghcr.io/goauthentik/server:2025.10.3":
			return 524288000, true // 500 MiB
		case "docker.io/postgres:16-alpine":
			return 262144000, true // 250 MiB
		default:
			return 0, false
		}
	})

	apps, err := mod.GetCatalog(context.Background())
	require.NoError(t, err)

	byID := map[string]catalog.App{}
	for _, app := range apps {
		byID[app.CatalogID] = *app
	}
	assert.Equal(t, 1150, byID["jellyfin"].EstimatedSizeMB, "declared estimate must not be overwritten")
	assert.Equal(t, 750, byID["authentik"].EstimatedSizeMB, "shared image counted once, missing image skipped")
}

func TestAppsModule_GetCatalog_NoResolverKeepsZero(t *testing.T) {
	cache := NewFakeCatalogCache()
	addAppToCache(cache, &catalog.App{
		CatalogID:   "navidrome",
		DisplayName: "Navidrome",
		Containers:  []catalog.ContainerDef{{Name: "apps-navidrome", Image: "docker.io/deluan/navidrome:latest"}},
	})
	appStore := NewFakeAppStore()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	mod := NewAppsModule(cache, appStore, orch, logger)

	apps, err := mod.GetCatalog(context.Background())
	require.NoError(t, err)
	assert.Len(t, apps, 1)
	assert.Equal(t, 0, apps[0].EstimatedSizeMB)
}

func TestAppsModule_GetInstalled_ExcludesSystem(t *testing.T) {
	cache := NewFakeCatalogCache()
	appStore := NewFakeAppStore()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	appStore.AddApp(&store.InstalledApp{CatalogID: "traefik", DisplayName: "Traefik", IsSystem: true})
	appStore.AddApp(&store.InstalledApp{CatalogID: "jellyfin", DisplayName: "Jellyfin", IsSystem: false})
	appStore.AddApp(&store.InstalledApp{CatalogID: "navidrome", DisplayName: "Navidrome", IsSystem: false})

	mod := NewAppsModule(cache, appStore, orch, logger)

	installed, err := mod.GetInstalled()
	require.NoError(t, err)
	assert.Len(t, installed, 2)
	for _, app := range installed {
		assert.False(t, app.IsSystem, "should not include system apps")
	}
}

func TestAppsModule_GetInstalled_CatalogMissing(t *testing.T) {
	cache := NewFakeCatalogCache()
	addAppToCache(cache, &catalog.App{CatalogID: "jellyfin", DisplayName: "Jellyfin"})
	appStore := NewFakeAppStore()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	appStore.AddApp(&store.InstalledApp{CatalogID: "jellyfin", DisplayName: "Jellyfin", IsSystem: false})
	appStore.AddApp(&store.InstalledApp{CatalogID: "ghost", DisplayName: "Ghost", IsSystem: false})

	mod := NewAppsModule(cache, appStore, orch, logger)

	installed, err := mod.GetInstalled()
	require.NoError(t, err)
	require.Len(t, installed, 2)
	for _, app := range installed {
		if app.CatalogID == "ghost" {
			assert.True(t, app.CatalogMissing, "an installed app with no catalog entry must be flagged")
		} else {
			assert.False(t, app.CatalogMissing)
		}
	}
}

// TestAppsModule_GetInstalled_Headless pins the flag the dashboard reads to
// keep a UI-less app off the grid. The catalog decides it; the installed read
// carries it; an app the catalog does not mark stays unmarked, and an installed
// app with no catalog entry at all is not headless either.
func TestAppsModule_GetInstalled_Headless(t *testing.T) {
	cache := NewFakeCatalogCache()
	addAppToCache(cache, &catalog.App{CatalogID: "affine-mcp", DisplayName: "AFFiNE MCP", Headless: true})
	addAppToCache(cache, &catalog.App{CatalogID: "jellyfin", DisplayName: "Jellyfin"})
	appStore := NewFakeAppStore()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	appStore.AddApp(&store.InstalledApp{CatalogID: "affine-mcp", DisplayName: "AFFiNE MCP"})
	appStore.AddApp(&store.InstalledApp{CatalogID: "jellyfin", DisplayName: "Jellyfin"})
	appStore.AddApp(&store.InstalledApp{CatalogID: "ghost", DisplayName: "Ghost"})

	mod := NewAppsModule(cache, appStore, orch, logger)

	installed, err := mod.GetInstalled()
	require.NoError(t, err)
	require.Len(t, installed, 3)

	marked := map[string]bool{}
	for _, app := range installed {
		marked[app.CatalogID] = app.Headless
	}
	assert.True(t, marked["affine-mcp"], "a headless catalog entry must arrive marked")
	assert.False(t, marked["jellyfin"], "an app with a UI must not be marked")
	assert.False(t, marked["ghost"], "no catalog entry means nothing marks it headless")
}

// TestAppsModule_Install_CarriesHeadless covers the optimistic path: the 202
// response is what puts the tile on the grid without a poll, so a headless app
// must arrive marked there too or it flashes on screen until the next snapshot.
func TestAppsModule_Install_CarriesHeadless(t *testing.T) {
	cache := NewFakeCatalogCache()
	addAppToCache(cache, &catalog.App{CatalogID: "affine-mcp", DisplayName: "AFFiNE MCP", Headless: true})
	appStore := NewFakeAppStore()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	appStore.AddApp(&store.InstalledApp{CatalogID: "affine-mcp", DisplayName: "AFFiNE MCP", Status: "installing"})

	mod := NewAppsModule(cache, appStore, orch, logger)

	_, app, err := mod.Install("affine-mcp")
	require.NoError(t, err)
	require.NotNil(t, app)
	assert.True(t, app.Headless)
}

func TestAppsModule_GetInstalled_Empty(t *testing.T) {
	cache := NewFakeCatalogCache()
	appStore := NewFakeAppStore()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	mod := NewAppsModule(cache, appStore, orch, logger)

	installed, err := mod.GetInstalled()
	require.NoError(t, err)
	assert.Len(t, installed, 0)
}
func TestAppsModule_AppMetadata(t *testing.T) {
	cache := NewFakeCatalogCache()
	addAppToCache(cache, &catalog.App{CatalogID: "jellyfin", DisplayName: "Jellyfin", Description: "A media server"})
	appStore := NewFakeAppStore()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	mod := NewAppsModule(cache, appStore, orch, logger)

	app, err := mod.AppMetadata("jellyfin")
	require.NoError(t, err)
	assert.Equal(t, "jellyfin", app.CatalogID)
	assert.Equal(t, "Jellyfin", app.DisplayName)
}

func TestAppsModule_AppMetadata_NotFound(t *testing.T) {
	cache := NewFakeCatalogCache()
	appStore := NewFakeAppStore()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	mod := NewAppsModule(cache, appStore, orch, logger)

	_, err := mod.AppMetadata("nonexistent")
	assert.Error(t, err)
}

// ---- HTTP handler tests ----

func TestAppsHTTP_ListInstalledApps(t *testing.T) {
	cache := NewFakeCatalogCache()
	appStore := NewFakeAppStore()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	appStore.AddApp(&store.InstalledApp{
		CatalogID: "jellyfin", DisplayName: "Jellyfin", Status: "running", IsSystem: false,
	})

	mod := NewAppsModule(cache, appStore, orch, logger)
	appMod := mod
	r := chi.NewRouter()
	NewAppsRouter(appMod, r)

	req := httptest.NewRequest(http.MethodGet, "/apps/installed", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	var resp map[string]any
	err := json.NewDecoder(w.Body).Decode(&resp)
	require.NoError(t, err)
	apps, ok := resp["apps"].([]any)
	require.True(t, ok)
	assert.Len(t, apps, 1)
}

func TestAppsHTTP_Install_Returns202WithAppRecord(t *testing.T) {
	cache := NewFakeCatalogCache()
	addAppToCache(cache, &catalog.App{CatalogID: "jellyfin", DisplayName: "Jellyfin"})
	appStore := NewFakeAppStore()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	mod := NewAppsModule(cache, appStore, orch, logger)
	appMod := mod
	r := chi.NewRouter()
	NewAppsRouter(appMod, r)

	req := httptest.NewRequest(http.MethodPost, "/apps/jellyfin/install", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusAccepted, w.Code)
	var resp struct {
		IntentID string `json:"intentId"`
		App      *struct {
			CatalogID string `json:"catalog_id"`
			Status    string `json:"status"`
		} `json:"app"`
	}
	err := json.NewDecoder(w.Body).Decode(&resp)
	require.NoError(t, err)
	assert.NotEmpty(t, resp.IntentID)
	require.NotNil(t, resp.App, "202 must carry the installing app record")
	assert.Equal(t, "jellyfin", resp.App.CatalogID)
	assert.Equal(t, "installing", resp.App.Status)
}

func TestAppsHTTP_Install_NotFound(t *testing.T) {
	cache := NewFakeCatalogCache()
	appStore := NewFakeAppStore()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	mod := NewAppsModule(cache, appStore, orch, logger)
	appMod := mod
	r := chi.NewRouter()
	NewAppsRouter(appMod, r)

	req := httptest.NewRequest(http.MethodPost, "/apps/nonexistent/install", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestAppsHTTP_Uninstall_Returns202(t *testing.T) {
	cache := NewFakeCatalogCache()
	appStore := NewFakeAppStore()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	mod := NewAppsModule(cache, appStore, orch, logger)
	appMod := mod
	r := chi.NewRouter()
	NewAppsRouter(appMod, r)

	req := httptest.NewRequest(http.MethodPost, "/apps/jellyfin/uninstall", strings.NewReader(`{"clearData":true}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusAccepted, w.Code)
}

func TestAppsHTTP_Rename_Returns202(t *testing.T) {
	cache := NewFakeCatalogCache()
	appStore := NewFakeAppStore()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	mod := NewAppsModule(cache, appStore, orch, logger)
	appMod := mod
	r := chi.NewRouter()
	NewAppsRouter(appMod, r)

	body := `{"displayName":"My Jellyfin"}`
	req := httptest.NewRequest(http.MethodPatch, "/apps/jellyfin/rename", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusAccepted, w.Code)
}

func TestAppsHTTP_Rename_MissingDisplayName(t *testing.T) {
	cache := NewFakeCatalogCache()
	appStore := NewFakeAppStore()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	mod := NewAppsModule(cache, appStore, orch, logger)
	appMod := mod
	r := chi.NewRouter()
	NewAppsRouter(appMod, r)

	body := `{"displayName":""}`
	req := httptest.NewRequest(http.MethodPatch, "/apps/jellyfin/rename", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestAppsHTTP_AppMetadata(t *testing.T) {
	cache := NewFakeCatalogCache()
	addAppToCache(cache, &catalog.App{CatalogID: "jellyfin", DisplayName: "Jellyfin"})
	appStore := NewFakeAppStore()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	mod := NewAppsModule(cache, appStore, orch, logger)
	appMod := mod
	r := chi.NewRouter()
	NewAppsRouter(appMod, r)

	req := httptest.NewRequest(http.MethodGet, "/apps/jellyfin/metadata", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	var resp catalog.App
	err := json.NewDecoder(w.Body).Decode(&resp)
	require.NoError(t, err)
	assert.Equal(t, "jellyfin", resp.CatalogID)
}

func TestAppsHTTP_Icon_ServesFile(t *testing.T) {
	cache := NewFakeCatalogCache()
	appStore := NewFakeAppStore()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	tmpDir := t.TempDir()
	appDir := filepath.Join(tmpDir, "jellyfin")
	require.NoError(t, os.MkdirAll(appDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(appDir, "icon.png"), []byte("png-bytes"), 0o644))

	mod := NewAppsModule(cache, appStore, orch, logger)
	mod.SetAppsDir(tmpDir)
	r := chi.NewRouter()
	NewAppsRouter(mod, r)

	req := httptest.NewRequest(http.MethodGet, "/apps/jellyfin/icon", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "png-bytes", w.Body.String())
	assert.Equal(t, "public, max-age=86400", w.Header().Get("Cache-Control"))
}

func TestAppsHTTP_Icon_Missing(t *testing.T) {
	cache := NewFakeCatalogCache()
	appStore := NewFakeAppStore()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	tmpDir := t.TempDir()
	mod := NewAppsModule(cache, appStore, orch, logger)
	mod.SetAppsDir(tmpDir)
	r := chi.NewRouter()
	NewAppsRouter(mod, r)

	req := httptest.NewRequest(http.MethodGet, "/apps/jellyfin/icon", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusNotFound, w.Code)
}

// TestAppsHTTP_RefreshCatalogIsNotOnTheMemberRouter pins that refresh-catalog is
// admin-only: registering it on the member router as well would leave the
// effective middleware depending on chi's last-registration-wins order.
func TestAppsHTTP_RefreshCatalogIsNotOnTheMemberRouter(t *testing.T) {
	cache := NewFakeCatalogCache()
	appStore := NewFakeAppStore()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	tmpDir := t.TempDir()
	mod := NewAppsModule(cache, appStore, orch, logger)
	appMod := mod
	appMod.SetAppsDir(tmpDir)
	r := chi.NewRouter()
	NewAppsRouter(appMod, r)

	req := httptest.NewRequest(http.MethodPost, "/apps/refresh-catalog", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusNotFound, w.Code,
		"refresh-catalog must be registered on the admin router only")
}

// TestAppsHTTP_Icon_RejectsNamesOutsideTheCatalogID pins that the icon route
// validates the name against the catalog ID rule instead of screening for
// dangerous characters. A name such as ".." passes a slash check but resolves
// outside appsDir, so the route must answer 404 for it.
func TestAppsHTTP_Icon_RejectsNamesOutsideTheCatalogID(t *testing.T) {
	cache := NewFakeCatalogCache()
	appStore := NewFakeAppStore()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	// The apps dir sits one level below a parent that carries an icon.png.
	// A name of ".." resolves to that parent icon, so serving it proves the
	// route walked out of appsDir. The validation rule must refuse it.
	root := t.TempDir()
	appsDir := filepath.Join(root, "apps")
	require.NoError(t, os.MkdirAll(appsDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "icon.png"), []byte("outside"), 0o644))

	mod := NewAppsModule(cache, appStore, orch, logger)
	mod.SetAppsDir(appsDir)
	r := chi.NewRouter()
	NewAppsRouter(mod, r)

	for _, target := range []string{
		"/apps/../icon",
		"/apps/%2e%2e/icon",
		"/apps/Bad_Name/icon",
		"/apps/bad%20name/icon",
	} {
		t.Run(target, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, target, nil)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			assert.Equal(t, http.StatusNotFound, w.Code, "target %s must not escape appsDir", target)
		})
	}
}

// TestAppsHTTP_Icon_ServesAValidCatalogID is the positive control: a name
// that matches the rule and has an icon on disk is served, so the 404s above
// are the validation, not a dead route.
func TestAppsHTTP_Icon_ServesAValidCatalogID(t *testing.T) {
	cache := NewFakeCatalogCache()
	appStore := NewFakeAppStore()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	appsDir := t.TempDir()
	appDir := filepath.Join(appsDir, "jellyfin")
	require.NoError(t, os.MkdirAll(appDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(appDir, "icon.png"), []byte("icon-bytes"), 0o644))

	mod := NewAppsModule(cache, appStore, orch, logger)
	mod.SetAppsDir(appsDir)
	r := chi.NewRouter()
	NewAppsRouter(mod, r)

	req := httptest.NewRequest(http.MethodGet, "/apps/jellyfin/icon", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "icon-bytes", w.Body.String())
}

// catalog index helpers are shared by the home payload and the installed-app
// read, so both report the same launch path, headless, and clientAccess flags.
func TestCatalogIndexHelpers(t *testing.T) {
	cache := NewFakeCatalogCache()
	addAppToCache(cache, &catalog.App{
		CatalogID:   "hermes-webui",
		DisplayName: "Hermes",
		Headless:    false,
		SSO:         catalog.SSO{LaunchPath: "/chat"},
		Provides: map[string]catalog.ContractProvides{
			"chat": {ClientAccess: &catalog.ClientAccess{Secret: "token", Reveal: catalog.ClientRevealOnce, Rotate: catalog.ClientRotateBloud}},
		},
	})
	addAppToCache(cache, &catalog.App{CatalogID: "headless-app", DisplayName: "Headless", Headless: true})

	paths := catalogLaunchPathIndex(cache)
	assert.Equal(t, "/chat", paths["hermes-webui"])
	assert.NotContains(t, paths, "headless-app")

	headless := catalogHeadlessIndex(cache)
	assert.True(t, headless["headless-app"])
	assert.False(t, headless["hermes-webui"])

	clientAccess := catalogClientAccessIndex(cache)
	assert.True(t, clientAccess["hermes-webui"])
	assert.False(t, clientAccess["headless-app"])

	// A nil cache yields empty indexes rather than panicking.
	assert.Empty(t, catalogLaunchPathIndex(nil))
	assert.Empty(t, catalogHeadlessIndex(nil))
	assert.Empty(t, catalogClientAccessIndex(nil))
}

func TestAppsModule_GetCatalog_HidesDerivedApps(t *testing.T) {
	cache := NewFakeCatalogCache()
	addAppToCache(cache, &catalog.App{CatalogID: "jellyfin", DisplayName: "Jellyfin"})
	addAppToCache(cache, &catalog.App{CatalogID: "hermes", DisplayName: "Hermes", AgentRuntime: true})
	addAppToCache(cache, &catalog.App{CatalogID: "immich-mcp", DisplayName: "Immich MCP", AgentToolsFor: []string{"immich"}})
	appStore := NewFakeAppStore()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	mod := NewAppsModule(cache, appStore, orch, logger)
	apps, err := mod.GetCatalog(context.Background())
	require.NoError(t, err)
	require.Len(t, apps, 1)
	assert.Equal(t, "jellyfin", apps[0].CatalogID)
}

func TestAppsModule_Install_RefusesDerivedApp(t *testing.T) {
	cache := NewFakeCatalogCache()
	addAppToCache(cache, &catalog.App{CatalogID: "hermes", DisplayName: "Hermes", AgentRuntime: true})
	addAppToCache(cache, &catalog.App{
		CatalogID: "immich-mcp", DisplayName: "Immich MCP", AgentToolsFor: []string{"immich"},
	})
	appStore := NewFakeAppStore()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	mod := NewAppsModule(cache, appStore, orch, logger)

	_, _, err := mod.Install("hermes")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "inference")
	assert.Contains(t, err.Error(), "hermes")
	assert.Equal(t, 0, orch.IntentCount())

	_, _, err = mod.Install("immich-mcp")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "inference")
	assert.Contains(t, err.Error(), "immich")
	assert.Equal(t, 0, orch.IntentCount())
}

func TestAppsModule_Uninstall_RefusesDerivedApp(t *testing.T) {
	cache := NewFakeCatalogCache()
	addAppToCache(cache, &catalog.App{CatalogID: "hermes", DisplayName: "Hermes", AgentRuntime: true})
	appStore := NewFakeAppStore()
	appStore.AddApp(&store.InstalledApp{CatalogID: "hermes", DisplayName: "Hermes", Status: "running", Derived: true})
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	mod := NewAppsModule(cache, appStore, orch, logger)

	_, err := mod.Uninstall("hermes", false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "inference")
	assert.Equal(t, 0, orch.IntentCount())
}

func TestAppsModule_Uninstall_DerivedRefusalFollowsInstalledRow(t *testing.T) {
	cache := NewFakeCatalogCache()
	addAppToCache(cache, &catalog.App{CatalogID: "hermes", DisplayName: "Hermes", AgentRuntime: true})
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	cases := []struct {
		name    string
		row     *store.InstalledApp
		wantErr bool
	}{
		{
			name: "manual row uninstalls",
			row:  &store.InstalledApp{CatalogID: "hermes", DisplayName: "Hermes", Status: "running"},
		},
		{
			name:    "derived row refused",
			row:     &store.InstalledApp{CatalogID: "hermes", DisplayName: "Hermes", Status: "running", Derived: true},
			wantErr: true,
		},
		{name: "missing row is not a derived refusal"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			appStore := NewFakeAppStore()
			if tc.row != nil {
				appStore.AddApp(tc.row)
			}
			orch := newFakeOrchestrator()
			mod := NewAppsModule(cache, appStore, orch, logger)

			_, err := mod.Uninstall("hermes", false)
			if tc.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), "inference")
				assert.Equal(t, 0, orch.IntentCount())
				return
			}
			require.NoError(t, err)
			assert.Equal(t, 1, orch.IntentCount())
		})
	}
}

func TestAppsModule_Uninstall_RefusesDerivedRowWithoutCatalogEntry(t *testing.T) {
	cache := NewFakeCatalogCache()
	appStore := NewFakeAppStore()
	appStore.AddApp(&store.InstalledApp{CatalogID: "hermes", DisplayName: "Hermes", Status: "running", Derived: true})
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	mod := NewAppsModule(cache, appStore, orch, logger)

	_, err := mod.Uninstall("hermes", false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "inference")
	assert.Equal(t, 0, orch.IntentCount())
}

func TestAppsHTTP_DerivedRefusalsReturn409(t *testing.T) {
	cache := NewFakeCatalogCache()
	addAppToCache(cache, &catalog.App{CatalogID: "hermes", DisplayName: "Hermes", AgentRuntime: true})
	appStore := NewFakeAppStore()
	appStore.AddApp(&store.InstalledApp{CatalogID: "hermes", DisplayName: "Hermes", Status: "running", Derived: true})
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	mod := NewAppsModule(cache, appStore, orch, logger)
	r := chi.NewRouter()
	NewAppsRouter(mod, r)

	req := httptest.NewRequest(http.MethodPost, "/apps/hermes/install", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, w.Body.String(), "inference")

	req = httptest.NewRequest(http.MethodPost, "/apps/hermes/uninstall", nil)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, w.Body.String(), "inference")
	assert.Equal(t, 0, orch.IntentCount())
}

func TestAppsModule_GetInstalled_CarriesDerivedFlag(t *testing.T) {
	cache := NewFakeCatalogCache()
	addAppToCache(cache, &catalog.App{CatalogID: "hermes", DisplayName: "Hermes", AgentRuntime: true})
	appStore := NewFakeAppStore()
	appStore.AddApp(&store.InstalledApp{CatalogID: "hermes", DisplayName: "Hermes", Status: "running", Derived: true})
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	mod := NewAppsModule(cache, appStore, orch, logger)
	installed, err := mod.GetInstalled()
	require.NoError(t, err)
	require.Len(t, installed, 1)
	assert.True(t, installed[0].Derived)
}
