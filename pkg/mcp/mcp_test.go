// SPDX-License-Identifier: AGPL-3.0-only

package mcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/bloud-os/bloud/pkg/appclient"
)

// TestProbeStreamedHandshakeWithoutEOF pins the shape a streamable-HTTP
// server uses and the probe must survive: the initialize answer arrives as an
// SSE frame, then the server keeps the stream open for later notifications.
// Waiting for the body to reach EOF would sit on the request deadline forever
// and a healthy server would never be reported ready.
func TestProbeStreamedHandshakeWithoutEOF(t *testing.T) {
	held := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("event: message\n" +
			`data: {"jsonrpc":"2.0","id":1,"result":{"serverInfo":{"name":"held-open"}}}` + "\n\n"))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		<-held
	}))
	defer srv.Close()
	defer close(held)

	cl := appclient.New(appclient.Spec{Name: "probe", BaseURL: srv.URL})
	cl.WithSleeper(func(time.Duration) {})

	start := time.Now()
	if err := Probe(context.Background(), cl, "/mcp", "", 5*time.Second); err != nil {
		t.Fatalf("Probe against a server that holds the stream open: %v", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("Probe took %v; it must return when the frame lands, not when the stream closes", elapsed)
	}
}

// TestProbeBareJSONAnswer is the other legal answer shape: one JSON body,
// then the connection ends. The probe must read it exactly as before.
func TestProbeBareJSONAnswer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"serverInfo":{"name":"bare"}}}`))
	}))
	defer srv.Close()

	cl := appclient.New(appclient.Spec{Name: "probe", BaseURL: srv.URL})
	if err := Probe(context.Background(), cl, "/mcp", "", 5*time.Second); err != nil {
		t.Fatalf("Probe against a bare-JSON server: %v", err)
	}
}

// TestProbeNeverAnsweringFailsAtTheDeadline is the timeout path: a server
// that accepts the connection and never sends an answer must still fail the
// probe at the declared budget, not hang past it.
func TestProbeNeverAnsweringFailsAtTheDeadline(t *testing.T) {
	held := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		<-held
	}))
	defer srv.Close()
	defer close(held)

	cl := appclient.New(appclient.Spec{Name: "probe", BaseURL: srv.URL, Timeout: 300 * time.Millisecond})
	cl.WithSleeper(func(time.Duration) {})

	start := time.Now()
	err := Probe(context.Background(), cl, "/mcp", "", 2*time.Second)
	if err == nil {
		t.Fatal("Probe against a server that never answers must fail")
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("Probe took %v; the deadline path must not outlive the budget by much", elapsed)
	}
}

// TestProbePresentsTheBearer is the regression guard for a failure a live
// install actually hit: the server came up healthy while every probe was
// refused with 401, because the probe sent no credential and the server
// enforces one. A green node every consumer is about to be refused by is worse
// than a red one.
func TestProbePresentsTheBearer(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("event: message\ndata: {\"result\":{\"serverInfo\":{\"name\":\"mcp\",\"version\":\"1\"}},\"jsonrpc\":\"2.0\",\"id\":1}\n\n"))
	}))
	defer srv.Close()

	cl := appclient.New(appclient.Spec{Name: "probe", BaseURL: srv.URL})
	if err := Probe(context.Background(), cl, "/mcp", "the-bearer", 5*time.Second); err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if gotAuth != "Bearer the-bearer" {
		t.Fatalf("Authorization = %q, want Bearer the-bearer", gotAuth)
	}
}

// TestProbeSendsNoAuthHeaderWithoutABearer pins the other half: an empty
// bearer sends no header, and the probe fails rather than promoting a server
// that is refusing everything.
func TestProbeSendsNoAuthHeaderWithoutABearer(t *testing.T) {
	var gotAuth string
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		gotAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"error":{"code":-32001,"message":"Unauthorized"}}`))
	}))
	defer srv.Close()

	cl := appclient.New(appclient.Spec{Name: "probe", BaseURL: srv.URL})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if err := Probe(ctx, cl, "/mcp", "", 2*time.Second); err == nil {
		t.Fatal("Probe without a bearer must fail against a server that refuses it")
	}
	if gotAuth != "" {
		t.Fatalf("Authorization = %q, want empty", gotAuth)
	}
	if calls <= 1 {
		t.Fatalf("calls = %d, want retries", calls)
	}
}
