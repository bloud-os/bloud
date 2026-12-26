// SPDX-License-Identifier: AGPL-3.0-only

package hermes

import (
	"strings"

	"github.com/bloud-os/bloud/pkg/mcp"
)

const (
	// approvalsKey is the Hermes config section holding tool approval policy.
	approvalsKey = "approvals"
	// approvalToolsKey is the map of tool name to approval rule.
	approvalToolsKey = "tools"
	// approvalAskValue makes Hermes require a human answer.
	approvalAskValue = "ask"
	// bloudToolPrefix is the MCP namespace of the bloud-mcp tool table.
	bloudToolPrefix = "mcp__bloud__"
)

// applyApprovalRules merges the ask rules for every change and destructive
// tool in the shared table. It keeps operator rules and removes only stale
// rules from the bloud namespace. With no live MCP server it removes only its
// own rules.
func applyApprovalRules(doc map[string]any, active bool) {
	approvals, ok := writableSection(doc, approvalsKey)
	if !ok {
		return
	}
	rules, ok := writableSection(approvals, approvalToolsKey)
	if !ok {
		return
	}

	desired := map[string]bool{}
	if active {
		for _, spec := range mcp.ToolTable {
			if spec.Tier != mcp.TierChange && spec.Tier != mcp.TierDestructive {
				continue
			}
			desired[bloudToolPrefix+spec.Name] = true
		}
	}

	changed := false
	for key := range rules {
		if !strings.HasPrefix(key, bloudToolPrefix) {
			continue
		}
		if !desired[key] {
			delete(rules, key)
			changed = true
		}
	}
	for key := range desired {
		if _, exists := rules[key]; exists {
			continue
		}
		rules[key] = approvalAskValue
		changed = true
	}
	if !changed {
		return
	}
	if len(rules) > 0 {
		doc[approvalsKey] = approvals
		approvals[approvalToolsKey] = rules
		return
	}
	delete(approvals, approvalToolsKey)
	if len(approvals) == 0 {
		delete(doc, approvalsKey)
		return
	}
	doc[approvalsKey] = approvals
}
