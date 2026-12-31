// SPDX-License-Identifier: AGPL-3.0-only

package hermes

import (
	"strings"

	"github.com/bloud-os/bloud/pkg/configurator"
)

// The Bloud MCP server gives the agent its tools for this server. Hermes keeps
// those tools behind Tool Search, so the system prompt names the server the
// tools belong to. A plain request such as "Install Home Assistant" then finds
// bloud_install_app instead of trying to run docker inside its own container.
const (
	agentKey             = "agent"
	environmentHintKey   = "environment_hint"
	bloudMCPName         = "bloud"
	bloudEnvironmentHint = "This server runs Bloud. Use the bloud MCP tools to " +
		"inspect the server, install or remove apps, and change settings. " +
		"Call tool_describe for a bloud MCP tool before you call it."
)

// applyEnvironmentHint writes Bloud's environment hint while the Bloud MCP
// server is wired. It is adopt-once: an operator hint stays, and removing the
// server removes only the text Bloud wrote.
func applyEnvironmentHint(doc map[string]any, state *configurator.AppState) {
	active := false
	for _, name := range mcpServerNames(state) {
		if name == bloudMCPName {
			active = true
			break
		}
	}
	agent, ok := writableSection(doc, agentKey)
	if !ok {
		return
	}
	existing, _ := agent[environmentHintKey].(string)
	if active {
		if strings.TrimSpace(existing) != "" {
			return
		}
		doc[agentKey] = agent
		agent[environmentHintKey] = bloudEnvironmentHint
		return
	}
	if existing != bloudEnvironmentHint {
		return
	}
	delete(agent, environmentHintKey)
	if len(agent) == 0 {
		delete(doc, agentKey)
		return
	}
	doc[agentKey] = agent
}
