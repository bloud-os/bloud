// SPDX-License-Identifier: AGPL-3.0-only

package mcpwrapper

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/pkg/appclient"
	"github.com/bloud-os/bloud/pkg/configurator"
)

type testSecrets struct {
	values map[string]string
}

func (s *testSecrets) GenerateAppAdminPassword(string) (string, error) { return "", nil }
func (s *testSecrets) GetAppSecret(_, key string) string               { return s.values[key] }
func (s *testSecrets) SetAppSecret(_, key, value string) error {
	s.values[key] = value
	return nil
}
func (s *testSecrets) SetAppContractValue(string, string, string, string) error { return nil }
func (s *testSecrets) GetAppContractValue(string, string, string) string        { return "" }
func (s *testSecrets) DeleteAppSecrets(string) error                            { return nil }

func TestWrapperGeneratesAndProbesThePublishedBearer(t *testing.T) {
	secrets := &testSecrets{values: map[string]string{}}
	var probed string
	path := func(state *configurator.AppState) string {
		return filepath.Join(state.DataPath, "config", "demo.env")
	}
	w := New(0, configurator.Deps{Secrets: secrets, HTTP: appclient.Factory{}}, Config{
		App:         "demo",
		Node:        "apps-demo",
		DefaultPort: 1234,
		TokenKey:    "httpToken",
		Mode:        0o600,
		Path:        path,
		Render: func(_ *configurator.AppState, bearer string) (string, error) {
			return "token=" + bearer, nil
		},
		Probe: func(_ context.Context, _ *appclient.Client, bearer string) error {
			probed = bearer
			return nil
		},
	})
	state := &configurator.AppState{DataPath: t.TempDir()}

	first, err := w.PreStart(context.Background(), state)
	require.NoError(t, err)
	require.True(t, first.RestartNeeded)
	bearer := secrets.values["httpToken"]
	require.NotEmpty(t, bearer)
	content, err := os.ReadFile(path(state))
	require.NoError(t, err)
	assert.Equal(t, "token="+bearer, string(content))

	second, err := w.PreStart(context.Background(), state)
	require.NoError(t, err)
	assert.False(t, second.RestartNeeded)
	assert.Equal(t, bearer, secrets.values["httpToken"])

	require.NoError(t, w.PostStart(context.Background(), state))
	assert.Equal(t, bearer, probed, "the probe presents the published bearer")
}

func TestGateWritesOnceAndStaysLockedWithoutABearer(t *testing.T) {
	secrets := &testSecrets{values: map[string]string{}}
	var probed string
	g := NewGate(8080, configurator.Deps{
		Secrets: secrets,
		HTTP:    appclient.Factory{},
		Logger:  slog.New(slog.NewTextHandler(os.Stderr, nil)),
	}, GateConfig{
		App:      "demo",
		Node:     "apps-demo-gate",
		TokenKey: "httpToken",
		Render:   func(configurator.AppSecretsProvider, *slog.Logger) (string, error) { return "gate config", nil },
		Probe: func(_ context.Context, _ *appclient.Client, bearer string) error {
			probed = bearer
			return nil
		},
	})
	state := &configurator.AppState{DataPath: t.TempDir()}

	first, err := g.PreStart(context.Background(), state)
	require.NoError(t, err)
	require.True(t, first.RestartNeeded)
	content, err := os.ReadFile(filepath.Join(state.DataPath, "config", nginxFileName))
	require.NoError(t, err)
	assert.Equal(t, "gate config", string(content))

	second, err := g.PreStart(context.Background(), state)
	require.NoError(t, err)
	assert.False(t, second.RestartNeeded)

	require.NoError(t, g.PostStart(context.Background(), state))
	assert.Empty(t, probed, "a gate with no bearer stays locked without a probe")

	secrets.values["httpToken"] = "gate-bearer"
	require.NoError(t, g.PostStart(context.Background(), state))
	assert.Equal(t, "gate-bearer", probed)
}

func TestWrapperPostStartSkipsTheProbeOnceConverged(t *testing.T) {
	secrets := &testSecrets{values: map[string]string{}}
	probes := 0
	w := New(0, configurator.Deps{Secrets: secrets, HTTP: appclient.Factory{}}, Config{
		App:         "demo",
		Node:        "apps-demo",
		DefaultPort: 1234,
		TokenKey:    "httpToken",
		Mode:        0o600,
		Path: func(state *configurator.AppState) string {
			return filepath.Join(state.DataPath, "config", "demo.env")
		},
		Render: func(_ *configurator.AppState, bearer string) (string, error) {
			return "token=" + bearer, nil
		},
		Probe: func(_ context.Context, _ *appclient.Client, _ string) error {
			probes++
			return nil
		},
	})
	state := &configurator.AppState{DataPath: t.TempDir()}

	_, err := w.PreStart(context.Background(), state)
	require.NoError(t, err)
	require.NoError(t, w.PostStart(context.Background(), state))
	require.Equal(t, 1, probes)

	require.NoError(t, w.PostStart(context.Background(), state))
	assert.Equal(t, 1, probes, "a converged wrapper must not probe the server again")

	secrets.values["httpToken"] = "rotated-bearer"
	changed, err := w.PreStart(context.Background(), state)
	require.NoError(t, err)
	require.True(t, changed.RestartNeeded, "a changed config must recreate the container")

	require.NoError(t, w.PostStart(context.Background(), state))
	assert.Equal(t, 2, probes, "a changed config must re-probe after the recreate")
}

func TestGatePostStartSkipsTheProbeOnceConverged(t *testing.T) {
	secrets := &testSecrets{values: map[string]string{"httpToken": "first-bearer"}}
	probes := 0
	g := NewGate(8080, configurator.Deps{
		Secrets: secrets,
		HTTP:    appclient.Factory{},
		Logger:  slog.New(slog.NewTextHandler(os.Stderr, nil)),
	}, GateConfig{
		App:      "demo",
		Node:     "apps-demo-gate",
		TokenKey: "httpToken",
		Render: func(s configurator.AppSecretsProvider, _ *slog.Logger) (string, error) {
			return "bearer=" + s.GetAppSecret("demo", "httpToken"), nil
		},
		Probe: func(_ context.Context, _ *appclient.Client, _ string) error {
			probes++
			return nil
		},
	})
	state := &configurator.AppState{DataPath: t.TempDir()}

	_, err := g.PreStart(context.Background(), state)
	require.NoError(t, err)
	require.NoError(t, g.PostStart(context.Background(), state))
	require.Equal(t, 1, probes)

	require.NoError(t, g.PostStart(context.Background(), state))
	assert.Equal(t, 1, probes, "a converged gate must not probe the endpoint again")

	secrets.values["httpToken"] = "second-bearer"
	changed, err := g.PreStart(context.Background(), state)
	require.NoError(t, err)
	require.True(t, changed.RestartNeeded, "a changed gate config must recreate the container")

	require.NoError(t, g.PostStart(context.Background(), state))
	assert.Equal(t, 2, probes, "a changed gate config must re-probe after the recreate")
}
