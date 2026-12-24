// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/bloud-os/bloud/pkg/authentik"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/bloud-os/bloud/services/host-agent/internal/timezone"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newSettingsModule(t *testing.T, authConfig *AuthConfig) *settingsModule {
	t.Helper()
	prefsStore := NewFakePreferencesStore()
	var sessionStore store.SessionStoreInterface = nil // nil for tests: session invalidation tested via direct fakes
	authClient := NewFakeSettingsAuthentikClient()
	orch := newFakeOrchestrator()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	if authConfig == nil {
		authConfig = &AuthConfig{}
	}

	settings := &fakeAISettings{values: map[string]string{}}

	return &settingsModule{
		prefsStore:      prefsStore,
		sessionStore:    sessionStore,
		authentikClient: authClient,
		orch:            orch,
		authConfig:      newAuthRef(authConfig),
		// The settings row and the clock read through it, wired the way production
		// wires them: one store, and the clock is a read of that store rather than
		// a second copy.
		settingsStore: settings,
		timezone:      timezone.NewResolver(settings, store.SettingTimezone, logger),
		// The real default agent port, so first-run adoption tests exercise the
		// "never adopt the agent's own port" guard the way production does.
		selfPort: 3000,
		logger:   logger,
	}
}

// ---- Setup wizard tests ----

func TestSettingsHTTP_SetupStatus_NoUsers(t *testing.T) {
	mod := newSettingsModule(t, nil)
	r := chi.NewRouter()
	NewSetupRouter(mod, r)

	req := httptest.NewRequest(http.MethodGet, "/setup/status", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	var resp SetupStatusResponse
	err := json.NewDecoder(w.Body).Decode(&resp)
	require.NoError(t, err)
	assert.True(t, resp.SetupRequired)
}

func TestSettingsHTTP_SetupStatus_AuthReadyReflectsSharedRef(t *testing.T) {
	// A shared ref (as wired by NewRouter) starts disabled and flips to ready
	// once Server.InitAuth runs post-convergence.
	ref := newAuthRef(nil)
	mod := newSettingsModule(t, &AuthConfig{})
	mod.authConfig = ref
	r := chi.NewRouter()
	NewSetupRouter(mod, r)

	getAuthReady := func() bool {
		req := httptest.NewRequest(http.MethodGet, "/setup/status", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		var resp SetupStatusResponse
		require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
		return resp.AuthReady
	}

	assert.False(t, getAuthReady())

	ref.SetEnsure(func() *AuthConfig {
		return &AuthConfig{OIDCConfig: &authentik.OIDCConfig{ClientID: "bootstrapped"}}
	})
	ref.Ensure()

	assert.True(t, getAuthReady())
}

func TestSettingsHTTP_SetupStatus_WithUsers(t *testing.T) {
	mod := newSettingsModule(t, nil)
	_ = mod.prefsStore.(*FakePreferencesStore).EnsureUser("alice")
	r := chi.NewRouter()
	NewSetupRouter(mod, r)

	req := httptest.NewRequest(http.MethodGet, "/setup/status", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	var resp SetupStatusResponse
	err := json.NewDecoder(w.Body).Decode(&resp)
	require.NoError(t, err)
	assert.False(t, resp.SetupRequired)
}

// systemReady carries the app-level truth the bootstrap gate cannot: the gate
// opens when the first pass returns, and systemReady says whether the system
// apps actually reached RUNNING.
func TestSettingsHTTP_SetupStatus_SystemReady(t *testing.T) {
	newReadyModule := func(t *testing.T) *settingsModule {
		t.Helper()
		mod := newSettingsModule(t, nil)
		appStore := NewFakeAppStore()
		cat := NewFakeCatalogCache()
		addAppToCache(cat, &catalog.App{CatalogID: "authentik", DisplayName: "Authentik", IsSystem: true})
		addAppToCache(cat, &catalog.App{CatalogID: "traefik", DisplayName: "Traefik", IsSystem: true})
		// A user app is never part of the system set: its absence must not keep
		// the instance from reporting ready.
		addAppToCache(cat, &catalog.App{CatalogID: "jellyfin", DisplayName: "Jellyfin"})
		mod.appStore = appStore
		mod.catalog = cat
		return mod
	}

	getStatus := func(t *testing.T, mod *settingsModule) SetupStatusResponse {
		t.Helper()
		r := chi.NewRouter()
		NewSetupRouter(mod, r)
		req := httptest.NewRequest(http.MethodGet, "/setup/status", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code)
		var resp SetupStatusResponse
		require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
		return resp
	}

	t.Run("starting: no system app has converged yet", func(t *testing.T) {
		mod := newReadyModule(t)
		resp := getStatus(t, mod)
		assert.False(t, resp.SystemReady)
		assert.ElementsMatch(t, []string{"authentik", "traefik"}, resp.SystemAppsNotReady)
	})

	t.Run("converged: every system app is RUNNING", func(t *testing.T) {
		mod := newReadyModule(t)
		appStore := mod.appStore.(*FakeAppStore)
		for _, name := range []string{"authentik", "traefik"} {
			appStore.AddApp(&store.InstalledApp{CatalogID: name, Status: store.AppStatusRunning})
		}
		resp := getStatus(t, mod)
		assert.True(t, resp.SystemReady)
		assert.Empty(t, resp.SystemAppsNotReady)
	})

	t.Run("failed: a system app is in ERROR", func(t *testing.T) {
		mod := newReadyModule(t)
		appStore := mod.appStore.(*FakeAppStore)
		appStore.AddApp(&store.InstalledApp{CatalogID: "authentik", Status: store.AppStatusRunning})
		appStore.AddApp(&store.InstalledApp{CatalogID: "traefik", Status: store.AppStatusError, LastError: "boom"})
		resp := getStatus(t, mod)
		assert.False(t, resp.SystemReady)
		assert.Equal(t, []string{"traefik"}, resp.SystemAppsNotReady)
	})
}

func TestSettingsHTTP_CreateFirstUser_AlreadySetup(t *testing.T) {
	mod := newSettingsModule(t, nil)
	_ = mod.prefsStore.(*FakePreferencesStore).EnsureUser("alice")
	r := chi.NewRouter()
	NewSetupRouter(mod, r)

	body := `{"username":"bob","password":"password123"}`
	req := httptest.NewRequest(http.MethodPost, "/setup/create-user", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusConflict, w.Code)
}

func TestSettingsHTTP_CreateFirstUser_NoAuthentik(t *testing.T) {
	mod := newSettingsModule(t, nil)
	mod.authentikClient = nil
	r := chi.NewRouter()
	NewSetupRouter(mod, r)

	body := `{"username":"bob","password":"password123"}`
	req := httptest.NewRequest(http.MethodPost, "/setup/create-user", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
}

func TestSettingsHTTP_CreateFirstUser_InvalidUsername(t *testing.T) {
	mod := newSettingsModule(t, nil)
	r := chi.NewRouter()
	NewSetupRouter(mod, r)

	body := `{"username":"ab","password":"password123"}`
	req := httptest.NewRequest(http.MethodPost, "/setup/create-user", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestSettingsHTTP_CreateFirstUser_ShortPassword(t *testing.T) {
	mod := newSettingsModule(t, nil)
	r := chi.NewRouter()
	NewSetupRouter(mod, r)

	body := `{"username":"bob","password":"short"}`
	req := httptest.NewRequest(http.MethodPost, "/setup/create-user", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestSettingsHTTP_CreateFirstUser_Success(t *testing.T) {
	mod := newSettingsModule(t, nil)
	fake := mod.authentikClient.(*FakeSettingsAuthentikClient)
	r := chi.NewRouter()
	NewSetupRouter(mod, r)

	body := `{"username":"admin","password":"securepass123"}`
	req := httptest.NewRequest(http.MethodPost, "/setup/create-user", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	var resp CreateUserResponse
	err := json.NewDecoder(w.Body).Decode(&resp)
	require.NoError(t, err)
	assert.True(t, resp.Success)
	// The user gets a valid identity email (TLD-bearing): SSO apps like
	// AFFiNE reject email addresses without a TLD.
	assert.Equal(t, "admin@localhost.local", fake.users["admin"].Email)
}

func TestSettingsHTTP_CreateFirstUser_AdoptsExistingUser(t *testing.T) {
	mod := newSettingsModule(t, nil)
	fake := mod.authentikClient.(*FakeSettingsAuthentikClient)
	// Simulate a fresh install: the bootstrap already created "admin" in
	// Authentik, so creating it again fails with a duplicate error.
	adminID := fake.userIDCounter
	// The bootstrap admin carries the legacy invalid email (no TLD).
	fake.users["admin"] = &authentik.ManagedUserInfo{ID: adminID, Username: "admin", Email: "admin@localhost"}
	fake.userIDCounter++
	fake.failCreateUsername = "admin"
	r := chi.NewRouter()
	NewSetupRouter(mod, r)

	body := `{"username":"admin","password":"password"}`
	req := httptest.NewRequest(http.MethodPost, "/setup/create-user", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	var resp CreateUserResponse
	err := json.NewDecoder(w.Body).Decode(&resp)
	require.NoError(t, err)
	assert.True(t, resp.Success)
	// The existing user was adopted: password updated and local record created.
	assert.Equal(t, "password", fake.lastSetPasswords[adminID])
	// Adoption also repairs the legacy invalid email so SSO apps can
	// create accounts for the user.
	assert.Equal(t, "admin@localhost.local", fake.users["admin"].Email)
	hasUsers, err := mod.prefsStore.HasUsers()
	require.NoError(t, err)
	assert.True(t, hasUsers)
}

// ---- User management tests ----

func TestSettingsHTTP_ListUsers_NoAuthentik(t *testing.T) {
	mod := newSettingsModule(t, nil)
	mod.authentikClient = nil
	r := chi.NewRouter()
	NewSettingsRouter(mod, r)

	req := httptest.NewRequest(http.MethodGet, "/admin/users", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
}

func TestSettingsHTTP_ListUsers_Empty(t *testing.T) {
	mod := newSettingsModule(t, nil)
	r := chi.NewRouter()
	NewSettingsRouter(mod, r)

	req := httptest.NewRequest(http.MethodGet, "/admin/users", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
}

func TestSettingsHTTP_ListUsers_WithUsers(t *testing.T) {
	mod := newSettingsModule(t, nil)
	client := mod.authentikClient.(*FakeSettingsAuthentikClient)
	client.users["alice"] = &authentik.ManagedUserInfo{ID: 1, Username: "alice", IsAdmin: true}

	r := chi.NewRouter()
	NewSettingsRouter(mod, r)

	req := httptest.NewRequest(http.MethodGet, "/admin/users", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
}

func TestSettingsHTTP_CreateManagedUser_NoAuthentik(t *testing.T) {
	mod := newSettingsModule(t, nil)
	mod.authentikClient = nil
	r := chi.NewRouter()
	NewSettingsRouter(mod, r)

	body := `{"username":"bob","password":"password123"}`
	req := httptest.NewRequest(http.MethodPost, "/admin/users", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
}

func TestSettingsHTTP_CreateManagedUser_MissingFields(t *testing.T) {
	mod := newSettingsModule(t, nil)
	r := chi.NewRouter()
	NewSettingsRouter(mod, r)

	body := `{"username":"bob"}`
	req := httptest.NewRequest(http.MethodPost, "/admin/users", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestSettingsHTTP_CreateManagedUser_InvalidRole(t *testing.T) {
	mod := newSettingsModule(t, nil)
	r := chi.NewRouter()
	NewSettingsRouter(mod, r)

	body := `{"username":"bob","password":"password123","role":"superadmin"}`
	req := httptest.NewRequest(http.MethodPost, "/admin/users", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestSettingsHTTP_CreateManagedUser_DefaultRole(t *testing.T) {
	mod := newSettingsModule(t, nil)
	r := chi.NewRouter()
	NewSettingsRouter(mod, r)

	body := `{"username":"bob","password":"password123"}`
	req := httptest.NewRequest(http.MethodPost, "/admin/users", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusCreated, w.Code)
}

// A name the identity provider already holds is a conflict, not a server fault.
// The provider reports a duplicate only as a failed create, so the handler has
// to look the account up to tell the two apart.
func TestSettingsHTTP_CreateManagedUser_DuplicateName(t *testing.T) {
	mod := newSettingsModule(t, nil)
	fake := mod.authentikClient.(*FakeSettingsAuthentikClient)
	fake.users["bob"] = &authentik.ManagedUserInfo{ID: 7, Username: "bob"}
	fake.failCreateUsername = "bob"
	r := chi.NewRouter()
	NewSettingsRouter(mod, r)

	body := `{"username":"bob","password":"password123"}`
	req := httptest.NewRequest(http.MethodPost, "/admin/users", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusConflict, w.Code)
}

func TestSettingsHTTP_DeleteManagedUser_SelfDelete(t *testing.T) {
	mod := newSettingsModule(t, nil)
	r := chi.NewRouter()
	NewSettingsRouter(mod, r)

	ctx := context.WithValue(context.Background(), userContextKey, &store.User{
		Username: "alice",
		Role:     store.RoleAdmin,
	})
	req := httptest.NewRequest(http.MethodDelete, "/admin/users/alice", nil).WithContext(ctx)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestSettingsHTTP_DeleteManagedUser_NoAuthentik(t *testing.T) {
	mod := newSettingsModule(t, nil)
	mod.authentikClient = nil
	r := chi.NewRouter()
	NewSettingsRouter(mod, r)

	req := httptest.NewRequest(http.MethodDelete, "/admin/users/alice", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
}

func TestSettingsHTTP_DeleteManagedUser_Success(t *testing.T) {
	mod := newSettingsModule(t, nil)
	r := chi.NewRouter()
	NewSettingsRouter(mod, r)

	req := httptest.NewRequest(http.MethodDelete, "/admin/users/alice", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
}

func TestSettingsHTTP_SetUserRole_NoAuthentik(t *testing.T) {
	mod := newSettingsModule(t, nil)
	mod.authentikClient = nil
	r := chi.NewRouter()
	NewSettingsRouter(mod, r)

	body := `{"role":"admin"}`
	req := httptest.NewRequest(http.MethodPut, "/admin/users/alice/role", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
}

func TestSettingsHTTP_SetUserRole_InvalidRole(t *testing.T) {
	mod := newSettingsModule(t, nil)
	r := chi.NewRouter()
	NewSettingsRouter(mod, r)

	body := `{"role":"superadmin"}`
	req := httptest.NewRequest(http.MethodPut, "/admin/users/alice/role", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestSettingsHTTP_SetUserRole_NotFound(t *testing.T) {
	mod := newSettingsModule(t, nil)
	r := chi.NewRouter()
	NewSettingsRouter(mod, r)

	body := `{"role":"admin"}`
	req := httptest.NewRequest(http.MethodPut, "/admin/users/nonexistent/role", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	// FindUserID returns an error for unknown users, which maps to 500
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestSettingsHTTP_SetUserRole_Success(t *testing.T) {
	mod := newSettingsModule(t, nil)
	r := chi.NewRouter()
	NewSettingsRouter(mod, r)

	mod.authentikClient.(*FakeSettingsAuthentikClient).users["bob"] = &authentik.ManagedUserInfo{
		ID: 1, Username: "bob", IsAdmin: false,
	}

	body := `{"role":"admin"}`
	req := httptest.NewRequest(http.MethodPut, "/admin/users/bob/role", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
}

// ---- Router registration ----

func TestSettingsRouter_RegistersRoutes(t *testing.T) {
	mod := newSettingsModule(t, nil)
	r := chi.NewRouter()
	NewSettingsRouter(mod, r)

	routes := []struct {
		method string
		path   string
	}{
		{"GET", "/admin/users"},
		{"POST", "/admin/users"},
		{"DELETE", "/admin/users/alice"},
		{"PUT", "/admin/users/bob/role"},
	}

	for _, route := range routes {
		t.Run(route.path, func(t *testing.T) {
			req := httptest.NewRequest(route.method, route.path, nil)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			// The handler may return 4xx/5xx legitimately; we only check it doesn't return
			// chi's own 404 (no route match). A handler-level 404 will still return JSON.
			if w.Code == http.StatusNotFound {
				ct := w.Header().Get("Content-Type")
				assert.Contains(t, ct, "application/json",
					"route %s %s should return JSON even when handler returns 404", route.method, route.path)
			}
		})
	}
}

// TestSetupRouter_IsSeparateFromAdminRouter pins the security split: the
// bootstrap pair is public, and it is NOT also mounted on the admin router
// (duplicate registration made the effective middleware depend on chi's
// last-registration-wins order, which had silently made /setup/status admin-only
// and broken first-run for every non-loopback client).
func TestSetupRouter_IsSeparateFromAdminRouter(t *testing.T) {
	mod := newSettingsModule(t, nil)

	public := chi.NewRouter()
	NewSetupRouter(mod, public)
	admin := chi.NewRouter()
	NewSettingsRouter(mod, admin)

	for _, route := range []struct{ method, path string }{
		{"GET", "/setup/status"},
		{"POST", "/setup/create-user"},
	} {
		t.Run("public "+route.path, func(t *testing.T) {
			req := httptest.NewRequest(route.method, route.path, nil)
			w := httptest.NewRecorder()
			public.ServeHTTP(w, req)
			assert.NotEqual(t, http.StatusNotFound, w.Code, "bootstrap route must be registered publicly")
		})
		t.Run("absent from admin router "+route.path, func(t *testing.T) {
			req := httptest.NewRequest(route.method, route.path, nil)
			w := httptest.NewRecorder()
			admin.ServeHTTP(w, req)
			assert.Equal(t, http.StatusNotFound, w.Code,
				"bootstrap route must not be registered a second time on the admin router")
		})
	}

	t.Run("admin routes are absent from the public router", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/settings/public-url", nil)
		w := httptest.NewRecorder()
		public.ServeHTTP(w, req)
		assert.Equal(t, http.StatusNotFound, w.Code, "the public bootstrap router must expose only the setup pair")
	})
}

// ---- Interface contract ----

var _ = io.EOF
var _ = chi.NewRouter
var _ store.PreferencesStoreInterface = (*FakePreferencesStore)(nil)

// Suppress unused
var _ = strings.NewReader

func TestRespondSettingsWriteError(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantError  string
		wantCode   string
	}{
		{"unavailable is 503", errSettingsUnavailable, http.StatusServiceUnavailable, errSettingsUnavailable.Error(), "settings_unavailable"},
		{"store failure is 500 with caller message", fmt.Errorf("%w: disk full", errSettingStoreFailed), http.StatusInternalServerError, "could not store it", "settings_store_failed"},
		{"validation is 400 with its own text", errors.New("bad value"), http.StatusBadRequest, "bad value", "settings_invalid"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			respondSettingsWriteError(w, tc.err, "could not store it")
			assert.Equal(t, tc.wantStatus, w.Code)

			var body map[string]string
			require.NoError(t, json.NewDecoder(w.Body).Decode(&body))
			assert.Equal(t, tc.wantError, body["error"])
			assert.Equal(t, tc.wantCode, body["code"])
		})
	}
}

func TestDecodeJSONBody(t *testing.T) {
	t.Run("valid body decodes", func(t *testing.T) {
		var body struct {
			Value string `json:"value"`
		}
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"value":"ok"}`))
		assert.True(t, decodeJSONBody(w, r, &body))
		assert.Equal(t, "ok", body.Value)
	})

	t.Run("malformed body answers 400", func(t *testing.T) {
		var body struct {
			Value string `json:"value"`
		}
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{not json`))
		assert.False(t, decodeJSONBody(w, r, &body))
		assert.Equal(t, http.StatusBadRequest, w.Code)

		var resp map[string]string
		require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
		assert.Equal(t, "invalid request body", resp["error"])
	})
}
