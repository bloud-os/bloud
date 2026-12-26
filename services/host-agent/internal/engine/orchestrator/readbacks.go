// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import "github.com/bloud-os/bloud/pkg/configurator"

// readBackContracts calls the optional ReadBacks declaration under the app-call
// guard. It runs no lifecycle phase and adds no live read of its own.
func (o *Orchestrator) readBackContracts(nodeID string, cfg configurator.NodeLifecycle, state *configurator.AppState) []string {
	rb, ok := cfg.(configurator.ReadBacks)
	if !ok {
		return nil
	}
	var contracts []string
	if err := o.guardAppCall(nodeID, "ReadBacks", func() error {
		contracts = rb.ReadBacks(state)
		return nil
	}); err != nil {
		return nil
	}
	return contracts
}

// recordPostStartFailure stores the error on the consumer's revision rows
// without touching verified_at or the applied hash. A later successful apply
// clears it.
func (o *Orchestrator) recordPostStartFailure(nodeID string, err error) {
	if o.revisions == nil || err == nil {
		return
	}
	o.revisionsMu.Lock()
	defer o.revisionsMu.Unlock()
	owner := o.ownerApp(nodeID)
	rows, getErr := o.revisions.GetByConsumer(owner)
	if getErr != nil {
		o.logger.Warn("failed to read integration revisions for failure", "consumer", owner, "error", getErr)
		return
	}
	msg := err.Error()
	for _, row := range rows {
		if row.LastError == msg {
			continue
		}
		row.LastError = msg
		if upsertErr := o.revisions.Upsert(row); upsertErr != nil {
			o.logger.Warn("failed to record integration revision failure",
				"consumer", row.Consumer, "contract", row.Contract, "error", upsertErr)
		}
	}
}
