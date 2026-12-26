// SPDX-License-Identifier: AGPL-3.0-only

package catalog

import (
	"fmt"
	"maps"
	"slices"

	"gopkg.in/yaml.v3"
)

// validateAgentToolsFor holds every agentToolsFor entry to a catalog ID. An
// empty list is rejected while loading the file, and an ID the catalog does
// not contain would never install its wrapper.
func validateAgentToolsFor(apps map[string]*App) error {
	for _, id := range slices.Sorted(maps.Keys(apps)) {
		app := apps[id]
		for _, target := range app.AgentToolsFor {
			if _, ok := apps[target]; !ok {
				return fmt.Errorf("apps %q: agentToolsFor names %q, which is not in the catalog", id, target)
			}
		}
	}
	return nil
}

// validateAgentToolsForPresence rejects an agentToolsFor key that is present
// with no entries. The struct cannot tell an absent key from an empty sequence,
// so the YAML node is where that difference lives.
func validateAgentToolsForPresence(data []byte) error {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("failed to parse YAML: %w", err)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil
	}
	root := doc.Content[0]
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value != "agentToolsFor" {
			continue
		}
		value := root.Content[i+1]
		if value.Kind == yaml.SequenceNode && len(value.Content) == 0 {
			return fmt.Errorf("agentToolsFor must name at least one catalog app")
		}
		if value.Tag == "!!null" {
			return fmt.Errorf("agentToolsFor must name at least one catalog app")
		}
	}
	return nil
}
