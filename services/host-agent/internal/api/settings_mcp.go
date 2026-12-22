// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"net/http"

	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// This file is the MCP write gate: one settings row, read and written through
// the admin settings surface. The MCP write tools refuse to run while the row
// is absent or not "true", so enabling MCP writes is a deliberate operator
// action with an API, and the tools fail closed until it is taken.

// mcpWriteEnabledResponse is the API representation of the MCP write gate.
type mcpWriteEnabledResponse struct {
	Enabled bool `json:"enabled"`
}

// GetMCPWriteEnabledHandler reports whether MCP writes are enabled. An
// absent row means false: the gate fails closed.
func (m *settingsModule) GetMCPWriteEnabledHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		respondJSON(w, http.StatusOK, mcpWriteEnabledResponse{Enabled: m.mcpWriteEnabled()})
	}
}

// mcpWriteEnabled reads the flag. A read failure reports false rather than
// erroring: the gate cannot be proven open, and closed is the safe answer.
func (m *settingsModule) mcpWriteEnabled() bool {
	if m.settingsStore == nil {
		return false
	}
	value, err := m.settingsStore.Get(store.SettingMCPWriteEnabled)
	if err != nil {
		m.logger.Error("failed to read the MCP write flag", "error", err)
		return false
	}
	return value == "true"
}

// SetMCPWriteEnabledHandler stores the flag as the literal strings "true" or
// "false", and answers with the stored value.
//
// This is a plain settings write: no reconcile pass is submitted, because no
// container or app reads the row. The MCP tools read it at call time.
func (m *settingsModule) SetMCPWriteEnabledHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Enabled bool `json:"enabled"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			respondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		if m.settingsStore == nil {
			respondError(w, http.StatusServiceUnavailable, "settings cannot be stored right now")
			return
		}
		value := "false"
		if req.Enabled {
			value = "true"
		}
		if err := m.settingsStore.Set(store.SettingMCPWriteEnabled, value); err != nil {
			m.logger.Error("failed to store the MCP write flag", "error", err)
			respondError(w, http.StatusInternalServerError, "could not store the setting")
			return
		}
		respondJSON(w, http.StatusOK, mcpWriteEnabledResponse{Enabled: m.mcpWriteEnabled()})
	}
}
