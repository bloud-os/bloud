// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/container"
	"github.com/bloud-os/bloud/services/host-agent/internal/containersvc"
	"github.com/bloud-os/bloud/services/host-agent/internal/eventbus"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

// This file covers the admin terminal session route: the authorization
// gate, the container resolution rules, the stream protocol, the session
// cap, the idle timeout, and the activity events. It runs the real router
// over httptest with a fake container service and a gorilla WebSocket
// client, so the assertions sit on the user-facing path, not on the handler
// in isolation.

const (
	terminalTestAdmin        = "fake-session-admin1"
	terminalTestAdminUser    = "admin1"
	terminalTestMemberCookie = "fake-session-member1"
)

// termStream is a programmable containersvc.Stream for the terminal tests.
// Read carries out and then blocks until Close, unless eofOnEmpty is set,
// which makes an empty Read answer io.EOF at once. Wait answers at once
// with exitCode when immediate is set, and otherwise waits for Close or the
// context. Write and Resize record what the session sent them.
type termStream struct {
	mu         sync.Mutex
	out        []byte
	eofOnEmpty bool
	immediate  bool
	exitCode   int
	written    [][]byte
	resizes    [][2]int
	closed     chan struct{}
	closeOnce  sync.Once
}

var _ containersvc.Stream = (*termStream)(nil)

func newTermStream() *termStream {
	return &termStream{closed: make(chan struct{})}
}

func (s *termStream) Read(p []byte) (int, error) {
	s.mu.Lock()
	if len(s.out) > 0 {
		n := copy(p, s.out)
		s.out = s.out[n:]
		s.mu.Unlock()
		return n, nil
	}
	eof := s.eofOnEmpty
	s.mu.Unlock()
	if eof {
		return 0, io.EOF
	}
	<-s.closed
	return 0, io.EOF
}

func (s *termStream) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.written = append(s.written, append([]byte(nil), p...))
	return len(p), nil
}

func (s *termStream) Resize(_ context.Context, cols, rows int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resizes = append(s.resizes, [2]int{cols, rows})
	return nil
}

func (s *termStream) Wait(ctx context.Context) (int, error) {
	if s.immediate {
		return s.exitCode, nil
	}
	select {
	case <-s.closed:
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.exitCode, nil
	case <-ctx.Done():
		return 0, ctx.Err()
	}
}

func (s *termStream) Close() error {
	s.closeOnce.Do(func() { close(s.closed) })
	return nil
}

func (s *termStream) writes() [][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([][]byte, len(s.written))
	copy(out, s.written)
	return out
}

func (s *termStream) resizeCalls() [][2]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([][2]int, len(s.resizes))
	copy(out, s.resizes)
	return out
}

// terminalTestService is a mutex-protected containersvc.Service for the
// terminal tests. The cap test opens four sessions at once, so every call
// and every answer is guarded. Every Stream call answers with the one
// session stream the test configured.
type terminalTestService struct {
	mu         sync.Mutex
	state      container.State
	inspectErr error
	streamErr  error

	inspectCalls []string
	streamCalls  []containersvc.StreamCall
	execCalls    int
	session      *termStream
}

var _ containersvc.Service = (*terminalTestService)(nil)

func (s *terminalTestService) ListContainers(context.Context) ([]container.ContainerInfo, error) {
	return nil, nil
}

func (s *terminalTestService) Inspect(_ context.Context, name string) (container.State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inspectCalls = append(s.inspectCalls, name)
	if s.inspectErr != nil {
		return container.State{}, s.inspectErr
	}
	return s.state, nil
}

func (s *terminalTestService) Logs(context.Context, string, int) (string, error) {
	return "", nil
}

func (s *terminalTestService) Exec(context.Context, string, []string) (containersvc.ExecResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.execCalls++
	return containersvc.ExecResult{}, nil
}

func (s *terminalTestService) Stream(_ context.Context, name string, cmd []string, opts containersvc.StreamOptions) (containersvc.Stream, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.streamCalls = append(s.streamCalls, containersvc.StreamCall{Container: name, Cmd: cmd, Options: opts})
	if s.streamErr != nil {
		return nil, s.streamErr
	}
	return s.session, nil
}

func (s *terminalTestService) setSession(st *termStream) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.session = st
}

func (s *terminalTestService) calls() (inspects []string, streams []containersvc.StreamCall, execs int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	inspects = append([]string(nil), s.inspectCalls...)
	streams = append([]containersvc.StreamCall(nil), s.streamCalls...)
	return inspects, streams, s.execCalls
}

// terminalSessionStore completes fakeSessionStore for the router's full
// SessionStoreInterface. The terminal tests only create and read sessions.
type terminalSessionStore struct {
	*fakeSessionStore
}

func (terminalSessionStore) DeleteByUserID(string) error   { return nil }
func (terminalSessionStore) DeleteByUsername(string) error { return nil }
func (terminalSessionStore) Refresh(string) error          { return nil }
func (terminalSessionStore) PurgeExpired() (int64, error)  { return 0, nil }

// setupTerminalTest builds the real router over fakes: a catalog with one
// single-container app (solo), one multi-container app (multi, primary
// declared last), and one app with no container (bare); an app store that
// installs the first three; admin and member sessions; a shared event bus;
// and a container service that reports a running container by default.
// configure applies extra router options, so a test can override the idle
// timeout.
func setupTerminalTest(t *testing.T, configure ...func(*routerOptions)) (*httptest.Server, *terminalTestService, *eventbus.Bus) {
	t.Helper()

	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test.db")
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, initTestDB(db))

	cat := NewFakeCatalogCache()
	cat.AddApp(&catalog.App{CatalogID: "solo", DisplayName: "Solo", Containers: []catalog.ContainerDef{{Name: "apps-solo"}}})
	cat.AddApp(&catalog.App{CatalogID: "multi", DisplayName: "Multi", Containers: []catalog.ContainerDef{{Name: "apps-multi-db"}, {Name: "apps-multi"}}})
	cat.AddApp(&catalog.App{CatalogID: "bare", DisplayName: "Bare"})

	appStore := NewFakeAppStore()
	for _, id := range []string{"solo", "multi", "bare"} {
		require.NoError(t, appStore.Install(id, id, "1.0.0", nil, nil))
	}

	sessStore := terminalSessionStore{newFakeSessionStore()}
	_, err = sessStore.Create("u1", terminalTestAdminUser, store.RoleAdmin)
	require.NoError(t, err)
	_, err = sessStore.Create("u2", "member1", store.RoleMember)
	require.NoError(t, err)

	bus := eventbus.New()
	svc := &terminalTestService{
		state:   container.State{Exists: true, Running: true},
		session: newTermStream(),
	}

	cfg := ServerConfig{
		AppsDir:           tmpDir,
		DataDir:           tmpDir,
		TraefikDynamicDir: tmpDir,
		Port:              8080,
		EventsBus:         bus,
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	router, _ := NewRouter(db, cfg, logger, func(o *routerOptions) {
		o.catalog = cat
		o.appStore = appStore
		o.sessionStore = sessStore
		o.containers = svc
		for _, fn := range configure {
			fn(o)
		}
	})
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)
	return srv, svc, bus
}

// dialTerminal opens a WebSocket session as the admin test user. The
// connection is closed when the test ends.
func dialTerminal(t *testing.T, srv *httptest.Server, target string) *websocket.Conn {
	t.Helper()
	url := "ws" + strings.TrimPrefix(srv.URL, "http") + target
	header := http.Header{}
	header.Set("Cookie", sessionCookieName+"="+terminalTestAdmin)
	conn, resp, err := websocket.DefaultDialer.Dial(url, header)
	if err != nil {
		status := 0
		body := ""
		if resp != nil {
			status = resp.StatusCode
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			body = string(b)
		}
		t.Fatalf("dial %s: %v (status %d, body %q)", target, err, status, body)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

// terminalRequest performs a plain (non-WebSocket) request as the admin
// test user and returns the response.
func terminalRequest(t *testing.T, srv *httptest.Server, target string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, srv.URL+target, nil)
	require.NoError(t, err)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: terminalTestAdmin})
	resp, err := srv.Client().Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

// awaitActivity waits for one activity event on the bus and returns it.
func awaitActivity(t *testing.T, ch <-chan eventbus.Event, event string) eventbus.ActivityInfo {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case evt, ok := <-ch:
			if !ok {
				t.Fatalf("event channel closed before %q", event)
			}
			if evt.Type == eventbus.TypeActivity && evt.Activity != nil && evt.Activity.Event == event {
				return *evt.Activity
			}
		case <-deadline:
			t.Fatalf("timed out waiting for %q activity event", event)
		}
	}
}

func decodeTerminalError(t *testing.T, body []byte) string {
	t.Helper()
	var frame struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	}
	require.NoError(t, json.Unmarshal(body, &frame), "body %q", body)
	require.Equal(t, "error", frame.Type, "body %q", body)
	return frame.Message
}

// TestTerminalSessionFlow covers the full session: the shell opens with a
// TTY at 80x24, output reaches the browser, stdin reaches the stream, a
// resize frame resizes the stream, and closing the browser ends the
// session.
func TestTerminalSessionFlow(t *testing.T) {
	srv, svc, bus := setupTerminalTest(t)
	st := &termStream{out: []byte("hello from shell\n"), closed: make(chan struct{})}
	svc.setSession(st)
	events, cancel := bus.Subscribe()
	defer cancel()

	conn := dialTerminal(t, srv, "/api/apps/solo/terminal")

	msgType, data, err := conn.ReadMessage()
	require.NoError(t, err)
	assert.Equal(t, websocket.BinaryMessage, msgType)
	assert.Equal(t, "hello from shell\n", string(data))

	require.NoError(t, conn.WriteMessage(websocket.BinaryMessage, []byte("whoami\n")))
	require.Eventually(t, func() bool {
		w := st.writes()
		return len(w) == 1 && string(w[0]) == "whoami\n"
	}, 5*time.Second, 10*time.Millisecond)

	require.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"resize","cols":120,"rows":40}`)))
	require.Eventually(t, func() bool {
		r := st.resizeCalls()
		return len(r) == 1 && r[0] == [2]int{120, 40}
	}, 5*time.Second, 10*time.Millisecond)

	require.NoError(t, conn.Close())

	inspects, streams, execs := svc.calls()
	assert.Equal(t, []string{"apps-solo"}, inspects)
	require.Len(t, streams, 1)
	assert.Equal(t, "apps-solo", streams[0].Container)
	assert.Equal(t, []string{"/bin/sh"}, streams[0].Cmd)
	assert.True(t, streams[0].Options.TTY)
	assert.Equal(t, 80, streams[0].Options.Cols)
	assert.Equal(t, 24, streams[0].Options.Rows)
	assert.Zero(t, execs)

	_ = awaitActivity(t, events, "terminal_end")
}

// TestTerminalExitFrame covers the protocol rule that the command ending
// reports its exit code as a JSON frame.
func TestTerminalExitFrame(t *testing.T) {
	srv, svc, _ := setupTerminalTest(t)
	st := &termStream{out: []byte("bye\n"), eofOnEmpty: true, immediate: true, exitCode: 3, closed: make(chan struct{})}
	svc.setSession(st)

	conn := dialTerminal(t, srv, "/api/apps/solo/terminal")

	msgType, data, err := conn.ReadMessage()
	require.NoError(t, err)
	assert.Equal(t, websocket.BinaryMessage, msgType)
	assert.Equal(t, "bye\n", string(data))

	msgType, data, err = conn.ReadMessage()
	require.NoError(t, err)
	assert.Equal(t, websocket.TextMessage, msgType)
	var frame struct {
		Type string `json:"type"`
		Code int    `json:"code"`
	}
	require.NoError(t, json.Unmarshal(data, &frame))
	assert.Equal(t, "exit", frame.Type)
	assert.Equal(t, 3, frame.Code)
}

// TestTerminalContainerSelection covers the resolution rules: a single
// container app uses that container, a multi-container app without a query
// uses the last declared container, and a declared query value is honored.
func TestTerminalContainerSelection(t *testing.T) {
	srv, svc, _ := setupTerminalTest(t)

	dialTerminal(t, srv, "/api/apps/multi/terminal")
	require.Eventually(t, func() bool {
		_, streams, _ := svc.calls()
		return len(streams) == 1
	}, 5*time.Second, 10*time.Millisecond)
	_, streams, _ := svc.calls()
	assert.Equal(t, "apps-multi", streams[0].Container, "no query: the last declared container is the primary")

	dialTerminal(t, srv, "/api/apps/multi/terminal?container=apps-multi-db")
	require.Eventually(t, func() bool {
		_, streams, _ := svc.calls()
		return len(streams) == 2
	}, 5*time.Second, 10*time.Millisecond)
	_, streams, _ = svc.calls()
	assert.Equal(t, "apps-multi-db", streams[1].Container, "a declared container query is honored")
}

// TestTerminalRequiresAdmin covers the authorization gate: a member gets
// HTTP 403 before any upgrade, and nothing is inspected.
func TestTerminalRequiresAdmin(t *testing.T) {
	srv, svc, _ := setupTerminalTest(t)

	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/apps/solo/terminal", nil)
	require.NoError(t, err)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: terminalTestMemberCookie})
	resp, err := srv.Client().Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)
	var body map[string]string
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	assert.Equal(t, "Admin access required", body["error"])

	// The refusal happens before the handler, so the WebSocket handshake
	// itself never completes and no container is inspected.
	_, _, err = websocket.DefaultDialer.Dial(
		"ws"+strings.TrimPrefix(srv.URL, "http")+"/api/apps/solo/terminal",
		http.Header{"Cookie": []string{sessionCookieName + "=" + terminalTestMemberCookie}},
	)
	assert.Error(t, err, "a member must not reach the upgrade")

	inspects, streams, execs := svc.calls()
	assert.Empty(t, inspects)
	assert.Empty(t, streams)
	assert.Zero(t, execs)
}

// TestTerminalUnknownApp covers the 404 for an app the store does not hold.
func TestTerminalUnknownApp(t *testing.T) {
	srv, _, _ := setupTerminalTest(t)

	resp := terminalRequest(t, srv, "/api/apps/ghost/terminal")
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Contains(t, string(body), "ghost")
}

// TestTerminalNoContainer covers the 400 for an app with no containers.
func TestTerminalNoContainer(t *testing.T) {
	srv, _, _ := setupTerminalTest(t)

	resp := terminalRequest(t, srv, "/api/apps/bare/terminal")
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Contains(t, string(body), "bare")
}

// TestTerminalArbitraryContainer covers the 400 for a container query the
// app does not declare: a caller-supplied name is never accepted.
func TestTerminalArbitraryContainer(t *testing.T) {
	srv, _, _ := setupTerminalTest(t)

	resp := terminalRequest(t, srv, "/api/apps/multi/terminal?container=evil")
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Contains(t, string(body), "evil")
}

// TestTerminalStoppedContainer covers the 409 for a container that is not
// running, and that the service never starts it. An inspect failure is a
// server error, not a container state.
func TestTerminalStoppedContainer(t *testing.T) {
	srv, svc, _ := setupTerminalTest(t)
	svc.mu.Lock()
	svc.state = container.State{Exists: true, Running: false}
	svc.mu.Unlock()

	resp := terminalRequest(t, srv, "/api/apps/solo/terminal")
	assert.Equal(t, http.StatusConflict, resp.StatusCode)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Contains(t, string(body), "apps-solo")

	svc.mu.Lock()
	svc.state = container.State{Exists: false}
	svc.mu.Unlock()
	resp = terminalRequest(t, srv, "/api/apps/solo/terminal")
	assert.Equal(t, http.StatusConflict, resp.StatusCode)

	svc.mu.Lock()
	svc.inspectErr = fmt.Errorf("socket down")
	svc.mu.Unlock()
	resp = terminalRequest(t, srv, "/api/apps/solo/terminal")
	assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)

	_, streams, execs := svc.calls()
	assert.Empty(t, streams, "a refused container is never streamed into")
	assert.Zero(t, execs, "a refused container is never started")
}

// TestTerminalSessionCap covers the per-process cap: four open sessions,
// and the fifth request gets 429 before the upgrade.
func TestTerminalSessionCap(t *testing.T) {
	srv, svc, _ := setupTerminalTest(t)

	var conns []*websocket.Conn
	for i := 0; i < 4; i++ {
		conns = append(conns, dialTerminal(t, srv, "/api/apps/solo/terminal"))
	}
	require.Eventually(t, func() bool {
		_, streams, _ := svc.calls()
		return len(streams) == 4
	}, 5*time.Second, 10*time.Millisecond)

	resp := terminalRequest(t, srv, "/api/apps/solo/terminal")
	assert.Equal(t, http.StatusTooManyRequests, resp.StatusCode)

	for _, c := range conns {
		require.NoError(t, c.Close())
	}
}

// TestTerminalIdleTimeout covers the idle rule: a session with no input,
// no resize, and no output closes on the timeout.
func TestTerminalIdleTimeout(t *testing.T) {
	srv, _, bus := setupTerminalTest(t, func(o *routerOptions) {
		o.terminalIdleTimeout = 100 * time.Millisecond
	})
	events, cancel := bus.Subscribe()
	defer cancel()

	conn := dialTerminal(t, srv, "/api/apps/solo/terminal")

	msgType, data, err := conn.ReadMessage()
	require.NoError(t, err)
	assert.Equal(t, websocket.TextMessage, msgType)
	assert.Contains(t, decodeTerminalError(t, data), "idle")

	_ = awaitActivity(t, events, "terminal_end")
}

// TestTerminalActivityEvents covers the activity log: a start and an end
// event name the app, the container, and the user, and neither carries
// command or output bytes.
func TestTerminalActivityEvents(t *testing.T) {
	srv, svc, bus := setupTerminalTest(t)
	st := &termStream{out: []byte("secret-output\n"), closed: make(chan struct{})}
	svc.setSession(st)
	events, cancel := bus.Subscribe()
	defer cancel()

	conn := dialTerminal(t, srv, "/api/apps/solo/terminal")

	_, data, err := conn.ReadMessage()
	require.NoError(t, err)
	assert.Equal(t, "secret-output\n", string(data))

	require.NoError(t, conn.WriteMessage(websocket.BinaryMessage, []byte("secret-cmd-bytes\n")))
	require.Eventually(t, func() bool {
		return len(st.writes()) == 1
	}, 5*time.Second, 10*time.Millisecond)

	require.NoError(t, conn.Close())

	start := awaitActivity(t, events, "terminal_start")
	assert.Contains(t, start.Detail, "app=solo")
	assert.Contains(t, start.Detail, "container=apps-solo")
	assert.Contains(t, start.Detail, "user="+terminalTestAdminUser)

	end := awaitActivity(t, events, "terminal_end")
	assert.Contains(t, end.Detail, "app=solo")
	assert.Contains(t, end.Detail, "container=apps-solo")
	assert.Contains(t, end.Detail, "user="+terminalTestAdminUser)
	assert.Contains(t, end.Detail, "duration=")

	for _, detail := range []string{start.Detail, end.Detail} {
		assert.NotContains(t, detail, "secret-cmd-bytes")
		assert.NotContains(t, detail, "secret-output")
	}
}
