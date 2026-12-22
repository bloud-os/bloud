// SPDX-License-Identifier: AGPL-3.0-only

package immichmcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/pkg/appclient"
	"github.com/bloud-os/bloud/pkg/bindings"
	"github.com/bloud-os/bloud/pkg/configurator"
)

// fakeSecrets is the in-memory secrets provider both nodes' passes need.
type fakeSecrets struct {
	mu     sync.Mutex
	values map[string]string
}

func newFakeSecrets() *fakeSecrets {
	return &fakeSecrets{values: map[string]string{}}
}

func (s *fakeSecrets) GenerateAppAdminPassword(string) (string, error) {
	return "bootstrap-password", nil
}
func (s *fakeSecrets) GetAppSecret(_, key string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.values[key]
}
func (s *fakeSecrets) SetAppSecret(_, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.values[key] = value
	return nil
}
func (s *fakeSecrets) SetAppContractValue(_, _, _, _ string) error { return nil }
func (s *fakeSecrets) GetAppContractValue(_, _, _ string) string   { return "" }
func (s *fakeSecrets) DeleteAppSecrets(string) error               { return nil }

// boundState is the AppState the wrapper needs to render its real config: an
// installed Immich publishing its address and its API key.
func boundState(t *testing.T, dataDir, apiKey string) *configurator.AppState {
	t.Helper()
	return &configurator.AppState{
		DataPath:      dataDir,
		BloudDataPath: t.TempDir(),
		Integrations: bindings.Integrations{
			AppAPIs: []bindings.AppAPIBinding{
				{
					ProviderRef: bindings.ProviderRef{
						App:       "immich",
						Installed: true,
						BaseURL:   "http://apps-immich-server:2283",
					},
					Username: "bloud-bootstrap-admin",
					Password: bindings.Secret(apiKey),
				},
			},
		},
	}
}

// --- server node ---

// TestPreStartWritesTheEnvFile covers the server node's whole pass: the two
// resolved values land in the env file, the data directory is writable, and a
// second pass asks for no recreate.
func TestPreStartWritesTheEnvFile(t *testing.T) {
	secrets := newFakeSecrets()
	c := NewConfigurator(0, configurator.Deps{Secrets: secrets})
	state := boundState(t, t.TempDir(), "immich-api-key-1")

	first, err := c.PreStart(context.Background(), state)
	require.NoError(t, err)
	require.True(t, first.RestartNeeded)

	content, err := os.ReadFile(filepath.Join(state.DataPath, configDir, envFileName))
	require.NoError(t, err)
	require.Contains(t, string(content), "IMMICH_BASE_URL='http://apps-immich-server:2283'")
	require.Contains(t, string(content), "IMMICH_API_KEY='immich-api-key-1'")

	info, err := os.Stat(filepath.Join(state.DataPath, dataDirName))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(dataDirPerm), info.Mode().Perm(), "the /data mount must be writable by the container's uid")

	second, err := c.PreStart(context.Background(), state)
	require.NoError(t, err)
	require.False(t, second.RestartNeeded, "a steady-state pass must be a read-only diff")
}

// TestPreStartWithoutABindingWritesAbsentVariables pins the "not ready" shape:
// an unresolved binding is an absent variable, never an empty one, because the
// image reads an absent IMMICH_API_KEY as a configuration to report and an
// empty one as a credential to try.
func TestPreStartWithoutABindingWritesAbsentVariables(t *testing.T) {
	c := NewConfigurator(0, configurator.Deps{Secrets: newFakeSecrets()})
	state := &configurator.AppState{DataPath: t.TempDir(), BloudDataPath: t.TempDir()}

	_, err := c.PreStart(context.Background(), state)
	require.NoError(t, err)

	content, err := os.ReadFile(filepath.Join(state.DataPath, configDir, envFileName))
	require.NoError(t, err)
	require.NotContains(t, string(content), envURLKey)
	require.NotContains(t, string(content), envAPIKeyKey)
}

// TestPreStartMintsTheBearerOnce: the gate compares the bearer, so it must
// exist before the gate's first render, and a mint per pass would restart the
// gate every reconciliation cycle.
func TestPreStartMintsTheBearerOnce(t *testing.T) {
	secrets := newFakeSecrets()
	c := NewConfigurator(0, configurator.Deps{Secrets: secrets})
	state := boundState(t, t.TempDir(), "immich-api-key-1")

	_, err := c.PreStart(context.Background(), state)
	require.NoError(t, err)
	bearer := secrets.GetAppSecret(appName, httpTokenKey)
	require.NotEmpty(t, bearer)

	_, err = c.PreStart(context.Background(), state)
	require.NoError(t, err)
	require.Equal(t, bearer, secrets.GetAppSecret(appName, httpTokenKey),
		"the bearer must be stable across passes")
}

// TestPreStartRefusesAnUnquotableValue: a file whose quoting no longer means
// what it says is worse than no file.
func TestPreStartRefusesAnUnquotableValue(t *testing.T) {
	c := NewConfigurator(0, configurator.Deps{Secrets: newFakeSecrets()})
	state := boundState(t, t.TempDir(), "immich-api-key-1")
	state.Integrations.AppAPIs[0].Password = "bad'\nvalue"

	_, err := c.PreStart(context.Background(), state)
	require.Error(t, err)
}

// --- gate node ---

// TestRenderNginxConfigIsDefaultDeny pins the properties the gate is for: the
// bearer comparison, no route to the server on any other path, and the one
// canonical Host header the image's DNS-rebinding check accepts.
func TestRenderNginxConfigIsDefaultDeny(t *testing.T) {
	conf, err := renderNginxConfig("bearer-value")
	require.NoError(t, err)

	require.Contains(t, conf, `if ($http_authorization != "Bearer bearer-value") { return 401; }`)
	require.Contains(t, conf, "location = /mcp {")
	require.Contains(t, conf, "location / { return 404; }")
	require.NotContains(t, conf, "rewrite")
	// The proxy target is the server container by name, and the Host header is
	// that same name with the port, which is the one non-loopback host the
	// metadata allows.
	require.Contains(t, conf, "set $immich_mcp_upstream apps-immich-mcp;")
	require.Contains(t, conf, "proxy_set_header Host apps-immich-mcp:8626;")
	// The placeholder the container's entrypoint substitutes at start.
	require.Contains(t, conf, "resolver @RESOLVER@ valid=10s ipv6=off;")
	// A streamable-HTTP response is a held-open stream: buffering it would hold
	// the response until the upstream finished, which is never.
	require.Contains(t, conf, "proxy_buffering off;")
}

// TestRenderNginxConfigLockedHasNoRoute: before the bearer exists the gate
// must refuse rather than proxy. Rendering the comparison with an empty bearer
// would match nothing and serve everything, which is the one configuration
// worse than refusing.
func TestRenderNginxConfigLockedHasNoRoute(t *testing.T) {
	conf, err := renderNginxConfig("")
	require.NoError(t, err)
	require.NotContains(t, conf, "proxy_pass")
	require.Contains(t, conf, "location = /mcp { return 401; }")
}

// TestRenderNginxConfigRefusesAnUnsafeBearer: the bearer is generated as
// base64url, so anything else means the config would mean something other than
// what the value says.
func TestRenderNginxConfigRefusesAnUnsafeBearer(t *testing.T) {
	_, err := renderNginxConfig(`bearer"; drop`)
	require.Error(t, err)
}

// TestGatePreStartWritesAndSettles covers the gate node's own pass: the config
// lands with the bearer the server node minted, and a second pass asks for no
// recreate.
func TestGatePreStartWritesAndSettles(t *testing.T) {
	secrets := newFakeSecrets()
	require.NoError(t, secrets.SetAppSecret(appName, httpTokenKey, "bearer-value"))
	c := NewGateConfigurator(0, configurator.Deps{Secrets: secrets})
	state := boundState(t, t.TempDir(), "immich-api-key-1")

	first, err := c.PreStart(context.Background(), state)
	require.NoError(t, err)
	require.True(t, first.RestartNeeded)

	conf, err := os.ReadFile(filepath.Join(state.DataPath, configDir, "nginx.conf"))
	require.NoError(t, err)
	require.Contains(t, string(conf), "Bearer bearer-value")

	second, err := c.PreStart(context.Background(), state)
	require.NoError(t, err)
	require.False(t, second.RestartNeeded)
}

// TestGatePostStartIsQuietWhileLocked: a gate with no bearer is deliberately
// locked, and that state is a no-op rather than an error: the next pass retries
// once the credential exists. The probe must not dial while locked.
func TestGatePostStartIsQuietWhileLocked(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)

	gate := NewGateConfigurator(0, configurator.Deps{Secrets: newFakeSecrets(), HTTP: appclient.Factory{}})
	gate.SetBaseURL(srv.URL)

	require.NoError(t, gate.PostStart(context.Background(), nil))
}

// TestPreStartRewritesWhenTheKeyChanges is the convergence path an operator
// key save takes: the pass that renders the old key wrote the file and
// recreated the container, the save changes what the binding carries, and the
// next pass rewrites the env file with the new key because the bytes changed.
// The pass after that is a read-only diff: same binding, same file, no
// restart. No reinstall is involved at any step.
func TestPreStartRewritesWhenTheKeyChanges(t *testing.T) {
	c := NewConfigurator(0, configurator.Deps{Secrets: newFakeSecrets()})
	dataDir := t.TempDir()

	first, err := c.PreStart(context.Background(), boundState(t, dataDir, "minted-bootstrap-admin-key"))
	require.NoError(t, err)
	require.True(t, first.RestartNeeded)

	// The operator's saved key reaches the binding on the next pass.
	second, err := c.PreStart(context.Background(), boundState(t, dataDir, "operator-key"))
	require.NoError(t, err)
	require.True(t, second.RestartNeeded, "changed bytes recreate the container")

	content, err := os.ReadFile(filepath.Join(dataDir, configDir, envFileName))
	require.NoError(t, err)
	require.Contains(t, string(content), "IMMICH_API_KEY='operator-key'")
	require.NotContains(t, string(content), "minted-bootstrap-admin-key")

	third, err := c.PreStart(context.Background(), boundState(t, dataDir, "operator-key"))
	require.NoError(t, err)
	require.False(t, third.RestartNeeded, "a steady-state pass writes no bytes and asks for no restart")
}
