// SPDX-License-Identifier: AGPL-3.0-only

package coder

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRenderEnvFile_WithoutAnOIDCClient(t *testing.T) {
	// No PrimaryBaseURL is the CLI/test shape: the localhost dev default.
	assert.Equal(t, "CODER_ACCESS_URL=http://coder.localhost:8080\n",
		renderEnvFile(&configurator.AppState{}))
}

func TestRenderEnvFile_WithAnOIDCClient(t *testing.T) {
	state := &configurator.AppState{
		PrimaryBaseURL: func() string { return "https://dev.example.com" },
		OIDC: &configurator.OIDCOutput{
			ClientID:     "client-id",
			ClientSecret: "client-secret",
			IssuerURL:    "https://dev.example.com/application/o/coder/",
		},
	}
	assert.Equal(t, `CODER_ACCESS_URL=https://coder.dev.example.com
CODER_OIDC_ISSUER_URL=https://dev.example.com/application/o/coder/
CODER_OIDC_CLIENT_ID=client-id
CODER_OIDC_CLIENT_SECRET=client-secret
`, renderEnvFile(state))
}

func TestPreStart_WritesTheEnvFileAndAsksForARecreate(t *testing.T) {
	dir := t.TempDir()
	c := NewConfigurator(0)
	state := &configurator.AppState{DataPath: dir}

	got, err := c.PreStart(t.Context(), state)
	require.NoError(t, err)
	assert.True(t, got.RestartNeeded, "a first pass has no env file, so the container must be created after it exists")

	body, err := os.ReadFile(filepath.Join(dir, configDirName, envFileName))
	require.NoError(t, err)
	assert.Contains(t, string(body), "CODER_ACCESS_URL=http://coder.localhost:8080\n")
}

func TestPreStart_IsAReadOnceTheFileMatches(t *testing.T) {
	dir := t.TempDir()
	c := NewConfigurator(0)
	state := &configurator.AppState{DataPath: dir}

	_, err := c.PreStart(t.Context(), state)
	require.NoError(t, err)

	got, err := c.PreStart(t.Context(), state)
	require.NoError(t, err)
	assert.False(t, got.RestartNeeded, "a steady-state pass must not recreate the container")
}

func TestPreStart_RecreatesWhenTheAddressMoves(t *testing.T) {
	dir := t.TempDir()
	c := NewConfigurator(0)
	base := "https://dev.example.com"
	state := &configurator.AppState{DataPath: dir, PrimaryBaseURL: func() string { return base }}

	_, err := c.PreStart(t.Context(), state)
	require.NoError(t, err)

	base = "https://codes.example.com"
	got, err := c.PreStart(t.Context(), state)
	require.NoError(t, err)
	assert.True(t, got.RestartNeeded, "Coder builds its sign-in routes from the access URL, so a moved address is a container that must re-read it")

	body, err := os.ReadFile(filepath.Join(dir, configDirName, envFileName))
	require.NoError(t, err)
	assert.Contains(t, string(body), "CODER_ACCESS_URL=https://coder.codes.example.com\n")
}

func TestPreStart_RecreatesWhenTheOIDCClientArrivesLate(t *testing.T) {
	// Authentik can be installed after Coder: the first passes write the access
	// URL alone, and the pass that sees a provisioned client must add the OIDC
	// block and recreate, because the server reads those variables at startup.
	dir := t.TempDir()
	c := NewConfigurator(0)
	state := &configurator.AppState{DataPath: dir}

	first, err := c.PreStart(t.Context(), state)
	require.NoError(t, err)
	require.True(t, first.RestartNeeded)

	state.OIDC = &configurator.OIDCOutput{
		ClientID:     "client-id",
		ClientSecret: "client-secret",
		IssuerURL:    "http://sso.localhost:8080/application/o/coder/",
	}
	got, err := c.PreStart(t.Context(), state)
	require.NoError(t, err)
	assert.True(t, got.RestartNeeded, "the OIDC client is read at startup, so a late client is a container that must be recreated")

	body, err := os.ReadFile(filepath.Join(dir, configDirName, envFileName))
	require.NoError(t, err)
	assert.Contains(t, string(body), "CODER_OIDC_ISSUER_URL=http://sso.localhost:8080/application/o/coder/\n")
	assert.Contains(t, string(body), "CODER_OIDC_CLIENT_ID=client-id\n")
	assert.Contains(t, string(body), "CODER_OIDC_CLIENT_SECRET=client-secret\n")
}
