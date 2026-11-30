// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A settings read answers from the same row the write wrote, so a save is
// visible on the next read without a pass in between.
//
// This is the property the dashboard's convergence poll rests on. Under the
// earlier shape the read answered from a live copy the orchestrator swapped, and
// the poll settled when that copy moved. Now there is one copy, so what these
// tests hold is simpler: the write and the read cannot disagree, and nothing else
// has to happen for the form to show the saved value.

func TestGetTimezoneHandler_ReadsWhatTheSaveStored(t *testing.T) {
	mod := newSettingsModule(t, nil)

	w := putTimezone(t, mod, `{"zone":"Europe/Berlin"}`)
	require.Equal(t, http.StatusOK, w.Code)

	w = getTimezone(t, mod)
	require.Equal(t, http.StatusOK, w.Code)

	var resp timezoneResponse
	require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
	assert.Equal(t, "Europe/Berlin", resp.Zone)
}

func TestGetPublicURLHandler_ReadsWhatTheSaveStored(t *testing.T) {
	mod := newFirstRunModule(t, "http://localhost:8080")

	w := putPublicURL(t, mod, `{"url":"https://bloud.example.com:8443"}`)
	require.Equal(t, http.StatusOK, w.Code)

	w = getPublicURL(t, mod)
	require.Equal(t, http.StatusOK, w.Code)

	var resp publicURLResponse
	require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
	assert.Equal(t, "https://bloud.example.com:8443", resp.URL)
}

// A row that names no zone is a value, not a missing read: the form renders
// "no zone stated" rather than an error.
func TestGetTimezoneHandler_UnsetRowIsNoZone(t *testing.T) {
	mod := newSettingsModule(t, nil)
	require.NoError(t, mod.settingsStore.Set(store.SettingTimezone, ""))

	w := getTimezone(t, mod)
	require.Equal(t, http.StatusOK, w.Code)

	var resp timezoneResponse
	require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
	assert.Equal(t, "", resp.Zone)
}
