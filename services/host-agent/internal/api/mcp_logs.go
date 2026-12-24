// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/bloud-os/bloud/services/host-agent/internal/containersvc"
	"github.com/go-chi/chi/v5"
	mcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// The tail bounds of app log reads: the default when the caller names none,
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

// appLogLine is one entry in the per-app logs endpoint response.
type appLogLine struct {
	TS   string `json:"ts"`
	App  string `json:"app"`
	Line string `json:"line"`
}

// clampLogTail applies the shared default and ceiling to a tail count.
func clampLogTail(tail int) int {
	if tail < 1 {
		return mcpLogsDefaultTail
	}
	if tail > mcpLogsMaxTail {
		return mcpLogsMaxTail
	}
	return tail
}

// readContainerLogText is the one path that reads container log text through
// the container service. The chat tool, the MCP tool, and the HTTP endpoint
// all use it, and no caller holds a podman client.
func readContainerLogText(
	ctx context.Context,
	containers containersvc.Service,
	container string,
	tail int,
) (string, error) {
	if containers == nil {
		return "", fmt.Errorf("container logs are unavailable: no podman socket")
	}
	return containers.Logs(ctx, container, tail)
}

// parseAppLogsTail reads the optional tail query parameter. Empty means the
// default; a non-numeric value is an error.
func parseAppLogsTail(raw string) (int, error) {
	if raw == "" {
		return clampLogTail(0), nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, err
	}
	return clampLogTail(n), nil
}

// splitLogLines turns container log text into lines without stripping any
// content. Empty log text returns no lines, and only one trailing newline is
// removed.
func splitLogLines(logs string) []string {
	if logs == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(logs, "\n"), "\n")
}

// logLineTimestamp returns the line's leading RFC3339 timestamp when present,
// otherwise the fallback read time.
func logLineTimestamp(line, fallback string) string {
	token, _, _ := strings.Cut(line, " ")
	if token != "" {
		if _, err := time.Parse(time.RFC3339Nano, token); err == nil {
			return token
		}
	}
	return fallback
}

// buildAppLogLines converts raw log text into response entries in source
// order, so the newest line is last.
func buildAppLogLines(app, logs string, readAt time.Time) []appLogLine {
	raw := splitLogLines(logs)
	out := make([]appLogLine, 0, len(raw))
	fallback := readAt.UTC().Format(time.RFC3339Nano)
	for _, line := range raw {
		out = append(out, appLogLine{
			TS:   logLineTimestamp(line, fallback),
			App:  app,
			Line: line,
		})
	}
	return out
}

// AppLogsHandler answers GET /api/apps/{name}/logs?tail=N.
//
// The response is a JSON array of {ts, app, line} objects in source order,
// with the newest line at the bottom. ts is the line's leading RFC3339
// timestamp when present, otherwise the UTC read time. line is the raw log
// line, unchanged. tail defaults to 100 and is capped at 2000. The route is
// registered on the admin router, so a public caller gets 401 and a member
// gets 403. Unknown apps are 404, apps without a container are 400, and a
// stopped or absent container is 409.
func (m *mcpModule) AppLogsHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if m.containers == nil {
			respondError(w, http.StatusServiceUnavailable, "container runtime unavailable")
			return
		}
		tail, err := parseAppLogsTail(r.URL.Query().Get("tail"))
		if err != nil {
			respondError(w, http.StatusBadRequest, "invalid tail parameter")
			return
		}
		appName := chi.URLParam(r, "name")
		installed, err := m.apps.IsInstalled(appName)
		if err != nil || !installed {
			respondError(w, http.StatusNotFound, fmt.Sprintf("app %q is not installed", appName))
			return
		}
		catApp, err := m.catalog.Get(appName)
		if err != nil || catApp == nil {
			respondError(w, http.StatusNotFound, fmt.Sprintf("app %q is not in the catalog", appName))
			return
		}
		container := primaryContainer(catApp)
		if container == "" {
			respondError(w, http.StatusBadRequest, fmt.Sprintf("app %q has no container", appName))
			return
		}
		state, err := m.containers.Inspect(r.Context(), container)
		if err != nil {
			respondError(w, http.StatusInternalServerError,
				fmt.Sprintf("cannot inspect container %q: %v", container, err))
			return
		}
		if !state.Exists {
			respondError(w, http.StatusConflict, fmt.Sprintf("container %q does not exist", container))
			return
		}
		if !state.Running {
			respondError(w, http.StatusConflict, fmt.Sprintf("container %q is not running", container))
			return
		}
		logs, err := readContainerLogText(r.Context(), m.containers, container, tail)
		if err != nil {
			respondError(w, http.StatusInternalServerError,
				fmt.Sprintf("failed to read logs of container %q: %v", container, err))
			return
		}
		respondJSON(w, http.StatusOK, buildAppLogLines(appName, logs, time.Now()))
	}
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
	tail := clampLogTail(in.Tail)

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
	container := primaryContainer(app)
	if container == "" {
		return nil, appLogsResult{}, fmt.Errorf("app %q declares no containers", in.App)
	}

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

	logs, err := readContainerLogText(ctx, m.containers, container, tail)
	if err != nil {
		return nil, appLogsResult{}, err
	}
	return nil, appLogsResult{App: in.App, Container: container, Logs: logs}, nil
}
