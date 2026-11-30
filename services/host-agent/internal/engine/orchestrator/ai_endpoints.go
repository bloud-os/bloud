// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"encoding/json"

	"github.com/bloud-os/bloud/services/host-agent/internal/endpoints"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// aiRecords projects each capability the operator pointed at a pool endpoint into
// the record shape resolution already speaks.
//
// The projection is what keeps one endpoint serving four contracts from becoming
// four special cases in every binder: a capability that resolves looks, to
// `resolveProviders`, `configuredContracts`, and every binder, exactly like a
// record that fills that contract. What it is not is a row in the table, and
// nothing writes it back.
func (o *Orchestrator) aiRecords() []*store.ExternalApp {
	if o.ai == nil {
		return nil
	}
	out := make([]*store.ExternalApp, 0, len(endpoints.Capabilities))
	for _, capability := range endpoints.Capabilities {
		e, sel, ok := o.ai.Resolve(capability)
		if !ok {
			continue
		}
		values := map[string]string{}
		if sel.Model != "" {
			values["model"] = sel.Model
		}
		encoded := "{}"
		if len(values) > 0 {
			if b, err := json.Marshal(map[string]any{capability: values}); err == nil {
				encoded = string(b)
			}
		}
		out = append(out, &store.ExternalApp{
			ID:     e.ID,
			Kind:   string(store.ExternalAppKindProvider),
			Source: store.ExternalAppSourceForContract(capability),
			Name:   e.Name,
			URL:    e.BaseURL,
			Values: encoded,
		})
	}
	return out
}
