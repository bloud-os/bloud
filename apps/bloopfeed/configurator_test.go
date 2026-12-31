// SPDX-License-Identifier: AGPL-3.0-only

package bloopfeed

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/bloud-os/bloud/pkg/bindings"
	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPreStart_WritesTheEnvFileAndAsksForARecreate(t *testing.T) {
	dir := t.TempDir()
	c := NewConfigurator(0)
	state := &configurator.AppState{DataPath: dir}

	got, err := c.PreStart(t.Context(), state)
	require.NoError(t, err)
	assert.True(t, got.RestartNeeded)

	body, err := os.ReadFile(filepath.Join(dir, configDirName, envFileName))
	require.NoError(t, err)
	assert.Contains(t, string(body), "BLOOPFEED_BASE_URL=http://bloopfeed.localhost:8080\n")
	assert.Contains(t, string(body), "BLOOPFEED_REQUIRE_AUTH=false\n")
	assert.NotContains(t, string(body), "BLOOPFEED_SSO_ENABLED=true\n")
}

func TestPreStart_IsAReadOnceTheFileMatches(t *testing.T) {
	dir := t.TempDir()
	c := NewConfigurator(0)
	state := &configurator.AppState{DataPath: dir}

	_, err := c.PreStart(t.Context(), state)
	require.NoError(t, err)

	got, err := c.PreStart(t.Context(), state)
	require.NoError(t, err)
	assert.False(t, got.RestartNeeded)
}

func TestPreStart_RecreatesWhenTheOIDCClientArrivesLate(t *testing.T) {
	dir := t.TempDir()
	c := NewConfigurator(0)
	state := &configurator.AppState{DataPath: dir}

	_, err := c.PreStart(t.Context(), state)
	require.NoError(t, err)

	state.OIDC = &configurator.OIDCOutput{
		ClientID:     "client-id",
		ClientSecret: "client-secret",
		IssuerURL:    "http://sso.localhost:8080/application/o/bloopfeed/",
	}
	got, err := c.PreStart(t.Context(), state)
	require.NoError(t, err)
	assert.True(t, got.RestartNeeded)

	body, err := os.ReadFile(filepath.Join(dir, configDirName, envFileName))
	require.NoError(t, err)
	assert.Contains(t, string(body), "BLOOPFEED_REQUIRE_AUTH=true\n")
	assert.Contains(t, string(body), "BLOOPFEED_LOCAL_LOGIN_ENABLED=false\n")
	assert.Contains(t, string(body), "BLOOPFEED_SSO_ENABLED=true\n")
	assert.Contains(t, string(body), "BLOOPFEED_SSO_ISSUER_URL=http://sso.localhost:8080/application/o/bloopfeed/\n")
	assert.Contains(t, string(body), "BLOOPFEED_SSO_CLIENT_ID=client-id\n")
	assert.Contains(t, string(body), "BLOOPFEED_SSO_CLIENT_SECRET=client-secret\n")
}

func TestRenderEnvFile_WiresTranscriptionAndInference(t *testing.T) {
	state := &configurator.AppState{
		Integrations: bindings.Integrations{
			Transcription: []bindings.TranscriptionBinding{{
				ProviderRef: bindings.ProviderRef{Installed: true},
				Endpoint:    "http://apps-gateway:4000/v1",
				APIKey:      bindings.Secret("stt-key"),
				Model:       "whisper-large-v3-turbo",
			}},
			Inference: []bindings.InferenceBinding{{
				ProviderRef:  bindings.ProviderRef{Installed: true},
				Endpoint:     "http://apps-gateway:4000/v1",
				APIKey:       bindings.Secret("llm-key"),
				DefaultModel: "qwen4-35b-a3b",
			}},
		},
	}
	env := renderEnvFile(state)
	assert.Contains(t, env, "BLOOPFEED_TRANSCRIBE_BASE_URL=http://apps-gateway:4000/v1\n")
	assert.Contains(t, env, "BLOOPFEED_TRANSCRIBE_API_KEY=stt-key\n")
	assert.Contains(t, env, "BLOOPFEED_TRANSCRIBE_MODEL=whisper-large-v3-turbo\n")
	assert.Contains(t, env, "BLOOPFEED_LLM_BASE_URL=http://apps-gateway:4000/v1\n")
	assert.Contains(t, env, "BLOOPFEED_LLM_API_KEY=llm-key\n")
	assert.Contains(t, env, "BLOOPFEED_LLM_MODEL=qwen4-35b-a3b\n")
}
