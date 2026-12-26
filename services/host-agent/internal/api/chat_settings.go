// SPDX-License-Identifier: AGPL-3.0-only

package api

import "github.com/bloud-os/bloud/services/host-agent/internal/store"

func firstSettings(settings []store.SettingsStoreInterface) store.SettingsStoreInterface {
	if len(settings) > 0 {
		return settings[0]
	}
	return nil
}

// SetSettingsStore wires the settings KV the approval capability reads.
func (m *chatModule) SetSettingsStore(settings store.SettingsStoreInterface) {
	m.settingsStore = settings
}

// mcpWriteEnabled reports whether the assistant may change the instance. An
// absent row, a read failure, or no store fails closed.
func (m *chatModule) mcpWriteEnabled() bool {
	if m.settingsStore == nil {
		return false
	}
	value, err := m.settingsStore.Get(store.SettingMCPWriteEnabled)
	if err != nil {
		return false
	}
	return value == "true"
}
