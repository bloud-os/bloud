// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import "time"

// EdgeState is the read-model state of one integration edge. The set is closed
// and follows the fixed priority order in docs/plans/edge-status.md.
type EdgeState string

const (
	EdgeStateFailed   EdgeState = "failed"
	EdgeStateDrifted  EdgeState = "drifted"
	EdgeStateStale    EdgeState = "stale"
	EdgeStateUnknown  EdgeState = "unknown"
	EdgeStateVerified EdgeState = "verified"
)

// DefaultVerificationCutoff is five times the default reconcile interval, so a
// healthy instance re-verifies well before an edge ages out.
const DefaultVerificationCutoff = 5 * DefaultSelfHealInterval

// computeEdgeState derives one edge state from its revision row and the
// current time. It writes nothing and reads nothing outside its arguments.
func computeEdgeState(
	desired, applied string,
	appliedAt, verifiedAt time.Time,
	verifyMismatch bool,
	lastErr string,
	now time.Time,
	cutoff time.Duration,
) EdgeState {
	if lastErr != "" {
		return EdgeStateFailed
	}
	if verifyMismatch {
		return EdgeStateDrifted
	}
	if desired != applied {
		return EdgeStateStale
	}
	if appliedAt.IsZero() {
		return EdgeStateUnknown
	}
	if verifiedAt.IsZero() || now.Sub(verifiedAt) > cutoff {
		return EdgeStateUnknown
	}
	return EdgeStateVerified
}

// ComputeEdgeState exposes the pure edge state computation to the API read
// model, which lives outside this package.
func ComputeEdgeState(
	desired, applied string,
	appliedAt, verifiedAt time.Time,
	verifyMismatch bool,
	lastErr string,
	now time.Time,
	cutoff time.Duration,
) EdgeState {
	return computeEdgeState(desired, applied, appliedAt, verifiedAt, verifyMismatch, lastErr, now, cutoff)
}
