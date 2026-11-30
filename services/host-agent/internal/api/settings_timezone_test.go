// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bloud-os/bloud/services/host-agent/internal/engine/orchestrator"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func putTimezone(t *testing.T, mod *settingsModule, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := chi.NewRouter()
	r.Put("/settings/timezone", mod.SetTimezoneHandler())
	req := httptest.NewRequest(http.MethodPut, "/settings/timezone", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func getTimezone(t *testing.T, mod *settingsModule) *httptest.ResponseRecorder {
	t.Helper()
	r := chi.NewRouter()
	r.Get("/settings/timezone", mod.GetTimezoneHandler())
	req := httptest.NewRequest(http.MethodGet, "/settings/timezone", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// storedZone reads back what the settings row holds.
func storedZone(t *testing.T, mod *settingsModule) string {
	t.Helper()
	zone, err := mod.settingsStore.Get(store.SettingTimezone)
	require.NoError(t, err)
	return zone
}

// A valid IANA name is stored, and the response echoes the zone the save
// accepted so the caller sees the canonical form rather than what it typed.
func TestSetTimezoneHandler(t *testing.T) {
	mod := newSettingsModule(t, nil)

	w := putTimezone(t, mod, `{"zone":" Europe/Berlin "}`)
	require.Equal(t, http.StatusOK, w.Code)

	assert.Equal(t, "Europe/Berlin", storedZone(t, mod))
	assert.IsType(t, orchestrator.ReconcileIntent{}, mod.orch.(*FakeOrchestrator).LastIntent(),
		"a saved setting asks for a pass and carries nothing else")

	var resp map[string]string
	require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
	assert.Equal(t, "Europe/Berlin", resp["zone"])
}

// An empty zone is a value, not a mistake: it clears the setting and returns
// every container to the default its image ships with.
func TestSetTimezoneHandler_EmptyClears(t *testing.T) {
	mod := newSettingsModule(t, nil)
	require.NoError(t, mod.settingsStore.Set(store.SettingTimezone, "Europe/Berlin"))

	w := putTimezone(t, mod, `{"zone":""}`)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "", storedZone(t, mod))
}

// A name nothing can resolve gets a 400 rather than a 200 that quietly does
// nothing and later shows up as a container that cannot set its own clock.
func TestSetTimezoneHandler_RejectsBadZones(t *testing.T) {
	for _, body := range []string{
		`{"zone":"Mars/Olympus"}`,
		`{"zone":"Local"}`,
		`{"zone":"+02:00"}`,
		`{"zone":"/usr/share/zoneinfo/Europe/Berlin"}`,
		`{"zone":"../../etc/passwd"}`,
		`{"zone":"Europe/Berlin/"}`,
	} {
		t.Run(body, func(t *testing.T) {
			mod := newSettingsModule(t, nil)
			require.NoError(t, mod.settingsStore.Set(store.SettingTimezone, "Etc/UTC"))

			w := putTimezone(t, mod, body)
			assert.Equal(t, http.StatusBadRequest, w.Code, "%s must be rejected", body)
			assert.Equal(t, 0, mod.orch.(*FakeOrchestrator).IntentCount(),
				"a rejected request must not ask for a pass")
			assert.Equal(t, "Etc/UTC", storedZone(t, mod), "a rejection changes nothing")
		})
	}
}

func TestSetTimezoneHandler_RejectsMalformedBody(t *testing.T) {
	mod := newSettingsModule(t, nil)
	w := putTimezone(t, mod, `{not json`)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Equal(t, "", storedZone(t, mod))
}

func TestSetTimezoneHandler_NoOrchestratorIs503(t *testing.T) {
	mod := newSettingsModule(t, nil)
	mod.orch = nil

	w := putTimezone(t, mod, `{"zone":"Europe/Berlin"}`)
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	// Refused before the write: a stored zone nothing will apply is not a saved
	// setting, it is a setting the UI will report as in force by mistake.
	assert.Equal(t, "", storedZone(t, mod))
}

// GET reports the stored zone, which is the value a container spec is built from.
func TestGetTimezoneHandler(t *testing.T) {
	mod := newSettingsModule(t, nil)
	require.NoError(t, mod.settingsStore.Set(store.SettingTimezone, "Asia/Kolkata"))

	w := getTimezone(t, mod)
	require.Equal(t, http.StatusOK, w.Code)

	var resp timezoneResponse
	require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
	assert.Equal(t, "Asia/Kolkata", resp.Zone)
}

// With no clock resolver the endpoint answers with no zone rather than failing,
// so a fresh install renders the form instead of an error.
func TestGetTimezoneHandler_WithoutState(t *testing.T) {
	mod := newSettingsModule(t, nil)
	mod.timezone = nil

	w := getTimezone(t, mod)
	require.Equal(t, http.StatusOK, w.Code)

	var resp timezoneResponse
	require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
	assert.Equal(t, "", resp.Zone)
}
