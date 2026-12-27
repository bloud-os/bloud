// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import "github.com/bloud-os/bloud/pkg/configurator"

// readBackContracts calls the optional ReadBacks declaration under the app-call
// guard. It runs no lifecycle phase and adds no live read of its own.
func (o *Orchestrator) readBackContracts(nodeID string, cfg configurator.NodeLifecycle) []string {
	rb, ok := cfg.(configurator.ReadBacks)
	if !ok {
		return nil
	}
	var contracts []string
	if err := o.guardAppCall(nodeID, "ReadBacks", func() error {
		contracts = rb.ReadBacks()
		return nil
	}); err != nil {
		return nil
	}
	return contracts
}

// stampReadBacksLocked records a successful read-back on the matching contract
// rows for one consumer. verified_at is written only here, after a PostStart
// that returned nil and a configurator that declared the contract.
func (o *Orchestrator) stampReadBacksLocked(consumer string, contracts []string, now string) {
	if len(contracts) == 0 {
		return
	}
	wanted := make(map[string]bool, len(contracts))
	for _, contract := range contracts {
		wanted[contract] = true
	}
	rows, err := o.revisions.GetByConsumer(consumer)
	if err != nil {
		o.logger.Warn("failed to read integration revisions for verification", "consumer", consumer, "error", err)
		return
	}
	for _, row := range rows {
		if !wanted[row.Contract] {
			continue
		}
		row.VerifiedAt = now
		row.VerifyMismatch = false
		row.LastError = ""
		if err := o.revisions.Upsert(row); err != nil {
			o.logger.Warn("failed to record integration revision verification",
				"consumer", row.Consumer, "contract", row.Contract, "error", err)
		}
	}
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
