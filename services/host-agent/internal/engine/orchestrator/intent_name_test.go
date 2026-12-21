// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import "testing"

// allIntentTypes returns one sample of every concrete Intent type, with the
// human-readable name each one must report. The table is the exhaustive pin:
// the two tests below hold every type to both halves of the contract, that it
// is named and that it has a drain arm. A new intent type must be added here,
// next to the compile-time assertion block in intent.go, or it is invisible
// to both tests.
func allIntentTypes() []struct {
	intent Intent
	want   string
} {
	return []struct {
		intent Intent
		want   string
	}{
		{NewInstallAppIntent("x"), "InstallApp"},
		{NewUninstallAppIntent("x", false), "UninstallApp"},
		{NewRenameAppIntent("x", "y"), "RenameApp"},
		{NewReconcileIntent(), "Reconcile"},
		{NewRevokeClientSessionsIntent("x"), "RevokeClientSessions"},
		{NewAddExternalAppIntent(ExternalAppSpec{ID: "x"}), "AddExternalApp"},
		{NewUpdateExternalAppIntent(ExternalAppSpec{ID: "x"}), "UpdateExternalApp"},
		{NewRemoveExternalAppIntent("x"), "RemoveExternalApp"},
	}
}

// TestIntentTypeName_AllTypes pins the human-readable name of every intent
// type. intentTypeName derives the name from the concrete type, so this test
// is the exhaustive check that a newly added intent type is acknowledged and
// gets the expected name rather than silently reporting "Unknown".
func TestIntentTypeName_AllTypes(t *testing.T) {
	for _, c := range allIntentTypes() {
		if got := intentTypeName(c.intent); got != c.want {
			t.Errorf("intentTypeName(%T) = %q, want %q", c.intent, got, c.want)
		}
	}
}

// TestApplyIntents_EveryTypeHasDrainArm proves no intent type falls through
// to the unhandled warning. Every sample goes through the drain, and the
// list of unhandled names the drain returns must stay empty. An intent type
// with no drain arm is a wiring bug: a constructor builds it, a handler
// submits it, and nothing ever consumes it.
func TestApplyIntents_EveryTypeHasDrainArm(t *testing.T) {
	h := newConvergeHarness(t)
	intents := make([]Intent, 0, len(allIntentTypes()))
	for _, c := range allIntentTypes() {
		intents = append(intents, c.intent)
	}

	unhandled := h.orch.applyIntents(intents)

	if len(unhandled) != 0 {
		t.Errorf("intent types with no drain arm: %v", unhandled)
	}
}
