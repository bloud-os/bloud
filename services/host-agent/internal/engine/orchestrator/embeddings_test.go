// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/endpoints"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// The embeddings and text-to-speech contracts share their binder shape with
// transcription, so these tests assert the same behaviours through each of the
// other two arms. A shared implementation needs a test on each of its instances:
// a spec field wired to the wrong contract name passes one of them and fails the
// other, and passing only one is exactly the drift the shared code is supposed to
// prevent.
//
// The write half of these surfaces lives in the API now. See
// internal/api/settings_ai_test.go.

func TestBuildIntegrations_EmbeddingsFromTheInstanceSetting(t *testing.T) {
	appStore := NewFakeAppStore()
	install(t, appStore, "hindsight", nil)

	consumer := settingConsumerApp("hindsight", "embeddings", requires("apiKey"))
	orch, secrets := bindingsOrchestrator(t, appStore, consumer)
	pointCapability(t, orch, endpoints.ContractEmbeddings, "embed", "Embeddings", "https://api.example.com/v1", "bge-m3")
	secrets.publish(store.ExternalSecretScope("embed"), endpoints.SecretAPIKey, "sk-embed")

	bindings := orch.buildIntegrations("hindsight", consumer).Embeddings
	require.Len(t, bindings, 1)
	assert.Equal(t, "https://api.example.com/v1", bindings[0].Endpoint)
	assert.Equal(t, "sk-embed", bindings[0].APIKey.String())
	assert.Equal(t, "bge-m3", bindings[0].Model)
	assert.True(t, bindings[0].Installed)
	assert.Equal(t, "embed", bindings[0].App)
}

func TestBuildIntegrations_EmbeddingsSecretOnlyWhenRequired(t *testing.T) {
	appStore := NewFakeAppStore()
	install(t, appStore, "hindsight", nil)

	consumer := settingConsumerApp("hindsight", "embeddings", nil)
	orch, secrets := bindingsOrchestrator(t, appStore, consumer)
	pointCapability(t, orch, endpoints.ContractEmbeddings, "embed", "Embeddings", "https://api.example.com/v1", "")
	secrets.publish(store.ExternalSecretScope("embed"), endpoints.SecretAPIKey, "sk-embed")

	bindings := orch.buildIntegrations("hindsight", consumer).Embeddings
	require.Len(t, bindings, 1)
	assert.Equal(t, "https://api.example.com/v1", bindings[0].Endpoint)
	assert.Empty(t, bindings[0].APIKey, "a consumer that did not declare the secret must not be handed it")
}

func TestBuildIntegrations_NoEmbeddingsSelectionBindsNothing(t *testing.T) {
	appStore := NewFakeAppStore()
	install(t, appStore, "hindsight", nil)

	consumer := settingConsumerApp("hindsight", "embeddings", requires("apiKey"))
	orch, _ := bindingsOrchestrator(t, appStore, consumer)

	assert.Empty(t, orch.buildIntegrations("hindsight", consumer).Embeddings,
		"nothing configured reads to the consumer as no provider, not as a broken one")
}

func TestBuildIntegrations_SpeechFromTheInstanceSetting(t *testing.T) {
	appStore := NewFakeAppStore()
	install(t, appStore, "podly", nil)

	consumer := settingConsumerApp("podly", "tts", requires("apiKey"))
	orch, secrets := bindingsOrchestrator(t, appStore, consumer)
	pointCapability(t, orch, endpoints.ContractSpeech, "voice", "OpenAI", "https://api.openai.com/v1", "tts-1")
	secrets.publish(store.ExternalSecretScope("voice"), endpoints.SecretAPIKey, "sk-voice")

	bindings := orch.buildIntegrations("podly", consumer).Speech
	require.Len(t, bindings, 1)
	assert.Equal(t, "https://api.openai.com/v1", bindings[0].Endpoint)
	assert.Equal(t, "sk-voice", bindings[0].APIKey.String())
	assert.Equal(t, "tts-1", bindings[0].Model)
}

// One endpoint serving four capabilities is the whole point of the pool, so the
// four bindings a consumer declares must all name the same address and share the
// one token stored for it.
func TestBuildIntegrations_OneEndpointServesEveryCapability(t *testing.T) {
	appStore := NewFakeAppStore()
	install(t, appStore, "allfour", nil)

	consumer := &catalog.App{
		CatalogID:    "allfour",
		Integrations: map[string]catalog.Integration{},
	}
	for _, capability := range endpoints.Capabilities {
		consumer.Integrations[capability] = catalog.Integration{
			Requires:   []string{"apiKey"},
			Compatible: []catalog.CompatibleApp{{Source: catalog.SettingProviderSource}},
		}
	}
	orch, secrets := bindingsOrchestrator(t, appStore, consumer)
	require.NoError(t, orch.ai.Save(endpoints.Endpoint{ID: "one", Name: "One server", BaseURL: "https://ai.example.com/v1"}))
	for _, capability := range endpoints.Capabilities {
		require.NoError(t, orch.ai.SetSelection(capability, endpoints.Selection{EndpointID: "one", Model: "m-" + capability}))
	}
	secrets.publish(store.ExternalSecretScope("one"), endpoints.SecretAPIKey, "sk-one")

	got := orch.buildIntegrations("allfour", consumer)
	require.Len(t, got.Inference, 1)
	require.Len(t, got.Transcription, 1)
	require.Len(t, got.Embeddings, 1)
	require.Len(t, got.Speech, 1)
	assert.Equal(t, "https://ai.example.com/v1", got.Inference[0].Endpoint)
	assert.Equal(t, "https://ai.example.com/v1", got.Transcription[0].Endpoint)
	assert.Equal(t, "https://ai.example.com/v1", got.Embeddings[0].Endpoint)
	assert.Equal(t, "https://ai.example.com/v1", got.Speech[0].Endpoint)
	assert.Equal(t, "sk-one", got.Inference[0].APIKey.String())
	assert.Equal(t, "sk-one", got.Transcription[0].APIKey.String())
	assert.Equal(t, "sk-one", got.Embeddings[0].APIKey.String())
	assert.Equal(t, "sk-one", got.Speech[0].APIKey.String())
}
