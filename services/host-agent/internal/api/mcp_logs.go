// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"fmt"

	mcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// The tail bounds of bloud_app_logs: the default when the caller names none,
// and the ceiling one call may ask for.
const (
	mcpLogsDefaultTail = 100
	mcpLogsMaxTail     = 2000
)

// appLogsParams is the bloud_app_logs input: the app to read, and the optional
// tail count.
type appLogsParams struct {
	// App is the catalog ID of an installed app.
	App string `json:"app"`
	// Tail is the number of log lines to return. Zero or less means the
	// default; a value above the cap is clamped to it.
	Tail int `json:"tail,omitempty"`
}

// appLogsResult is the bloud_app_logs output: the app, the container the
// logs came from, and the log text itself.
type appLogsResult struct {
	App       string `json:"app"`
	Container string `json:"container"`
	Logs      string `json:"logs"`
}

// bloudAppLogs returns the recent log lines of one installed app's container.
// The container is resolved from the app metadata the same way the orchestrator
// resolves the primary node: one container, its declared name; several, the
// last declared one. The tool never accepts an arbitrary container name, and
// it never holds a podman client: it confirms the container exists through
// the container service and reads the tail through the same service.
func (m *mcpModule) bloudAppLogs(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in appLogsParams,
) (*mcp.CallToolResult, appLogsResult, error) {
	m.recordToolCall("bloud_app_logs", in.App)

	tail := in.Tail
	if tail < 1 {
		tail = mcpLogsDefaultTail
	}
	if tail > mcpLogsMaxTail {
		tail = mcpLogsMaxTail
	}

	if m.containers == nil {
		return nil, appLogsResult{}, fmt.Errorf("container logs are unavailable: no podman socket")
	}

	installed, err := m.apps.IsInstalled(in.App)
	if err != nil {
		return nil, appLogsResult{}, err
	}
	if !installed {
		return nil, appLogsResult{}, fmt.Errorf("app %q is not installed", in.App)
	}

	app, err := m.catalog.Get(in.App)
	if err != nil || app == nil {
		return nil, appLogsResult{}, fmt.Errorf("app %q is not in the catalog", in.App)
	}
	defs := app.ContainerDefs()
	if len(defs) == 0 {
		return nil, appLogsResult{}, fmt.Errorf("app %q declares no containers", in.App)
	}
	container := defs[len(defs)-1].Name

	containers, err := m.containers.ListContainers(ctx)
	if err != nil {
		return nil, appLogsResult{}, err
	}
	exists := false
	for _, c := range containers {
		if c.Name == container {
			exists = true
			break
		}
	}
	if !exists {
		return nil, appLogsResult{}, fmt.Errorf("container %q for app %q does not exist", container, in.App)
	}

	logs, err := m.containers.Logs(ctx, container, tail)
	if err != nil {
		return nil, appLogsResult{}, err
	}
	return nil, appLogsResult{App: in.App, Container: container, Logs: logs}, nil
}
