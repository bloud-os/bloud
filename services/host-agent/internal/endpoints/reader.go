// SPDX-License-Identifier: AGPL-3.0-only

package endpoints

import (
	"encoding/json"
	"strings"

	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// SecretAPIKey is the secrets key holding an endpoint's token. It is one key per
// endpoint rather than one per contract because one OpenAI-compatible server
// answers every capability with the same token.
const SecretAPIKey = "apiKey"

// Secrets is the slice of the secrets manager the pool needs.
type Secrets interface {
	GetAppSecret(scope, key string) string
	SetAppSecret(scope, key, value string) error
}

// Reader reads and writes the pool and the capability selections. It is the only
// way either is reached: a configurator, an API module, and the migration all go
// through it, so the two stores cannot be updated separately.
type Reader struct {
	settings store.SettingsStoreInterface
	external store.ExternalAppStoreInterface
	secrets  Secrets
}

// New wires a reader over the three stores. Any of them may be nil, and the
// methods answer "nothing configured" rather than panicking, because a host-agent
// brought up before its stores exist still has to serve.
func New(settings store.SettingsStoreInterface, external store.ExternalAppStoreInterface, secrets Secrets) *Reader {
	return &Reader{settings: settings, external: external, secrets: secrets}
}

// Pool returns every endpoint, in the order the registry returns them.
func (r *Reader) Pool() ([]Endpoint, error) {
	if r.external == nil {
		return nil, nil
	}
	records, err := r.external.FindAllBySource(store.ExternalAppSourceForEndpoint(store.ExternalAppProtocolOpenAI))
	if err != nil {
		return nil, err
	}
	out := make([]Endpoint, 0, len(records))
	for _, rec := range records {
		if e, ok := FromExternal(rec); ok {
			out = append(out, e)
		}
	}
	return out, nil
}

// Find returns one endpoint by id.
func (r *Reader) Find(id string) (Endpoint, bool) {
	pool, err := r.Pool()
	if err != nil {
		return Endpoint{}, false
	}
	for _, e := range pool {
		if e.ID == id {
			return e, true
		}
	}
	return Endpoint{}, false
}

// APIKey returns the token stored for one endpoint, or "" when it has none.
func (r *Reader) APIKey(id string) string {
	if r.secrets == nil || strings.TrimSpace(id) == "" {
		return ""
	}
	return r.secrets.GetAppSecret(store.ExternalSecretScope(id), SecretAPIKey)
}

// SaveAPIKey stores or clears one endpoint's token.
func (r *Reader) SaveAPIKey(id, value string) error {
	if r.secrets == nil || strings.TrimSpace(id) == "" {
		return nil
	}
	return r.secrets.SetAppSecret(store.ExternalSecretScope(id), SecretAPIKey, value)
}

// ModelsError returns why one endpoint's last discovery failed, empty when it did
// not.
func (r *Reader) ModelsError(id string) string {
	e, ok := r.Find(id)
	if !ok {
		return ""
	}
	return e.ModelsError
}

// SetDiscovery records the outcome of one model-list read: the list on a success,
// the reason on a failure. Both are stored rather than passed through the response
// so the next read of the pool says the same thing this one did.
func (r *Reader) SetDiscovery(id string, models []string, errText string) error {
	e, ok := r.Find(id)
	if !ok {
		return nil
	}
	e.Models = models
	e.ModelsError = strings.TrimSpace(errText)
	return r.Save(e)
}

// Save upserts one endpoint. The id is the caller's: a stable id is what lets a
// capability selection, and a stored token, survive a rename.
func (r *Reader) Save(e Endpoint) error {
	if r.external == nil {
		return nil
	}
	return r.external.Upsert(ToExternal(e))
}

// Remove deletes one endpoint, clears every capability that pointed at it, and
// drops its token. A capability is cleared in the same breath because a selection
// that names a removed endpoint is not a pending choice, it is a broken one.
func (r *Reader) Remove(id string) error {
	sels, err := r.Selections()
	if err != nil {
		return err
	}
	changed := false
	for contract, sel := range sels {
		if sel.EndpointID == id {
			sels[contract] = Selection{}
			changed = true
		}
	}
	if changed {
		if err := r.writeSelections(sels); err != nil {
			return err
		}
	}
	if r.secrets != nil {
		if err := r.secrets.SetAppSecret(store.ExternalSecretScope(id), SecretAPIKey, ""); err != nil {
			return err
		}
	}
	if r.external == nil {
		return nil
	}
	return r.external.Delete(id)
}

// Selections returns the stored selections. A row that does not parse reads as
// empty rather than as an error: one unreadable row must not take every AI
// consumer down, and a capability with no row is simply not configured.
func (r *Reader) Selections() (map[string]Selection, error) {
	if r.settings == nil {
		return map[string]Selection{}, nil
	}
	raw, err := r.settings.Get(SettingCapabilities)
	if err != nil {
		return nil, err
	}
	out := map[string]Selection{}
	if strings.TrimSpace(raw) == "" {
		return out, nil
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return map[string]Selection{}, nil
	}
	return out, nil
}

// Selection returns what one capability points at.
func (r *Reader) Selection(contract string) Selection {
	sels, err := r.Selections()
	if err != nil {
		return Selection{}
	}
	return sels[contract]
}

// SetSelection points one capability at an endpoint and model, and leaves the
// other capabilities alone.
func (r *Reader) SetSelection(contract string, sel Selection) error {
	sels, err := r.Selections()
	if err != nil {
		return err
	}
	sels[contract] = sel
	return r.writeSelections(sels)
}

// Resolve answers what one capability points at: the endpoint and the model to ask
// it for. ok=false when the capability names no endpoint or names one that is
// gone, and the caller treats that as "not configured" and writes nothing.
func (r *Reader) Resolve(contract string) (Endpoint, Selection, bool) {
	sel := r.Selection(contract)
	if !sel.Configured() {
		return Endpoint{}, Selection{}, false
	}
	e, ok := r.Find(sel.EndpointID)
	if !ok || strings.TrimSpace(e.BaseURL) == "" {
		return Endpoint{}, Selection{}, false
	}
	return e, sel, true
}

func (r *Reader) writeSelections(sels map[string]Selection) error {
	if r.settings == nil {
		return nil
	}
	// Only the four known capabilities are stored, so a stray key from a rolled
	// back build cannot persist and outlive its reader.
	filtered := map[string]Selection{}
	for _, contract := range Capabilities {
		if sel, ok := sels[contract]; ok && sel.Configured() {
			filtered[contract] = sel
		}
	}
	encoded, err := json.Marshal(filtered)
	if err != nil {
		return err
	}
	return r.settings.Set(SettingCapabilities, string(encoded))
}
