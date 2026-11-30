// SPDX-License-Identifier: AGPL-3.0-only

package catalog

// DeclaredProviders returns the providers an integration declares, in
// declaration order, deduplicated. An integration is a dependency set, not a
// menu: every declared provider is a provider, and Bloud never picks one.
// Three consumers must agree on this rule; see docs/specs/contracts.md.
func DeclaredProviders(integration Integration) []BoundProvider {
	var out []BoundProvider
	add := func(p BoundProvider) {
		for _, existing := range out {
			if existing == p {
				return
			}
		}
		out = append(out, p)
	}

	for _, compatible := range integration.Compatible {
		if compatible.Source != "" {
			// A non-app provider carries no catalog ID: naming one here would
			// invite a lookup that resolves to nothing.
			add(BoundProvider{Source: compatible.Source})
			continue
		}
		add(BoundProvider{App: compatible.App})
	}
	return out
}

// BoundProvider is one provider an integration declares: a catalog app, or
// the instance for a `source: setting` entry. Source is empty for a catalog
// app, which lets each consumer map it to its own vocabulary.
type BoundProvider struct {
	// App is the catalog app ID. Empty when Source is set.
	App string
	// Source is the provider source as declared (`SettingProviderSource`),
	// empty for a catalog app.
	Source string
}

// IsSetting reports whether this provider is the instance rather than a
// catalog app.
func (p BoundProvider) IsSetting() bool {
	return p.Source == SettingProviderSource
}
