// SPDX-License-Identifier: AGPL-3.0-only

// Package immichmcp configures the standalone Immich MCP server
// (immich-photo-manager) as a Bloud app: two containers, two nodes.
//
//   - apps-immich-mcp, the MCP server. Its PreStart writes the env file its
//     container is created from; it publishes no port.
//   - apps-immich-mcp-gate, an nginx front that enforces the bearer the `mcp`
//     contract promises, because the image has no bearer concept. Its PreStart
//     writes the nginx config; its PostStart proves the composed endpoint.
//
// See INTEGRATION.md for the credential, the gate, and what the app does not
// get; see apps/immich/INTEGRATION.md for the key's mint and revocation.
package immichmcp

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/pkg/managedfile"
)

const (
	appName = "immich-mcp"

	// nodeName is the MCP server container; gateNodeName is the bearer front.
	// Both are graph nodes, and each has its own configurator: the graph sees
	// containers, not apps.
	nodeName     = "apps-immich-mcp"
	gateNodeName = "apps-immich-mcp-gate"

	// defaultPort is the port the image listens on and the gate publishes. The
	// server container itself publishes nothing.
	defaultPort = 8626

	// configDir is the subdirectory of the app data tree holding everything
	// this app generates. Both containers read out of it, and neither mounts
	// the env file: the runtime reads that on the host and passes the values in
	// at create time.
	configDir   = "config"
	envFileName = "env"

	// dataDirName is the directory mounted at the image's /data, where the
	// tools that write files drop them.
	dataDirName = "data"

	// dataDirPerm is the mode the mounted directory carries. The image runs as
	// its own `server` uid, which Bloud cannot set on a bind mount, so the
	// directory has to be writable by whatever uid arrives.
	dataDirPerm = 0o777

	// The environment variable names the image reads. Kept as constants so the
	// renderer and the tests name the same keys upstream expects.
	envURLKey    = "IMMICH_BASE_URL"
	envAPIKeyKey = "IMMICH_API_KEY"

	// httpTokenKey is the secret name the `mcp` contract carries: the bearer a
	// consumer presents and the gate compares.
	httpTokenKey = "httpToken"

	// mcpPath is the endpoint the app publishes under its `mcp` offer, and the
	// path the image serves the streamable-HTTP transport on. The gate maps the
	// published path onto it unchanged: the bearer is the credential, and the
	// path carries no secrecy.
	mcpPath = "/mcp"
)

// Configurator drives the MCP server container: write the env file it is
// created from, and nothing else. Readiness is the gate's to prove, because
// the server publishes no port this process can dial.
type Configurator struct {
	configurator.Base
	secrets configurator.AppSecretsProvider
	logger  *slog.Logger
}

// NewConfigurator builds the server node's configurator.
func NewConfigurator(port int, deps configurator.Deps) *Configurator {
	return &Configurator{
		Base:    configurator.NewBase(port, defaultPort, nodeName),
		secrets: deps.Secrets,
		logger:  configurator.AppLogger(deps.Logger, appName).With("node", nodeName),
	}
}

// PreStart writes the env file the container spec declares as its envFile,
// and makes the directory the image mounts at /data writable.
//
// The file carries the two values `environment:` cannot render: the Immich
// address from the `appApi` binding and the API key from that binding's
// secret. A binding that has not resolved yet is written as absent rather
// than empty, so "not ready" stays distinguishable from "configured with
// nothing"; the image serves without credentials and every tool answers
// "No Immich credentials configured" until the next pass fixes it.
//
// It also mints the bearer the gate enforces, on first use.
func (c *Configurator) PreStart(_ context.Context, state *configurator.AppState) (configurator.PreStartResult, error) {
	if err := c.ensureBearer(); err != nil {
		return configurator.NoRestart(), err
	}

	dataDir := filepath.Join(state.DataPath, dataDirName)
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return configurator.NoRestart(), fmt.Errorf("creating the %s data directory: %w", appName, err)
	}
	// EnsureWritable rather than os.Chmod: the container recreates this
	// directory as its own uid, and a chmod there is refused forever. The call
	// is idempotent, so it runs on every pass rather than only on the first.
	if err := managedfile.EnsureWritable(dataDir, dataDirPerm); err != nil {
		return configurator.NoRestart(), fmt.Errorf("opening the %s data directory to the container's uid: %w", appName, err)
	}

	baseURL, hasURL := immichURL(state)
	apiKey, hasKey := immichKey(state)
	content, err := renderEnvFile(baseURL, hasURL, apiKey, hasKey)
	if err != nil {
		return configurator.NoRestart(), err
	}

	envPath := filepath.Join(state.DataPath, configDir, envFileName)
	if err := os.MkdirAll(filepath.Dir(envPath), 0o755); err != nil {
		return configurator.NoRestart(), fmt.Errorf("creating the %s config directory: %w", appName, err)
	}
	result, err := configurator.WriteConfig(envPath, []byte(content), managedfile.ModeHostOnly, "immich-mcp config rewritten")
	if err != nil {
		return configurator.NoRestart(), fmt.Errorf("writing %s config: %w", appName, err)
	}
	if result.RestartNeeded {
		c.logger.Info("wrote immich-mcp config", "path", envPath,
			"immich", hasURL, "api_key", hasKey)
	}
	return result, nil
}

// PostStart does nothing on this node. The server publishes no port, so there
// is nothing this process can reach: the only address into this app is the
// gate's, and the gate is a dependent node that has not started yet when this
// phase runs. apps-immich-mcp-gate's PostStart proves the endpoint once both
// exist.
func (c *Configurator) PostStart(_ context.Context, _ *configurator.AppState) error {
	return nil
}

// ensureBearer mints the bearer the gate enforces, on first use. Either node's
// PreStart may need it, so this is idempotent by construction: read, and mint
// only what is missing. Without a secrets provider nothing can be stored, and
// the gate renders its locked shape rather than inventing a value that would
// change on every pass.
func (c *Configurator) ensureBearer() error {
	if c.secrets == nil {
		return nil
	}
	_, minted, err := configurator.EnsureSecret(c.secrets, appName, httpTokenKey, 32, "MCP bearer")
	if err != nil {
		return err
	}
	if minted {
		c.logger.Info("generated the immich-mcp MCP bearer")
	}
	return nil
}

// --- bindings ---

// immichURL returns the address the MCP server dials for its target: the
// container address of the Immich server node. The server-side call is the
// whole reason this is the container address and not the browser-facing one.
func immichURL(state *configurator.AppState) (string, bool) {
	if state == nil {
		return "", false
	}
	for _, b := range state.Integrations.AppAPIs {
		if !b.Installed || b.BaseURL == "" {
			continue
		}
		return b.BaseURL, true
	}
	return "", false
}

// immichKey returns the API key Immich published under its `appApi` offer. An
// empty password is the provider's "not published yet", never a usable
// credential.
func immichKey(state *configurator.AppState) (string, bool) {
	if state == nil {
		return "", false
	}
	for _, b := range state.Integrations.AppAPIs {
		if !b.Installed || !b.Password.Published() {
			continue
		}
		return b.Password.String(), true
	}
	return "", false
}

// --- config rendering ---

// renderEnvFile renders the env file the container is created from: one
// KEY=value line per setting, single-quoted. Only values that resolved are
// written, so an unresolved binding is an absent variable rather than an empty
// one, which the server reads differently: an absent IMMICH_API_KEY is a
// configuration the server reports through every tool call, an empty one is a
// credential it will try.
//
// A value that cannot be quoted is an error rather than an escape. Every value
// here is resolved from catalog metadata (a container URL) or a published
// secret (an Immich API key, a random hex-ish string), so none should ever
// contain a quote or a line break; a file whose quoting no longer means what
// it says is worse than no file.
func renderEnvFile(baseURL string, hasURL bool, apiKey string, hasKey bool) (string, error) {
	var b strings.Builder
	b.WriteString("# Generated by Bloud; rewritten on every reconciliation.\n")

	settings := make([][2]string, 0, 2)
	if hasURL {
		settings = append(settings, [2]string{envURLKey, baseURL})
	}
	if hasKey {
		settings = append(settings, [2]string{envAPIKeyKey, apiKey})
	}
	for _, s := range settings {
		if !safeSingleQuoted(s[1]) {
			return "", fmt.Errorf("refusing to write %s: its value cannot be quoted on one line", s[0])
		}
		fmt.Fprintf(&b, "%s='%s'\n", s[0], s[1])
	}
	return b.String(), nil
}

// safeSingleQuoted reports whether a value can sit inside single quotes on one
// line: no single quote, no line break, no carriage return.
func safeSingleQuoted(v string) bool {
	return !strings.ContainsAny(v, "'\n\r")
}
