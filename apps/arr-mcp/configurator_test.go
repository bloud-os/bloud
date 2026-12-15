// SPDX-License-Identifier: AGPL-3.0-only

package arrmcp

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/bloud-os/bloud/pkg/appclient"
	"github.com/bloud-os/bloud/pkg/bindings"
	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/stretchr/testify/require"
)

// fakeSecrets implements configurator.AppSecretsProvider with an in-memory
// map, so PreStart's mint-and-persist flow can be observed.
type fakeSecrets struct {
	values map[string]string
}

func newFakeSecrets() *fakeSecrets {
	return &fakeSecrets{values: map[string]string{}}
}

func (f *fakeSecrets) GenerateAppAdminPassword(string) (string, error) { return "", nil }
func (f *fakeSecrets) GetAppSecret(_, key string) string               { return f.values[key] }
func (f *fakeSecrets) SetAppSecret(_, key, value string) error {
	f.values[key] = value
	return nil
}
func (f *fakeSecrets) SetAppContractValue(_, _, _, _ string) error { return nil }
func (f *fakeSecrets) GetAppContractValue(_, _, _ string) string   { return "" }
func (f *fakeSecrets) DeleteAppSecrets(string) error               { return nil }

func writeConfig(t *testing.T, c *Configurator, state *configurator.AppState) string {
	t.Helper()
	_, err := c.PreStart(context.Background(), state)
	require.NoError(t, err)
	content, err := os.ReadFile(filepath.Join(state.DataPath, configDir, configFileName))
	require.NoError(t, err)
	return string(content)
}

// TestPreStartUnboundIsOfflineAndIdempotent pins the unbound shape the
// conformance harness also exercises: no service bindings means the config is
// auth-only, written with no network, and a second pass reports no change.
func TestPreStartUnboundIsOfflineAndIdempotent(t *testing.T) {
	secrets := newFakeSecrets()
	c := NewConfigurator(0, configurator.Deps{Secrets: secrets})
	state := &configurator.AppState{DataPath: t.TempDir(), Integrations: bindings.Integrations{}}

	first, err := c.PreStart(context.Background(), state)
	require.NoError(t, err)
	require.True(t, first.RestartNeeded, "first write must recreate the container")

	second, err := c.PreStart(context.Background(), state)
	require.NoError(t, err)
	require.False(t, second.RestartNeeded, "steady-state PreStart must not ask for a recreate")

	content, err := os.ReadFile(filepath.Join(state.DataPath, configDir, configFileName))
	require.NoError(t, err)
	s := string(content)
	require.Contains(t, s, "username: bloud")
	require.Contains(t, s, "tier: write")
	require.Contains(t, s, "sha256:")
	require.Contains(t, s, "scrypt$")
	require.NotContains(t, s, "seerr:", "an unbound config writes no service blocks")

	require.NotEmpty(t, secrets.values[httpTokenKey], "the inbound bearer must be published")
	require.NotEmpty(t, secrets.values[uiPasswordKey], "the UI password must be held")
}

// TestPreStartRendersSeerr pins the one binding this app is built around: the
// request manager's address, the derived API key and the default user land in
// the config. The key is pre-seeded so the derive is skipped and PreStart
// stays offline.
func TestPreStartRendersSeerr(t *testing.T) {
	secrets := newFakeSecrets()
	secrets.values[seerrAPIKeyKey] = "derived-key"
	c := NewConfigurator(0, configurator.Deps{Secrets: secrets})
	state := &configurator.AppState{
		DataPath: t.TempDir(),
		Integrations: bindings.Integrations{
			RequestManagers: []bindings.RequestManagerBinding{{
				ProviderRef: bindings.ProviderRef{
					App: "seerr", Node: "apps-seerr", Port: 5055,
					BaseURL: "http://apps-seerr:5055", LocalURL: "http://localhost:5055",
					Installed: true,
				},
				Username: "bloud-bootstrap-admin",
				Password: "jellyfin-pw",
			}},
		},
	}

	s := writeConfig(t, c, state)
	require.Contains(t, s, "seerr:")
	require.Contains(t, s, "url: http://apps-seerr:5055")
	require.Contains(t, s, "api_key: derived-key")
	require.Contains(t, s, "default_user: bloud-bootstrap-admin")
}

// TestPreStartRendersPVRs pins the optional multi contract: whichever Servarrs
// are installed land under their own service key.
func TestPreStartRendersPVRs(t *testing.T) {
	c := NewConfigurator(0, configurator.Deps{Secrets: newFakeSecrets()})
	state := &configurator.AppState{
		DataPath: t.TempDir(),
		Integrations: bindings.Integrations{
			PVRs: []bindings.PVRBinding{
				{ProviderRef: bindings.ProviderRef{App: "radarr", Node: "apps-radarr", Port: 7878, BaseURL: "http://apps-radarr:7878", Installed: true}, APIKey: "radarr-key"},
				{ProviderRef: bindings.ProviderRef{App: "sonarr", Node: "apps-sonarr", Port: 8989, BaseURL: "http://apps-sonarr:8989", Installed: true}, APIKey: "sonarr-key"},
				{ProviderRef: bindings.ProviderRef{App: "lidarr", Node: "apps-lidarr", Port: 8686, BaseURL: "http://apps-lidarr:8686", Installed: true}, APIKey: "lidarr-key"},
			},
		},
	}

	s := writeConfig(t, c, state)
	require.Contains(t, s, "radarr:")
	require.Contains(t, s, "api_key: radarr-key")
	require.Contains(t, s, "sonarr:")
	require.Contains(t, s, "api_key: sonarr-key")
	require.Contains(t, s, "lidarr:")
	require.Contains(t, s, "api_key: lidarr-key")
}

// TestPreStartRendersProwlarr pins the indexer manager wiring. Without the
// service block the image answers `get_indexers` with an empty set and no
// degraded entry, so a harness reads "no indexers" about a stack that has a
// running Prowlarr.
func TestPreStartRendersProwlarr(t *testing.T) {
	c := NewConfigurator(0, configurator.Deps{Secrets: newFakeSecrets()})
	state := &configurator.AppState{
		DataPath: t.TempDir(),
		Integrations: bindings.Integrations{
			ProwlarrServers: []bindings.ProwlarrBinding{{
				ProviderRef: bindings.ProviderRef{
					App: "prowlarr", Node: "apps-prowlarr", Port: 9696,
					BaseURL: "http://apps-prowlarr:9696", Installed: true,
				},
				APIKey: "prowlarr-key",
			}},
		},
	}

	s := writeConfig(t, c, state)
	require.Contains(t, s, "prowlarr:")
	require.Contains(t, s, "url: http://apps-prowlarr:9696")
	require.Contains(t, s, "api_key: prowlarr-key")
	require.Contains(t, s, "safe_write: true")
}

// TestPreStartOmitsAnUninstalledProwlarr pins the absent shape: a provider the
// graph does not order gets no block, because the schema rejects a keyed
// service with no api_key.
func TestPreStartOmitsAnUninstalledProwlarr(t *testing.T) {
	c := NewConfigurator(0, configurator.Deps{Secrets: newFakeSecrets()})
	state := &configurator.AppState{
		DataPath: t.TempDir(),
		Integrations: bindings.Integrations{
			ProwlarrServers: []bindings.ProwlarrBinding{{
				ProviderRef: bindings.ProviderRef{App: "prowlarr", Installed: false},
			}},
		},
	}

	require.NotContains(t, writeConfig(t, c, state), "prowlarr:")
}

// TestPreStartSetsJellyfinDefaultUser pins that the media server's bootstrap
// admin becomes arr-mcp's jellyfin default_user, so the agent has an account to
// act as without the operator naming one by hand. The jellyfin key is
// pre-seeded, so the mint is skipped and PreStart stays offline.
func TestPreStartSetsJellyfinDefaultUser(t *testing.T) {
	secrets := newFakeSecrets()
	secrets.values[jellyfinAPIKeyKey] = "cached-key"
	c := NewConfigurator(0, configurator.Deps{Secrets: secrets})
	state := &configurator.AppState{
		DataPath: t.TempDir(),
		Integrations: bindings.Integrations{
			MediaServers: []bindings.MediaServerBinding{{
				ProviderRef: bindings.ProviderRef{
					App: "jellyfin", Node: "apps-jellyfin", Port: 8096,
					BaseURL: "http://apps-jellyfin:8096", LocalURL: "http://localhost:8096",
					Installed: true,
				},
				AdminUsername: "bloud-bootstrap-admin",
				AdminPassword: "pw",
			}},
		},
	}

	s := writeConfig(t, c, state)
	require.Contains(t, s, "jellyfin:")
	require.Contains(t, s, "url: http://apps-jellyfin:8096")
	require.Contains(t, s, "api_key: cached-key")
	require.Contains(t, s, "default_user: bloud-bootstrap-admin")
}

// TestPreStartGrantsSafeWritesOnly pins the write contract the harness depends
// on. arr-mcp gates a write twice, and refuses unless both gates allow it: the
// token's tier, and a per-service permissions block that defaults to all-false.
// Pinning only one of them would let the other drift back to "nothing works"
// unnoticed, which is exactly how a read-only default survives a change that
// meant to remove it.
//
// `write` plus safe_write is the pair that files and approves a request, adds a
// film, and starts a search. Destructive stays off: delete_media, delete_request
// and the queue tools need it, and nothing here should be able to lose a file.
func TestPreStartGrantsSafeWritesOnly(t *testing.T) {
	secrets := newFakeSecrets()
	secrets.values[seerrAPIKeyKey] = "derived-key"
	secrets.values[jellyfinAPIKeyKey] = "cached-key"
	c := NewConfigurator(0, configurator.Deps{Secrets: secrets})
	state := &configurator.AppState{
		DataPath: t.TempDir(),
		Integrations: bindings.Integrations{
			RequestManagers: []bindings.RequestManagerBinding{{
				ProviderRef: bindings.ProviderRef{App: "seerr", Node: "apps-seerr", Port: 5055, BaseURL: "http://apps-seerr:5055", Installed: true},
				Username:    "bloud-bootstrap-admin", Password: "jellyfin-pw",
			}},
			PVRs: []bindings.PVRBinding{
				{ProviderRef: bindings.ProviderRef{App: "radarr", Node: "apps-radarr", Port: 7878, BaseURL: "http://apps-radarr:7878", Installed: true}, APIKey: "radarr-key"},
			},
			MediaServers: []bindings.MediaServerBinding{{
				ProviderRef:   bindings.ProviderRef{App: "jellyfin", Node: "apps-jellyfin", Port: 8096, BaseURL: "http://apps-jellyfin:8096", Installed: true},
				AdminUsername: "bloud-bootstrap-admin", AdminPassword: "pw",
			}},
		},
	}

	s := writeConfig(t, c, state)
	require.Contains(t, s, "tier: write", "the token must carry the tier the safe writes need")
	// One block per wired service, and every wired service gets one: a service
	// left at the image's all-false default is a tool that refuses for a reason
	// nothing in the config explains.
	require.Equal(t, 3, strings.Count(s, "safe_write: true"), "every wired service must allow safe writes")
	require.Equal(t, 3, strings.Count(s, "destructive: false"), "every wired service must refuse destructive writes")
	require.NotContains(t, s, "destructive: true")
	require.NotContains(t, s, "tier: destructive")
}

// writeConfigFile parses the config at path, appends one raw token entry to
// auth.tokens, and writes it back. It builds the fixture through the YAML
// parser instead of string surgery, so the result is valid whatever indent
// style the renderer used.
func writeConfigFile(t *testing.T, path, tokenYAML string) {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal(data, &doc))
	var file struct {
		Auth struct {
			Tokens []yaml.Node `yaml:"tokens"`
		} `yaml:"auth"`
	}
	require.NoError(t, doc.Decode(&file))
	var extra yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(tokenYAML), &extra))
	if extra.Kind == yaml.DocumentNode && len(extra.Content) == 1 {
		extra = *extra.Content[0]
	}
	file.Auth.Tokens = append(file.Auth.Tokens, extra)
	out, err := yaml.Marshal(&file)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, out, 0o644))
}

// removeConfigToken parses the config at path, drops the token entry whose
// name matches, and writes it back. It goes through the YAML parser so the
// result stays valid whatever indent style the renderer used.
func removeConfigToken(t *testing.T, path, name string) {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal(data, &doc))
	var file struct {
		Auth struct {
			Tokens []yaml.Node `yaml:"tokens"`
		} `yaml:"auth"`
	}
	require.NoError(t, doc.Decode(&file))
	var kept []yaml.Node
	for _, tok := range file.Auth.Tokens {
		var probe struct {
			Name string `yaml:"name"`
		}
		if tok.Decode(&probe) == nil && probe.Name == name {
			continue
		}
		kept = append(kept, tok)
	}
	file.Auth.Tokens = kept
	out, err := yaml.Marshal(&file)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, out, 0o644))
}

// TestPreStartPreservesForeignTokens pins the credential-preservation rule:
// a token the operator minted in the config UI lives only in config.yaml, so a
// rewrite that dropped it would silently 401 every client holding it. The
// foreign token must survive PreStart byte-for-byte, including `expires`, a
// field configToken does not model, and the steady state must hold: a second
// pass with unchanged disk content reports no change.
func TestPreStartPreservesForeignTokens(t *testing.T) {
	secrets := newFakeSecrets()
	c := NewConfigurator(0, configurator.Deps{Secrets: secrets})
	state := &configurator.AppState{DataPath: t.TempDir(), Integrations: bindings.Integrations{}}

	// First pass mints the bearer and writes the auth-only config.
	_, err := c.PreStart(context.Background(), state)
	require.NoError(t, err)
	path := filepath.Join(state.DataPath, configDir, configFileName)

	// The operator mints a token in the config UI, with an expiry the
	// Bloud-side struct does not model.
	writeConfigFile(t, path, "name: operator-token\ntier: write\nhash: sha256:deadbeef\nexpires: 2027-01-01T00:00:00Z\n")

	// A binding change forces a rewrite; the foreign token must ride along.
	second, err := c.PreStart(context.Background(), state)
	require.NoError(t, err)
	require.True(t, second.RestartNeeded, "the rewrite must recreate the container")

	content, err := os.ReadFile(path)
	require.NoError(t, err)
	s := string(content)
	require.Contains(t, s, "name: operator-token")
	require.Contains(t, s, "expires: 2027-01-01T00:00:00Z", "a field configToken does not model must survive")
	require.Contains(t, s, "hash: sha256:deadbeef")
	require.Contains(t, s, "name: "+tokenName, "Bloud's own token must still be there")

	// Steady state: the carried token is now part of the desired bytes, so a
	// third pass with unchanged disk content asks for no recreate.
	third, err := c.PreStart(context.Background(), state)
	require.NoError(t, err)
	require.False(t, third.RestartNeeded, "a rewrite that preserves the file must reach steady state")
}

// TestPreStartReAppendsBloudToken pins the ownership boundary on Bloud's own
// entry: if the operator deleted it from the file, the next pass re-appends it
// from the secrets store, and a pass that finds it present does not duplicate
// it.
func TestPreStartReAppendsBloudToken(t *testing.T) {
	secrets := newFakeSecrets()
	c := NewConfigurator(0, configurator.Deps{Secrets: secrets})
	state := &configurator.AppState{DataPath: t.TempDir(), Integrations: bindings.Integrations{}}

	_, err := c.PreStart(context.Background(), state)
	require.NoError(t, err)
	path := filepath.Join(state.DataPath, configDir, configFileName)

	// The operator revokes Bloud's token in the UI and adds one of their own.
	// The next pass owns Bloud's credential lifecycle and re-appends it.
	removeConfigToken(t, path, tokenName)
	writeConfigFile(t, path, "name: operator-token\ntier: write\nhash: sha256:deadbeef\n")

	_, err = c.PreStart(context.Background(), state)
	require.NoError(t, err)
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	s := string(content)
	require.Equal(t, 1, strings.Count(s, "name: "+tokenName+"\n"), "the managed token must appear exactly once")
	require.Contains(t, s, "name: operator-token", "the foreign token still rides along")

	// And a pass that finds the managed token present does not duplicate it.
	_, err = c.PreStart(context.Background(), state)
	require.NoError(t, err)
	content, err = os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, 1, strings.Count(string(content), "name: "+tokenName+"\n"))
}

// TestPreStartWarnsWhenRewriteDropsAToken pins the defense-in-depth warn: a
// config file that cannot be parsed cannot be merged, and the rewrite that
// follows must name what it drops. The log carries the token name, never the
// hash or the value.
func TestPreStartWarnsWhenRewriteDropsAToken(t *testing.T) {
	secrets := newFakeSecrets()
	c := NewConfigurator(0, configurator.Deps{Secrets: secrets})
	state := &configurator.AppState{DataPath: t.TempDir(), Integrations: bindings.Integrations{}}

	var logs bytes.Buffer
	c.logger = slog.New(slog.NewTextHandler(&logs, nil))

	// A hand-edit that broke the YAML (a tab in the indentation is illegal):
	// the merge cannot read it, so the rewrite drops the token the file
	// carried.
	path := filepath.Join(state.DataPath, configDir, configFileName)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), configDirPerm))
	require.NoError(t, os.WriteFile(path, []byte("auth:\n\ttokens:\n  - name: broken-token\n    tier: write\n"), 0o644))

	_, err := c.PreStart(context.Background(), state)
	require.NoError(t, err, "an unparseable config must not wedge the node")

	require.Contains(t, logs.String(), "level=WARN", "the rewrite must warn")
	require.Contains(t, logs.String(), "could not be read", "the warn must name the unreadable file")

	// The rewrite still happened: the file is valid again and carries
	// Bloud's own token.
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Contains(t, string(content), "name: "+tokenName)
}

// TestScryptHashIsDeterministic pins the reason the salt is derived rather than
// random: a steady-state resync must write the same hash, or every pass would
// report a change and restart the container forever.
func TestScryptHashIsDeterministic(t *testing.T) {
	a, err := scryptHash("password")
	require.NoError(t, err)
	b, err := scryptHash("password")
	require.NoError(t, err)
	require.Equal(t, a, b)
	require.True(t, strings.HasPrefix(a, "scrypt$"), "hash must be scrypt$<salt>$<hash>")
}

func TestSha256TokenHash(t *testing.T) {
	h := sha256TokenHash("token")
	require.True(t, strings.HasPrefix(h, "sha256:"), "hash must be sha256:<hex>")
	require.Len(t, strings.TrimPrefix(h, "sha256:"), 64)
	require.NotEqual(t, sha256TokenHash("a"), sha256TokenHash("b"))
}

// sseMessage writes one server-sent-events message, the framing arr-mcp uses
// for every JSON-RPC answer.
func sseMessage(w http.ResponseWriter, payload string) {
	w.Header().Set("Content-Type", "text/event-stream")
	_, _ = w.Write([]byte("event: message\ndata: " + payload + "\n\n"))
}

// TestPostStartToleratesStatelessServer pins the behaviour the first live
// install caught: arr-mcp answers `initialize` with no Mcp-Session-Id header.
// A probe that required a session id fails against the real server, so this
// fake refuses to issue one and PostStart must still converge.
func TestPostStartToleratesStatelessServer(t *testing.T) {
	secrets := newFakeSecrets()
	secrets.values[seerrAPIKeyKey] = "derived-key"
	c := NewConfigurator(0, configurator.Deps{Secrets: secrets, HTTP: appclient.Factory{}})
	state := &configurator.AppState{
		DataPath: t.TempDir(),
		Integrations: bindings.Integrations{
			RequestManagers: []bindings.RequestManagerBinding{{
				ProviderRef: bindings.ProviderRef{
					App: "seerr", Node: "apps-seerr", Port: 5055,
					BaseURL: "http://apps-seerr:5055", LocalURL: "http://localhost:5055",
					Installed: true,
				},
				Username: "bloud-bootstrap-admin",
				Password: "jellyfin-pw",
			}},
		},
	}
	_, err := c.PreStart(t.Context(), state)
	require.NoError(t, err)
	bearer := c.currentBearer()
	require.NotEmpty(t, bearer)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != mcpEndpoint {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+bearer {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		body := string(raw)
		switch {
		case strings.Contains(body, `"initialize"`):
			// No session header on purpose: stateless, the mode arr-mcp runs.
			sseMessage(w, `{"jsonrpc":"2.0","id":1,"result":{"serverInfo":{"name":"arr-mcp","version":"1.41.1"}}}`)
		case strings.Contains(body, `"notifications/initialized"`):
			w.WriteHeader(http.StatusAccepted)
		case strings.Contains(body, `"tools/call"`):
			sseMessage(w, `{"jsonrpc":"2.0","id":2,"result":{"content":[{"type":"text","text":"All 1 configured service(s) healthy."}],"structuredContent":{"services":[{"ok":true,"service":"seerr"}],"degraded":[]}}}`)
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(srv.Close)
	c.SetBaseURL(srv.URL)

	require.NoError(t, c.PostStart(t.Context(), state))
}

// TestPostStartPassesWithNothingWired pins that an arr-mcp installed without
// Seerr (or any provider) still converges: the handshake proves the server is
// serving, and get_stack_health answering with an empty services list is a valid
// empty state, not a fault.
func TestPostStartPassesWithNothingWired(t *testing.T) {
	secrets := newFakeSecrets()
	c := NewConfigurator(0, configurator.Deps{Secrets: secrets, HTTP: appclient.Factory{}})
	state := &configurator.AppState{DataPath: t.TempDir()}
	_, err := c.PreStart(t.Context(), state)
	require.NoError(t, err)
	bearer := c.currentBearer()
	require.NotEmpty(t, bearer)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != mcpEndpoint {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+bearer {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		body := string(raw)
		switch {
		case strings.Contains(body, `"initialize"`):
			sseMessage(w, `{"jsonrpc":"2.0","id":1,"result":{"serverInfo":{"name":"arr-mcp","version":"1.41.1"}}}`)
		case strings.Contains(body, `"notifications/initialized"`):
			w.WriteHeader(http.StatusAccepted)
		case strings.Contains(body, `"tools/call"`):
			sseMessage(w, `{"jsonrpc":"2.0","id":2,"result":{"content":[{"type":"text","text":"No configured services."}],"structuredContent":{"services":[],"degraded":[]}}}`)
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(srv.Close)
	c.SetBaseURL(srv.URL)

	require.NoError(t, c.PostStart(t.Context(), state))
}

// TestOpenSessionAgainstHeldOpenStreams pins the streamable-HTTP behavior an
// EOF read breaks: the server answers both `initialize` and
// `notifications/initialized` with an SSE stream and keeps it open, because
// the stream carries later notifications. A client that waits for a response
// body to reach EOF blocks on the request deadline even though every step of
// the handshake already succeeded.
func TestOpenSessionAgainstHeldOpenStreams(t *testing.T) {
	held := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != mcpEndpoint {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		body := string(raw)
		switch {
		case strings.Contains(body, `"initialize"`):
			w.Header().Set(sessionHeader, "sess-held")
			sseMessage(w, `{"jsonrpc":"2.0","id":1,"result":{"serverInfo":{"name":"arr-mcp","version":"1.41.1"}}}`)
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			<-held
		case strings.Contains(body, `"notifications/initialized"`):
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(": keepalive\n\n"))
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			<-held
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(held) })

	api := newAPI(appclient.Factory{}, func() string { return srv.URL })

	start := time.Now()
	session, err := api.openSession(t.Context(), "the-bearer")
	require.NoError(t, err)
	require.Equal(t, "sess-held", session)
	require.Less(t, time.Since(start), 2*time.Second,
		"openSession must return when each answer lands, not when a held-open stream closes")
}
