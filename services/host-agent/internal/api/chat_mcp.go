// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/bloud-os/bloud/services/host-agent/internal/agent"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	mcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// This file gives the built-in assistant the tool surfaces that installed MCP
// providers expose. A provider publishes the `mcp` contract: an address, a
// path, and the bearer its listener validates. The chat module dials each
// installed provider the way Hermes does, from the host loopback plus the
// path plus the bearer, lists its tools once per turn, and registers each one
// as an agent tool under a namespaced name. The model can then ask Immich for
// a photo the same way it asks Bloud what is installed, and the transcript
// can name the app behind every call.
//
// bloud-mcp itself is deliberately not among them: its endpoint is this
// process's own listener, it publishes no port to dial, and its one tool (the
// wiring picture) answers a question the chat's own tools already cover.

const (
	// mcpListTimeout bounds one provider's tools/list dial. The common
	// failure, a provider that is not up, refuses the connection at once; the
	// timeout is the ceiling for the slow kind, and a provider that hits it
	// contributes no tools instead of stalling the turn.
	mcpListTimeout = 10 * time.Second
	// mcpCallTimeout bounds one tool call. A tool that searches a large
	// library can be slow, but a call that outlives a minute is not coming
	// back.
	mcpCallTimeout = 60 * time.Second
)

// mcpToolMeta is the display metadata of one MCP-sourced tool. The SSE tool
// event carries it, and the transcript renders the app's identity next to the
// tool's own name instead of a raw function name.
type mcpToolMeta struct {
	// App is the provider's catalog ID.
	App string
	// Display is the provider's display name, from the installed record.
	Display string
	// Tool is the tool's own name on the provider, before namespacing.
	Tool string
}

// mcpTools resolves the installed MCP providers and registers each one's
// tools. The returned map is keyed by the namespaced tool name and carries
// the metadata the tool event needs.
func (m *chatModule) mcpTools(ctx context.Context) ([]agent.Tool, map[string]mcpToolMeta) {
	var tools []agent.Tool
	meta := map[string]mcpToolMeta{}

	installed, err := m.apps.GetAll()
	if err != nil {
		return tools, meta
	}
	for _, a := range installed {
		if a.CatalogID == mcpAppName {
			// See the file note: this process serves that endpoint itself.
			continue
		}
		provider, err := m.catalog.Get(a.CatalogID)
		if err != nil || provider == nil {
			continue
		}
		offer, ok := provider.Provides["mcp"]
		if !ok {
			continue
		}
		pt, pm := m.mcpProviderTools(ctx, a, provider, offer)
		tools = append(tools, pt...)
		for name, tm := range pm {
			meta[name] = tm
		}
	}
	return tools, meta
}

// mcpProviderTools dials one provider and registers its tools. A provider
// without a published bearer, a path, or a port contributes nothing: the
// binding is incomplete, and the next pass or install finishes it.
func (m *chatModule) mcpProviderTools(
	ctx context.Context,
	installed *store.InstalledApp,
	provider *catalog.App,
	offer catalog.ContractProvides,
) ([]agent.Tool, map[string]mcpToolMeta) {
	var tools []agent.Tool
	meta := map[string]mcpToolMeta{}

	token := m.mcpBearer(installed.CatalogID, offer)
	path := m.mcpPath(installed.CatalogID, offer)
	if token == "" || path == "" || provider.Port <= 0 {
		return tools, meta
	}
	url := fmt.Sprintf("http://localhost:%d%s", provider.Port, path)

	listCtx, cancel := context.WithTimeout(ctx, mcpListTimeout)
	defer cancel()
	remote, err := mcpListTools(listCtx, url, token)
	if err != nil {
		m.logger.Warn("chat: MCP provider tool list failed; skipping its tools",
			"app", installed.CatalogID, "error", err)
		return tools, meta
	}

	for _, rt := range remote.Tools {
		name := mcpToolName(installed.CatalogID, rt.Name)
		toolName := rt.Name
		tools = append(tools, agent.Tool{
			Name:        name,
			Description: rt.Description,
			InputSchema: mcpInputSchema(rt),
			Fn: func(ctx context.Context, args json.RawMessage) (any, error) {
				return m.callMCPTool(ctx, url, token, toolName, args)
			},
		})
		meta[name] = mcpToolMeta{App: installed.CatalogID, Display: installed.DisplayName, Tool: toolName}
	}
	return tools, meta
}

// mcpBearer returns the bearer the provider's listener validates: the secret
// the `mcp` offer publishes, which is the contract's one credential
// (httpToken). The chat module is the instance itself, so it reads the
// published credential directly; a catalog consumer would have to declare
// `requires` first (invariant 15).
func (m *chatModule) mcpBearer(appID string, offer catalog.ContractProvides) string {
	if len(offer.Secrets) == 0 {
		return ""
	}
	return m.secrets.GetAppSecret(appID, offer.Secrets[0])
}

// mcpPath returns the endpoint path: the runtime-published value when the
// offer names one (a path an app mints at boot), else the catalog's static
// value. This mirrors the orchestrator's mcp binder, so the chat and a harness
// never dial two different paths for one provider.
func (m *chatModule) mcpPath(appID string, offer catalog.ContractProvides) string {
	if slices.Contains(offer.RuntimeValues, "path") {
		if v := m.secrets.GetAppContractValue(appID, "mcp", "path"); v != "" {
			return v
		}
	}
	return offer.Values["path"]
}

// callMCPTool dials the provider and calls one of its tools. An MCP-level
// error is returned as an error, so the agent loop reports the failure to the
// model as a failed call instead of passing it off as an answer.
func (m *chatModule) callMCPTool(ctx context.Context, url, token, name string, args json.RawMessage) (any, error) {
	callCtx, cancel := context.WithTimeout(ctx, mcpCallTimeout)
	defer cancel()

	var out any
	var callErr error
	err := mcpWithSession(callCtx, url, token, func(cs *mcp.ClientSession) error {
		res, err := cs.CallTool(callCtx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			return err
		}
		out, callErr = mcpToolOutput(res)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if callErr != nil {
		return nil, callErr
	}
	return out, nil
}

// mcpListTools opens one session and lists the provider's tools.
func mcpListTools(ctx context.Context, url, token string) (*mcp.ListToolsResult, error) {
	var res *mcp.ListToolsResult
	err := mcpWithSession(ctx, url, token, func(cs *mcp.ClientSession) error {
		var err error
		res, err = cs.ListTools(ctx, &mcp.ListToolsParams{})
		return err
	})
	return res, err
}

// mcpWithSession opens one streamable-HTTP session against a provider and runs
// fn against it. The bearer rides a header the SDK does not carry on its own:
// its transport only sets Authorization from its OAuth handler.
func mcpWithSession(ctx context.Context, url, token string, fn func(*mcp.ClientSession) error) error {
	transport := &mcp.StreamableClientTransport{
		Endpoint: url,
		// The chat needs request-response only: a server-initiated stream
		// would hold a connection open for the life of the session for
		// nothing.
		DisableStandaloneSSE: true,
		// A provider that refuses the connection should cost the turn once,
		// not five reconnect attempts. The context timeout is the ceiling.
		MaxRetries: -1,
		HTTPClient: &http.Client{
			Transport: bearerRoundTripper{token: token, base: http.DefaultTransport},
		},
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "bloud-chat", Version: "1"}, nil)
	cs, err := client.Connect(ctx, transport, nil)
	if err != nil {
		return err
	}
	defer func() { _ = cs.Close() }()
	return fn(cs)
}

// bearerRoundTripper adds the provider's bearer to every request.
type bearerRoundTripper struct {
	token string
	base  http.RoundTripper
}

func (t bearerRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+t.token)
	return t.base.RoundTrip(r)
}

// mcpToolOutput renders one call result as the value the model receives: the
// content blocks joined, or the structured output when a server sends only
// that. A result the provider marked as an error comes back as an error.
func mcpToolOutput(res *mcp.CallToolResult) (any, error) {
	text := mcpResultText(res)
	if res.IsError {
		if text == "" {
			return nil, fmt.Errorf("the tool reported an error")
		}
		return nil, fmt.Errorf("%s", text)
	}
	if text != "" {
		return text, nil
	}
	if res.StructuredContent != nil {
		return res.StructuredContent, nil
	}
	return "the tool returned no content", nil
}

// mcpResultText joins the text content blocks of a call result.
func mcpResultText(res *mcp.CallToolResult) string {
	var parts []string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			parts = append(parts, tc.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// mcpInputSchema converts a provider's schema into the map the agent's request
// carries. A client-side schema arrives as a map after the SDK's decode; a
// raw JSON schema is unmarshaled; anything else gets an empty object, so a
// malformed schema costs that tool's arguments and not the turn.
func mcpInputSchema(tool *mcp.Tool) map[string]any {
	switch schema := tool.InputSchema.(type) {
	case map[string]any:
		return schema
	case json.RawMessage:
		var out map[string]any
		if json.Unmarshal(schema, &out) == nil {
			return out
		}
	}
	return map[string]any{"type": "object", "properties": map[string]any{}}
}

// mcpToolName namespaces one provider tool for the model's function calling:
// `<app>__<tool>`, sanitized to the character set OpenAI-compatible endpoints
// accept. The 64-character cap is the endpoints' own; truncation can only
// collide between two providers whose names share a 64-character prefix.
func mcpToolName(app, tool string) string {
	name := sanitizeToolName(app) + "__" + sanitizeToolName(tool)
	if len(name) > 64 {
		name = name[:64]
	}
	return name
}

// sanitizeToolName replaces every character outside the function-name charset
// with an underscore.
func sanitizeToolName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}
