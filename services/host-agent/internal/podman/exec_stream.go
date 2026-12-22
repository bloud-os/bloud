// SPDX-License-Identifier: AGPL-3.0-only

package podman

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
)

// This file holds the streaming exec surface of the client: an exec session
// whose stdin, output, resize, and exit code stay open for the life of the
// command. The dashboard terminal session manager builds on it.
//
// The API shape is the one verified against the running podman 5.4.2 socket:
// create (POST /libpod/containers/<name>/exec, body Cmd/AttachStdin/
// AttachStdout/AttachStderr/Tty, answers 201 {"Id": ...}); start (POST
// /libpod/exec/<id>/start, body {"Detach": ..., "Tty": ...}, hijacks the
// connection); a non-TTY stream is the Docker multiplexed frame format; resize
// (POST /libpod/exec/<id>/resize?h=&w=, 201); inspect (GET
// /libpod/exec/<id>/json, answers ExitCode and Running).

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
	execID, err := c.createExec(ctx, container, cmd, opts.TTY)
	if err != nil {
		return nil, err
	}
	conn, reader, err := c.startExec(ctx, execID, opts.TTY)
	if err != nil {
		return nil, err
	}
	if opts.TTY && (opts.Cols > 0 || opts.Rows > 0) {
		if err := c.resizeExec(ctx, execID, opts.Cols, opts.Rows); err != nil {
			_ = conn.Close()
			return nil, err
		}
	}
	pr, pw := io.Pipe()
	s := &execStream{
		conn:   conn,
		read:   reader,
		pr:     pr,
		pw:     pw,
		execID: execID,
		client: c,
		done:   make(chan error, 1),
	}
	go func() { s.done <- pumpExecStream(s.read, pw, opts.TTY) }()
	return s, nil
}

// createExec registers the exec and returns its id.
func (c *Client) createExec(ctx context.Context, container string, cmd []string, tty bool) (string, error) {
	body, err := json.Marshal(map[string]any{
		"Cmd":          cmd,
		"AttachStdin":  true,
		"AttachStdout": true,
		"AttachStderr": true,
		"Tty":          tty,
	})
	if err != nil {
		return "", fmt.Errorf("encode exec create: %w", err)
	}
	resp, err := c.post(ctx, "/libpod/containers/"+url.PathEscape(container)+"/exec", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("create exec in %s: %w", container, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("create exec in %s: status %d: %s", container, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var result struct {
		ID string `json:"Id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("decode exec create for %s: %w", container, err)
	}
	if result.ID == "" {
		return "", fmt.Errorf("create exec in %s: empty exec id", container)
	}
	return result.ID, nil
}

// startExec starts the exec and takes over the connection that carries its
// streams. http.Client cannot hand the connection back, so the request is
// written on a raw unix-socket connection: podman answers a real 200 header
// block and then hijacks the connection, which is exactly what this reads.
// The returned reader is the hijacked stream (it may already hold buffered
// bytes); the conn is the same connection, for stdin writes and closing.
func (c *Client) startExec(ctx context.Context, execID string, tty bool) (net.Conn, io.Reader, error) {
	if c.socketPath == "" {
		return nil, nil, errors.New("podman socket not configured")
	}
	dialer := net.Dialer{}
	conn, err := dialer.DialContext(ctx, "unix", c.socketPath)
	if err != nil {
		return nil, nil, fmt.Errorf("dial podman socket: %w", err)
	}
	body, err := json.Marshal(map[string]any{"Detach": false, "Tty": tty})
	if err != nil {
		_ = conn.Close()
		return nil, nil, fmt.Errorf("encode exec start: %w", err)
	}
	req := "POST /v5.0.0/libpod/exec/" + execID + "/start HTTP/1.1\r\n" +
		"Host: podman\r\n" +
		"Content-Type: application/json\r\n" +
		"Content-Length: " + strconv.Itoa(len(body)) + "\r\n" +
		"\r\n"
	if _, err := conn.Write(append([]byte(req), body...)); err != nil {
		_ = conn.Close()
		return nil, nil, fmt.Errorf("start exec %s: write request: %w", execID, err)
	}
	br := bufio.NewReader(conn)
	status, err := readHTTPStatus(br)
	if err != nil {
		_ = conn.Close()
		return nil, nil, fmt.Errorf("start exec %s: read response: %w", execID, err)
	}
	if status != http.StatusOK && status != http.StatusSwitchingProtocols {
		respBody, _ := io.ReadAll(io.LimitReader(br, 4096))
		_ = conn.Close()
		return nil, nil, fmt.Errorf("start exec %s: status %d: %s", execID, status, strings.TrimSpace(string(respBody)))
	}
	return conn, br, nil
}

// readHTTPStatus reads the status line and the header block of an HTTP
// response and returns the status code. The reader is left positioned at
// the first body byte.
func readHTTPStatus(br *bufio.Reader) (int, error) {
	line, err := br.ReadString('\n')
	if err != nil {
		return 0, err
	}
	parts := strings.SplitN(strings.TrimSpace(line), " ", 3)
	if len(parts) < 2 {
		return 0, fmt.Errorf("malformed status line %q", line)
	}
	code, err := strconv.Atoi(parts[1])
	if err != nil {
		return 0, fmt.Errorf("malformed status code in %q", line)
	}
	for {
		header, err := br.ReadString('\n')
		if err != nil {
			return 0, err
		}
		if header == "\r\n" || header == "\n" {
			break
		}
	}
	return code, nil
}

// resizeExec sets the terminal size of a TTY exec session.
func (c *Client) resizeExec(ctx context.Context, execID string, cols, rows int) error {
	path := fmt.Sprintf("/libpod/exec/%s/resize?h=%d&w=%d", execID, rows, cols)
	resp, err := c.post(ctx, path, nil)
	if err != nil {
		return fmt.Errorf("resize exec %s: %w", execID, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("resize exec %s: status %d: %s", execID, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

// execStream is the open exec session.
type execStream struct {
	conn   net.Conn
	read   io.Reader
	pr     *io.PipeReader
	pw     *io.PipeWriter
	execID string
	client *Client
	done   chan error // the pump's end: nil on a clean stream end
	once   sync.Once
}

func (s *execStream) Read(p []byte) (int, error) { return s.pr.Read(p) }

func (s *execStream) Write(p []byte) (int, error) { return s.conn.Write(p) }

func (s *execStream) Resize(ctx context.Context, cols, rows int) error {
	return s.client.resizeExec(ctx, s.execID, cols, rows)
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
	resp, err := s.client.get(ctx, "/libpod/exec/"+s.execID+"/json")
	if err != nil {
		return 0, fmt.Errorf("inspect exec %s: %w", s.execID, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return 0, fmt.Errorf("inspect exec %s: status %d: %s", s.execID, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var result struct {
		ExitCode int `json:"ExitCode"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return 0, fmt.Errorf("decode exec inspect %s: %w", s.execID, err)
	}
	return result.ExitCode, nil
}

// Close closes stdin and the underlying connection, and releases the output
// pipe so a pump blocked writing it ends too. It is safe to call twice: the
// second call is a no-op.
func (s *execStream) Close() error {
	var err error
	s.once.Do(func() {
		err = s.conn.Close()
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
		err = pumpDemultiplexed(r, pw)
	}
	pw.CloseWithError(err)
	return err
}

func pumpDemultiplexed(r io.Reader, pw *io.PipeWriter) error {
	var hdr [8]byte
	for {
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		n := binary.BigEndian.Uint32(hdr[4:8])
		if _, err := io.CopyN(pw, r, int64(n)); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}

// ensure bufio stays referenced for the Hijack contract documentation.
var _ = bufio.NewReader
