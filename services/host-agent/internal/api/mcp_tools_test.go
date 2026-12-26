// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	bloudmcp "github.com/bloud-os/bloud/pkg/mcp"
	mcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mcpToolsSession connects a real MCP client to the full tool surface.
func mcpToolsSession(t *testing.T) *mcp.ClientSession {
	t.Helper()
	ts := newMCPTestServer(t, nil, nil)
	client := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:   ts.URL + "/mcp",
		HTTPClient: bearerClient(testBearer),
	}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// TestMCPToolTableMatchesRegisteredTools fails when a registered tool has no
// table entry and when a table entry names no registered tool. It also pins
// the annotations and the removed confirm argument across every tool.
func TestMCPToolTableMatchesRegisteredTools(t *testing.T) {
	session := mcpToolsSession(t)
	list, err := session.ListTools(context.Background(), nil)
	require.NoError(t, err)

	registered := make(map[string]*mcp.Tool, len(list.Tools))
	for _, tool := range list.Tools {
		registered[tool.Name] = tool
	}

	for name, tool := range registered {
		spec, ok := bloudmcp.ToolSpecFor(name)
		require.True(t, ok, "registered tool %s has no table entry", name)

		assert.NotNil(t, tool.Annotations, name)
		assert.Equal(t, spec.Tier == bloudmcp.TierRead, tool.Annotations.ReadOnlyHint, name)
		require.NotNil(t, tool.Annotations.DestructiveHint, name)
		assert.Equal(t, spec.Tier == bloudmcp.TierDestructive, *tool.Annotations.DestructiveHint, name)

		schema, err := json.Marshal(tool.InputSchema)
		require.NoError(t, err)
		text := strings.ToLower(tool.Description + " " + string(schema))
		assert.NotContains(t, text, "confirm", "%s input or description names confirm", name)

		if tool.OutputSchema != nil {
			raw, err := json.Marshal(tool.OutputSchema)
			require.NoError(t, err)
			var output map[string]any
			require.NoError(t, json.Unmarshal(raw, &output))
			assert.Equal(t, "object", output["type"], "%s output schema must be an object", name)
		}
	}
	for _, spec := range bloudmcp.ToolTable {
		assert.Contains(t, registered, spec.Name, "table entry %s has no registered tool", spec.Name)
	}
}
