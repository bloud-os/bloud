// SPDX-License-Identifier: AGPL-3.0-only

package forgejo

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRenderEnvFile(t *testing.T) {
	tests := []struct {
		name string
		url  string
		want string
	}{
		{
			name: "adds the trailing slash Forgejo joins the callback path to",
			url:  "http://forgejo.localhost:8080",
			want: "FORGEJO__server__ROOT_URL='http://forgejo.localhost:8080/'",
		},
		{
			name: "keeps one address that already carries the slash",
			url:  "https://git.example.com/",
			want: "FORGEJO__server__ROOT_URL='https://git.example.com/'",
		},
		{
			name: "keeps a quote out of the value so the line stays one value",
			url:  `http://fo'gejo.localhost:8080`,
			want: `FORGEJO__server__ROOT_URL='http://fo'\''gejo.localhost:8080/'`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Contains(t, renderEnvFile(tc.url), tc.want)
		})
	}
}

func TestPreStart_WritesTheEnvFileAndAsksForARecreate(t *testing.T) {
	dir := t.TempDir()
	c := NewConfigurator(0, configurator.Deps{})
	state := &configurator.AppState{DataPath: dir}

	got, err := c.PreStart(t.Context(), state)
	require.NoError(t, err)
	assert.True(t, got.RestartNeeded, "a first pass has no env file, so the container must be created after it exists")

	body, err := os.ReadFile(filepath.Join(dir, configDirName, envFileName))
	require.NoError(t, err)
	assert.Contains(t, string(body), "FORGEJO__server__ROOT_URL='http://forgejo.localhost:8080/'")
}

func TestPreStart_IsAReadOnceTheFileMatches(t *testing.T) {
	dir := t.TempDir()
	c := NewConfigurator(0, configurator.Deps{})
	state := &configurator.AppState{DataPath: dir}

	_, err := c.PreStart(t.Context(), state)
	require.NoError(t, err)

	got, err := c.PreStart(t.Context(), state)
	require.NoError(t, err)
	assert.False(t, got.RestartNeeded, "a steady-state pass must not recreate the container")
}

func TestPreStart_RecreatesWhenTheAddressMoves(t *testing.T) {
	dir := t.TempDir()
	c := NewConfigurator(0, configurator.Deps{})
	base := "https://example.com"
	state := &configurator.AppState{DataPath: dir, PrimaryBaseURL: func() string { return base }}

	_, err := c.PreStart(t.Context(), state)
	require.NoError(t, err)

	base = "https://git.example.com"
	got, err := c.PreStart(t.Context(), state)
	require.NoError(t, err)
	assert.True(t, got.RestartNeeded, "the callback URL Forgejo sends is built from ROOT_URL, so a moved address is a container that must re-read it")

	body, err := os.ReadFile(filepath.Join(dir, configDirName, envFileName))
	require.NoError(t, err)
	assert.Contains(t, string(body), "FORGEJO__server__ROOT_URL='https://forgejo.git.example.com/'")
}

func TestPreStart_OpensTheDataDirToTheContainerUser(t *testing.T) {
	dir := t.TempDir()
	c := NewConfigurator(0, configurator.Deps{})

	_, err := c.PreStart(t.Context(), &configurator.AppState{DataPath: dir})
	require.NoError(t, err)

	info, err := os.Stat(filepath.Join(dir, dataDirName))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(writableDirMode), info.Mode().Perm(),
		"the image writes here as uid 1000, which is not the host user under rootless podman")
}

func TestPostStart_WithoutAnOIDCClientDoesNothing(t *testing.T) {
	execs := 0
	c := NewConfigurator(0, configurator.Deps{
		Runtime: configurator.RuntimeDeps{
			Exec: func(context.Context, string, map[string]string, []string) ([]byte, error) {
				execs++
				return nil, nil
			},
		},
	})

	require.NoError(t, c.PostStart(t.Context(), &configurator.AppState{}))
	assert.Zero(t, execs, "there is no source to write until the identity provider provisions a client")
}

func TestPostStart_WithoutAContainerExecFailsClearly(t *testing.T) {
	c := NewConfigurator(0, configurator.Deps{})
	state := &configurator.AppState{OIDC: &configurator.OIDCOutput{ClientID: "id"}}

	err := c.PostStart(t.Context(), state)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no container exec")
}
