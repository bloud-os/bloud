// SPDX-License-Identifier: AGPL-3.0-only

package appclient

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// closedAddress returns an address on this host that refuses connections:
// a listener that was opened and closed again.
func closedAddress(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := l.Addr().String()
	require.NoError(t, l.Close())
	return addr
}

// A refused dial never reached the server, so the failure is an
// *UnreachableError. The wrapped transport error keeps the request
// coordinates and the transient classification the retry machinery uses.
func TestDialRefusalIsUnreachable(t *testing.T) {
	c := New(Spec{Name: "probe", BaseURL: "http://" + closedAddress(t)})
	_, err := c.GET("/mcp").NoRetry().Do(context.Background())
	require.Error(t, err)
	require.True(t, IsUnreachable(err), "a refused dial must classify as unreachable: %v", err)
	var he *HTTPError
	require.ErrorAs(t, err, &he)
	require.Equal(t, 0, he.Status)
	require.True(t, he.IsTransient(), "a refused dial is still retried")
}

// A server that answered, even with a failure, is not unreachable: the
// target was reached, so the fault is the answer, not the path to it.
func TestAnsweredFailureIsNotUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := New(Spec{Name: "probe", BaseURL: srv.URL})
	_, err := c.GET("/mcp").NoRetry().Do(context.Background())
	require.Error(t, err)
	require.False(t, IsUnreachable(err))
}

func TestIsDialPhase(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"dial timeout", &net.OpError{Op: "dial", Err: os.ErrDeadlineExceeded}, true},
		{"dial refused", &net.OpError{Op: "dial", Err: errors.New("connection refused")}, true},
		{"dns failure", &net.DNSError{Err: "no such host"}, true},
		{"read failure after the connection was made", &net.OpError{Op: "read", Err: os.ErrDeadlineExceeded}, false},
		{"cancelled context", context.Canceled, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, isDialPhase(tt.err))
		})
	}
}

// The classification must survive the wait's terminal error: a readiness
// probe that never reached its server fails with the typed fault, so the
// caller (a PostStart, say) can announce it. The terminal message keeps its
// shape: the last error is named, the cause comes last.
func TestWaitTerminalKeepsUnreachable(t *testing.T) {
	c := New(Spec{Name: "probe", BaseURL: "http://" + closedAddress(t)})
	c.WithSleeper(func(time.Duration) { time.Sleep(10 * time.Millisecond) })

	err := c.GET("/mcp").
		Wait(StatusIs(http.StatusOK)).
		Within(500 * time.Millisecond).
		Do(context.Background())
	require.Error(t, err)
	require.True(t, IsUnreachable(err), "the wait terminal error must keep the classification: %v", err)
	msg := err.Error()
	require.Contains(t, msg, "wait GET /mcp did not become ready after")
	require.Contains(t, msg, "(last error:")
	require.Contains(t, msg, "): deadline exceeded")
}
