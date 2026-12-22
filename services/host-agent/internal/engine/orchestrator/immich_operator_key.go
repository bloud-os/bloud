// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"slices"

	"github.com/bloud-os/bloud/pkg/bindings"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// appAPIPassword resolves the credential one appApi provider carries.
//
// The published secret is the ordinary answer. Immich is the one provider with
// a better one: its minted key belongs to the internal bootstrap admin, an
// account that never signs in and owns no photos, and Immich scopes asset
// reads to the requesting user, so the minted key sees an empty library.
// A key the operator saved under Settings belongs to the account that owns the
// photos and sees the library, so it replaces the mint when one is stored.
// The least-privilege gate still runs first: a consumer that did not declare
// the password gets no credential either way.
func (o *Orchestrator) appAPIPassword(src providerSource, offer catalog.ContractProvides, requires []string) bindings.Secret {
	published := o.publishedSecret(src, "appApi", offer, requires)
	if src.id != "immich" || !slices.Contains(requires, "password") {
		return published
	}
	if o.settings == nil {
		return published
	}
	key, err := o.settings.Get(store.SettingImmichAPIKey)
	if err != nil {
		o.logger.Warn("could not read the operator Immich API key; the minted companion key stays in force", "error", err)
		return published
	}
	if key == "" {
		return published
	}
	return bindings.Secret(key)
}
