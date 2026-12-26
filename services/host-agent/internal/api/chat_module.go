// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/go-chi/chi/v5"

	"github.com/bloud-os/bloud/services/host-agent/internal/agent"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/container"
	"github.com/bloud-os/bloud/services/host-agent/internal/containersvc"
	"github.com/bloud-os/bloud/services/host-agent/internal/endpoints"
	"github.com/bloud-os/bloud/services/host-agent/internal/inference"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// chatModule is the built-in assistant: a chat surface over the instance's
// inference endpoint, with server-side sessions so conversations persist, can be
// listed, switched, and deleted. It is read-only in this version: the tools it
// offers read instance state and nothing writes.
type chatModule struct {
	ai      *endpoints.Reader
	apps    store.AppStoreInterface
	catalog catalog.CacheInterface
	chat    store.ChatStoreInterface
	// secrets reads the published credentials the MCP providers' tools
	// authenticate with.
	secrets configurator.AppSecretsProvider
	// containers reads container state and logs. Nil when the podman socket is
	// absent, in which case the log tool reports that logs are unavailable
	// rather than failing.
	containers containersvc.Service
	logger     *slog.Logger
	// settingsStore reads the MCP write capability. Nil fails closed.
	settingsStore store.SettingsStoreInterface
	// proxy holds the Hermes chat proxy state. It is built on first use so
	// tests that construct chatModule directly keep working.
	proxyOnce  sync.Once
	proxyState *chatProxy
}

// NewChatModule wires a chatModule over the endpoint pool, the read stores the
// tools use, the session store, the secret store, and the container service.
func NewChatModule(
	ai *endpoints.Reader,
	apps store.AppStoreInterface,
	cat catalog.CacheInterface,
	chat store.ChatStoreInterface,
	secrets configurator.AppSecretsProvider,
	containers containersvc.Service,
	logger *slog.Logger,
	settings ...store.SettingsStoreInterface,
) *chatModule {
	settingsStore := firstSettings(settings)
	return &chatModule{ai: ai, apps: apps, catalog: cat, chat: chat, secrets: secrets,
		containers: containers, logger: logger, settingsStore: settingsStore}
}

// NewChatRouter registers the chat and session routes. The chat route streams;
// the session routes are plain JSON, except regenerate, which streams the same
// events as the chat route.
func NewChatRouter(mod *chatModule, r chi.Router) {
	r.Post("/chat", mod.ChatHandler())
	r.Get("/chat/state", mod.ChatStateHandler())
	r.Post("/chat/turns", mod.ChatTurnHandler())
	r.Get("/chat/runs/{run_id}", mod.ChatRunStatusHandler())
	r.Get("/chat/runs/{run_id}/events", mod.ChatRunEventsHandler())
	r.Post("/chat/runs/{run_id}/approval", mod.ChatRunApprovalHandler())
	r.Post("/chat/runs/{run_id}/stop", mod.ChatRunStopHandler())
	r.Get("/chat/sessions", mod.ProxyListSessionsHandler())
	r.Post("/chat/sessions", mod.ProxyCreateSessionHandler())
	r.Get("/chat/sessions/{id}", mod.ProxyGetSessionHandler())
	r.Patch("/chat/sessions/{id}", mod.ProxyRenameSessionHandler())
	r.Delete("/chat/sessions/{id}", mod.ProxyDeleteSessionHandler())
	r.Post("/chat/sessions/{id}/regenerate", mod.RegenerateHandler())
}

// chatRequest is the body the dashboard posts: the session to continue and the
// new user message. The server holds the history, so the client sends only the
// latest turn.
type chatRequest struct {
	SessionID string `json:"session_id"`
	Message   string `json:"message"`
}

// sessionResponse is one session plus its messages.
type sessionResponse struct {
	Session  store.ChatSession    `json:"session"`
	Messages []*store.ChatMessage `json:"messages"`
}

// writeSSEEvent writes one server-sent-event and flushes it, so the client sees
// each delta the moment it is produced rather than at the end of the turn.
func writeSSEEvent(w http.ResponseWriter, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}

// chatSystemPrompt tells the agent what it is and what it may not do.
const chatSystemPrompt = "You are the Bloud assistant, built into the Bloud dashboard. " +
	"You answer questions about this Bloud instance and the apps on it. " +
	"Use the tools to read the current state; never guess at what is installed. " +
	"You can read an app's recent container logs with read_app_logs; use it to answer questions about errors. " +
	"Installed apps may also provide their own tools. A tool whose name carries an app prefix " +
	"belongs to that app: use those tools to answer questions about the app's own data, and tell " +
	"the user when a tool changed something. " +
	"You cannot change Bloud itself: you cannot install, uninstall, or change settings. " +
	"If asked to change Bloud, say that this version is read-only for the instance and point the operator to the dashboard. " +
	"Be concise."

// ChatHandler answers one chat turn as a server-sent-events stream. It emits a
// session event with the session id, a tool event for each tool the agent calls,
// delta events as the final answer is generated, and a done (or error) event at
// the end. The user message and the final reply are persisted to the session.
func (m *chatModule) ChatHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			respondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		message := strings.TrimSpace(req.Message)
		if message == "" {
			respondError(w, http.StatusBadRequest, "the message is empty")
			return
		}

		sess, err := m.resolveSession(req.SessionID, message)
		if err != nil {
			m.logger.Error("chat: resolve session failed", "error", err)
			respondError(w, http.StatusInternalServerError, "could not open the chat session")
			return
		}
		if err := m.saveUserTurn(sess, message); err != nil {
			respondError(w, http.StatusInternalServerError, "could not save the message")
			return
		}

		history, err := m.chat.GetMessages(sess.ID)
		if err != nil {
			respondError(w, http.StatusInternalServerError, "could not read the conversation")
			return
		}

		if !setSSEHeaders(w) {
			respondError(w, http.StatusInternalServerError, "streaming unsupported")
			return
		}
		writeSSEEvent(w, chatSessionEvent{ID: sess.ID, Type: "session"})
		m.streamTurn(w, r, sess, history)
	}
}

// RegenerateHandler re-answers the last turn of a session. It deletes the
// trailing assistant message, then streams the same events the chat route sends
// for a fresh answer to the user message that preceded it. The session id is
// unchanged, so a client that just re-reads the stream sees the same shape as
// a new turn.
func (m *chatModule) RegenerateHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		sess, err := m.chat.GetSession(id)
		if err != nil {
			respondError(w, http.StatusInternalServerError, "could not read session")
			return
		}
		if sess == nil {
			respondError(w, http.StatusNotFound, "no such session")
			return
		}

		messages, err := m.chat.GetMessages(id)
		if err != nil {
			respondError(w, http.StatusInternalServerError, "could not read messages")
			return
		}
		last := lastAssistantMessage(messages)
		if last == nil {
			respondError(w, http.StatusConflict, "this session has no assistant answer to regenerate")
			return
		}
		if err := m.chat.DeleteMessage(last.ID); err != nil {
			respondError(w, http.StatusInternalServerError, "could not remove the previous answer")
			return
		}

		// The history without the deleted answer. The turn it answered is the
		// last message that is left, and the agent path answers it again.
		history := make([]*store.ChatMessage, 0, len(messages))
		for _, msg := range messages {
			if msg.ID != last.ID {
				history = append(history, msg)
			}
		}

		if !setSSEHeaders(w) {
			respondError(w, http.StatusInternalServerError, "streaming unsupported")
			return
		}
		writeSSEEvent(w, chatSessionEvent{ID: sess.ID, Type: "session"})
		m.streamTurn(w, r, sess, history)
	}
}

// lastAssistantMessage returns the newest assistant message of a session, or
// nil when the session holds none. Messages arrive in insertion order.
func lastAssistantMessage(messages []*store.ChatMessage) *store.ChatMessage {
	var last *store.ChatMessage
	for _, msg := range messages {
		if msg.Role == "assistant" {
			last = msg
		}
	}
	return last
}

// streamTurn runs one agent turn over the stored history and streams it: a tool
// event per call, delta events as the answer generates, then done, or one error
// event when the turn cannot finish. The reply is persisted to the session when
// the model answers. The caller has set the SSE headers and written the session
// event; both the chat route and the regenerate route reach this.
func (m *chatModule) streamTurn(w http.ResponseWriter, r *http.Request, sess *store.ChatSession, history []*store.ChatMessage) {
	ep, sel, ok := m.ai.ResolveInference()
	if !ok {
		writeSSEEvent(w, chatErrorEvent{Message: "no AI provider is configured for inference; add an endpoint and point the inference capability at it under Settings, then AI", Type: "error"})
		return
	}

	tools, mcpMeta := m.toolSet(r.Context())
	client := agent.NewClient(chatBaseURL(ep.BaseURL), m.ai.APIKey(ep.ID), chatModel(ep, sel), tools)
	reply, err := client.RunStream(r.Context(), chatSystemPrompt, toAgentMessages(history),
		func(text string) { writeSSEEvent(w, chatDeltaEvent{Text: text, Type: "delta"}) },
		func(name string) { writeSSEEvent(w, toolEvent(name, mcpMeta)) },
	)
	if err != nil {
		m.logger.Warn("chat: agent run failed", "error", err)
		writeSSEEvent(w, chatErrorEvent{Message: "the model endpoint failed: " + err.Error(), Type: "error"})
		return
	}
	if _, err := m.chat.AddMessage(sess.ID, "assistant", reply); err != nil {
		m.logger.Warn("chat: could not save the reply", "error", err)
	}
	_ = m.chat.Touch(sess.ID)
	writeSSEEvent(w, chatDoneEvent{Type: "done"})
}

// saveUserTurn saves the user message to the session and titles a session
// that has no title yet.
func (m *chatModule) saveUserTurn(sess *store.ChatSession, message string) error {
	if _, err := m.chat.AddMessage(sess.ID, "user", message); err != nil {
		return err
	}
	if sess.Title == "" {
		_ = m.chat.SetTitle(sess.ID, titleFromMessage(message))
	}
	return nil
}

// setSSEHeaders writes the server-sent-events response headers. It reports
// false when the ResponseWriter cannot flush, so the caller answers before any
// event is written.
func setSSEHeaders(w http.ResponseWriter) bool {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	_, ok := w.(http.Flusher)
	return ok
}

// resolveSession returns the named session, or creates a new one when no id was
// given or the id is unknown.
func (m *chatModule) resolveSession(id, firstMessage string) (*store.ChatSession, error) {
	if id != "" {
		sess, err := m.chat.GetSession(id)
		if err != nil {
			return nil, err
		}
		if sess != nil {
			return sess, nil
		}
	}
	return m.chat.CreateSession(newChatID(), titleFromMessage(firstMessage))
}

// ListSessionsHandler returns the sessions, newest first.
func (m *chatModule) ListSessionsHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sessions, err := m.chat.ListSessions()
		if err != nil {
			respondError(w, http.StatusInternalServerError, "could not list sessions")
			return
		}
		// An empty session list answers with an empty array, never null.
		// The dashboard reads the body as an array. A null body made the
		// chat page's render throw on a fresh install. GetSessionHandler
		// coerces nil messages the same way.
		if sessions == nil {
			sessions = []*store.ChatSession{}
		}
		respondJSON(w, http.StatusOK, sessions)
	}
}

// CreateSessionHandler opens an empty session.
func (m *chatModule) CreateSessionHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sess, err := m.chat.CreateSession(newChatID(), "")
		if err != nil {
			respondError(w, http.StatusInternalServerError, "could not create session")
			return
		}
		respondJSON(w, http.StatusOK, sessionResponse{Session: *sess, Messages: []*store.ChatMessage{}})
	}
}

// GetSessionHandler returns one session and its messages.
func (m *chatModule) GetSessionHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		sess, err := m.chat.GetSession(id)
		if err != nil {
			respondError(w, http.StatusInternalServerError, "could not read session")
			return
		}
		if sess == nil {
			respondError(w, http.StatusNotFound, "no such session")
			return
		}
		messages, err := m.chat.GetMessages(id)
		if err != nil {
			respondError(w, http.StatusInternalServerError, "could not read messages")
			return
		}
		if messages == nil {
			messages = []*store.ChatMessage{}
		}
		respondJSON(w, http.StatusOK, sessionResponse{Session: *sess, Messages: messages})
	}
}

// DeleteSessionHandler removes a session and, by cascade, its messages.
func (m *chatModule) DeleteSessionHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		if err := m.chat.DeleteSession(id); err != nil {
			respondError(w, http.StatusInternalServerError, "could not delete session")
			return
		}
		respondJSON(w, http.StatusOK, StatusResponse{Status: "deleted"})
	}
}

// toAgentMessages maps stored turns onto the agent's message shape.
func toAgentMessages(msgs []*store.ChatMessage) []agent.Message {
	out := make([]agent.Message, 0, len(msgs))
	for _, msg := range msgs {
		if msg.Role != "user" && msg.Role != "assistant" {
			continue
		}
		out = append(out, agent.Message{Role: msg.Role, Content: msg.Content})
	}
	return out
}

// titleFromMessage derives a short session title from the first message.
func titleFromMessage(msg string) string {
	msg = strings.Join(strings.Fields(msg), " ")
	runes := []rune(msg)
	if len(runes) > 48 {
		return string(runes[:48]) + "…"
	}
	return msg
}

// newChatID mints a session id.
func newChatID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("chat-%d", time.Now().UnixNano())
	}
	return "chat-" + hex.EncodeToString(b)
}

// chatBaseURL normalizes an endpoint's base URL so the agent appends
// /chat/completions to a canonical form.
func chatBaseURL(raw string) string {
	if ep, err := inference.ParseEndpoint(raw); err == nil {
		return ep.String()
	}
	return raw
}

// chatModel picks the model to ask: the capability's selection, else the first
// model the endpoint discovered.
func chatModel(ep endpoints.Endpoint, sel endpoints.Selection) string {
	if sel.Model != "" {
		return sel.Model
	}
	if len(ep.Models) > 0 {
		return ep.Models[0]
	}
	return ""
}

// toolSet is the tool set for one turn: the built-in read-only tools, plus
// the tools of every installed MCP provider. A provider that cannot be reached
// contributes nothing and logs why; the built-ins are always there.
func (m *chatModule) toolSet(ctx context.Context) ([]agent.Tool, map[string]mcpToolMeta) {
	tools := m.tools()
	providerTools, meta := m.mcpTools(ctx)
	return append(tools, providerTools...), meta
}

// toolEvent is one SSE tool event. A built-in tool carries its name alone; an
// MCP-sourced tool also carries the app it belongs to, so the transcript can
// render the app's identity instead of a raw function name.
func toolEvent(name string, mcpMeta map[string]mcpToolMeta) chatToolEvent {
	evt := chatToolEvent{Name: name, Type: "tool"}
	if meta, ok := mcpMeta[name]; ok {
		evt.App = &meta.App
		evt.Display = &meta.Display
		evt.Tool = &meta.Tool
	}
	return evt
}

// tools is the built-in read-only tool set.
func (m *chatModule) tools() []agent.Tool {
	return []agent.Tool{
		{
			Name:        "list_installed_apps",
			Description: "List the apps installed on this Bloud instance, with each app's lifecycle status and last error.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
			Fn:          m.listInstalledAppsTool,
		},
		{
			Name:        "list_catalog",
			Description: "List the apps available in the Bloud catalog that are not installed yet, with a short description of each.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
			Fn:          m.listCatalogTool,
		},
		{
			Name:        "read_app_logs",
			Description: "Read recent log lines from an installed app's container. Pass an app name to see its last log lines; omit the name to scan every installed app and report which ones have recent error-level lines.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"app":  map[string]any{"type": "string", "description": "the app's catalog name; omit to scan all installed apps"},
					"tail": map[string]any{"type": "integer", "description": "how many recent lines to read; default 100"},
				},
			},
			Fn: m.readAppLogsTool,
		},
	}
}

// listInstalledAppsTool is the list_installed_apps tool: the installed apps
// with each one's lifecycle status and last error.
func (m *chatModule) listInstalledAppsTool(_ context.Context, _ json.RawMessage) (any, error) {
	apps, err := m.apps.GetAll()
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(apps))
	for _, a := range apps {
		out = append(out, map[string]any{
			"name":         a.CatalogID,
			"display_name": a.DisplayName,
			"status":       string(a.Status),
			"last_error":   a.LastError,
			"is_system":    a.IsSystem,
		})
	}
	return out, nil
}

// listCatalogTool is the list_catalog tool: the catalog apps that are not
// installed yet.
func (m *chatModule) listCatalogTool(_ context.Context, _ json.RawMessage) (any, error) {
	installed, err := m.apps.GetInstalledCatalogIDs()
	if err != nil {
		return nil, err
	}
	isInstalled := make(map[string]bool, len(installed))
	for _, id := range installed {
		isInstalled[id] = true
	}
	apps, err := m.catalog.GetUserApps()
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(apps))
	for _, a := range apps {
		if isInstalled[a.CatalogID] {
			continue
		}
		out = append(out, map[string]any{
			"name":         a.CatalogID,
			"display_name": a.DisplayName,
			"description":  a.Description,
			"category":     a.Category,
		})
	}
	return out, nil
}

// readAppLogsTool is the read_app_logs tool. With an app name it reads that
// app's recent log lines; without one it scans every installed app and reports
// which ones have recent error-level lines.
func (m *chatModule) readAppLogsTool(ctx context.Context, args json.RawMessage) (any, error) {
	if m.containers == nil {
		return nil, fmt.Errorf("container logs are unavailable: no podman socket")
	}
	var a struct {
		App  string `json:"app"`
		Tail int    `json:"tail"`
	}
	_ = json.Unmarshal(args, &a)
	if a.Tail <= 0 {
		a.Tail = 100
	}
	containers, err := m.containers.ListContainers(ctx)
	if err != nil {
		return nil, err
	}
	if a.App != "" {
		name := bestContainer(containers, a.App)
		if name == "" {
			return nil, fmt.Errorf("no container found for %q", a.App)
		}
		text, err := readContainerLogText(ctx, m.containers, name, a.Tail)
		if err != nil {
			return nil, err
		}
		return map[string]any{"app": a.App, "logs": text}, nil
	}
	return m.scanAllAppLogs(ctx, containers)
}

// scanAllAppLogs reads a recent slice of every installed app's container and
// reports the apps whose recent lines contain an error marker.
func (m *chatModule) scanAllAppLogs(ctx context.Context, containers []container.ContainerInfo) (any, error) {
	apps, err := m.apps.GetAll()
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(apps))
	for _, app := range apps {
		name := bestContainer(containers, app.CatalogID)
		if name == "" {
			out = append(out, map[string]any{"app": app.CatalogID, "error": "no container"})
			continue
		}
		text, err := readContainerLogText(ctx, m.containers, name, 200)
		if err != nil {
			out = append(out, map[string]any{"app": app.CatalogID, "error": err.Error()})
			continue
		}
		lines := errorLines(text)
		entry := map[string]any{"app": app.CatalogID, "error_lines": len(lines)}
		if len(lines) > 0 {
			sample := lines
			if len(sample) > 3 {
				sample = sample[:3]
			}
			entry["sample"] = sample
		}
		out = append(out, entry)
	}
	return out, nil
}

// bestContainer returns the container name to read logs for, best match first:
// the bare apps-<id>, then apps-<id>-server, then any apps-<id>-*.
func bestContainer(containers []container.ContainerInfo, catalogID string) string {
	var server, first string
	for _, c := range containers {
		n := c.Name
		switch {
		case n == "apps-"+catalogID:
			return n
		case n == "apps-"+catalogID+"-server":
			server = n
		case strings.HasPrefix(n, "apps-"+catalogID+"-") && first == "":
			first = n
		}
	}
	if server != "" {
		return server
	}
	return first
}

// logErrorNeedles are the case-insensitive markers a log line must contain to
// count as an error for the scan.
var logErrorNeedles = []string{"error", "fatal", "panic", "fail", "exception", "crit"}

// errorLines returns the lines of a log whose text contains an error marker.
func errorLines(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		lower := strings.ToLower(line)
		for _, needle := range logErrorNeedles {
			if strings.Contains(lower, needle) {
				out = append(out, strings.TrimSpace(line))
				break
			}
		}
	}
	return out
}
