// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"errors"
	"fmt"
	"strings"

	mcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// registerMCPExecTools registers the one-shot app exec tool, next to the
// handler it serves.
func registerMCPExecTools(server *mcp.Server, mod *mcpModule) {
	addMCPTool(server, mod, &mcp.Tool{
		Name: "bloud_app_exec",
		Description: "Run one command inside the container of an installed Bloud app " +
			"and report exit code, stdout, and stderr. The command runs without a " +
			"shell: command is the argv. Requires MCP writes enabled. " +
			"Input: {\"app\": \"<id>\", \"command\": [\"<argv>\"]}.",
	}, func(in appExecInput) string {
		// The audit event includes the command because it is the tool's payload.
		return in.App + " " + strings.Join(in.Command, " ")
	}, mod.bloudAppExec)
}

// appExecInput is the bloud_app_exec argument: the app and the argv.
type appExecInput struct {
	App     string   `json:"app"`
	Command []string `json:"command"`
}

// appExecDoc is the bloud_app_exec result: the captured output and the exit
// code the command ended with. A non-zero exit code is a completed command
// result, carried here; it is never a transport error.
type appExecDoc struct {
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	ExitCode int    `json:"exitCode"`
}

// bloudAppExec runs one argv command inside one installed app's container.
// The write gate and the tool annotations gate the call. The container is
// resolved the way the terminal handler resolves it: the app's declared
// container names, and for a multi-container app the last declared container.
// An arbitrary container name is never accepted. Every refusal happens before
// the container call.
func (m *mcpModule) bloudAppExec(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in appExecInput,
) (*mcp.CallToolResult, appExecDoc, error) {
	if m.containers == nil {
		return nil, appExecDoc{}, errors.New("container runtime unavailable: no podman socket")
	}
	if err := m.requireWrite(ctx); err != nil {
		return nil, appExecDoc{}, err
	}
	if strings.TrimSpace(in.App) == "" {
		return nil, appExecDoc{}, errors.New("app is required")
	}
	if len(in.Command) == 0 {
		return nil, appExecDoc{}, errors.New("command is required: pass at least one argv element")
	}

	// The app must be installed, and its catalog metadata names the
	// containers it declares.
	row, err := m.apps.GetByCatalogID(in.App)
	if err != nil || row == nil {
		return nil, appExecDoc{}, fmt.Errorf("app %q is not installed", in.App)
	}
	catApp, err := m.catalog.Get(in.App)
	if err != nil || catApp == nil {
		return nil, appExecDoc{}, fmt.Errorf("app %q is not in the catalog", in.App)
	}
	containerName := primaryContainer(catApp)
	if containerName == "" {
		return nil, appExecDoc{}, fmt.Errorf("app %q has no container", in.App)
	}

	state, err := m.containers.Inspect(ctx, containerName)
	if err != nil {
		return nil, appExecDoc{}, fmt.Errorf("cannot inspect container %q: %w", containerName, err)
	}
	if !state.Exists {
		return nil, appExecDoc{}, fmt.Errorf("container %q does not exist", containerName)
	}
	if !state.Running {
		return nil, appExecDoc{}, fmt.Errorf("container %q is not running", containerName)
	}

	res, err := m.containers.Exec(ctx, containerName, in.Command)
	if err != nil {
		return nil, appExecDoc{}, err
	}
	return nil, appExecDoc{Stdout: res.Stdout, Stderr: res.Stderr, ExitCode: res.ExitCode}, nil
}
