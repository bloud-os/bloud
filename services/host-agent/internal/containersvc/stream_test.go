// SPDX-License-Identifier: AGPL-3.0-only

package containersvc

import (
	"context"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/bloud-os/bloud/services/host-agent/internal/podman"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// This file covers the streaming exec contract of the service against a fake
// transport: the scripted stream stands in for the podman session, and the
// recording client records what the service sent to the transport.

// scriptedStream is a programmable podman.Stream.
type scriptedStream struct {
	// immediate makes Wait answer at once with exitCode instead of blocking
	// until Close or the context ends.
	immediate bool
	readOut   []byte
	exitCode  int

	written [][]byte
	resizes [][2]int

	closed     chan struct{}
	closeOnce  sync.Once
	closeCount int
	mu         sync.Mutex
}

func newScriptedStream() *scriptedStream {
	return &scriptedStream{closed: make(chan struct{})}
}

func (s *scriptedStream) Read(p []byte) (int, error) {
	if len(s.readOut) == 0 {
		return 0, io.EOF
	}
	n := copy(p, s.readOut)
	s.readOut = s.readOut[n:]
	return n, nil
}

func (s *scriptedStream) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.written = append(s.written, append([]byte(nil), p...))
	return len(p), nil
}

func (s *scriptedStream) Resize(_ context.Context, cols, rows int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resizes = append(s.resizes, [2]int{cols, rows})
	return nil
}

func (s *scriptedStream) Wait(ctx context.Context) (int, error) {
	if s.immediate {
		return s.exitCode, nil
	}
	select {
	case <-s.closed:
		return s.exitCode, nil
	case <-ctx.Done():
		return 0, ctx.Err()
	}
}

func (s *scriptedStream) Close() error {
	s.closeOnce.Do(func() {
		close(s.closed)
		s.mu.Lock()
		s.closeCount++
		s.mu.Unlock()
	})
	s.mu.Lock()
	defer s.mu.Unlock()
	return nil
}

// streamTestClient records what the service sent to the transport.
type streamTestClient struct {
	*fakePodmanClient
	stream    podman.Stream
	streamErr error

	gotContainer string
	gotCmd       []string
	gotOpts      podman.StreamOptions
}

func (c *streamTestClient) ExecStream(_ context.Context, name string, cmd []string, opts podman.StreamOptions) (podman.Stream, error) {
	c.gotContainer = name
	c.gotCmd = cmd
	c.gotOpts = opts
	if c.streamErr != nil {
		return nil, c.streamErr
	}
	return c.stream, nil
}

// TestStreamStartReturnsAStream: the session starts, satisfies the Stream
// contract, and carries the container, command, and options to the transport.
func TestStreamStartReturnsAStream(t *testing.T) {
	st := newScriptedStream()
	client := &streamTestClient{fakePodmanClient: &fakePodmanClient{}, stream: st}
	svc := newPodman(client)

	got, err := svc.Stream(context.Background(), "apps-jellyfin", []string{"sh"}, StreamOptions{TTY: true, Cols: 80, Rows: 24})

	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "apps-jellyfin", client.gotContainer)
	assert.Equal(t, []string{"sh"}, client.gotCmd)
	assert.True(t, client.gotOpts.TTY)
	assert.Equal(t, 80, client.gotOpts.Cols)
	assert.Equal(t, 24, client.gotOpts.Rows)
}

// TestStreamStartError: a session that could not start is an error.
func TestStreamStartError(t *testing.T) {
	client := &streamTestClient{fakePodmanClient: &fakePodmanClient{}, streamErr: assert.AnError}
	svc := newPodman(client)

	_, err := svc.Stream(context.Background(), "apps-nope", []string{"sh"}, StreamOptions{})

	require.Error(t, err)
}

// TestStreamWriteReadAndWait: a write reaches the transport, a read returns
// the output, and wait returns the exit code.
func TestStreamWriteReadAndWait(t *testing.T) {
	st := newScriptedStream()
	st.immediate = true
	st.exitCode = 3
	st.readOut = []byte("output")
	svc := newPodman(&streamTestClient{fakePodmanClient: &fakePodmanClient{}, stream: st})

	got, err := svc.Stream(context.Background(), "apps-jellyfin", []string{"sh"}, StreamOptions{})
	require.NoError(t, err)

	n, err := got.Write([]byte("ls\n"))
	require.NoError(t, err)
	assert.Equal(t, 3, n)

	out, err := io.ReadAll(got)
	require.NoError(t, err)
	assert.Equal(t, "output", string(out))

	code, err := got.Wait(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 3, code)

	st.mu.Lock()
	defer st.mu.Unlock()
	assert.Equal(t, [][]byte{[]byte("ls\n")}, st.written)
}

// TestStreamResizeReachesTransport: the given cols and rows reach the
// transport.
func TestStreamResizeReachesTransport(t *testing.T) {
	st := newScriptedStream()
	svc := newPodman(&streamTestClient{fakePodmanClient: &fakePodmanClient{}, stream: st})

	got, err := svc.Stream(context.Background(), "apps-jellyfin", []string{"sh"}, StreamOptions{TTY: true})
	require.NoError(t, err)

	require.NoError(t, got.Resize(context.Background(), 120, 40))

	st.mu.Lock()
	defer st.mu.Unlock()
	assert.Equal(t, [][2]int{{120, 40}}, st.resizes)
}

// TestStreamCloseIdempotentAndUnblocksWait: Close is safe to call twice and
// ends a blocked Wait.
func TestStreamCloseIdempotentAndUnblocksWait(t *testing.T) {
	st := newScriptedStream()
	svc := newPodman(&streamTestClient{fakePodmanClient: &fakePodmanClient{}, stream: st})

	got, err := svc.Stream(context.Background(), "apps-jellyfin", []string{"sh"}, StreamOptions{})
	require.NoError(t, err)

	done := make(chan error, 1)
	go func() {
		_, err := got.Wait(context.Background())
		done <- err
	}()

	require.NoError(t, got.Close())
	require.NoError(t, got.Close(), "Close must be safe to call twice")

	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("Wait did not unblock after Close")
	}

	st.mu.Lock()
	defer st.mu.Unlock()
	assert.Equal(t, 1, st.closeCount, "Close reached the transport once")
}

// TestStreamWaitContextCancel: a canceled context ends Wait with an error.
func TestStreamWaitContextCancel(t *testing.T) {
	st := newScriptedStream()
	svc := newPodman(&streamTestClient{fakePodmanClient: &fakePodmanClient{}, stream: st})

	got, err := svc.Stream(context.Background(), "apps-jellyfin", []string{"sh"}, StreamOptions{})
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	code, err := got.Wait(ctx)
	require.Error(t, err)
	assert.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, 0, code)
}

// TestFakeStreamIsProgrammable: callers can test against the fake service.
func TestFakeStreamIsProgrammable(t *testing.T) {
	st := newScriptedStream()
	st.immediate = true
	st.exitCode = 0
	fake := &Fake{Session: st}

	got, err := fake.Stream(context.Background(), "apps-jellyfin", []string{"bash"}, StreamOptions{TTY: true, Cols: 10, Rows: 5})

	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, []StreamCall{{Container: "apps-jellyfin", Cmd: []string{"bash"}, Options: StreamOptions{TTY: true, Cols: 10, Rows: 5}}}, fake.StreamCalls)

	failing := &Fake{StreamErr: assert.AnError}
	_, err = failing.Stream(context.Background(), "apps-jellyfin", []string{"bash"}, StreamOptions{})
	require.Error(t, err)
}
