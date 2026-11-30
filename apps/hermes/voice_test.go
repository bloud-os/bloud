// SPDX-License-Identifier: AGPL-3.0-only

package hermes

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/bloud-os/bloud/pkg/bindings"
	"github.com/bloud-os/bloud/pkg/configurator"
)

// voiceConfigurator builds a configurator with SSO off, so a test reads only
// what the audio sections did.
func voiceConfigurator() *Configurator {
	return NewConfigurator(0, configurator.Deps{
		Logger: quietLogger(),
		Address: configurator.AddressDeps{
			PrimaryBaseURL: func() string { return "http://localhost:8080" },
		},
	})
}

// voiceState builds an AppState carrying the two audio bindings the instance
// declares. An empty endpoint means the capability row is not filled, which is
// the case each section has to strip on.
func voiceState(dir string, stt bindings.TranscriptionBinding, speech bindings.SpeechBinding) *configurator.AppState {
	st := &configurator.AppState{DataPath: dir}
	if stt.Endpoint != "" {
		st.Integrations.Transcription = []bindings.TranscriptionBinding{stt}
	}
	if speech.Endpoint != "" {
		st.Integrations.Speech = []bindings.SpeechBinding{speech}
	}
	return st
}

// writtenConfig parses the config.yaml the pass left on disk.
func writtenConfig(t *testing.T, dir string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "data", "config.yaml"))
	if err != nil {
		t.Fatalf("reading written config: %v", err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("written config is not valid yaml: %v", err)
	}
	return doc
}

// seedConfig puts a document on disk before a pass, the way Hermes and an
// operator would have left it.
func seedConfig(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "data", "config.yaml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestPreStartWritesVoiceEndpoints: the two capability rows reach Hermes as the
// two sections its voice chain dials. `provider: openai` is the part that makes
// it work rather than decoration: Hermes seeds `tts.provider: edge` and tries a
// local Whisper first for STT, so an endpoint written into the sub-map without
// the selection is never dialed.
func TestPreStartWritesVoiceEndpoints(t *testing.T) {
	dir := t.TempDir()
	state := voiceState(dir,
		bindings.TranscriptionBinding{
			Endpoint: "https://audio.example.com/v1",
			APIKey:   "sk-stt",
			Model:    "whisper-large-v3",
		},
		bindings.SpeechBinding{
			Endpoint: "https://speech.example.com/v1",
			APIKey:   "sk-tts",
			Model:    "gpt-4o-mini-tts",
		})

	changed, err := voiceConfigurator().PreStart(context.Background(), state)
	if err != nil {
		t.Fatalf("PreStart: %v", err)
	}
	if !changed.RestartNeeded {
		t.Fatal("expected changed=true when writing the audio sections")
	}

	doc := writtenConfig(t, dir)
	for _, tc := range []struct {
		section, endpoint, key, model string
	}{
		{sttSection, "https://audio.example.com/v1", "sk-stt", "whisper-large-v3"},
		{ttsSection, "https://speech.example.com/v1", "sk-tts", "gpt-4o-mini-tts"},
	} {
		section := nested(t, doc, tc.section)
		if section["provider"] != audioProvider {
			t.Errorf("%s.provider = %v, want %q", tc.section, section["provider"], audioProvider)
		}
		provider := nested(t, doc, tc.section, audioProvider)
		if provider["base_url"] != tc.endpoint {
			t.Errorf("%s.%s.base_url = %v, want %s", tc.section, audioProvider, provider["base_url"], tc.endpoint)
		}
		if provider["api_key"] != tc.key {
			t.Errorf("%s.%s.api_key = %v, want %s", tc.section, audioProvider, provider["api_key"], tc.key)
		}
		if provider["model"] != tc.model {
			t.Errorf("%s.%s.model = %v, want %s", tc.section, audioProvider, provider["model"], tc.model)
		}
	}
}

// TestPreStartVoiceKeepsOperatorProvider: an operator who chose a voice provider
// in the Hermes dashboard keeps it. Bloud still registers its endpoint, so the
// instance default stays one switch away in the app the person is using.
func TestPreStartVoiceKeepsOperatorProvider(t *testing.T) {
	dir := t.TempDir()
	seedConfig(t, dir, "tts:\n  provider: elevenlabs\n  elevenlabs:\n    voice_id: abc123\n")
	state := voiceState(dir,
		bindings.TranscriptionBinding{Endpoint: "https://audio.example.com/v1", APIKey: "sk-stt"},
		bindings.SpeechBinding{Endpoint: "https://speech.example.com/v1", APIKey: "sk-tts"})

	if _, err := voiceConfigurator().PreStart(context.Background(), state); err != nil {
		t.Fatalf("PreStart: %v", err)
	}

	doc := writtenConfig(t, dir)
	if got := nested(t, doc, ttsSection)["provider"]; got != "elevenlabs" {
		t.Errorf("the operator's tts.provider was overwritten: %v", got)
	}
	if got := nested(t, doc, ttsSection, "elevenlabs")["voice_id"]; got != "abc123" {
		t.Errorf("the operator's elevenlabs block was disturbed: %v", got)
	}
	// Registered anyway, so the dashboard can select it.
	if nested(t, doc, ttsSection, audioProvider)["base_url"] != "https://speech.example.com/v1" {
		t.Error("expected the Bloud speech endpoint to stay registered")
	}
	// STT had no selection of its own, so Bloud's stands.
	if got := nested(t, doc, sttSection)["provider"]; got != audioProvider {
		t.Errorf("stt.provider = %v, want %q", got, audioProvider)
	}
}

func TestPreStartVoiceIdempotent(t *testing.T) {
	dir := t.TempDir()
	state := voiceState(dir,
		bindings.TranscriptionBinding{Endpoint: "https://audio.example.com/v1", APIKey: "sk-stt"},
		bindings.SpeechBinding{Endpoint: "https://speech.example.com/v1", APIKey: "sk-tts"})
	c := voiceConfigurator()
	if _, err := c.PreStart(context.Background(), state); err != nil {
		t.Fatalf("first PreStart: %v", err)
	}
	changed, err := c.PreStart(context.Background(), state)
	if err != nil {
		t.Fatalf("second PreStart: %v", err)
	}
	if changed.RestartNeeded {
		t.Fatal("expected changed=false when the audio sections already match")
	}
}

// TestPreStartStripsVoiceWhenRowCleared: clearing a capability row in Settings
// takes the address and the selection back out, so the agent falls back to what
// Hermes would have done before Bloud had an opinion. A leftover
// `provider: openai` with no credential would fail every voice turn loudly.
func TestPreStartStripsVoiceWhenRowCleared(t *testing.T) {
	dir := t.TempDir()
	seedConfig(t, dir, "stt:\n  provider: openai\n  openai:\n    base_url: https://old.example.com/v1\n    api_key: sk-old\n    model: old-model\ntts:\n  provider: openai\n  openai:\n    base_url: https://old.example.com/v1\n    api_key: sk-old\n")

	if _, err := voiceConfigurator().PreStart(context.Background(), voiceState(dir, bindings.TranscriptionBinding{}, bindings.SpeechBinding{})); err != nil {
		t.Fatalf("PreStart: %v", err)
	}

	doc := writtenConfig(t, dir)
	for _, section := range []string{sttSection, ttsSection} {
		if _, ok := doc[section]; ok {
			t.Errorf("expected %s removed, got %v", section, doc[section])
		}
	}
}

// TestStripAudioKeepsOperatorProviderConfig: a sub-map holding a key Bloud never
// writes belongs to the operator, so the selection beside it stays too. Stripping
// Bloud's wiring must not undo a configuration someone built by hand.
func TestStripAudioKeepsOperatorProviderConfig(t *testing.T) {
	doc := map[string]any{
		ttsSection: map[string]any{
			"provider": audioProvider,
			audioProvider: map[string]any{
				"base_url": "https://bloud.example.com/v1",
				"api_key":  "sk-bloud",
				"voice":    "alloy",
			},
		},
	}
	stripAudio(doc, ttsSection)

	section := doc[ttsSection].(map[string]any)
	if section["provider"] != audioProvider {
		t.Errorf("provider = %v, want it left alone beside an operator key", section["provider"])
	}
	provider := section[audioProvider].(map[string]any)
	if provider["voice"] != "alloy" {
		t.Errorf("the operator's voice was disturbed: %v", provider["voice"])
	}
	if _, ok := provider["api_key"]; ok {
		t.Error("expected Bloud's credential removed")
	}
}

// TestPreStartVoiceNoCredential: an endpoint with no key must not leave an empty
// api_key. Hermes builds an OpenAI SDK client for both routes, and a blank
// bearer is a request the server rejects rather than a keyless endpoint.
func TestPreStartVoiceNoCredential(t *testing.T) {
	dir := t.TempDir()
	state := voiceState(dir,
		bindings.TranscriptionBinding{Endpoint: "http://192.168.1.20:8000/v1"},
		bindings.SpeechBinding{Endpoint: "http://192.168.1.20:8000/v1"})

	if _, err := voiceConfigurator().PreStart(context.Background(), state); err != nil {
		t.Fatalf("PreStart: %v", err)
	}

	doc := writtenConfig(t, dir)
	for _, section := range []string{sttSection, ttsSection} {
		provider := nested(t, doc, section, audioProvider)
		if _, ok := provider["api_key"]; ok {
			t.Errorf("%s: expected no api_key for a keyless endpoint, got %v", section, provider["api_key"])
		}
		if _, ok := provider["model"]; ok {
			t.Errorf("%s: expected no model when the row names none, got %v", section, provider["model"])
		}
	}
}

// TestMetadata_DeclaresTheVoiceContracts: the resolver binds only what the app
// declares, so a section written from a contract metadata.yaml never names is a
// section that stays empty forever. Both rows are `source: setting` because the
// provider is a Settings row with no container behind it.
func TestMetadata_DeclaresTheVoiceContracts(t *testing.T) {
	raw, err := os.ReadFile("metadata.yaml")
	if err != nil {
		t.Fatalf("reading metadata.yaml: %v", err)
	}
	var m struct {
		Integrations map[string]struct {
			Requires   []string `yaml:"requires"`
			Compatible []struct {
				App    string `yaml:"app"`
				Source string `yaml:"source"`
			} `yaml:"compatible"`
		} `yaml:"integrations"`
	}
	if err := yaml.Unmarshal(raw, &m); err != nil {
		t.Fatalf("parsing metadata.yaml: %v", err)
	}

	for _, contract := range []string{"transcription", "tts"} {
		integration, ok := m.Integrations[contract]
		if !ok {
			t.Errorf("integrations.%s is not declared, so no binding ever reaches the configurator", contract)
			continue
		}
		if len(integration.Requires) != 1 || integration.Requires[0] != "apiKey" {
			t.Errorf("integrations.%s.requires = %v, want [apiKey]: the credential is what the endpoint needs", contract, integration.Requires)
		}
		fromSetting := false
		for _, c := range integration.Compatible {
			if c.Source == "setting" {
				fromSetting = true
			}
		}
		if !fromSetting {
			t.Errorf("integrations.%s declares no `source: setting` provider, so the Settings row cannot fill it", contract)
		}
	}
}
