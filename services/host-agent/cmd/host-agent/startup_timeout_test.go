// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"testing"

	"github.com/bloud-os/bloud/pkg/appclient"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/orchestrator"
)

// TestStartupGateExceedsNodePhaseBudget pins the coupling that keeps a slow but
// healthy boot from being reported as a failure.
//
// Each configurator phase of a node runs under DefaultAppPhaseBudget. The
// startup gate is the wall-clock limit on reporting the whole first convergence
// pass. A trip is no longer fatal (the API stays up and reports unhealthy), but
// it still produces a false verdict if the gate sat at or below the per-node
// budget: one node spending its entire budget would make a healthy boot report
// "did not converge". The gate has to sit above the budget with room for the
// other levels that converge in the same window.
func TestStartupGateExceedsNodePhaseBudget(t *testing.T) {
	if systemConvergenceTimeout <= orchestrator.DefaultAppPhaseBudget {
		t.Fatalf(
			"startup gate %s must exceed the per-node phase budget %s: one node spending its full budget would report a healthy boot as failed",
			systemConvergenceTimeout, orchestrator.DefaultAppPhaseBudget)
	}
	// The gate is expressed in terms of MaxWaitBudget, and the phase budget is
	// now defined tighter than that (configurator.PhaseBudget). The gate only
	// has to clear the tighter of the two, so this asserts against both: the
	// library ceiling any declared wait is bounded by, and the framework
	// ceiling each phase is bounded by.
	if systemConvergenceTimeout <= appclient.MaxWaitBudget {
		t.Fatalf(
			"startup gate %s must exceed appclient.MaxWaitBudget %s, the ceiling on any single declared wait",
			systemConvergenceTimeout, appclient.MaxWaitBudget)
	}
	if orchestrator.DefaultAppPhaseBudget > appclient.MaxWaitBudget {
		t.Fatalf(
			"phase budget %s must not exceed appclient.MaxWaitBudget %s, or a declared wait could fit the phase but not the library ceiling",
			orchestrator.DefaultAppPhaseBudget, appclient.MaxWaitBudget)
	}
}
