// SPDX-License-Identifier: AGPL-3.0-only

// Package endpoints holds the AI endpoint pool and the capability selections that
// point at it.
//
// An endpoint is one OpenAI-compatible server the operator added: an address, a
// name, and the model list Bloud read from it. It fills no contract by itself. A
// capability (chat, transcription, embeddings, text to speech) names one endpoint
// and one model, and that pair is what a consumer of the matching contract is
// handed.
//
// This is the one place Bloud picks between two providers, and the operator makes
// the pick. Why that does not contradict invariant 15 is in
// docs/specs/contracts.md, under "The pool behind the four rows".
package endpoints

import (
	"encoding/json"
	"strings"

	"github.com/bloud-os/bloud/services/host-agent/internal/inference"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// The four capabilities a capability row offers. Each name is a contract name: a
// consumer declares the same name under `integrations:` and receives whatever
// the operator pointed the row at.
const (
	ContractInference     = "inference"
	ContractTranscription = "transcription"
	ContractEmbeddings    = "embeddings"
	ContractSpeech        = "tts"
)

// Capabilities lists the contracts in the order the Settings surface shows them.
// The order is the order a person is likely to want them in: the model an app
// chats with first, then the two audio jobs, then embeddings last because
// changing it later will not match the vectors already stored.
var Capabilities = []string{
	ContractInference,
	ContractTranscription,
	ContractSpeech,
	ContractEmbeddings,
}

// IsCapability reports whether a contract name is one of the four a capability row
// fills.
func IsCapability(contract string) bool {
	for _, c := range Capabilities {
		if c == contract {
			return true
		}
	}
	return false
}

// SettingCapabilities is the settings key holding the selections as one JSON
// object keyed by contract. One row, because the four are read together on every
// resolution pass and written together whenever the pool changes.
const SettingCapabilities = "ai_capabilities"

// ValueModels is the endpoint record's values key holding the last discovered
// model list, newline-joined. It is a display-and-selection convenience and not
// authority: a server gains and loses models without telling Bloud.
const ValueModels = "models"

// ValueModelsError is the endpoint record's values key holding why the last
// discovery failed. It is stored rather than carried on the response so a reload
// shows a reason instead of an empty list that reads as a page still loading.
const ValueModelsError = "modelsError"

// Endpoint health states. A failed endpoint answers an error or does not answer
// at all. A suspect endpoint answered a probe, but a consumer that depends on it
// failed anyway, so the graph carries the weaker signal until the next good probe.
const (
	HealthUnknown = ""
	HealthHealthy = "healthy"
	HealthFailed  = "failed"
	HealthSuspect = "suspect"
)

// ValueHealth and ValueHealthError hold the endpoint's last health signal and
// the reason for a failure or suspect state. Both live in the record's values
// so every reader of the pool sees the same health without a shared process map.
const (
	ValueHealth      = "health"
	ValueHealthError = "healthError"
)

// valuesNamespace is the values column's namespace for endpoint records. That
// column is keyed by contract, and an endpoint belongs to none of them.
const valuesNamespace = "endpoint"

// Endpoint is one server in the pool. The credential is absent by construction:
// it lives in the secrets manager under the record's `external/<id>` scope, and a
// struct that could carry it would end up echoed into a settings response.
type Endpoint struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	BaseURL string   `json:"baseUrl"`
	Models  []string `json:"models,omitempty"`
	// ModelsError is why the last discovery failed, empty when it succeeded.
	ModelsError string `json:"modelsError,omitempty"`
	// Health is the last health signal for this endpoint: healthy, failed, or
	// suspect. Unknown means no probe has run yet.
	Health string `json:"health,omitempty"`
	// HealthError carries the cause behind a failed or suspect health signal.
	HealthError string `json:"healthError,omitempty"`
}

// Selection is what one capability points at: a pool endpoint, and the model to
// ask it for. An empty Model asks the endpoint's own default.
type Selection struct {
	EndpointID string `json:"endpointId"`
	Model      string `json:"model,omitempty"`
}

// Configured reports whether the selection names an endpoint at all. Whether that
// endpoint still exists is a question for the pool, not for this row.
func (s Selection) Configured() bool {
	return strings.TrimSpace(s.EndpointID) != ""
}

// Parsed returns the endpoint's base URL in the shared parsed form. It keeps
// stored-address validation on the same rule the settings write uses, so a
// caller does not repeat ParseEndpoint over the record.
func (e Endpoint) Parsed() (inference.Endpoint, error) {
	return inference.ParseEndpoint(e.BaseURL)
}

// FromExternal converts one record, reporting whether it is a pool endpoint.
func FromExternal(app *store.ExternalApp) (Endpoint, bool) {
	if app == nil {
		return Endpoint{}, false
	}
	kind, ref, ok := store.ParseExternalAppSource(app.Source)
	if !ok || kind != store.ExternalAppSourceKindEndpoint || ref != store.ExternalAppProtocolOpenAI {
		return Endpoint{}, false
	}
	return Endpoint{
		ID:          app.ID,
		Name:        app.Name,
		BaseURL:     app.URL,
		Models:      splitModels(app.Value(valuesNamespace, ValueModels)),
		ModelsError: app.Value(valuesNamespace, ValueModelsError),
		Health:      app.Value(valuesNamespace, ValueHealth),
		HealthError: app.Value(valuesNamespace, ValueHealthError),
	}, true
}

// ToExternal renders the reverse: the record an endpoint is stored as. The
// endpoint's own stable ID becomes the record ID, which is what keeps a rename
// from reading as remove-plus-add to a consumer mid-reconcile.
func ToExternal(e Endpoint) *store.ExternalApp {
	fields := map[string]string{}
	if len(e.Models) > 0 {
		fields[ValueModels] = strings.Join(e.Models, "\n")
	}
	if e.ModelsError != "" {
		fields[ValueModelsError] = e.ModelsError
	}
	if e.Health != "" {
		fields[ValueHealth] = e.Health
	}
	if e.HealthError != "" {
		fields[ValueHealthError] = e.HealthError
	}
	encoded := "{}"
	if len(fields) > 0 {
		b, err := json.Marshal(map[string]any{valuesNamespace: fields})
		if err == nil {
			encoded = string(b)
		}
	}
	return &store.ExternalApp{
		ID:     e.ID,
		Kind:   string(store.ExternalAppKindProvider),
		Source: store.ExternalAppSourceForEndpoint(store.ExternalAppProtocolOpenAI),
		Name:   e.Name,
		URL:    e.BaseURL,
		Values: encoded,
	}
}

// splitModels turns the stored newline-joined list back into a slice, dropping
// blanks so a trailing newline does not become a phantom model.
func splitModels(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, "\n")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
