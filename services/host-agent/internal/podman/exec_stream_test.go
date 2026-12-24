// SPDX-License-Identifier: AGPL-3.0-only

package podman

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// This file tests the streaming exec surface against a fake podman socket
// server. The API shape it asserts is the one verified against the running
// podman 5.4.2 socket: create takes Cmd/AttachStdin/AttachStdout/
// AttachStderr/Tty and answers {"Id":...}; start takes {"Detach":..,"Tty":..}
// and hijacks the connection; the non-TTY stream is the Docker multiplexed
// frame format; resize takes h/w query values; inspect answers ExitCode.

// execProbe records the exec API calls the client made.
type execProbe struct {
	mu            sync.Mutex
	createPath    string
	createdCmd    []string
	createdTTY    bool
	createdAttach [3]bool // stdin, stdout, stderr
	startTTY      bool
	startDetach   bool
	resizes       [][2]int // {cols, rows}
	inspectCalls  int
	echoStdin     bool
	holdOpen      bool // stream stays open until the client closes it
}

func (p *execProbe) recordResize(r *http.Request) {
	cols, _ := strconv.Atoi(r.URL.Query().Get("w"))
	rows, _ := strconv.Atoi(r.URL.Query().Get("h"))
	p.mu.Lock()
	p.resizes = append(p.resizes, [2]int{cols, rows})
	p.mu.Unlock()
}

func writeFrame(w io.Writer, stream byte, payload string) {
	var hdr [8]byte
	hdr[0] = stream
	binary.BigEndian.PutUint32(hdr[4:8], uint32(len(payload)))
	_, _ = w.Write(hdr[:])
	_, _ = w.Write([]byte(payload))
}

// newExecProbeServer starts the fake podman socket server and returns its
// socket path. tty selects what the start handler writes on the hijacked
// connection: merged raw output for a TTY session, multiplexed frames for a
// plain one.
func newExecProbeServer(t *testing.T, probe *execProbe, tty bool) (string, func()) {
	t.Helper()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(path, "/exec"):
			var body struct {
				Cmd          []string `json:"Cmd"`
				AttachStdin  bool     `json:"AttachStdin"`
				AttachStdout bool     `json:"AttachStdout"`
				AttachStderr bool     `json:"AttachStderr"`
				Tty          bool     `json:"Tty"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			probe.mu.Lock()
			probe.createPath = path
			probe.createdCmd = body.Cmd
			probe.createdTTY = body.Tty
			probe.createdAttach = [3]bool{body.AttachStdin, body.AttachStdout, body.AttachStderr}
			probe.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"Id":"exec1"}`))
		case r.Method == http.MethodPost && strings.HasSuffix(path, "/start"):
			var body struct {
				Detach bool `json:"Detach"`
				Tty    bool `json:"Tty"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			probe.mu.Lock()
			probe.startTTY = body.Tty
			probe.startDetach = body.Detach
			probe.mu.Unlock()
			hj, ok := w.(http.Hijacker)
			require.True(t, ok, "test server must support hijack")
			conn, _, err := hj.Hijack()
			require.NoError(t, err)
			serveProbeStream(conn, probe, tty)
		case r.Method == http.MethodPost && strings.HasSuffix(path, "/resize"):
			probe.recordResize(r)
			w.WriteHeader(http.StatusCreated)
		case r.Method == http.MethodGet && strings.HasSuffix(path, "/json"):
			probe.mu.Lock()
			probe.inspectCalls++
			probe.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ExitCode":7,"Running":false}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	return setupMockPodman(t, handler)
}

// serveProbeStream writes the session output on the hijacked connection,
// behind the same 200 header block podman sends before hijacking, and then
// either closes it, echoes one stdin read back, or holds it open.
func serveProbeStream(conn net.Conn, probe *execProbe, tty bool) {
	_, _ = conn.Write([]byte("HTTP/1.1 200 OK\r\nContent-Type: application/vnd.docker.raw-stream\r\n\r\n"))
	if tty {
		_, _ = conn.Write([]byte("tty output\n"))
	} else {
		writeFrame(conn, 1, "hello\n")
		writeFrame(conn, 2, "world\n")
	}
	switch {
	case probe.echoStdin:
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		buf := make([]byte, 64)
		n, err := conn.Read(buf)
		if err == nil && n > 0 {
			if tty {
				_, _ = conn.Write([]byte("echo:" + string(buf[:n])))
			} else {
				writeFrame(conn, 1, "echo:"+string(buf[:n]))
			}
		}
		_ = conn.Close()
	case probe.holdOpen:
		select {} // hold the connection until the test process ends
	default:
		_ = conn.Close()
	}
}

func newProbeClient(t *testing.T, probe *execProbe, tty bool) (*Client, func()) {
	t.Helper()
	socketPath, cleanup := newExecProbeServer(t, probe, tty)
	client, err := NewClientWithSocket(socketPath)
	require.NoError(t, err)
	return client, cleanup
}

func TestExecStreamCreateRequestCarriesContainerCommandAndTTY(t *testing.T) {
	probe := &execProbe{}
	client, cleanup := newProbeClient(t, probe, false)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	stream, err := client.ExecStream(ctx, "exec-probe", []string{"sh", "-c", "echo hi"}, StreamOptions{})
	require.NoError(t, err)
	defer func() { _ = stream.Close() }()

	probe.mu.Lock()
	defer probe.mu.Unlock()
	assert.Equal(t, "/libpod/containers/exec-probe/exec", probe.createPath)
	assert.Equal(t, []string{"sh", "-c", "echo hi"}, probe.createdCmd)
	assert.Equal(t, [3]bool{true, true, true}, probe.createdAttach)
	assert.False(t, probe.createdTTY)
	assert.False(t, probe.startTTY)
	assert.False(t, probe.startDetach)
}

func TestExecStreamReadCarriesCombinedOutputAndWaitReturnsExitCode(t *testing.T) {
	probe := &execProbe{}
	client, cleanup := newProbeClient(t, probe, false)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	stream, err := client.ExecStream(ctx, "exec-probe", []string{"sh"}, StreamOptions{})
	require.NoError(t, err)

	out, err := io.ReadAll(stream)
	require.NoError(t, err)
	assert.Equal(t, "hello\nworld\n", string(out), "Read must carry stdout and stderr combined, without frame headers")

	code, err := stream.Wait(ctx)
	require.NoError(t, err)
	assert.Equal(t, 7, code)

	probe.mu.Lock()
	assert.Equal(t, 1, probe.inspectCalls)
	probe.mu.Unlock()
	assert.NoError(t, stream.Close())
}

func TestExecStreamTTYMergesOutputAndSendsInitialResize(t *testing.T) {
	probe := &execProbe{}
	client, cleanup := newProbeClient(t, probe, true)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	stream, err := client.ExecStream(ctx, "exec-probe", []string{"bash"}, StreamOptions{TTY: true, Cols: 100, Rows: 40})
	require.NoError(t, err)
	defer func() { _ = stream.Close() }()

	probe.mu.Lock()
	assert.True(t, probe.createdTTY)
	assert.True(t, probe.startTTY)
	assert.Equal(t, [][2]int{{100, 40}}, probe.resizes, "a TTY session with an initial size must send the resize")
	probe.mu.Unlock()

	out, err := io.ReadAll(stream)
	require.NoError(t, err)
	assert.Equal(t, "tty output\n", string(out))

	code, err := stream.Wait(ctx)
	require.NoError(t, err)
	assert.Equal(t, 7, code)
}

func TestExecStreamResizeSendsColsAndRows(t *testing.T) {
	probe := &execProbe{}
	client, cleanup := newProbeClient(t, probe, false)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	stream, err := client.ExecStream(ctx, "exec-probe", []string{"sh"}, StreamOptions{})
	require.NoError(t, err)
	defer func() { _ = stream.Close() }()

	require.NoError(t, stream.Resize(ctx, 120, 40))

	probe.mu.Lock()
	defer probe.mu.Unlock()
	assert.Equal(t, [][2]int{{120, 40}}, probe.resizes)
}

func TestExecStreamWriteReachesStdin(t *testing.T) {
	probe := &execProbe{echoStdin: true}
	client, cleanup := newProbeClient(t, probe, false)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	stream, err := client.ExecStream(ctx, "exec-probe", []string{"sh"}, StreamOptions{})
	require.NoError(t, err)

	n, err := stream.Write([]byte("ping\n"))
	require.NoError(t, err)
	assert.Equal(t, 5, n)

	out, err := io.ReadAll(stream)
	require.NoError(t, err)
	assert.Contains(t, string(out), "echo:ping\n")
}

func TestExecStreamCloseIsIdempotentAndUnblocksWait(t *testing.T) {
	probe := &execProbe{holdOpen: true}
	client, cleanup := newProbeClient(t, probe, false)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	stream, err := client.ExecStream(ctx, "exec-probe", []string{"sh"}, StreamOptions{})
	require.NoError(t, err)

	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = stream.Wait(ctx)
	}()

	assert.NoError(t, stream.Close())
	assert.NoError(t, stream.Close(), "Close must be safe to call twice")

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Wait did not unblock after Close")
	}
}

func TestExecStreamWaitContextCancelEndsWithError(t *testing.T) {
	probe := &execProbe{holdOpen: true}
	client, cleanup := newProbeClient(t, probe, false)
	defer cleanup()

	stream, err := client.ExecStream(context.Background(), "exec-probe", []string{"sh"}, StreamOptions{})
	require.NoError(t, err)
	defer func() { _ = stream.Close() }()

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()

	code, err := stream.Wait(ctx)
	require.Error(t, err)
	assert.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, 0, code)
}

func TestPumpDemuxedRejectsServiceErrorFrame(t *testing.T) {
	var frame bytes.Buffer
	writeFrame(&frame, 3, "boom")
	pr, pw := io.Pipe()
	go func() { _, _ = io.Copy(io.Discard, pr) }()
	defer func() { _ = pr.Close() }()

	err := pumpDemuxed(&frame, pw)
	require.ErrorContains(t, err, "exec stream error: boom")
}
