// SPDX-License-Identifier: AGPL-3.0-only

package inference

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Settings keys. Declared next to the type that decodes them, so what a key
// means is this package's business rather than a string the callers each
// remember independently.
const (
	// SettingUpstreams holds the JSON-encoded upstream list.
	SettingUpstreams = "ai_upstreams"
	// SettingDefaultModel holds the instance default model id: the model a
	// consumer uses where it has not chosen its own.
	SettingDefaultModel = "ai_default_model"
)

// SecretScope is the secrets-manager scope the upstream credential lives under.
// It is not a catalog app: the instance owns this credential, and putting it in
// the settings row would echo it into every API response that reads settings.
const SecretScope = "ai"

// SecretAPIKey is the legacy secret name holding the active upstream's API key.
// The endpoint pool keeps one key per endpoint under endpoints.SecretAPIKey;
// this name is read only by the startup migration.
const SecretAPIKey = "apiKey"

// Upstream is one configured OpenAI-compatible server.
type Upstream struct {
	// ID is a stable identifier, used to recognize the entry across saves so
	// renaming it does not read as remove-plus-add.
	ID string `json:"id"`
	// Name is the operator-facing label.
	Name string `json:"name"`
	// BaseURL is the OpenAI-compatible endpoint as entered, path included.
	BaseURL string `json:"baseUrl"`
	// Models is the last discovered model list. It is a display convenience,
	// not authority: the upstream owns which models exist, and Bloud does not
	// gate anything on this list.
	Models []string `json:"models,omitempty"`
	// Enabled reports whether the upstream is active. Disabled entries are
	// kept rather than deleted so toggling is reversible.
	Enabled bool `json:"enabled"`
}

// Settings is the decoded legacy upstream list. The instance default model is
// migrated separately by the endpoint pool.
type Settings struct {
	Upstreams []Upstream
}

// DecodeSettings parses the legacy upstream list. An empty payload is not an
// error: "no AI configured" is a normal state.
func DecodeSettings(upstreamsJSON string) (Settings, error) {
	out := Settings{}
	upstreamsJSON = strings.TrimSpace(upstreamsJSON)
	if upstreamsJSON == "" {
		return out, nil
	}
	if err := json.Unmarshal([]byte(upstreamsJSON), &out.Upstreams); err != nil {
		return Settings{}, fmt.Errorf("decode %s: %w", SettingUpstreams, err)
	}
	return out, nil
}

// ActiveUpstream returns the first enabled upstream, and whether one exists.
//
// v1 resolves to a single upstream. Returning "the first enabled" rather than
// "all of them" keeps the promotion rule unambiguous about which source a
// consumer gets: there is exactly one answer, and a multi-upstream design
// changes this function rather than every caller.
func (s Settings) ActiveUpstream() (Upstream, bool) {
	for _, u := range s.Upstreams {
		if u.Enabled {
			return u, true
		}
	}
	return Upstream{}, false
}
