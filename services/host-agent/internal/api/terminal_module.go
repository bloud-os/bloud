// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/containersvc"
	"github.com/bloud-os/bloud/services/host-agent/internal/eventbus"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/go-chi/chi/v5"
	"github.com/gorilla/websocket"
)

const (
	// terminalMaxSessions is the per-process cap on open terminal sessions.
	// A request over the cap gets 429 before the upgrade.
	terminalMaxSessions = 4
	// terminalCols and terminalRows are the initial terminal size of a
	// session.
	terminalCols = 80
	terminalRows = 24
)

// terminalIdleTimeout is the default for how long a session may stay
// silent before it closes: no client input, no resize, and no output. A
// module field overrides it, which is how tests use a short duration.
var terminalIdleTimeout = 15 * time.Minute

// terminalErrorFrame and terminalExitFrame are the two server-to-browser
// JSON frames: an error names what failed, and an exit carries the code the
// shell command ended with.
type terminalErrorFrame struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

type terminalExitFrame struct {
	Type string `json:"type"`
	Code int    `json:"code"`
}

// terminalResizeFrame is the browser-to-server resize frame.
type terminalResizeFrame struct {
	Type string `json:"type"`
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
}

// terminalModule is the admin-only exec session manager: one WebSocket
// session per request, a shell inside the app's container, and the limits
// and activity log that keep leaked sessions from living forever. It is not
// the dashboard UI, which is out of scope for this surface.
type terminalModule struct {
	appStore   store.AppStoreInterface
	catalog    catalog.CacheInterface
	containers containersvc.Service
	bus        *eventbus.Bus
	logger     *slog.Logger

	// sessions gates concurrent sessions at terminalMaxSessions. A slot is
	// held from before the upgrade until the session ends.
	sessions chan struct{}

	// idleTimeout is how long a session may stay silent before it closes.
	// It defaults to terminalIdleTimeout and a test can shorten it through
	// the router options.
	idleTimeout time.Duration

	upgrader websocket.Upgrader
}

// NewTerminalModule wires a terminalModule over the app store, the catalog,
// the container service, and the event bus.
func NewTerminalModule(
	appStore store.AppStoreInterface,
	cat catalog.CacheInterface,
	containers containersvc.Service,
	bus *eventbus.Bus,
	logger *slog.Logger,
) *terminalModule {
	return &terminalModule{
		appStore:    appStore,
		catalog:     cat,
		containers:  containers,
		bus:         bus,
		logger:      logger,
		sessions:    make(chan struct{}, terminalMaxSessions),
		idleTimeout: terminalIdleTimeout,
	}
}

// Register mounts the terminal route on r. The caller decides the timeout
// chain: the route is a long-lived stream, so it must not sit behind the
// request timeout.
func (m *terminalModule) Register(r chi.Router) {
	r.Get("/apps/{name}/terminal", m.TerminalHandler())
}

// buildTerminalModule builds the terminal module from the resolved
// dependencies. A configured idle timeout override replaces the default,
// which is how a test uses a short duration.
func buildTerminalModule(deps *routerDeps, logger *slog.Logger) *terminalModule {
	mod := NewTerminalModule(deps.appStore, deps.catalogCache, deps.containers,
		deps.eventsBus, logger)
	if deps.terminalIdleTimeout > 0 {
		mod.idleTimeout = deps.terminalIdleTimeout
	}
	return mod
}

// TerminalHandler answers GET /api/apps/{name}/terminal. Every refusal
// happens before the WebSocket upgrade, so a client that is not allowed a
// session gets a plain HTTP error, never a handshake.
func (m *terminalModule) TerminalHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if m.containers == nil {
			respondError(w, http.StatusServiceUnavailable, "container runtime unavailable")
			return
		}
		appName := chi.URLParam(r, "name")

		// The cap is a process gate, so it is checked first: a request over
		// the cap gets 429, never a session.
		select {
		case m.sessions <- struct{}{}:
		default:
			respondError(w, http.StatusTooManyRequests, "too many open terminal sessions")
			return
		}
		defer func() { <-m.sessions }()

		// Resolve the app through the store: an unknown or uninstalled app
		// is a 404.
		row, err := m.appStore.GetByCatalogID(appName)
		if err != nil || row == nil {
			respondError(w, http.StatusNotFound, fmt.Sprintf("app %q is not installed", appName))
			return
		}

		// Resolve the target container from the catalog metadata.
		containerName, status, msg := m.resolveContainer(appName, r.URL.Query().Get("container"))
		if status != 0 {
			respondError(w, status, msg)
			return
		}

		// The container must exist and run. A stopped container is a 409,
		// and the session never starts it.
		state, err := m.containers.Inspect(r.Context(), containerName)
		if err != nil {
			respondError(w, http.StatusInternalServerError, fmt.Sprintf("cannot inspect container %q: %v", containerName, err))
			return
		}
		if !state.Exists {
			respondError(w, http.StatusConflict, fmt.Sprintf("container %q does not exist", containerName))
			return
		}
		if !state.Running {
			respondError(w, http.StatusConflict, fmt.Sprintf("container %q is not running", containerName))
			return
		}

		conn, err := m.upgrader.Upgrade(w, r, nil)
		if err != nil {
			m.logger.Warn("terminal upgrade failed", "app", appName, "container", containerName, "error", err)
			return
		}
		defer func() { _ = conn.Close() }()

		m.runSession(r, conn, appName, containerName)
	}
}

// primaryContainer returns the app's primary node: the last declared
// container, the same resolution the orchestrator uses.
func primaryContainer(app *catalog.App) string {
	defs := app.ContainerDefs()
	if len(defs) == 0 {
		return ""
	}
	return defs[len(defs)-1].Name
}

// resolveContainer picks the container the session execs into, from the
// app's catalog metadata. It answers the container name on success, or a
// status and message when the app is not in the catalog, has no container,
// or the query names one the app does not declare. A caller-supplied name
// is never accepted unless it matches a declared container exactly.
func (m *terminalModule) resolveContainer(appName, query string) (string, int, string) {
	catApp, err := m.catalog.Get(appName)
	if err != nil || catApp == nil {
		return "", http.StatusNotFound, fmt.Sprintf("app %q is not in the catalog", appName)
	}
	declared := catApp.Containers
	if len(declared) == 0 {
		return "", http.StatusBadRequest, fmt.Sprintf("app %q has no container", appName)
	}
	if len(declared) == 1 {
		return declared[0].Name, 0, ""
	}
	if query == "" {
		return primaryContainer(catApp), 0, ""
	}
	for _, def := range declared {
		if def.Name == query {
			return query, 0, ""
		}
	}
	return "", http.StatusBadRequest, fmt.Sprintf("container %q is not declared by app %q", query, appName)
}

// terminalSession is the shared state of one open session: the browser
// connection, the exec stream, and the locks and timers both sides use. All
// writes to the connection go through its write helpers, because gorilla
// allows one writer at a time.
type terminalSession struct {
	conn    *websocket.Conn
	stream  containersvc.Stream
	writeMu sync.Mutex

	idleMu  sync.Mutex
	idle    *time.Timer
	idleDur time.Duration
}

func (s *terminalSession) writeText(frame any) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_ = writeTextFrame(s.conn, frame)
}

func (s *terminalSession) writeBinary(p []byte) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return s.conn.WriteMessage(websocket.BinaryMessage, p)
}

// resetIdle restarts the idle timer. Any client input, resize, or output
// calls it; the watchdog closes the session when the timer fires.
func (s *terminalSession) resetIdle() {
	s.idleMu.Lock()
	defer s.idleMu.Unlock()
	if !s.idle.Stop() {
		select {
		case <-s.idle.C:
		default:
		}
	}
	s.idle.Reset(s.idleDur)
}

// runSession drives one open session. It opens the shell stream, publishes
// the start and end activity events, and runs the output pump, the idle
// watchdog, and the browser read loop until the session ends. It never
// records command bytes or terminal output.
func (m *terminalModule) runSession(r *http.Request, conn *websocket.Conn, appName, containerName string) {
	start := time.Now()
	username := ""
	if user := getUserFromContext(r.Context()); user != nil {
		username = user.Username
	}

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	stream, err := m.containers.Stream(ctx, containerName, []string{"/bin/sh"}, containersvc.StreamOptions{
		TTY:  true,
		Cols: terminalCols,
		Rows: terminalRows,
	})
	if err != nil {
		_ = writeTextFrame(conn, terminalErrorFrame{Type: "error", Message: fmt.Sprintf("failed to start shell: %v", err)})
		return
	}
	defer func() { _ = stream.Close() }()

	m.publishActivity("terminal_start", fmt.Sprintf("app=%s container=%s user=%s", appName, containerName, username))
	defer func() {
		m.publishActivity("terminal_end", fmt.Sprintf("app=%s container=%s user=%s duration=%s",
			appName, containerName, username, time.Since(start)))
	}()

	sess := &terminalSession{
		conn:    conn,
		stream:  stream,
		idle:    time.NewTimer(m.idleTimeout),
		idleDur: m.idleTimeout,
	}
	defer sess.idle.Stop()

	// sessionEnd closes when the session ends, so the watchdog does not
	// outlive it.
	sessionEnd := make(chan struct{})
	defer close(sessionEnd)

	go sess.pumpOutput(ctx)
	go sess.watchIdle(sessionEnd)
	sess.readLoop(ctx)
}

// pumpOutput copies stream output to the browser. When the stream ends it
// reports the exit code, or the failure, and closes the connection so the
// read loop unblocks.
func (s *terminalSession) pumpOutput(ctx context.Context) {
	buf := make([]byte, 32*1024)
	for {
		n, rerr := s.stream.Read(buf)
		if n > 0 {
			if werr := s.writeBinary(buf[:n]); werr != nil {
				return // the browser is gone
			}
			s.resetIdle()
		}
		if rerr != nil {
			break
		}
	}
	code, werr := s.stream.Wait(ctx)
	if werr != nil {
		s.writeText(terminalErrorFrame{Type: "error", Message: fmt.Sprintf("shell session failed: %v", werr)})
	} else {
		s.writeText(terminalExitFrame{Type: "exit", Code: code})
	}
	_ = s.conn.Close()
}

// watchIdle closes a silent session when the idle timeout fires.
func (s *terminalSession) watchIdle(sessionEnd <-chan struct{}) {
	select {
	case <-s.idle.C:
		s.writeText(terminalErrorFrame{Type: "error", Message: "session closed: idle timeout"})
		_ = s.conn.Close()
	case <-sessionEnd:
	}
}

// readLoop carries the browser side: binary frames are stdin, and text
// frames resize the terminal. It ends when the browser closes or the
// session ends underneath it.
func (s *terminalSession) readLoop(ctx context.Context) {
readLoop:
	for {
		msgType, data, err := s.conn.ReadMessage()
		if err != nil {
			break
		}
		s.resetIdle()
		switch msgType {
		case websocket.BinaryMessage:
			if _, werr := s.stream.Write(data); werr != nil {
				s.writeText(terminalErrorFrame{Type: "error", Message: fmt.Sprintf("stdin write failed: %v", werr)})
				break readLoop
			}
		case websocket.TextMessage:
			var frame terminalResizeFrame
			if jerr := json.Unmarshal(data, &frame); jerr != nil || frame.Type != "resize" {
				s.writeText(terminalErrorFrame{Type: "error", Message: "expected a resize frame"})
				continue
			}
			if frame.Cols <= 0 || frame.Rows <= 0 {
				s.writeText(terminalErrorFrame{Type: "error", Message: "resize needs positive cols and rows"})
				continue
			}
			if rerr := s.stream.Resize(ctx, frame.Cols, frame.Rows); rerr != nil {
				s.writeText(terminalErrorFrame{Type: "error", Message: fmt.Sprintf("resize failed: %v", rerr)})
			}
		}
	}
}

// writeTextFrame marshals one JSON frame and writes it as a text message.
// The caller serializes writes to the connection, because gorilla allows
// one writer at a time.
func writeTextFrame(conn *websocket.Conn, frame any) error {
	data, err := json.Marshal(frame)
	if err != nil {
		return err
	}
	return conn.WriteMessage(websocket.TextMessage, data)
}

// publishActivity publishes one activity event on the bus. The detail names
// the facts of the session, never command bytes or terminal output.
func (m *terminalModule) publishActivity(event, detail string) {
	m.bus.Publish(eventbus.Event{
		Type:     eventbus.TypeActivity,
		Activity: &eventbus.ActivityInfo{Time: time.Now(), Event: event, Detail: detail},
	})
}
