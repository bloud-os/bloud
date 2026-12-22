// SPDX-License-Identifier: AGPL-3.0-only

package immich

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/bloud-os/bloud/pkg/appclient"
	"github.com/bloud-os/bloud/pkg/configurator"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
}

func TestEnsureMountMarkers_CreatesAllFoldersAndMarkers(t *testing.T) {
	dataPath := t.TempDir()

	require.NoError(t, ensureMountMarkers(dataPath, quietLogger()))

	for _, folder := range mountFolders {
		marker := filepath.Join(dataPath, "upload", folder, ".immich")
		info, err := os.Stat(marker)
		require.NoError(t, err, "marker for %s must exist", folder)
		assert.False(t, info.IsDir(), "marker for %s must be a file", folder)
		content, err := os.ReadFile(marker)
		require.NoError(t, err)
		assert.NotEmpty(t, content, "marker for %s must carry content", folder)
	}
}

func TestEnsureMountMarkers_IsIdempotent(t *testing.T) {
	dataPath := t.TempDir()
	logger := quietLogger()

	require.NoError(t, ensureMountMarkers(dataPath, logger))

	// First markers' content must survive a second run (the server may have
	// recorded the check as passed; only existence matters to it).
	first := map[string][]byte{}
	for _, folder := range mountFolders {
		content, err := os.ReadFile(filepath.Join(dataPath, "upload", folder, ".immich"))
		require.NoError(t, err)
		first[folder] = content
	}

	require.NoError(t, ensureMountMarkers(dataPath, logger))

	for folder, before := range first {
		after, err := os.ReadFile(filepath.Join(dataPath, "upload", folder, ".immich"))
		require.NoError(t, err)
		assert.Equal(t, before, after, "marker for %s must not be rewritten", folder)
	}
}

// The Immich admin flag comes from the role claim, and the claim must be
// Bloud's own: a hardcoded immich_role would leave every Bloud admin a plain
// Immich user, which is the state this setting exists to end.
func TestRenderConfigFile_CarriesTheBloudRoleClaim(t *testing.T) {
	content := renderConfigFile(&configurator.OIDCOutput{
		ClientID:     "immich-client",
		ClientSecret: "secret",
		IssuerURL:    "http://sso.localhost:8080/application/o/immich/",
	})

	assert.Contains(t, content, "roleClaim: \"bloud_role\"")
	assert.Contains(t, content, "storageLabelClaim: email")
}

// immichMetadata is the slice of metadata.yaml this package has to agree with.
type immichMetadata struct {
	Containers []immichContainer `yaml:"containers"`
}

type immichContainer struct {
	Name        string   `yaml:"name"`
	DependsOn   []string `yaml:"dependsOn"`
	HealthCheck *struct {
		Test []string `yaml:"test"`
	} `yaml:"healthCheck"`
}

func loadMetadata(t *testing.T) immichMetadata {
	t.Helper()
	raw, err := os.ReadFile("metadata.yaml")
	require.NoError(t, err)
	var meta immichMetadata
	require.NoError(t, yaml.Unmarshal(raw, &meta))
	return meta
}

func metadataContainer(t *testing.T, meta immichMetadata, name string) immichContainer {
	t.Helper()
	for _, c := range meta.Containers {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("metadata.yaml declares no container %q", name)
	return immichContainer{}
}

// renderedMLURL reads back the machine learning address the renderer wrote.
func renderedMLURL(t *testing.T, content string) *url.URL {
	t.Helper()
	var parsed struct {
		MachineLearning struct {
			URLs []string `yaml:"urls"`
		} `yaml:"machineLearning"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(content), &parsed))
	require.Len(t, parsed.MachineLearning.URLs, 1, "Bloud declares exactly one ML server")

	u, err := url.Parse(parsed.MachineLearning.URLs[0])
	require.NoError(t, err)
	return u
}

// TestRenderedMLURLNamesADeclaredContainer is the pin this app needs most. The
// address lives in Go and the container that answers it lives in metadata.yaml,
// and nothing else reads both files together. Immich falls back to the service
// name from its own compose file when the key is absent or wrong, and that host
// resolves on no Bloud install: every smart search and face detection job fails,
// and the model cache stays empty forever.
func TestRenderedMLURLNamesADeclaredContainer(t *testing.T) {
	meta := loadMetadata(t)

	u := renderedMLURL(t, renderConfigFile(nil))
	require.Equal(t, "http", u.Scheme)
	require.Equal(t, mlNodeName, u.Hostname())
	require.Equal(t, strconv.Itoa(mlPort), u.Port())

	// The host must name a container the catalog really creates.
	metadataContainer(t, meta, mlNodeName)
}

// TestRenderConfigFile_WiresMachineLearningWithoutSSO pins why the file is
// written unconditionally. The ML wiring has nothing to do with the identity
// provider, and metadata.yaml sets IMMICH_CONFIG_FILE for every install, so a
// render that returned nothing without OIDC would leave the server pointed at a
// missing file and an unreachable ML server.
func TestRenderConfigFile_WiresMachineLearningWithoutSSO(t *testing.T) {
	content := renderConfigFile(nil)

	assert.Contains(t, content, `urls: ["http://`+mlNodeName+`:3003"]`)
	assert.NotContains(t, content, "oauth:",
		"no identity provider is wired, so no OAuth section belongs in the file")
}

// TestMLNodeIsOrderedAndProbed keeps the two graph properties the ML node needs:
// the server that dials it starts after it, and something proves it came up.
func TestMLNodeIsOrderedAndProbed(t *testing.T) {
	meta := loadMetadata(t)

	server := metadataContainer(t, meta, nodeName)
	require.Contains(t, server.DependsOn, mlNodeName,
		"the server dials the ML node, so the graph must order it first")

	ml := metadataContainer(t, meta, mlNodeName)
	require.NotNil(t, ml.HealthCheck,
		"a node with no declared check promotes unverified")
	require.Len(t, ml.HealthCheck.Test, 2)
	require.Equal(t, "CMD-SHELL", ml.HealthCheck.Test[0])
	assert.Contains(t, ml.HealthCheck.Test[1], "python3",
		"the machine learning image ships no curl, so only the probe it can run counts")
}

// ---- operator key warning ----

// staticSettings is a fixed set of settings rows for the operator key check.
type staticSettings struct{ values map[string]string }

func (s *staticSettings) Get(key string) (string, error) { return s.values[key], nil }

var _ configurator.SettingsReader = (*staticSettings)(nil)

// immichPostStartStub answers the four endpoints a PostStart pass drives: the
// readiness ping, the bootstrap login, the key validity check, and the mint.
func immichPostStartStub() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/server/ping":
			w.WriteHeader(http.StatusOK)
		case "/api/auth/login":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"accessToken":"session-token"}`))
		case "/api/api-keys/me":
			w.WriteHeader(http.StatusOK)
		case "/api/api-keys":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"key-1","secret":"immich-key-1"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

// newPostStartConfigurator wires a configurator for a PostStart pass whose
// log output the test captures at WARN level and above.
func newPostStartConfigurator(t *testing.T, logs *bytes.Buffer, settings configurator.SettingsReader) *Configurator {
	t.Helper()
	c := NewConfigurator(0, configurator.Deps{
		Secrets:  newCompanionSecrets(),
		HTTP:     appclient.Factory{},
		Settings: settings,
	})
	c.api = newTestAPI(t, immichPostStartStub())
	c.logger = slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn}))
	return c
}

// With no operator key stored, the pass says why the asset tools see an empty
// library: the minted key belongs to an account that owns no photos. The
// message names the cause and the repair, because the operator cannot see the
// binding from outside.
func TestPostStart_WarnsWithoutAnOperatorKey(t *testing.T) {
	var logs bytes.Buffer
	c := newPostStartConfigurator(t, &logs, &staticSettings{values: map[string]string{}})

	require.NoError(t, c.PostStart(context.Background(), &configurator.AppState{}))

	out := logs.String()
	assert.Contains(t, out, "no operator Immich API key")
	assert.Contains(t, out, "owns no assets", "the warning names the cause")
	assert.Contains(t, out, "Settings", "the warning names the repair path")
}

// With an operator key stored there is nothing to warn about: the binding
// carries that key, and the asset tools see the library.
func TestPostStart_NoWarningWithAnOperatorKey(t *testing.T) {
	var logs bytes.Buffer
	c := newPostStartConfigurator(t, &logs, &staticSettings{
		values: map[string]string{operatorKeySetting: "operator-key"},
	})

	require.NoError(t, c.PostStart(context.Background(), &configurator.AppState{}))

	assert.NotContains(t, logs.String(), "empty library")
}
