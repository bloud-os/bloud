// SPDX-License-Identifier: AGPL-3.0-only

package podman

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/containers/podman/v5/pkg/bindings"
)

// requestTimeout bounds one non-streaming Podman API request.
const requestTimeout = 30 * time.Second

// connect returns a context that carries the lazily built bindings connection
// for the client's socket, with the caller's cancellation and deadline kept.
func (c *Client) connect(ctx context.Context) (context.Context, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		connCtx, err := c.newConnection(ctx)
		if err != nil {
			return nil, err
		}
		c.conn = connCtx
	}
	return mergedContext{Context: ctx, values: c.conn}, nil
}

// newConnection opens a bindings connection to the socket. The bindings package
// pings the socket on connect and reports the server API version.
func (c *Client) newConnection(ctx context.Context) (context.Context, error) {
	if c.socketPath == "" {
		return nil, errors.New("podman socket not configured")
	}
	connCtx, err := bindings.NewConnection(ctx, "unix://"+c.socketPath)
	if err != nil {
		return nil, fmt.Errorf("connect to podman socket %s: %w", c.socketPath, err)
	}
	conn, err := bindings.GetClient(connCtx)
	if err != nil {
		return nil, err
	}
	conn.Client.Timeout = requestTimeout
	return connCtx, nil
}

// streamConnection opens a dedicated bindings connection with no request
// timeout, for calls that stream until the caller's context ends, such as an
// image pull.
func (c *Client) streamConnection(ctx context.Context) (*bindings.Connection, error) {
	if c.socketPath == "" {
		return nil, errors.New("podman socket not configured")
	}
	connCtx, err := bindings.NewConnection(ctx, "unix://"+c.socketPath)
	if err != nil {
		return nil, fmt.Errorf("connect to podman socket %s: %w", c.socketPath, err)
	}
	return bindings.GetClient(connCtx)
}

// mergedContext keeps the caller's cancellation and deadline while exposing
// the connection values the bindings package stored on the client's context.
type mergedContext struct {
	context.Context
	values context.Context
}

func (m mergedContext) Value(key any) any {
	if v := m.values.Value(key); v != nil {
		return v
	}
	return m.Context.Value(key)
}

// isNotFound reports whether the Podman API answered 404.
func isNotFound(err error) bool {
	code, codeErr := bindings.CheckResponseCode(err)
	return codeErr == nil && code == http.StatusNotFound
}
