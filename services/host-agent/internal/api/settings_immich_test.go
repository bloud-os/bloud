// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/bloud-os/bloud/services/host-agent/internal/engine/orchestrator"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// immichKeyRouter mounts the three Immich key routes the way
// NewSettingsRouter does, so a test drives the real handler shapes.
func immichKeyRouter(t *testing.T, mod *settingsModule) *chi.Mux {
	t.Helper()
	r := chi.NewRouter()
	r.Get("/settings/immich-api-key", mod.GetImmichAPIKeyHandler())
	r.Put("/settings/immich-api-key", mod.SetImmichAPIKeyHandler())
	r.Delete("/settings/immich-api-key", mod.ClearImmichAPIKeyHandler())
	return r
}

func immichKeyGet(t *testing.T, mod *settingsModule) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	immichKeyRouter(t, mod).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/settings/immich-api-key", nil))
	return w
}

func immichKeyPut(t *testing.T, mod *settingsModule, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPut, "/settings/immich-api-key", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	immichKeyRouter(t, mod).ServeHTTP(w, req)
	return w
}

func immichKeyDelete(t *testing.T, mod *settingsModule) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	immichKeyRouter(t, mod).ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/settings/immich-api-key", nil))
	return w
}

// storedImmichKey reads the setting row back, which is where a save lands.
func storedImmichKey(t *testing.T, mod *settingsModule) string {
	t.Helper()
	key, err := mod.settingsStore.Get(store.SettingImmichAPIKey)
	require.NoError(t, err)
	return key
}

// newImmichModule is the settings module with a validator that accepts
// everything, the shape of an Immich that cannot be reached.
func newImmichModule(t *testing.T) *settingsModule {
	t.Helper()
	mod := newSettingsModule(t, nil)
	mod.validateImmichKey = func(context.Context, string) error { return nil }
	return mod
}

// The unset state is a plain "configured": false. No key, no placeholder, no
// error: a fresh install has never held one.
func TestGetImmichAPIKey_Unset(t *testing.T) {
	mod := newImmichModule(t)

	w := immichKeyGet(t, mod)
	require.Equal(t, http.StatusOK, w.Code)

	var resp immichAPIKeyResponse
	require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
	assert.False(t, resp.Configured)
}

// A save stores the trimmed key and asks for a convergence pass. The pass is
// what carries the key to the wrapper's env file; the save itself carries
// nothing.
func TestSetImmichAPIKey_Stored(t *testing.T) {
	mod := newImmichModule(t)

	w := immichKeyPut(t, mod, `{"apiKey":"  immich-key-1  "}`)
	require.Equal(t, http.StatusOK, w.Code)

	assert.Equal(t, "immich-key-1", storedImmichKey(t, mod), "the value is stored trimmed")
	assert.IsType(t, orchestrator.ReconcileIntent{}, mod.orch.(*FakeOrchestrator).LastIntent(),
		"a saved key asks for a pass and carries nothing else")
}

// A key Immich actively rejects gets a 400 and is not stored. The operator
// learns the paste was wrong at the field, not at the next reconcile.
func TestSetImmichAPIKey_RejectedKey(t *testing.T) {
	mod := newImmichModule(t)
	mod.validateImmichKey = func(context.Context, string) error {
		return errors.New("the API key was rejected by Immich")
	}

	w := immichKeyPut(t, mod, `{"apiKey":"wrong-key"}`)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "the API key was rejected by Immich")
	assert.Empty(t, storedImmichKey(t, mod), "a rejected key is never stored")
	assert.Equal(t, 0, mod.orch.(*FakeOrchestrator).IntentCount(),
		"a rejected request must not ask for a pass")
}

// An unreachable Immich stores the key: the outage is inconclusive, and
// refusing the save would strand the operator's paste until the server came
// back.
func TestSetImmichAPIKey_UnreachableImmichStores(t *testing.T) {
	mod := newImmichModule(t)
	// The default validator against an installed Immich whose port answers
	// nothing: a transport error is inconclusive, so the save lands.
	mod.validateImmichKey = nil
	appStore := NewFakeAppStore()
	require.NoError(t, appStore.Install("immich", "Immich", "1", nil, &store.InstallOptions{Port: closedPort(t)}))
	mod.appStore = appStore

	w := immichKeyPut(t, mod, `{"apiKey":"immich-key-1"}`)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "immich-key-1", storedImmichKey(t, mod))
}

// A 5xx is inconclusive too: the save lands.
func TestSetImmichAPIKey_ServerErrorStores(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)

	mod := newImmichModule(t)
	mod.validateImmichKey = nil
	appStore := NewFakeAppStore()
	require.NoError(t, appStore.Install("immich", "Immich", "1", nil, &store.InstallOptions{Port: srvPort(t, srv)}))
	mod.appStore = appStore

	w := immichKeyPut(t, mod, `{"apiKey":"immich-key-1"}`)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "immich-key-1", storedImmichKey(t, mod))
}

// A 401 from the live validator is the reject path end to end: the default
// validator turns it into the 400 the handler reports.
func TestSetImmichAPIKey_DefaultValidatorRejectsOn401(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/api/api-keys/me", r.URL.Path)
		assert.Equal(t, "wrong-key", r.Header.Get("x-api-key"))
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(srv.Close)

	mod := newImmichModule(t)
	mod.validateImmichKey = nil
	appStore := NewFakeAppStore()
	require.NoError(t, appStore.Install("immich", "Immich", "1", nil, &store.InstallOptions{Port: srvPort(t, srv)}))
	mod.appStore = appStore

	w := immichKeyPut(t, mod, `{"apiKey":"wrong-key"}`)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Empty(t, storedImmichKey(t, mod))
}

// With no Immich installed there is nothing to check the key against, and the
// save lands: the operator may be saving the key before the app installs.
func TestSetImmichAPIKey_ImmichNotInstalledStores(t *testing.T) {
	mod := newImmichModule(t)
	mod.validateImmichKey = nil
	mod.appStore = NewFakeAppStore()

	w := immichKeyPut(t, mod, `{"apiKey":"immich-key-1"}`)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "immich-key-1", storedImmichKey(t, mod))
}

// An empty key is refused: PUT is the save path, and an empty save would be a
// silent clear. The revocation path is DELETE.
func TestSetImmichAPIKey_EmptyIsRejected(t *testing.T) {
	mod := newImmichModule(t)

	for _, body := range []string{`{"apiKey":""}`, `{"apiKey":"   "}`, `{}`} {
		w := immichKeyPut(t, mod, body)
		assert.Equal(t, http.StatusBadRequest, w.Code, "%s must be rejected", body)
	}
	assert.Empty(t, storedImmichKey(t, mod))
}

// A key carrying a line break or another control character is refused: the
// wrapper renders it into an env file, where a line break would end the
// variable and start a new one.
func TestSetImmichAPIKey_ControlCharactersRejected(t *testing.T) {
	mod := newImmichModule(t)

	for _, body := range []string{
		`{"apiKey":"abc\ndef"}`,
		`{"apiKey":"abc\rdef"}`,
		`{"apiKey":"abc\u0000def"}`,
	} {
		w := immichKeyPut(t, mod, body)
		assert.Equal(t, http.StatusBadRequest, w.Code, "%s must be rejected", body)
	}
	assert.Empty(t, storedImmichKey(t, mod))
}

func TestSetImmichAPIKey_InvalidBody(t *testing.T) {
	mod := newImmichModule(t)
	w := immichKeyPut(t, mod, `{not json`)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Empty(t, storedImmichKey(t, mod))
}

// The two nil guards match SetPublicURLHandler: a module with no store or no
// orchestrator cannot apply the setting, so it says 503 instead of writing a
// row nothing will pick up.
func TestSetImmichAPIKey_NilCollaboratorsAre503(t *testing.T) {
	t.Run("no orchestrator", func(t *testing.T) {
		mod := newImmichModule(t)
		mod.orch = nil
		assert.Equal(t, http.StatusServiceUnavailable, immichKeyPut(t, mod, `{"apiKey":"k"}`).Code)
		assert.Equal(t, http.StatusServiceUnavailable, immichKeyDelete(t, mod).Code)
		assert.Empty(t, storedImmichKey(t, mod))
	})
	t.Run("no settings store", func(t *testing.T) {
		mod := newImmichModule(t)
		mod.settingsStore = nil
		assert.Equal(t, http.StatusServiceUnavailable, immichKeyPut(t, mod, `{"apiKey":"k"}`).Code)
		assert.Equal(t, http.StatusServiceUnavailable, immichKeyDelete(t, mod).Code)
	})
}

// DELETE is the revocation path: the row is cleared, a pass is asked for, and
// the answer reports the cleared state.
func TestDeleteImmichAPIKey_Clears(t *testing.T) {
	mod := newImmichModule(t)
	require.Equal(t, http.StatusOK, immichKeyPut(t, mod, `{"apiKey":"immich-key-1"}`).Code)

	w := immichKeyDelete(t, mod)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Empty(t, storedImmichKey(t, mod))
	assert.IsType(t, orchestrator.ReconcileIntent{}, mod.orch.(*FakeOrchestrator).LastIntent())

	var resp immichAPIKeyResponse
	require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
	assert.False(t, resp.Configured)
}

// The response never carries the key, in either state. The operator pastes a
// credential, and nothing on this surface hands it back.
func TestGetImmichAPIKey_NeverIncludesTheKey(t *testing.T) {
	mod := newImmichModule(t)
	require.Equal(t, http.StatusOK, immichKeyPut(t, mod, `{"apiKey":"super-secret-key"}`).Code)

	w := immichKeyGet(t, mod)
	require.Equal(t, http.StatusOK, w.Code)
	assert.NotContains(t, w.Body.String(), "super-secret-key")
	assert.JSONEq(t, `{"configured":true}`, w.Body.String())
}

// srvPort extracts the port from an httptest server URL.
func srvPort(t *testing.T, srv *httptest.Server) int {
	t.Helper()
	_, port, err := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	require.NoError(t, err)
	p, err := strconv.Atoi(port)
	require.NoError(t, err)
	return p
}

// closedPort returns a port nothing listens on.
func closedPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	_, port, err := net.SplitHostPort(ln.Addr().String())
	require.NoError(t, err)
	p, err := strconv.Atoi(port)
	require.NoError(t, err)
	require.NoError(t, ln.Close())
	return p
}
