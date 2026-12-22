// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

// The credentialed CORS allowlist for the Vite dev server and the local e2e
// origins is a development-mode switch (BLOUD_DEV_CORS). A page on the
// machine with the session cookie must not be able to read the API from an
// arbitrary localhost origin in a production install, and go-chi/cors treats
// an empty AllowedOrigins list as "allow every origin", so production installs
// no CORS middleware at all.

const publicAddr = "203.0.113.9:5555"

func TestCORS_ProductionRejectsLocalhostOrigins(t *testing.T) {
	server := newAuthTestServer(t, nil)

	for _, origin := range []string{"http://localhost:5173", "http://localhost:8080"} {
		w := do(t, server, http.MethodGet, "/api/health", publicAddr,
			map[string]string{"Origin": origin})
		require.Equal(t, http.StatusOK, w.Code, "the route itself still answers")
		require.Empty(t, w.Header().Get("Access-Control-Allow-Origin"),
			"production must not grant the dev origin %s", origin)
		require.Empty(t, w.Header().Get("Access-Control-Allow-Credentials"),
			"production must not allow credentialed cross-origin requests from %s", origin)
	}
}

func TestCORS_DevOriginsOnlyInDevMode(t *testing.T) {
	server := newAuthTestServer(t, func(c *ServerConfig) { c.DevCORS = true })

	for _, origin := range []string{"http://localhost:5173", "http://localhost:8080"} {
		w := do(t, server, http.MethodGet, "/api/health", publicAddr,
			map[string]string{"Origin": origin})
		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, origin, w.Header().Get("Access-Control-Allow-Origin"),
			"dev mode keeps the Vite and e2e origins")
		require.Equal(t, "true", w.Header().Get("Access-Control-Allow-Credentials"))
	}

	// Dev mode widens nothing else: an unrelated origin gets no grant.
	w := do(t, server, http.MethodGet, "/api/health", publicAddr,
		map[string]string{"Origin": "https://evil.example"})
	require.Empty(t, w.Header().Get("Access-Control-Allow-Origin"),
		"dev mode must not become allow-all")
}
