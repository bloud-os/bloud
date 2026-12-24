// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// aiRecords projects each capability the operator pointed at a pool endpoint into
// the record shape resolution already speaks.
//
// The projection is what keeps one endpoint serving four contracts from becoming
// four special cases in every binder: a capability that resolves looks, to
// `resolveProviders`, `configuredContracts`, and every binder, exactly like a
// record that fills that contract. What it is not is a row in the table, and
// nothing writes it back. The endpoint pool owns the projection so this caller
// does not construct raw record rows.
func (o *Orchestrator) aiRecords() []*store.ExternalApp {
	if o.ai == nil {
		return nil
	}
	return o.ai.ResolvedRecords()
}
