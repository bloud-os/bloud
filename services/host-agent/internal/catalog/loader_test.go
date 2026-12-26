// SPDX-License-Identifier: AGPL-3.0-only

package catalog

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeMetadataApp writes one app directory holding a metadata.yaml into a
// fresh temp apps dir and returns that dir.
func writeMetadataApp(t *testing.T, metadata string) string {
	t.Helper()

	dir := t.TempDir()
	appDir := filepath.Join(dir, "sso-app")
	require.NoError(t, os.MkdirAll(appDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(appDir, "metadata.yaml"), []byte(metadata), 0o644))
	return dir
}

// writeAppDir drops one named app into an existing apps directory, so a test
// can build a catalog of more than one app. The name goes in the directory,
// which is what the loader enumerates.
func writeAppDir(t *testing.T, dir, name, metadata string) {
	t.Helper()
	appDir := filepath.Join(dir, name)
	require.NoError(t, os.MkdirAll(appDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(appDir, "metadata.yaml"), []byte(metadata), 0o644))
}

// TestValidateApp_LoopbackIssuerRequiresHostNetwork pins the coupling between
// the loopback issuer and host networking: the issuer is
// http://localhost:<Traefik port>, which reaches Traefik only from inside the
// host network namespace. Without that, a mis-authored app would register its
// provider and pass its health check, failing only at login when discovery
// cannot reach the issuer.
func TestValidateApp_LoopbackIssuerRequiresHostNetwork(t *testing.T) {
	const tmpl = `name: sso-app
displayName: SSO App
description: An app
category: productivity
sso:
  strategy: native-oidc
  callbackPath: /cb
  loopbackIssuer: true
containers:
  - name: apps-sso-app
    image: example/sso-app:1.0
%s
`

	cases := []struct {
		name    string
		network string
		wantErr bool
	}{
		{name: "network field", network: "    network: host"},
		{name: "networks list", network: "    networks: [host]"},
		{name: "private network", network: "    network: apps-net", wantErr: true},
		{name: "no network", network: "", wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := writeMetadataApp(t, fmt.Sprintf(tmpl, tc.network))
			apps, err := NewLoader(dir).LoadAll()
			if tc.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), "sso.loopbackIssuer requires a container with network: host")
				return
			}
			require.NoError(t, err)
			assert.Contains(t, apps, "sso-app")
		})
	}
}

// TestLoader_LoadAll_ShippedMetadataValid runs the runtime load path over the
// real apps/ directory. LoadAll is what the catalog cache uses, and it is where
// validateApp runs, so a mis-authored shipped app fails here instead of at
// install time.
func TestLoader_LoadAll_ShippedMetadataValid(t *testing.T) {
	apps, err := NewLoader(realCatalogDir(t)).LoadAll()
	require.NoError(t, err)

	hermes, ok := apps["hermes"]
	require.True(t, ok, "hermes should be in the shipped catalog")
	assert.True(t, hermes.SSO.LoopbackIssuer, "hermes is the app that needs the loopback issuer")
	assert.True(t, hermes.HasHostNetworkedContainer(), "and the host-networked container that makes it reachable")
}

// TestValidateApp_ShmSizeMustParse pins that a container's declared shmSize is
// checked at load. Podman's create API ignores a field it does not understand
// rather than failing the create, so an unreadable size would otherwise ship as
// a container quietly left on the 64MB /dev/shm default. That is the condition
// #267 turns into a SIGBUS crash loop, so the typo has to be caught here, on
// the file that was written.
// TestLoader_LoadAll_RejectsInvalidCatalogID pins that the catalog trust
// boundary rejects a name outside the catalog ID shape. The name reaches
// filesystem paths and rendered pages, so only the allowlist shape may pass.
func TestLoader_LoadAll_RejectsInvalidCatalogID(t *testing.T) {
	for _, name := range []string{"Bad_Name", "../evil", "bad name"} {
		t.Run(name, func(t *testing.T) {
			dir := writeMetadataApp(t, fmt.Sprintf(`name: %s
displayName: X
description: X
category: x
containers:
  - name: apps-x
    image: example/x:1.0
`, name))
			_, err := NewLoader(dir).LoadAll()
			require.Error(t, err)
			assert.Contains(t, err.Error(), "catalog ID shape")
		})
	}
}

func TestValidateApp_ShmSizeMustParse(t *testing.T) {
	const tmpl = `name: sso-app
displayName: SSO App
description: An app
category: productivity
containers:
  - name: apps-sso-app
    image: example/sso-app:1.0
    shmSize: "%s"
`

	cases := []struct {
		name    string
		size    string
		wantErr bool
	}{
		{name: "suffix form", size: "256m"},
		{name: "byte count", size: "268435456"},
		{name: "unknown suffix", size: "256q", wantErr: true},
		{name: "zero", size: "0", wantErr: true},
		{name: "negative", size: "-1m", wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := writeMetadataApp(t, fmt.Sprintf(tmpl, tc.size))
			_, err := NewLoader(dir).LoadAll()
			if tc.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), `container "apps-sso-app": shmSize:`)
				return
			}
			require.NoError(t, err)
		})
	}
}

// TestShippedMetadata_AuthentikRaisesShmSize guards the fix for #267 from
// quietly going away. Authentik's gunicorn workers mmap /dev/shm, and at
// podman's 64MB default a full tmpfs sends each worker SIGBUS the moment it
// writes to a mapped page. The worker dies, the master boots a replacement, the
// replacement dies the same way, and the container never exits, so
// `restartPolicy: always` never fires and SSO stays down for every app on the
// install.
func TestShippedMetadata_AuthentikRaisesShmSize(t *testing.T) {
	apps, err := NewLoader(realCatalogDir(t)).LoadAll()
	require.NoError(t, err)

	authentik, ok := apps["authentik"]
	require.True(t, ok, "authentik should be in the shipped catalog")

	for _, name := range []string{"apps-authentik-server", "apps-authentik-worker"} {
		def := findContainerByName(t, authentik, name)
		size, err := def.ShmSizeBytes()
		require.NoError(t, err)
		assert.GreaterOrEqual(t, size, int64(256<<20),
			"%s needs at least 256MB of /dev/shm: the 64MB default is what filled up", name)
	}
}

func findContainerByName(t *testing.T, app *App, name string) ContainerDef {
	t.Helper()
	for _, c := range app.Containers {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("app %q has no container %q", app.CatalogID, name)
	return ContainerDef{}
}

// TestValidateApp_ConfigBlock covers the `config:` block: the valid shape
// loads with every declaration intact, and each rule the loader states fails
// the load with a message that names the field.
func TestValidateApp_ConfigBlock(t *testing.T) {
	const valid = `name: sso-app
displayName: SSO App
description: An app
category: productivity
config:
  mode:
    type: string
    default: fast
    enum: [fast, slow]
    description: The sync mode.
  interval:
    type: int
    default: 60
  debug:
    type: bool
  label:
    type: string
`

	dir := writeMetadataApp(t, valid)
	apps, err := NewLoader(dir).LoadAll()
	require.NoError(t, err)
	app := apps["sso-app"]
	require.Len(t, app.Config, 4)
	assert.Equal(t, "string", app.Config["mode"].Type)
	assert.Equal(t, "fast", app.Config["mode"].Default)
	assert.Equal(t, []string{"fast", "slow"}, app.Config["mode"].Enum)
	assert.Equal(t, "The sync mode.", app.Config["mode"].Description)
	assert.Equal(t, 60, app.Config["interval"].Default)
	assert.Equal(t, "bool", app.Config["debug"].Type)
	// A missing default is allowed and stays nil: the zero value stands.
	assert.Nil(t, app.Config["label"].Default)

	cases := []struct {
		name    string
		config  string
		wantErr string
	}{
		{
			name:    "unknown type",
			config:  "config:\n  mode:\n    type: float\n",
			wantErr: `config.mode.type must be one of "bool", "string", "int"`,
		},
		{
			name:    "default type mismatch",
			config:  "config:\n  interval:\n    type: int\n    default: soon\n",
			wantErr: "config.interval.default soon does not match type \"int\"",
		},
		{
			name:    "enum on int",
			config:  "config:\n  interval:\n    type: int\n    enum: [1, 2]\n",
			wantErr: `config.interval.enum is allowed only on type "string"`,
		},
		{
			name:    "default outside enum",
			config:  "config:\n  mode:\n    type: string\n    default: medium\n    enum: [fast, slow]\n",
			wantErr: "config.mode.default medium is not one of the enum values",
		},
		{
			name:    "enum duplicate",
			config:  "config:\n  mode:\n    type: string\n    enum: [fast, fast]\n",
			wantErr: "config.mode.enum lists a value twice",
		},
		{
			name:    "enum duplicate apart",
			config:  "config:\n  mode:\n    type: string\n    enum: [fast, slow, fast]\n",
			wantErr: "config.mode.enum lists a value twice",
		},
		{
			name:    "unknown field key",
			config:  "config:\n  mode:\n    type: string\n    deafult: fast\n",
			wantErr: `config field definition has unknown key "deafult"`,
		},
		{
			name:    "field name with a space",
			config:  "config:\n  sync mode:\n    type: string\n",
			wantErr: "config field name \"sync mode\" must contain only letters, digits, and underscores",
		},
		{
			name:    "empty field name",
			config:  "config:\n  \"\":\n    type: string\n",
			wantErr: "config entries need a name",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := writeMetadataApp(t, "name: sso-app\ndisplayName: SSO App\ndescription: An app\ncategory: productivity\n"+tc.config)
			_, err := NewLoader(dir).LoadAll()
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantErr)
		})
	}
}

// TestConfigFieldHelperBranches covers the helper branches the loader
// cannot reach: an empty name inside isConfigFieldName, and the int64 and
// unknown-type branches of configDefaultMatchesType.
func TestConfigFieldHelperBranches(t *testing.T) {
	assert.False(t, isConfigFieldName(""))
	assert.True(t, isConfigFieldName("a_1"))
	assert.True(t, configDefaultMatchesType(ConfigField{Type: "int", Default: int64(7)}))
	assert.False(t, configDefaultMatchesType(ConfigField{Type: "int", Default: "7"}))
	assert.False(t, configDefaultMatchesType(ConfigField{Type: "float", Default: 1.5}))
}

func TestHasDuplicate(t *testing.T) {
	assert.False(t, hasDuplicate(nil))
	assert.False(t, hasDuplicate([]string{"a", "b"}))
	assert.True(t, hasDuplicate([]string{"a", "a"}))
	assert.True(t, hasDuplicate([]string{"a", "b", "a"}),
		"a duplicate separated by another value is still a duplicate")
}

// TestValidateOffer_DuplicateCheckPreservesAdjacentOnly pins the outcome the
// loader has always had for a non-adjacent repeat in secrets or operatorValues.
// A stricter rule changes the metadata format and belongs in a separate change.
func TestValidateOffer_DuplicateCheckPreservesAdjacentOnly(t *testing.T) {
	contract := Contract{
		Name:    "test",
		Secrets: []string{"apiKey", "other"},
		Values:  []ValueSpec{{Key: "first"}, {Key: "second"}},
	}
	offer := ContractProvides{
		Secrets:        []string{"apiKey", "other", "apiKey"},
		Values:         map[string]string{"first": "one", "second": "two"},
		OperatorValues: []string{"first", "second", "first"},
	}

	require.NoError(t, validateContractSecrets("test", contract, offer))
	require.NoError(t, validateOperatorValues("test", contract, offer))
}

func TestLoader_AgentDerivedMetadata(t *testing.T) {
	dir := t.TempDir()
	writeAppDir(t, dir, "immich", `name: immich
displayName: Immich
description: Photos
category: media
`)
	writeAppDir(t, dir, "immich-mcp", `name: immich-mcp
displayName: Immich MCP
description: Tools
category: productivity
agentToolsFor: [immich]
`)
	writeAppDir(t, dir, "hermes", `name: hermes
displayName: Hermes
description: Agent
category: productivity
agentRuntime: true
`)

	apps, err := NewLoader(dir).LoadAll()
	require.NoError(t, err)
	assert.True(t, apps["hermes"].AgentRuntime)
	assert.Equal(t, []string{"immich"}, apps["immich-mcp"].AgentToolsFor)
	assert.True(t, apps["hermes"].IsDerived())
	assert.True(t, apps["immich-mcp"].IsDerived())
	assert.False(t, apps["immich"].IsDerived())
}

func TestLoader_RejectsEmptyAgentToolsFor(t *testing.T) {
	for _, line := range []string{"agentToolsFor: []\n", "agentToolsFor:\n"} {
		dir := writeMetadataApp(t, `name: sso-app
displayName: SSO App
description: An app
category: productivity
`+line)
		_, err := NewLoader(dir).LoadAll()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "agentToolsFor must name at least one catalog app")
	}
}

func TestLoader_RejectsUnknownAgentToolsForID(t *testing.T) {
	dir := t.TempDir()
	writeAppDir(t, dir, "wrapper", `name: wrapper
displayName: Wrapper
description: Tools
category: productivity
agentToolsFor: [missing]
`)
	_, err := NewLoader(dir).LoadAll()
	require.Error(t, err)
	assert.Contains(t, err.Error(), `agentToolsFor names "missing", which is not in the catalog`)
}

func TestShippedMetadata_AgentDerivedAssignments(t *testing.T) {
	apps, err := NewLoader(realCatalogDir(t)).LoadAll()
	require.NoError(t, err)
	assert.True(t, apps["hermes"].AgentRuntime)
	want := map[string][]string{
		"immich-mcp":    {"immich"},
		"affine-mcp":    {"affine"},
		"dav-mcp":       {"radicale"},
		"ha-mcp":        {"homeassistant"},
		"navidrome-mcp": {"navidrome"},
		"arr-mcp":       {"seerr", "sonarr", "radarr", "lidarr", "prowlarr", "jellyfin"},
	}
	for id, targets := range want {
		app, ok := apps[id]
		require.True(t, ok, id)
		assert.Equal(t, targets, app.AgentToolsFor, id)
	}
	assert.False(t, apps["bloud-mcp"].IsDerived(), "bloud-mcp stays a system app")
}
