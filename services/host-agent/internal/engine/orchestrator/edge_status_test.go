// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"testing"
	"time"
)

func TestComputeEdgeState(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	cutoff := 5 * time.Minute
	recent := now.Add(-time.Minute)
	old := now.Add(-6 * time.Minute)

	tests := []struct {
		name           string
		desired        string
		applied        string
		appliedAt      time.Time
		verifiedAt     time.Time
		verifyMismatch bool
		lastErr        string
		now            time.Time
		cutoff         time.Duration
		want           EdgeState
	}{
		{
			name:       "verified within cutoff",
			desired:    "hash-a",
			applied:    "hash-a",
			appliedAt:  recent,
			verifiedAt: recent,
			now:        now,
			cutoff:     cutoff,
			want:       EdgeStateVerified,
		},
		{
			name:           "last error wins over mismatch",
			desired:        "hash-a",
			applied:        "hash-a",
			appliedAt:      recent,
			verifiedAt:     recent,
			verifyMismatch: true,
			lastErr:        "read-back failed",
			now:            now,
			cutoff:         cutoff,
			want:           EdgeStateFailed,
		},
		{
			name:      "last error wins over stale",
			desired:   "hash-b",
			applied:   "hash-a",
			appliedAt: recent,
			lastErr:   "apply failed",
			now:       now,
			cutoff:    cutoff,
			want:      EdgeStateFailed,
		},
		{
			name:           "mismatch without error drifts",
			desired:        "hash-a",
			applied:        "hash-a",
			appliedAt:      recent,
			verifiedAt:     recent,
			verifyMismatch: true,
			now:            now,
			cutoff:         cutoff,
			want:           EdgeStateDrifted,
		},
		{
			name:           "mismatch outranks stale",
			desired:        "hash-b",
			applied:        "hash-a",
			appliedAt:      recent,
			verifiedAt:     recent,
			verifyMismatch: true,
			now:            now,
			cutoff:         cutoff,
			want:           EdgeStateDrifted,
		},
		{
			name:       "desired differs from applied is stale",
			desired:    "hash-b",
			applied:    "hash-a",
			appliedAt:  recent,
			verifiedAt: recent,
			now:        now,
			cutoff:     cutoff,
			want:       EdgeStateStale,
		},
		{
			name:       "stale outranks missing applied time",
			desired:    "hash-b",
			applied:    "hash-a",
			verifiedAt: recent,
			now:        now,
			cutoff:     cutoff,
			want:       EdgeStateStale,
		},
		{
			name:       "missing applied time is unknown",
			desired:    "hash-a",
			applied:    "hash-a",
			verifiedAt: recent,
			now:        now,
			cutoff:     cutoff,
			want:       EdgeStateUnknown,
		},
		{
			name:      "missing verified time is never verified",
			desired:   "hash-a",
			applied:   "hash-a",
			appliedAt: recent,
			now:       now,
			cutoff:    cutoff,
			want:      EdgeStateUnknown,
		},
		{
			name:       "verification past cutoff is unknown",
			desired:    "hash-a",
			applied:    "hash-a",
			appliedAt:  recent,
			verifiedAt: old,
			now:        now,
			cutoff:     cutoff,
			want:       EdgeStateUnknown,
		},
		{
			name:       "verification at cutoff is still verified",
			desired:    "hash-a",
			applied:    "hash-a",
			appliedAt:  recent,
			verifiedAt: now.Add(-cutoff),
			now:        now,
			cutoff:     cutoff,
			want:       EdgeStateVerified,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := computeEdgeState(
				tc.desired, tc.applied, tc.appliedAt, tc.verifiedAt,
				tc.verifyMismatch, tc.lastErr, tc.now, tc.cutoff,
			)
			if got != tc.want {
				t.Fatalf("computeEdgeState() = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestEdgeStateClosedSet pins the five edge state words. The wire encoding
// depends on these exact strings, so an added, removed, or renamed value must
// be a deliberate edit here, not an accident at a call site.
func TestEdgeStateClosedSet(t *testing.T) {
	want := map[EdgeState]string{
		EdgeStateFailed:   "failed",
		EdgeStateDrifted:  "drifted",
		EdgeStateStale:    "stale",
		EdgeStateUnknown:  "unknown",
		EdgeStateVerified: "verified",
	}
	if len(want) != 5 {
		t.Fatalf("EdgeState has %d values, want exactly 5", len(want))
	}
	for state, wire := range want {
		if string(state) != wire {
			t.Errorf("EdgeState %q has wire value %q, want %q", state, string(state), wire)
		}
	}
}
