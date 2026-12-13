// SPDX-License-Identifier: AGPL-3.0-only

package mcpwrapper

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/pkg/appclient"
	"github.com/bloud-os/bloud/pkg/configurator"
)

// TestPostStartAnnouncesUnreachableEndpoint pins the loud warning: when the
// endpoint never answers at all, PostStart names the fault and the target
// instead of failing quietly. An operator reading the log learns the wrapper
// is up to no use until the network path answers, without hunting for it.
func TestPostStartAnnouncesUnreachableEndpoint(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	closed := l.Addr().String()
	require.NoError(t, l.Close())

	var logs bytes.Buffer
	w := New(0, configurator.Deps{
		Logger: slog.New(slog.NewTextHandler(&logs, nil)),
		HTTP:   appclient.Factory{},
	}, Config{
		App:      "test-mcp",
		Node:     "apps-test-mcp",
		TokenKey: "httpToken",
		Probe: func(ctx context.Context, cl *appclient.Client, _ string) error {
			return cl.GET("/mcp").Wait(appclient.StatusIs(http.StatusOK)).Within(2 * time.Second).Do(ctx)
		},
	})
	w.SetBaseURL("http://" + closed)

	err = w.PostStart(context.Background(), nil)
	require.Error(t, err)
	require.Contains(t, logs.String(), "not reachable")
	require.Contains(t, logs.String(), closed)
}
