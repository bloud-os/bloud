// SPDX-License-Identifier: AGPL-3.0-only

package mcp

import (
	"strings"
	"testing"
)

// toolPlaceholders names every placeholder an effect or approval title may
// use. The chat proxy fills these keys from the tool arguments.
var toolPlaceholders = map[string]bool{
	"app":         true,
	"displayName": true,
	"key":         true,
	"username":    true,
	"name":        true,
	"instance":    true,
}

// checkToolPlaceholders refuses an unknown placeholder and an unbalanced
// brace pair in one effect or title template.
func checkToolPlaceholders(t *testing.T, name, field, text string) {
	t.Helper()
	rest := text
	for {
		open := strings.Index(rest, "{{")
		closeAt := strings.Index(rest, "}}")
		if open < 0 && closeAt < 0 {
			return
		}
		if open < 0 || closeAt < open {
			t.Fatalf("%s %s has an unmatched placeholder brace: %q", name, field, text)
		}
		tail := rest[open+2:]
		end := strings.Index(tail, "}}")
		key := tail[:end]
		if !toolPlaceholders[key] {
			t.Fatalf("%s %s has an unknown placeholder {{%s}}: %q", name, field, key, text)
		}
		rest = tail[end+2:]
	}
}

// checkToolTierAndApproval refuses an unknown tier and keeps the approval
// title rule: every change and destructive tool has one, a read tool has none.
func checkToolTierAndApproval(t *testing.T, spec ToolSpec) {
	t.Helper()
	switch spec.Tier {
	case TierRead, TierChange, TierDestructive:
	default:
		t.Fatalf("%s has unknown tier %q", spec.Name, spec.Tier)
	}
	if spec.Tier == TierChange || spec.Tier == TierDestructive {
		if spec.ApprovalTitle == "" {
			t.Fatalf("%s has no approval title", spec.Name)
		}
		return
	}
	if spec.ApprovalTitle != "" {
		t.Fatalf("%s read tool has an unexpected approval title %q", spec.Name, spec.ApprovalTitle)
	}
}

// checkUninstallClearDataPhrases pins the clear-data phrases on the uninstall
// entry, and refuses them on every other entry.
func checkUninstallClearDataPhrases(t *testing.T, spec ToolSpec) {
	t.Helper()
	if spec.Name != "bloud_uninstall_app" {
		if spec.EffectClearData != "" || spec.ApprovalTitleClearData != "" {
			t.Fatalf("%s has an unexpected clearData phrase", spec.Name)
		}
		return
	}
	if !strings.Contains(spec.Effect, "{{app}}") {
		t.Fatalf("uninstall effect has no app placeholder: %q", spec.Effect)
	}
	if !strings.Contains(spec.EffectClearData, "{{app}}") {
		t.Fatalf("uninstall clearData effect has no app placeholder: %q", spec.EffectClearData)
	}
	if !strings.Contains(spec.ApprovalTitle, "{{app}}") {
		t.Fatalf("uninstall approval title has no app placeholder: %q", spec.ApprovalTitle)
	}
	if !strings.Contains(spec.ApprovalTitleClearData, "{{app}}") {
		t.Fatalf("uninstall clearData approval title has no app placeholder: %q", spec.ApprovalTitleClearData)
	}
}

// checkToolEntry runs every per-entry rule for one table entry.
func checkToolEntry(t *testing.T, spec ToolSpec) {
	t.Helper()
	checkToolTierAndApproval(t, spec)
	if !strings.Contains(spec.Effect, "{{") {
		t.Fatalf("%s effect has no placeholder: %q", spec.Name, spec.Effect)
	}
	checkToolPlaceholders(t, spec.Name, "effect", spec.Effect)
	checkToolPlaceholders(t, spec.Name, "approval title", spec.ApprovalTitle)
	checkToolPlaceholders(t, spec.Name, "effect clearData", spec.EffectClearData)
	checkToolPlaceholders(t, spec.Name, "approval title clearData", spec.ApprovalTitleClearData)
	checkUninstallClearDataPhrases(t, spec)
}

// TestToolTableIsCompleteAndValid pins the table shape: unique names, a known
// tier, an effect phrase with a target placeholder, an approval title on every
// change and destructive tool, and the separate clear-data phrases on the
// uninstall entry only.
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
		checkToolEntry(t, spec)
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
