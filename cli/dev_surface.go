// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// surfaceFunc decides whether one raw line earns a place on the quiet console,
// returning the level tag and message to show.
type surfaceFunc = func(line string) (level, msg string, ok bool)

func noSurface(string) (string, string, bool) { return "", "", false }

// surfaceHostAgentLog turns one slog JSON record into a console line.
//
// The host-agent logs JSON to stdout, which is right for a journald-managed
// production process and unreadable in a developer terminal. Only WARN and
// above are surfaced: the INFO stream is mostly the reconciler describing
// work it is doing correctly.
func surfaceHostAgentLog(line string) (string, string, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || !strings.HasPrefix(trimmed, "{") {
		return "", "", false
	}
	var rec map[string]any
	if err := json.Unmarshal([]byte(trimmed), &rec); err != nil {
		return "", "", false
	}
	level := strings.ToUpper(strings.TrimSpace(fmt.Sprint(rec["level"])))
	switch level {
	case "WARN", "WARNING", "ERROR", "FATAL":
	default:
		return "", "", false
	}
	msg, _ := rec["msg"].(string)
	if strings.TrimSpace(msg) == "" {
		msg = "<no message>"
	}
	if fields := slogFields(rec); fields != "" {
		msg += "  " + fields
	}
	return level, clip(msg, 300), true
}

// slogFields renders the record's attributes, minus the envelope keys, as a
// compact `k=v` list in a stable order.
func slogFields(rec map[string]any) string {
	keys := make([]string, 0, len(rec))
	for k := range rec {
		switch k {
		case "time", "level", "msg", "source":
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		v := strings.TrimSpace(fmt.Sprint(rec[k]))
		if v == "" || v == "<nil>" {
			continue
		}
		if strings.ContainsAny(v, " \t\"") {
			v = fmt.Sprintf("%q", v)
		}
		parts = append(parts, k+"="+v)
	}
	return strings.Join(parts, " ")
}

// surfaceDashboardLog keeps the dashboard dev server's failures and drops its
// banner. Vite has no machine-readable output, so this is a keyword filter,
// and it errs toward showing anything that mentions a problem.
//
// A full page reload is on the list on purpose. It is the failure a developer
// feels as "my dashboard state is gone", and vite prints the trigger on a
// line of its own. Without it the console shows a reload with no cause.
func surfaceDashboardLog(line string) (string, string, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return "", "", false
	}
	lower := strings.ToLower(trimmed)
	switch {
	case strings.Contains(lower, "error"),
		strings.Contains(lower, "failed"),
		strings.Contains(lower, "cannot find"),
		strings.Contains(lower, "eaddrinuse"),
		strings.Contains(lower, "internal server error"):
		return "ERROR", "dashboard: " + clip(trimmed, 300), true
	}
	if msg, ok := dashboardReloadCause(lower, trimmed); ok {
		return "WARN", "dashboard: " + msg, true
	}
	return "", "", false
}

// dashboardReloadCause turns the three vite lines that end in a browser
// reload into one short reason. Only the client environment reloads the page:
// vite logs a matching `(ssr) page reload` for the server module graph, and
// that one is noise.
func dashboardReloadCause(lower, raw string) (string, bool) {
	if i := strings.Index(lower, "(client) page reload"); i >= 0 {
		rest := strings.TrimSpace(raw[i+len("(client) page reload"):])
		if rest == "" {
			return "full page reload", true
		}
		return "full page reload: " + rest, true
	}
	switch {
	case strings.Contains(lower, "changed tsconfig file detected"):
		return "full page reload: a tsconfig file changed", true
	case strings.Contains(lower, "optimized dependencies changed"):
		return "full page reload: the dependency optimizer re-bundled", true
	case strings.Contains(lower, "restarting server"):
		return clip(raw, 300), true
	}
	return "", false
}
