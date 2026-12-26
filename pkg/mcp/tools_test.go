// SPDX-License-Identifier: AGPL-3.0-only

package mcp

import (
	"strings"
	"testing"
)

// TestToolTableIsCompleteAndValid pins the table shape: unique names, a known
// tier, an effect phrase with a target placeholder, and the separate
// clear-data phrase on the uninstall entry only.
func TestToolTableIsCompleteAndValid(t *testing.T) {
	seen := make(map[string]bool, len(ToolTable))
	for _, spec := range ToolTable {
		if spec.Name == "" {
			t.Fatal("table entry has an empty name")
		}
		if seen[spec.Name] {
			t.Fatalf("duplicate table entry for %s", spec.Name)
		}
		seen[spec.Name] = true

		switch spec.Tier {
		case TierRead, TierChange, TierDestructive:
		default:
			t.Fatalf("%s has unknown tier %q", spec.Name, spec.Tier)
		}
		if !strings.Contains(spec.Effect, "{{") {
			t.Fatalf("%s effect has no placeholder: %q", spec.Name, spec.Effect)
		}
		if spec.Name == "bloud_uninstall_app" {
			if !strings.Contains(spec.Effect, "{{app}}") {
				t.Fatalf("uninstall effect has no app placeholder: %q", spec.Effect)
			}
			if !strings.Contains(spec.EffectClearData, "{{app}}") {
				t.Fatalf("uninstall clearData effect has no app placeholder: %q", spec.EffectClearData)
			}
		} else if spec.EffectClearData != "" {
			t.Fatalf("%s has an unexpected clearData effect %q", spec.Name, spec.EffectClearData)
		}
	}
}

// TestToolSpecFor looks up a known entry and refuses an unknown one.
func TestToolSpecFor(t *testing.T) {
	spec, ok := ToolSpecFor("bloud_uninstall_app")
	if !ok {
		t.Fatal("bloud_uninstall_app is in the table")
	}
	if spec.Tier != TierDestructive {
		t.Fatalf("bloud_uninstall_app tier = %q, want destructive", spec.Tier)
	}
	if _, ok := ToolSpecFor("no_such_tool"); ok {
		t.Fatal("no_such_tool must not resolve in the table")
	}
}
