// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"github.com/bloud-os/bloud/pkg/bindings"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/endpoints"
	"github.com/bloud-os/bloud/services/host-agent/internal/inference"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// providerSource identifies one provider of one contract: either an installed
// catalog app or the instance itself.
//
// The instance is a provider because the operator's external inference server is
// a thing they configure, not a thing Bloud runs. Giving it a source rather than a
// catalog entry keeps it out of the graph: no node, no lifecycle, no image to pin.
type providerSource struct {
	kind bindings.ProviderKind
	// id is the catalog app ID for an app provider, or
	// catalog.SettingProviderSource for the instance.
	id string
	// external is the operator-registered record when this provider is a
	// remote install of the catalog app rather than a local one. Nil for every
	// local app, for the instance, and for every catalog scan that has not been
	// consulted against the external registry.
	//
	// It travels on the source rather than being looked up at each read so the
	// registry is consulted once per resolution, and so the three places that
	// answer "where is this provider" (the ref, the secret, the value) cannot
	// disagree about which record they resolved.
	external *store.ExternalApp
}

func appSource(id string) providerSource {
	return providerSource{kind: bindings.ProviderKindApp, id: id}
}

// externalAppSource resolves one declared `app:` provider against the
// external registry: the record wins over the local install, because the
// operator registered it precisely to say "this app lives over there".
func externalAppSource(id string, record *store.ExternalApp) providerSource {
	if record == nil {
		return appSource(id)
	}
	return providerSource{kind: bindings.ProviderKindExternalApp, id: id, external: record}
}

func (s providerSource) isSetting() bool { return s.kind == bindings.ProviderKindSetting }

// isExternal reports whether this provider is a remote install rather than a
// container Bloud runs.
func (s providerSource) isExternal() bool { return s.external != nil }

// externalAppProviderRef builds the ProviderRef for a remote install of a
// catalog app.
//
// App keeps the catalog ID, which is what makes this different from a setting
// provider: a setting is anonymous, a remote AFFiNE is still
// AFFiNE, and a consumer that names AFFiNE in its `compatible:` list should
// see AFFiNE come back. Node and Port stay empty because there is neither.
// BaseURL and LocalURL are the same origin: with no container network between
// them, what the consumer's app stores and what its configurator dials are
// one address.
func externalAppProviderRef(catalogID, endpoint string) bindings.ProviderRef {
	return bindings.ProviderRef{
		Kind:      bindings.ProviderKindExternalApp,
		App:       catalogID,
		Installed: true,
		BaseURL:   endpoint,
		LocalURL:  endpoint,
	}
}

// settingProviderRef builds the ProviderRef for the instance's own settings as
// a contract provider.
//
// Node, Port, BaseURL and LocalURL stay empty on purpose: there is no container
// and no container-network address. The contract's own endpoint field carries the
// value a consumer dials. `installed` here means "the setting is populated",
// which is the instance analogue of a graph edge existing.
func settingProviderRef(populated bool) bindings.ProviderRef {
	return bindings.ProviderRef{
		Kind:      bindings.ProviderKindSetting,
		App:       catalog.SettingProviderSource,
		Installed: populated,
	}
}

// settingRecordProviderRef builds the ProviderRef for an off-host record that
// fills a contract directly, with no catalog app behind it.
//
// App carries the record's own ID rather than the literal "setting". A
// consumer that names its provider in a config file needs something stable to
// write, and two records for the same contract have to be tellable apart. The
// Kind stays ProviderKindSetting, which is what says "the operator filled this
// role" rather than "Bloud booted this app".
func settingRecordProviderRef(rec *store.ExternalApp) bindings.ProviderRef {
	return bindings.ProviderRef{
		Kind:      bindings.ProviderKindSetting,
		App:       rec.ID,
		Installed: true,
		BaseURL:   rec.URL,
		LocalURL:  rec.URL,
	}
}

// chatModel returns the model the chat capability row names. A gateway or a
// promoted raw upstream still answers to that pick: the operator chose one model
// for this instance to talk to, and which server happens to serve it is a
// separate question.
func (o *Orchestrator) chatModel() string {
	if o.ai == nil {
		return ""
	}
	return o.ai.Selection(endpoints.ContractInference).Model
}

// settingInferenceSource resolves the capability row the operator pointed at an
// endpoint into an inference binding.
//
// It returns ok=false when nothing is configured; a parse failure is logged and
// also reads as not-configured, because a binding built from an endpoint that
// does not parse would be worse than none.
func (o *Orchestrator) settingInferenceSource(requires []string) (bindings.InferenceBinding, bool) {
	if o.ai == nil {
		return bindings.InferenceBinding{}, false
	}
	endpoint, sel, ok := o.ai.Resolve(endpoints.ContractInference)
	if !ok {
		return bindings.InferenceBinding{}, false
	}
	ep, err := inference.ParseEndpoint(endpoint.BaseURL)
	if err != nil {
		o.logger.Warn("configured AI endpoint does not parse; providing no inference binding", "error", err)
		return bindings.InferenceBinding{}, false
	}

	binding := bindings.InferenceBinding{
		ProviderRef:  settingProviderRef(true),
		Endpoint:     ep.String(),
		DefaultModel: sel.Model,
		Models:       endpoint.Models,
		// ViaGateway is false: this is the operator's own endpoint, and the
		// credential carried with it is theirs, not a gateway-issued one.
		ViaGateway: false,
	}
	if secretAllowed(requires, "apiKey") && o.secrets != nil {
		binding.APIKey = bindings.Secret(o.ai.APIKey(endpoint.ID))
	}
	return binding, true
}

// secretAllowed applies the contract's least-privilege gate to a credential the
// resolver reads from a non-catalog scope. The registry gate in publishedSecret
// covers app providers; the instance's own scope needs the same rule, so a
// consumer that never declared `requires: [apiKey]` is not handed the
// operator's credential by accident.
func secretAllowed(requires []string, name string) bool {
	for _, r := range requires {
		if r == name {
			return true
		}
	}
	return false
}

// providersOfContract returns every catalog app that declares `provides:` for the
// named contract. It is what contract promotion scans: a consumer asking for
// `inference` with no gateway installed needs to discover that Ollama can stand
// in, and Ollama never appears in that consumer's own `compatible:` list.
func (o *Orchestrator) providersOfContract(contract string) []providerSource {
	if o.catalog == nil {
		return nil
	}
	apps, err := o.catalog.GetAll()
	if err != nil {
		o.logger.Warn("cannot scan the catalog for contract providers", "contract", contract, "error", err)
		return nil
	}
	var out []providerSource
	for _, app := range apps {
		if app == nil {
			continue
		}
		if _, offers := app.Provides[contract]; offers {
			out = append(out, appSource(app.CatalogID))
		}
	}
	return out
}

// promotedSources resolves the fallback providers for a contract that has no
// provider of its own, following the registry's SatisfiedBy list in order.
//
// The rule lives in the contract registry rather than here so a person reading a
// consumer's metadata can see why an unmet contract still resolves. The first
// fallback contract with an installed provider wins; falling through every
// fallback and binding nothing is the correct result when there is genuinely
// nothing to serve the contract.
func (o *Orchestrator) promotedSources(contract string, installed map[string]bool) (string, []providerSource) {
	spec, known := catalog.ContractFor(contract)
	if !known || len(spec.SatisfiedBy) == 0 {
		return "", nil
	}
	for _, fallback := range spec.SatisfiedBy {
		candidates := o.providersOfContract(fallback)
		var ready []providerSource
		for _, src := range candidates {
			if src.isSetting() {
				continue
			}
			if installed[src.id] {
				ready = append(ready, src)
			}
		}
		if len(ready) > 0 {
			return fallback, ready
		}
	}
	return "", nil
}
