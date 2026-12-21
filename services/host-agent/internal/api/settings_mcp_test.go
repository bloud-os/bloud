// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newMCPWriteSettingsRouter wires the settings module the way the admin
// router wires it, so the test drives the real registration in
// NewSettingsRouter.
func newMCPWriteSettingsRouter(t *testing.T, mod *settingsModule) *chi.Mux {
	t.Helper()
	r := chi.NewRouter()
	NewSettingsRouter(mod, r)
	return r
}

func getMCPWriteEnabled(t *testing.T, r *chi.Mux) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/settings/mcp-write-enabled", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func putMCPWriteEnabled(t *testing.T, r *chi.Mux, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPut, "/settings/mcp-write-enabled", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// The gate fails closed: an absent row means writes are off, and the read
// answers false rather than erroring.
func TestSettingsMCPWriteEnabled_DefaultFalse(t *testing.T) {
	mod := newSettingsModule(t, nil)
	r := newMCPWriteSettingsRouter(t, mod)

	w := getMCPWriteEnabled(t, r)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, `{"enabled":false}`, strings.TrimSpace(w.Body.String()))
}

// Enable and disable store the literal strings "true" and "false", and the
// response reports the stored value.
func TestSettingsMCPWriteEnabled_EnableAndDisable(t *testing.T) {
	mod := newSettingsModule(t, nil)
	r := newMCPWriteSettingsRouter(t, mod)

	w := putMCPWriteEnabled(t, r, `{"enabled":true}`)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, `{"enabled":true}`, strings.TrimSpace(w.Body.String()))
	value, err := mod.settingsStore.Get(store.SettingMCPWriteEnabled)
	require.NoError(t, err)
	assert.Equal(t, "true", value)

	w = getMCPWriteEnabled(t, r)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, `{"enabled":true}`, strings.TrimSpace(w.Body.String()))

	w = putMCPWriteEnabled(t, r, `{"enabled":false}`)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, `{"enabled":false}`, strings.TrimSpace(w.Body.String()))
	value, err = mod.settingsStore.Get(store.SettingMCPWriteEnabled)
	require.NoError(t, err)
	assert.Equal(t, "false", value)
}

// A body that is not a bool gets a 400 and stores nothing.
func TestSettingsMCPWriteEnabled_InvalidBody(t *testing.T) {
	mod := newSettingsModule(t, nil)
	r := newMCPWriteSettingsRouter(t, mod)

	for _, body := range []string{`{"enabled":"yes"}`, `not json`, `{"enabled":1}`} {
		w := putMCPWriteEnabled(t, r, body)
		assert.Equal(t, http.StatusBadRequest, w.Code, "body %q", body)
	}
	value, err := mod.settingsStore.Get(store.SettingMCPWriteEnabled)
	require.NoError(t, err)
	assert.Equal(t, "", value, "a refused save stores nothing")
}

// The response body is JSON with the enabled flag, the shape a client reads.
func TestSettingsMCPWriteEnabled_ResponseShape(t *testing.T) {
	mod := newSettingsModule(t, nil)
	r := newMCPWriteSettingsRouter(t, mod)

	w := putMCPWriteEnabled(t, r, `{"enabled":true}`)
	require.Equal(t, http.StatusOK, w.Code)
	var resp struct {
		Enabled bool `json:"enabled"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.True(t, resp.Enabled)
}
