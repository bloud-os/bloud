// SPDX-License-Identifier: AGPL-3.0-only

package immich

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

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

func TestEnsureMountMarkers_ContentIsDeterministic(t *testing.T) {
	firstDir := t.TempDir()
	require.NoError(t, ensureMountMarkers(firstDir, quietLogger()))
	first, err := os.ReadFile(filepath.Join(firstDir, "upload", mountFolders[0], ".immich"))
	require.NoError(t, err)

	time.Sleep(2 * time.Millisecond)
	secondDir := t.TempDir()
	require.NoError(t, ensureMountMarkers(secondDir, quietLogger()))
	second, err := os.ReadFile(filepath.Join(secondDir, "upload", mountFolders[0], ".immich"))
	require.NoError(t, err)

	assert.Equal(t, first, second, "fresh mount markers must carry deterministic content")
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

// The first admin is created with the operator's SSO identity email, not a
// synthetic address, so Immich links the operator's OIDC login to this account
// and the companion key minted from it owns the operator's photo library.
func TestPostStart_CreatesAdminWithOperatorEmail(t *testing.T) {
	var got map[string]string
	c := NewConfigurator(0, configurator.Deps{
		Secrets: newCompanionSecrets(),
		Identity: configurator.IdentityDeps{
			OperatorEmail: "admin@localhost.local",
		},
	})
	c.api = newTestAPI(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/server/ping":
			w.WriteHeader(http.StatusOK)
		case "/api/auth/admin-sign-up":
			require.NoError(t, json.NewDecoder(r.Body).Decode(&got))
			w.WriteHeader(http.StatusCreated)
		case "/api/auth/login":
			w.WriteHeader(http.StatusUnauthorized)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	c.logger = quietLogger()

	require.NoError(t, c.PostStart(context.Background(), &configurator.AppState{}))
	assert.Equal(t, "admin@localhost.local", got["email"],
		"the operator's identity, not a synthetic address")
	assert.Equal(t, bootstrapAdminName, got["name"])
}

func TestNewConfigurator_FallsBackToLocalAdminEmail(t *testing.T) {
	c := NewConfigurator(0, configurator.Deps{})
	assert.Equal(t, fallbackAdminEmail, c.adminEmail)
}
