// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/pkg/authentik"
)

func testServerWithAuth(t *testing.T, ensure func() *AuthConfig) *Server {
	t.Helper()
	ref := newAuthRef(nil)
	ref.SetEnsure(ensure)
	return &Server{
		authConfig: ref,
		logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

// A first convergence pass can finish before Authentik is up, and startup used
// to try the OIDC bootstrap exactly once. The retry is what makes a late
// identity provider recoverable: login comes back without a process restart.
func TestServer_RetryAuth_RecoversWhenTheProviderComesUpLate(t *testing.T) {
	var attempts atomic.Int32
	srv := testServerWithAuth(t, func() *AuthConfig {
		if attempts.Add(1) < 3 {
			return nil
		}
		return &AuthConfig{OIDCConfig: &authentik.OIDCConfig{ClientID: "bloud"}}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	srv.RetryAuth(ctx, time.Millisecond)

	assert.True(t, srv.AuthReady(), "the third attempt initialized auth")
	assert.EqualValues(t, 3, attempts.Load(), "the loop stops as soon as auth is ready")
}

// And it has to stop on shutdown rather than retry forever in a process that is
// going away.
func TestServer_RetryAuth_StopsOnShutdown(t *testing.T) {
	srv := testServerWithAuth(t, func() *AuthConfig { return nil })

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		srv.RetryAuth(ctx, time.Millisecond)
		close(done)
	}()

	require.Eventually(t, func() bool { return !srv.AuthReady() }, time.Second, time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("RetryAuth did not stop when the process context was cancelled")
	}
}

// AuthReady is the question the retry loop and the dev fast gate both ask, so it
// has to be answerable before any auth exists.
func TestServer_AuthReady_NilAuthHandle(t *testing.T) {
	srv := &Server{}
	assert.False(t, srv.AuthReady(), "a server with no auth handle is not ready")
	srv.InitAuth() // must not panic
}

// Startup asks for the OIDC bootstrap when the first pass lands, and the retry
// loop asks on a timer, so the two can coincide. The provider calls behind the
// factory are read-then-create, so two concurrent callers would make the loser's
// create fail with a duplicate. The factory must therefore never run twice at
// once.
func TestAuthRef_EnsureSerializesTheFactory(t *testing.T) {
	var inFlight, maxInFlight atomic.Int32
	ref := newAuthRef(nil)
	ref.SetEnsure(func() *AuthConfig {
		now := inFlight.Add(1)
		for {
			peak := maxInFlight.Load()
			if now <= peak || maxInFlight.CompareAndSwap(peak, now) {
				break
			}
		}
		time.Sleep(2 * time.Millisecond)
		inFlight.Add(-1)
		return &AuthConfig{OIDCConfig: &authentik.OIDCConfig{ClientID: "bloud"}}
	})

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ref.Ensure()
		}()
	}
	wg.Wait()

	assert.EqualValues(t, 1, maxInFlight.Load(), "the init factory must never run concurrently")
	assert.True(t, ref.Get() != nil, "a successful run still publishes the config")
}
