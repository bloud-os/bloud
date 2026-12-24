// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
)

// TestIntentTypeName_AllTypes pins the human-readable name of every intent
// type. intentTypeName derives the name from the concrete type, so this test
// is the exhaustive check that a newly added intent type is acknowledged and
// gets the expected name rather than silently reporting "Unknown".
func TestIntentTypeName_AllTypes(t *testing.T) {
	cases := []struct {
		intent Intent
		want   string
	}{
		{NewInstallAppIntent("x"), "InstallApp"},
		{NewUninstallAppIntent("x", false), "UninstallApp"},
		{NewRenameAppIntent("x", "y"), "RenameApp"},
		{NewRevokeClientSessionsIntent("x"), "RevokeClientSessions"},
		{NewReconcileIntent(), "Reconcile"},
		{NewAddExternalAppIntent(ExternalAppSpec{}), "AddExternalApp"},
		{NewUpdateExternalAppIntent(ExternalAppSpec{}), "UpdateExternalApp"},
		{NewRemoveExternalAppIntent("x"), "RemoveExternalApp"},
	}
	for _, c := range cases {
		if got := intentTypeName(c.intent); got != c.want {
			t.Errorf("intentTypeName(%T) = %q, want %q", c.intent, got, c.want)
		}
	}
}

// captureHandler records every Warn record so a test can assert what the
// drain phase complained about.
type captureHandler struct {
	warnings []string
}

func (h *captureHandler) Enabled(_ context.Context, _ slog.Level) bool { return true }

func (h *captureHandler) Handle(_ context.Context, r slog.Record) error {
	if r.Level >= slog.LevelWarn {
		h.warnings = append(h.warnings, r.Message)
	}
	return nil
}

func (h *captureHandler) WithAttrs([]slog.Attr) slog.Handler { return h }

func (h *captureHandler) WithGroup(string) slog.Handler { return h }

// TestNoIntentTypeFallsToUnhandledWarning proves the sealed intent set has no
// dead member. The drain switch in applyIntents ends in a default arm that
// logs "unhandled intent type"; an intent type without a drain arm is a
// request the orchestrator accepts and then drops. This list mirrors the
// compile-time assertions in intent.go, and every entry must drain without
// that warning.
func TestNoIntentTypeFallsToUnhandledWarning(t *testing.T) {
	intents := []Intent{
		NewInstallAppIntent("x"),
		NewUninstallAppIntent("x", true),
		NewRenameAppIntent("x", "y"),
		NewRevokeClientSessionsIntent("x"),
		NewReconcileIntent(),
		NewAddExternalAppIntent(ExternalAppSpec{ID: "x"}),
		NewUpdateExternalAppIntent(ExternalAppSpec{ID: "x"}),
		NewRemoveExternalAppIntent("x"),
	}
	h := newConvergeHarness(t)
	// The install intent needs the app in the catalog: the drain records the
	// row from the catalog entry.
	h.catalogCache.AddApp(&catalog.App{CatalogID: "x", DisplayName: "X", Version: "1.0.0"})
	capture := &captureHandler{}
	h.orch.logger = slog.New(capture)

	h.orch.applyIntents(intents, map[string]bool{})

	for _, warning := range capture.warnings {
		if strings.Contains(warning, "unhandled intent type") {
			t.Errorf("an intent type fell through to the unhandled warning: %s", warning)
		}
	}
}
