// SPDX-License-Identifier: AGPL-3.0-only

package hermes

import (
	"strings"

	"github.com/bloud-os/bloud/pkg/bindings"
	"github.com/bloud-os/bloud/pkg/configurator"
)

// Hermes runs a voice conversation as a chain of three endpoints: an STT endpoint
// turns the inbound clip into text, the inference model answers it, and a TTS
// endpoint speaks the reply. Bloud supplies all three, and the middle one is
// written by applyInference. These are the two ends.
const (
	sttSection = "stt"
	ttsSection = "tts"

	// audioProvider is the Hermes provider name for an OpenAI-compatible audio
	// server, and Hermes keys the provider's own sub-map with the same word:
	// `provider: openai` selects the settings under `openai:`. That endpoint is
	// dialed as `<base_url>/audio/transcriptions` and `<base_url>/audio/speech`,
	// which is the promise both contracts make.
	audioProvider = "openai"
)

// audioKeys are the keys Bloud owns inside an audio provider sub-map. Nothing
// else is written there, so nothing else is removed on a strip.
var audioKeys = []string{"base_url", "api_key", "model"}

// audioService is one resolved audio endpoint: an address, its bearer, and an
// optional model id. Both audio contracts carry those three fields, so one type
// serves both sections.
type audioService struct {
	baseURL string
	apiKey  string
	model   string
}

// transcriptionService returns the speech-to-text endpoint the instance declares.
// The first binding with an address wins: the contract is `multi: false`, so a
// consumer with two of them has no basis for choosing and should not invent one.
func transcriptionService(state *configurator.AppState) (audioService, bool) {
	if state == nil {
		return audioService{}, false
	}
	for _, b := range state.Integrations.Transcription {
		if s, ok := newAudioService(b.Endpoint, b.APIKey, b.Model); ok {
			return s, true
		}
	}
	return audioService{}, false
}

// speechService returns the text-to-speech endpoint the instance declares.
func speechService(state *configurator.AppState) (audioService, bool) {
	if state == nil {
		return audioService{}, false
	}
	for _, b := range state.Integrations.Speech {
		if s, ok := newAudioService(b.Endpoint, b.APIKey, b.Model); ok {
			return s, true
		}
	}
	return audioService{}, false
}

// newAudioService reports false only when there is no address to dial. An
// unpublished bearer is not a reason to skip the section: an OpenAI-compatible
// server with no credential is a thing operators run, and Hermes sends a
// placeholder of its own for a private address rather than refusing to build a
// client.
func newAudioService(endpoint string, key bindings.Secret, model string) (audioService, bool) {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return audioService{}, false
	}
	return audioService{baseURL: endpoint, apiKey: key.String(), model: strings.TrimSpace(model)}, true
}

// applyAudio writes one audio section: the address and credential of the
// endpoint the operator pointed the capability row at, and the selection that
// makes Hermes dial it.
func applyAudio(doc map[string]any, section string, svc audioService) {
	sec := mapAt(doc, section)
	provider := mapAt(sec, audioProvider)
	provider["base_url"] = svc.baseURL
	setOrDelete(provider, "api_key", svc.apiKey)
	setOrDelete(provider, "model", svc.model)
	adoptAudioProvider(sec)
}

// adoptAudioProvider names Bloud's endpoint as the section's provider only where
// Hermes has no selection of its own. An operator who picked ElevenLabs, or a
// local engine, in the Hermes dashboard keeps it: the Bloud endpoint stays
// registered, one switch away.
//
// Unlike the inference model, the selection cannot be left alone entirely. Hermes
// seeds `tts.provider: edge` and leaves STT on a ladder that tries a local Whisper
// first, so with no `provider` written the endpoint the operator declared in
// Bloud is never dialed.
func adoptAudioProvider(sec map[string]any) {
	if existing, ok := sec["provider"].(string); ok && strings.TrimSpace(existing) != "" {
		return
	}
	sec["provider"] = audioProvider
}

// stripAudio removes the address, bearer, and model Bloud wrote, then the provider
// selection when it still names the provider Bloud selects and the sub-map holds
// nothing else. That returns Hermes to whatever it did before Bloud had an
// opinion, which is what "the operator cleared the row" should mean. Leaving
// `provider: openai` behind would fail the turn instead: Hermes raises when a
// selected provider has no credential.
//
// A sub-map that still holds a key Bloud never writes is left in place with the
// selection beside it. That is an operator's own provider configuration.
func stripAudio(doc map[string]any, section string) {
	sec, ok := doc[section].(map[string]any)
	if !ok {
		return
	}
	provider, ok := sec[audioProvider].(map[string]any)
	if !ok {
		return
	}
	for _, key := range audioKeys {
		delete(provider, key)
	}
	if len(provider) > 0 {
		return
	}
	delete(sec, audioProvider)
	if sec["provider"] == audioProvider {
		delete(sec, "provider")
	}
	if len(sec) == 0 {
		delete(doc, section)
	}
}

// setOrDelete writes value when it is non-empty and removes the key otherwise, so
// a capability row with no model leaves Hermes' own default in charge rather than
// sending it a blank string.
func setOrDelete(m map[string]any, key, value string) {
	if strings.TrimSpace(value) == "" {
		delete(m, key)
		return
	}
	m[key] = value
}
