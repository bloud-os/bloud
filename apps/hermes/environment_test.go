// SPDX-License-Identifier: AGPL-3.0-only

package hermes

import (
	"context"
	"testing"
)

func TestPreStartWritesEnvironmentHintForBloudMCP(t *testing.T) {
	dir := t.TempDir()

	if _, err := mcpHermes().PreStart(context.Background(), mcpState(dir, bloudMCPBinding())); err != nil {
		t.Fatalf("PreStart: %v", err)
	}

	got := nested(t, readConfigDoc(t, dir), agentKey)[environmentHintKey]
	if got != bloudEnvironmentHint {
		t.Errorf("agent.%s = %v, want the Bloud hint", environmentHintKey, got)
	}
}

func TestPreStartKeepsOperatorEnvironmentHint(t *testing.T) {
	dir := t.TempDir()
	writeExistingConfig(t, dir, "agent:\n  environment_hint: keep me\n  max_iterations: 42\n")

	if _, err := mcpHermes().PreStart(context.Background(), mcpState(dir, bloudMCPBinding())); err != nil {
		t.Fatalf("PreStart: %v", err)
	}

	agent := nested(t, readConfigDoc(t, dir), agentKey)
	if got := agent[environmentHintKey]; got != "keep me" {
		t.Errorf("agent.%s = %v, want operator value", environmentHintKey, got)
	}
	if got := agent["max_iterations"]; got != 42 {
		t.Errorf("agent.max_iterations = %v, want 42", got)
	}
}

func TestPreStartRemovesOnlyBloudEnvironmentHint(t *testing.T) {
	dir := t.TempDir()
	c := mcpHermes()

	if _, err := c.PreStart(context.Background(), mcpState(dir, bloudMCPBinding())); err != nil {
		t.Fatalf("PreStart (install): %v", err)
	}
	gone := bloudMCPBinding()
	gone.Installed = false
	if _, err := c.PreStart(context.Background(), mcpState(dir, gone)); err != nil {
		t.Fatalf("PreStart (remove): %v", err)
	}
	if _, ok := readConfigDoc(t, dir)[agentKey]; ok {
		t.Errorf("%s must be gone once the Bloud MCP server is uninstalled", agentKey)
	}

	dir2 := t.TempDir()
	writeExistingConfig(t, dir2, "agent:\n  max_iterations: 42\n")
	if _, err := c.PreStart(context.Background(), mcpState(dir2, bloudMCPBinding())); err != nil {
		t.Fatalf("PreStart (install 2): %v", err)
	}
	if _, err := c.PreStart(context.Background(), mcpState(dir2, gone)); err != nil {
		t.Fatalf("PreStart (remove 2): %v", err)
	}
	agent := nested(t, readConfigDoc(t, dir2), agentKey)
	if _, ok := agent[environmentHintKey]; ok {
		t.Errorf("%s must be removed from an operator agent section", environmentHintKey)
	}
	if got := agent["max_iterations"]; got != 42 {
		t.Errorf("agent.max_iterations = %v, want 42", got)
	}
}
