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

// settingConsumerApp is catalog metadata for an app that declares one contract
// and names the operator's Settings as its only provider.
func settingConsumerApp(id, contract string, secrets []string) *catalog.App {
	return &catalog.App{
		CatalogID: id,
		Integrations: map[string]catalog.Integration{
			contract: {
				Requires: secrets,
				Compatible: []catalog.CompatibleApp{
					{Source: catalog.SettingProviderSource},
				},
			},
		},
	}
}

func TestBuildIntegrations_TranscriptionFromTheInstanceSetting(t *testing.T) {
	appStore := NewFakeAppStore()
	install(t, appStore, "podly", nil)

	consumer := settingConsumerApp("podly", "transcription", requires("apiKey"))
	orch, secrets := bindingsOrchestrator(t, appStore, consumer)
	pointCapability(t, orch, endpoints.ContractTranscription, "stt", "Local whisper", "https://api.example.com/v1", "whisper-1")
	secrets.publish(store.ExternalSecretScope("stt"), endpoints.SecretAPIKey, "sk-instance")

	bindings := orch.buildIntegrations("podly", consumer).Transcription
	require.Len(t, bindings, 1)
	assert.Equal(t, "https://api.example.com/v1", bindings[0].Endpoint)
	assert.Equal(t, "sk-instance", bindings[0].APIKey.String())
	assert.Equal(t, "whisper-1", bindings[0].Model)
	assert.True(t, bindings[0].Installed, "the operator filled the role, which is the setting analogue of a graph edge")
	assert.Equal(t, "stt", bindings[0].App,
		"a setting provider is named by the endpoint that serves it, so two of them are tellable apart")
}

// TestBuildIntegrations_TranscriptionSecretOnlyWhenRequired is invariant 15's
// least-privilege gate applied to a credential the operator typed: declaring the
// contract gets the address, never the key.
func TestBuildIntegrations_TranscriptionSecretOnlyWhenRequired(t *testing.T) {
	appStore := NewFakeAppStore()
	install(t, appStore, "podly", nil)

	consumer := settingConsumerApp("podly", "transcription", nil)
	orch, secrets := bindingsOrchestrator(t, appStore, consumer)
	pointCapability(t, orch, endpoints.ContractTranscription, "stt", "Transcription", "https://api.example.com/v1", "")
	secrets.publish(store.ExternalSecretScope("stt"), endpoints.SecretAPIKey, "sk-instance")

	bindings := orch.buildIntegrations("podly", consumer).Transcription
	require.Len(t, bindings, 1)
	assert.Equal(t, "https://api.example.com/v1", bindings[0].Endpoint)
	assert.Empty(t, bindings[0].APIKey, "a consumer that did not declare the secret must not be handed it")
}

func TestBuildIntegrations_NoTranscriptionSelectionBindsNothing(t *testing.T) {
	appStore := NewFakeAppStore()
	install(t, appStore, "podly", nil)

	consumer := settingConsumerApp("podly", "transcription", requires("apiKey"))
	orch, _ := bindingsOrchestrator(t, appStore, consumer)

	// An endpoint in the pool that no capability points at binds nothing: the
	// pool is a menu, and a menu is not an order.
	require.NoError(t, orch.ai.Save(endpoints.Endpoint{ID: "stt", BaseURL: "https://api.example.com/v1"}))

	bindings := orch.buildIntegrations("podly", consumer).Transcription
	assert.Empty(t, bindings, "nothing configured reads to the consumer as no provider, not as a broken one")
}

// The endpoint an operator removed is not a pending choice, so a capability that
// still named it must bind nothing rather than dial a dead address.
func TestBuildIntegrations_TranscriptionPointedAtAGoneEndpointBindsNothing(t *testing.T) {
	appStore := NewFakeAppStore()
	install(t, appStore, "podly", nil)

	consumer := settingConsumerApp("podly", "transcription", requires("apiKey"))
	orch, _ := bindingsOrchestrator(t, appStore, consumer)
	pointCapability(t, orch, endpoints.ContractTranscription, "stt", "Transcription", "https://api.example.com/v1", "")
	require.NoError(t, orch.ai.Remove("stt"))

	assert.Empty(t, orch.buildIntegrations("podly", consumer).Transcription)
}
