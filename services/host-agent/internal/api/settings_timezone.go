// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/bloud-os/bloud/services/host-agent/internal/timezone"
)

// timezoneResponse is the API representation of the instance clock setting.
//
// Zone is the IANA name in force, or "" when Bloud states no zone and every
// container keeps the default its image ships with.
type timezoneResponse struct {
	Zone string `json:"zone"`
}

// GetTimezoneHandler returns the instance clock.
//
// It reads the settings row through the resolver, which is the same read a
// container spec is built from. The answer cannot drift from what an app will be
// given next time it is created.
func (m *settingsModule) GetTimezoneHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		respondJSON(w, http.StatusOK, timezoneResponse{Zone: m.timezone.Get()})
	}
}

// CurrentTimezone returns the instance clock, the same read the timezone
// handler serves.
func (m *settingsModule) CurrentTimezone() string {
	return m.timezone.Get()
}

// setTimezoneRequest is the request body for PUT /api/settings/timezone.
type setTimezoneRequest struct {
	// Zone is an IANA zone name, for example Europe/Berlin. Empty clears the
	// setting.
	Zone string `json:"zone"`
}

// SetTimezoneHandler validates the zone, stores it, and asks for a convergence
// pass.
//
// An empty zone is accepted and means "state nothing": it clears the setting and
// returns every container to its image default. A non-empty zone is validated
// here because the API owes the operator a 400 that names what is wrong with the
// string they typed.
//
// Nothing recreates containers from here. The zone is written into a container's
// spec, so the spec revision changes, and the pass resets exactly the nodes whose
// revision no longer matches the running container. A save that changes nothing
// resets nothing, which is why the guard this used to need is gone.
func (m *settingsModule) SetTimezoneHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req setTimezoneRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			respondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		zone, err := m.SetTimezone(req.Zone)
		if err != nil {
			switch {
			case errors.Is(err, errSettingsUnavailable):
				respondError(w, http.StatusServiceUnavailable, err.Error())
			case errors.Is(err, errSettingStoreFailed):
				respondError(w, http.StatusInternalServerError, "could not store the timezone")
			default:
				respondError(w, http.StatusBadRequest, err.Error())
			}
			return
		}

		// The accepted zone comes back so the caller sees the canonical form
		// rather than what it typed: surrounding space is gone, and an empty
		// request stays empty rather than turning into a zone nobody chose.
		respondJSON(w, http.StatusOK, map[string]string{"zone": zone})
	}
}

// SetTimezone validates the zone, stores it, and asks for a convergence
// pass. It returns the canonical stored zone. The MCP set-setting tool
// calls it, so the dashboard and MCP write the row the same way.
//
// An empty zone is accepted and means "state nothing": it clears the setting
// and returns every container to its image default.
func (m *settingsModule) SetTimezone(raw string) (string, error) {
	zone := strings.TrimSpace(raw)
	if zone != "" {
		parsed, err := timezone.Parse(zone)
		if err != nil {
			return "", err
		}
		zone = parsed
	}
	if m.orch == nil || m.settingsStore == nil {
		return "", errSettingsUnavailable
	}
	if err := m.settingsStore.Set(store.SettingTimezone, zone); err != nil {
		m.logger.Error("failed to store the timezone", "error", err)
		return "", fmt.Errorf("%w: %w", errSettingStoreFailed, err)
	}
	requestConvergence(m.orch)
	return zone, nil
}
