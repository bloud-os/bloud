// SPDX-License-Identifier: AGPL-3.0-only

package podman

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"

	"github.com/containers/podman/v5/pkg/api/handlers"
	"github.com/containers/podman/v5/pkg/bindings"
	"github.com/containers/podman/v5/pkg/bindings/containers"
	dockerContainer "github.com/docker/docker/api/types/container"
)

// This file holds the streaming exec surface of the client: an exec session
// whose stdin, output, resize, and exit code stay open for the life of the
// command. The dashboard terminal session manager builds on it.

// StreamOptions selects how the exec session is attached.
type StreamOptions struct {
	// TTY attaches a pseudo-terminal: stdout and stderr arrive merged on
	// Read and stdin is line-buffered by the remote terminal.
	TTY bool
	// Cols and Rows set the initial terminal size. They are sent only for a
	// TTY session, because podman refuses a resize on a non-TTY exec.
	Cols int
	Rows int
}

// Stream is one open exec session. Read carries the command output (stdout
// and stderr combined), Write feeds stdin, Resize changes the terminal size,
// Wait blocks until the command exits or the context is canceled and returns
// the exit code, and Close closes stdin and the underlying connection. Close
// is safe to call twice.
type Stream interface {
	Read(p []byte) (int, error)
	Write(p []byte) (int, error)
	Resize(ctx context.Context, cols, rows int) error
	Wait(ctx context.Context) (int, error)
	Close() error
}

var _ Stream = (*execStream)(nil)

// ErrStreamClosed is the error Read and Wait report once the session is
// closed.
var ErrStreamClosed = errors.New("exec stream closed")

// ExecStream opens a streaming exec session inside a running container. The
// returned Stream carries the session until the command exits or Close is
// called. An error is returned only when the session could not start.
func (c *Client) ExecStream(ctx context.Context, container string, cmd []string, opts StreamOptions) (Stream, error) {
	if len(cmd) == 0 {
		return nil, fmt.Errorf("exec stream needs a command")
	}
	connCtx, err := c.connect(ctx)
	if err != nil {
		return nil, err
	}
	createConfig := &handlers.ExecCreateConfig{ExecOptions: dockerContainer.ExecOptions{
		Cmd:          cmd,
		AttachStdin:  true,
		AttachStdout: true,
		AttachStderr: true,
		Tty:          opts.TTY,
	}}
	execID, err := containers.ExecCreate(connCtx, container, createConfig)
	if err != nil {
		return nil, fmt.Errorf("create exec in %s: %w", container, err)
	}
	if execID == "" {
		return nil, fmt.Errorf("create exec in %s: empty exec id", container)
	}
	attached, err := c.startExec(ctx, connCtx, execID, opts.TTY)
	if err != nil {
		return nil, err
	}
	if opts.TTY && (opts.Cols > 0 || opts.Rows > 0) {
		if err := resizeExec(connCtx, execID, opts.Cols, opts.Rows); err != nil {
			_ = attached.Close()
			return nil, err
		}
	}
	pr, pw := io.Pipe()
	s := &execStream{
		socket: attached.socket,
		body:   attached.body,
		pr:     pr,
		pw:     pw,
		execID: execID,
		client: c,
		done:   make(chan error, 1),
	}
	go func() { s.done <- pumpExecStream(attached.body, pw, opts.TTY) }()
	return s, nil
}

// attachedExec is the hijacked connection of a started exec session.
type attachedExec struct {
	socket net.Conn
	body   io.ReadCloser
}

func (a *attachedExec) Close() error {
	_ = a.body.Close()
	return a.socket.Close()
}

// startExec starts the exec session and takes over the connection that carries
// its streams. The bindings' ExecStartAndAttach writes to os.Stdin/os.Stdout
// and owns no handle to close, so the request goes through the bindings'
// connection and request builder and the dialed socket is kept for stdin.
func (c *Client) startExec(ctx context.Context, connCtx context.Context, execID string, tty bool) (*attachedExec, error) {
	base, err := bindings.GetClient(connCtx)
	if err != nil {
		return nil, err
	}
	var mu sync.Mutex
	var socket net.Conn
	transport := &http.Transport{
		DisableCompression: true,
		DialContext: func(dialCtx context.Context, _, _ string) (net.Conn, error) {
			dialed, err := base.GetDialer(dialCtx)
			if err != nil {
				return nil, err
			}
			mu.Lock()
			socket = dialed
			mu.Unlock()
			return dialed, nil
		},
	}
	streamConn := &bindings.Connection{URI: base.URI, Client: &http.Client{Transport: transport}}
	startBody, err := json.Marshal(handlers.ExecStartConfig{Detach: false, Tty: tty})
	if err != nil {
		return nil, fmt.Errorf("encode exec start: %w", err)
	}
	resp, err := streamConn.DoRequest(ctx, bytes.NewReader(startBody), http.MethodPost, "/exec/%s/start", nil, nil, execID)
	if err != nil {
		return nil, fmt.Errorf("start exec %s: %w", execID, err)
	}
	if !resp.IsSuccess() && !resp.IsInformational() {
		defer func() { _ = resp.Body.Close() }()
		return nil, fmt.Errorf("start exec %s: %w", execID, resp.Process(nil))
	}
	mu.Lock()
	sock := socket
	mu.Unlock()
	if sock == nil {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("start exec %s: no socket connection", execID)
	}
	return &attachedExec{socket: sock, body: resp.Body}, nil
}

// resizeExec sets the terminal size of a TTY exec session.
func resizeExec(connCtx context.Context, execID string, cols, rows int) error {
	options := new(containers.ResizeExecTTYOptions).WithWidth(cols).WithHeight(rows)
	if err := containers.ResizeExecTTY(connCtx, execID, options); err != nil {
		return fmt.Errorf("resize exec %s: %w", execID, err)
	}
	return nil
}

// execStream is the open exec session.
type execStream struct {
	socket net.Conn
	body   io.ReadCloser
	pr     *io.PipeReader
	pw     *io.PipeWriter
	execID string
	client *Client
	done   chan error // the pump's end: nil on a clean stream end
	once   sync.Once
}

func (s *execStream) Read(p []byte) (int, error) { return s.pr.Read(p) }

func (s *execStream) Write(p []byte) (int, error) { return s.socket.Write(p) }

func (s *execStream) Resize(ctx context.Context, cols, rows int) error {
	connCtx, err := s.client.connect(ctx)
	if err != nil {
		return fmt.Errorf("resize exec %s: %w", s.execID, err)
	}
	return resizeExec(connCtx, s.execID, cols, rows)
}

// Wait blocks until the command exits or the context is canceled, then reads
// the exit code from the exec inspect endpoint. A canceled context ends Wait
// with an error and closes the session.
func (s *execStream) Wait(ctx context.Context) (int, error) {
	select {
	case err := <-s.done:
		if err != nil {
			return 0, err
		}
	case <-ctx.Done():
		_ = s.Close()
		return 0, ctx.Err()
	}
	return s.exitCode(ctx)
}

func (s *execStream) exitCode(ctx context.Context) (int, error) {
	connCtx, err := s.client.connect(ctx)
	if err != nil {
		return 0, fmt.Errorf("inspect exec %s: %w", s.execID, err)
	}
	session, err := containers.ExecInspect(connCtx, s.execID, nil)
	if err != nil {
		return 0, fmt.Errorf("inspect exec %s: %w", s.execID, err)
	}
	return session.ExitCode, nil
}

// Close closes stdin and the underlying connection, and releases the output
// pipe so a pump blocked writing it ends too. It is safe to call twice: the
// second call is a no-op.
func (s *execStream) Close() error {
	var err error
	s.once.Do(func() {
		if closeErr := s.socket.Close(); closeErr != nil && !errors.Is(closeErr, net.ErrClosed) {
			err = closeErr
		}
		if closeErr := s.body.Close(); closeErr != nil && !errors.Is(closeErr, net.ErrClosed) && err == nil {
			err = closeErr
		}
		_ = s.pw.CloseWithError(ErrStreamClosed)
	})
	return err
}

// pumpExecStream copies the hijacked stream into the pipe that Read reads.
// A TTY session passes through raw; a plain session is demultiplexed from
// the Docker frame format so Read carries the combined output. The returned
// error is nil on a clean end of stream (the command exited and podman
// closed the connection).
func pumpExecStream(r io.Reader, pw *io.PipeWriter, tty bool) error {
	var err error
	if tty {
		_, err = io.Copy(pw, r)
	} else {
		err = pumpDemuxed(r, pw)
	}
	pw.CloseWithError(err)
	return err
}

func pumpDemuxed(r io.Reader, pw *io.PipeWriter) error {
	buffer := make([]byte, 1024)
	for {
		fd, length, err := containers.DemuxHeader(r, buffer)
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil
			}
			return err
		}
		frame, err := containers.DemuxFrame(r, buffer, length)
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil
			}
			return err
		}
		if fd == 3 {
			return fmt.Errorf("exec stream error: %s", frame)
		}
		if _, err := pw.Write(frame); err != nil {
			return err
		}
	}
}
