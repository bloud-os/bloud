// SPDX-License-Identifier: AGPL-3.0-only

package endpoints

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// SecretAPIKey is the secrets key holding an endpoint's token. It is one key per
// endpoint rather than one per contract because one OpenAI-compatible server
// answers every capability with the same token.
const SecretAPIKey = "apiKey"

// ProbeTimeout bounds one endpoint health probe. It is short because a health
// check must report a dead server instead of holding a reconciliation pass.
const ProbeTimeout = 5 * time.Second

// Secrets is the slice of the secrets manager the pool needs.
type Secrets interface {
	GetAppSecret(scope, key string) string
	SetAppSecret(scope, key, value string) error
}

// Reader reads and writes the pool and the capability selections. It is the only
// way either is reached: a configurator, an API module, and the migration all go
// through it, so the two stores cannot be updated separately.
type Reader struct {
	settings store.SettingsStoreInterface
	external store.ExternalAppStoreInterface
	secrets  Secrets
}

// New wires a reader over the three stores. Any of them may be nil, and the
// methods answer "nothing configured" rather than panicking, because a host-agent
// brought up before its stores exist still has to serve.
func New(settings store.SettingsStoreInterface, external store.ExternalAppStoreInterface, secrets Secrets) *Reader {
	return &Reader{settings: settings, external: external, secrets: secrets}
}

// Pool returns every endpoint, in the order the registry returns them.
func (r *Reader) Pool() ([]Endpoint, error) {
	if r.external == nil {
		return nil, nil
	}
	records, err := r.external.FindAllBySource(store.ExternalAppSourceForEndpoint(store.ExternalAppProtocolOpenAI))
	if err != nil {
		return nil, err
	}
	out := make([]Endpoint, 0, len(records))
	for _, rec := range records {
		if e, ok := FromExternal(rec); ok {
			out = append(out, e)
		}
	}
	return out, nil
}

// Find returns one endpoint by id.
func (r *Reader) Find(id string) (Endpoint, bool) {
	pool, err := r.Pool()
	if err != nil {
		return Endpoint{}, false
	}
	for _, e := range pool {
		if e.ID == id {
			return e, true
		}
	}
	return Endpoint{}, false
}

// APIKey returns the token stored for one endpoint, or "" when it has none.
func (r *Reader) APIKey(id string) string {
	if r.secrets == nil || strings.TrimSpace(id) == "" {
		return ""
	}
	return r.secrets.GetAppSecret(store.ExternalSecretScope(id), SecretAPIKey)
}

// SaveAPIKey stores or clears one endpoint's token.
func (r *Reader) SaveAPIKey(id, value string) error {
	if r.secrets == nil || strings.TrimSpace(id) == "" {
		return nil
	}
	return r.secrets.SetAppSecret(store.ExternalSecretScope(id), SecretAPIKey, value)
}

// SetDiscovery records the outcome of one model-list read: the list on a success,
// the reason on a failure. Both are stored rather than passed through the response
// so the next read of the pool says the same thing this one did.
func (r *Reader) SetDiscovery(id string, models []string, errText string) error {
	e, ok := r.Find(id)
	if !ok {
		return nil
	}
	e.Models = models
	e.ModelsError = strings.TrimSpace(errText)
	if e.ModelsError != "" {
		e.Health = HealthFailed
		e.HealthError = e.ModelsError
		return r.Save(e)
	}
	if err := r.Save(e); err != nil {
		return err
	}
	r.ProbeSelections(context.Background(), id)
	return nil
}

// Health returns one endpoint's health signal and its cause, or empty strings
// when the endpoint is gone.
func (r *Reader) Health(id string) (string, string) {
	e, ok := r.Find(id)
	if !ok {
		return "", ""
	}
	return e.Health, e.HealthError
}

// SetHealth records an endpoint health signal and its cause.
func (r *Reader) SetHealth(id, health, cause string) error {
	e, ok := r.Find(id)
	if !ok {
		return nil
	}
	e.Health = health
	e.HealthError = strings.TrimSpace(cause)
	if health == HealthHealthy {
		e.HealthError = ""
	}
	return r.Save(e)
}

// MarkSuspect records the weaker signal a consumer failure leaves on an endpoint
// whose own probe has not failed. A failed endpoint stays failed: the failure is
// the stronger, more useful truth.
func (r *Reader) MarkSuspect(id, cause string) error {
	e, ok := r.Find(id)
	if !ok || e.Health == HealthFailed {
		return nil
	}
	e.Health = HealthSuspect
	e.HealthError = strings.TrimSpace(cause)
	return r.Save(e)
}

// Probe calls the endpoint's model list and records healthy or failed with the
// cause. It distinguishes an HTTP status answer, a connection failure, and a
// timeout so the operator sees which one happened.
func (r *Reader) Probe(ctx context.Context, id string) (string, string) {
	health, cause := r.probeModelList(ctx, id)
	return r.recordProbeResult(id, health, cause)
}

// ProbeSelections probes the endpoint model list and every capability whose
// selection points at the endpoint. It stops at the first failure so a later
// passing probe cannot clear an earlier failure, and it records healthy only
// after every probe passes.
func (r *Reader) ProbeSelections(ctx context.Context, id string) (string, string) {
	health, cause := r.probeModelList(ctx, id)
	if health == HealthFailed {
		return r.recordProbeFailure(id, cause)
	}
	if health != HealthHealthy {
		return health, cause
	}
	sels, err := r.Selections()
	if err != nil {
		return r.Health(id)
	}
	for _, capability := range Capabilities {
		sel, ok := sels[capability]
		if !ok || sel.EndpointID != id {
			continue
		}
		health, cause = r.probeCapability(ctx, id, capability, sel.Model)
		if health == HealthFailed {
			return r.recordProbeFailure(id, cause)
		}
		if health != HealthHealthy {
			return health, cause
		}
	}
	_ = r.SetHealth(id, HealthHealthy, "")
	return HealthHealthy, ""
}

// ProbeCapability probes the route one capability dials with its selected model,
// so a server that answers /models while failing /embeddings is still recorded
// failed. Capabilities without a cheap capability probe fall back to the
// model-list probe.
func (r *Reader) ProbeCapability(ctx context.Context, id, capability, model string) (string, string) {
	health, cause := r.probeCapability(ctx, id, capability, model)
	return r.recordProbeResult(id, health, cause)
}

func (r *Reader) probeModelList(ctx context.Context, id string) (string, string) {
	e, ok := r.Find(id)
	if !ok {
		return "", ""
	}
	ep, err := e.Parsed()
	if err != nil {
		return HealthFailed, "invalid endpoint: " + err.Error()
	}
	return r.probeRequest(ctx, id, http.MethodGet, ep.ModelsURL(), nil, "")
}

func (r *Reader) probeCapability(ctx context.Context, id, capability, model string) (string, string) {
	if capability != ContractEmbeddings {
		return r.probeModelList(ctx, id)
	}
	e, ok := r.Find(id)
	if !ok {
		return "", ""
	}
	ep, err := e.Parsed()
	if err != nil {
		return HealthFailed, "invalid endpoint: " + err.Error()
	}
	payload := map[string]any{"input": "health check"}
	if m := strings.TrimSpace(model); m != "" {
		payload["model"] = m
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return HealthFailed, "invalid probe request: " + err.Error()
	}
	return r.probeRequest(ctx, id, http.MethodPost, ep.EmbeddingsURL(), body, "application/json")
}

// probeRequest performs one bounded health probe without recording the result.
// A multi-probe sequence records healthy only after its final probe passes.
func (r *Reader) probeRequest(ctx context.Context, id, method, rawURL string, body []byte, contentType string) (string, string) {
	probeCtx, cancel := context.WithTimeout(ctx, ProbeTimeout)
	defer cancel()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(probeCtx, method, rawURL, reader)
	if err != nil {
		return HealthFailed, "connection failure: " + err.Error()
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Accept", "application/json")
	if key := r.APIKey(id); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return HealthUnknown, ""
		}
		return HealthFailed, probeErrorCause(probeCtx, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if _, err := io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20)); err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return HealthUnknown, ""
		}
		return HealthFailed, probeErrorCause(probeCtx, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return HealthFailed, fmt.Sprintf("HTTP %s", resp.Status)
	}
	return HealthHealthy, ""
}

func (r *Reader) recordProbeResult(id, health, cause string) (string, string) {
	if health == HealthFailed {
		return r.recordProbeFailure(id, cause)
	}
	if health == HealthHealthy {
		_ = r.SetHealth(id, HealthHealthy, "")
	}
	return health, cause
}

func (r *Reader) recordProbeFailure(id, cause string) (string, string) {
	_ = r.SetHealth(id, HealthFailed, cause)
	return HealthFailed, cause
}

// probeErrorCause names a transport failure as a timeout or a connection failure
// instead of leaving the raw driver sentence to explain itself.
func probeErrorCause(ctx context.Context, err error) string {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return "timeout: " + err.Error()
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "timeout: " + err.Error()
	}
	return "connection failure: " + err.Error()
}

// Save upserts one endpoint. The id is the caller's: a stable id is what lets a
// capability selection, and a stored token, survive a rename.
func (r *Reader) Save(e Endpoint) error {
	if r.external == nil {
		return nil
	}
	return r.external.Upsert(ToExternal(e))
}

// Remove deletes one endpoint, clears every capability that pointed at it, and
// drops its token. A capability is cleared in the same breath because a selection
// that names a removed endpoint is not a pending choice, it is a broken one.
func (r *Reader) Remove(id string) error {
	sels, err := r.Selections()
	if err != nil {
		return err
	}
	changed := false
	for contract, sel := range sels {
		if sel.EndpointID == id {
			sels[contract] = Selection{}
			changed = true
		}
	}
	if changed {
		if err := r.writeSelections(sels); err != nil {
			return err
		}
	}
	if r.secrets != nil {
		if err := r.secrets.SetAppSecret(store.ExternalSecretScope(id), SecretAPIKey, ""); err != nil {
			return err
		}
	}
	if r.external == nil {
		return nil
	}
	return r.external.Delete(id)
}

// Selections returns the stored selections. A row that does not parse reads as
// empty rather than as an error: one unreadable row must not take every AI
// consumer down, and a capability with no row is simply not configured.
func (r *Reader) Selections() (map[string]Selection, error) {
	if r.settings == nil {
		return map[string]Selection{}, nil
	}
	raw, err := r.settings.Get(SettingCapabilities)
	if err != nil {
		return nil, err
	}
	out := map[string]Selection{}
	if strings.TrimSpace(raw) == "" {
		return out, nil
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return map[string]Selection{}, nil
	}
	return out, nil
}

// Selection returns what one capability points at.
func (r *Reader) Selection(contract string) Selection {
	sels, err := r.Selections()
	if err != nil {
		return Selection{}
	}
	return sels[contract]
}

// SetSelection points one capability at an endpoint and model, and leaves the
// other capabilities alone.
func (r *Reader) SetSelection(contract string, sel Selection) error {
	sels, err := r.Selections()
	if err != nil {
		return err
	}
	sels[contract] = sel
	return r.writeSelections(sels)
}

// Resolve answers what one capability points at: the endpoint and the model to ask
// it for. ok=false when the capability names no endpoint or names one that is
// gone, and the caller treats that as "not configured" and writes nothing.
func (r *Reader) Resolve(contract string) (Endpoint, Selection, bool) {
	sel := r.Selection(contract)
	if !sel.Configured() {
		return Endpoint{}, Selection{}, false
	}
	e, ok := r.Find(sel.EndpointID)
	if !ok || strings.TrimSpace(e.BaseURL) == "" {
		return Endpoint{}, Selection{}, false
	}
	return e, sel, true
}

// ResolveInference answers whether inference is configured: the selection
// names an endpoint in the pool and that endpoint has a model source, either
// the selected model or a discovered model list. The inference binding and the
// derived-install pass both call this function.
func (r *Reader) ResolveInference() (Endpoint, Selection, bool) {
	e, sel, ok := r.Resolve(ContractInference)
	if !ok {
		return Endpoint{}, Selection{}, false
	}
	if strings.TrimSpace(sel.Model) == "" && len(e.Models) == 0 {
		return Endpoint{}, Selection{}, false
	}
	if _, err := e.Parsed(); err != nil {
		return Endpoint{}, Selection{}, false
	}
	return e, sel, true
}

// ResolvedRecords projects every configured capability into the record shape
// resolution already speaks. A capability with no resolvable endpoint is
// omitted. The records are a view, not stored rows, and nothing writes them
// back.
func (r *Reader) ResolvedRecords() []*store.ExternalApp {
	out := make([]*store.ExternalApp, 0, len(Capabilities))
	for _, capability := range Capabilities {
		var e Endpoint
		var sel Selection
		var ok bool
		if capability == ContractInference {
			e, sel, ok = r.ResolveInference()
		} else {
			e, sel, ok = r.Resolve(capability)
		}
		if !ok {
			continue
		}
		values := map[string]string{}
		if sel.Model != "" {
			values["model"] = sel.Model
		}
		encoded := "{}"
		if len(values) > 0 {
			if b, err := json.Marshal(map[string]any{capability: values}); err == nil {
				encoded = string(b)
			}
		}
		out = append(out, &store.ExternalApp{
			ID:     e.ID,
			Kind:   string(store.ExternalAppKindProvider),
			Source: store.ExternalAppSourceForContract(capability),
			Name:   e.Name,
			URL:    e.BaseURL,
			Values: encoded,
		})
	}
	return out
}

func (r *Reader) writeSelections(sels map[string]Selection) error {
	if r.settings == nil {
		return nil
	}
	// Only the four known capabilities are stored, so a stray key from a rolled
	// back build cannot persist and outlive its reader.
	filtered := map[string]Selection{}
	for _, contract := range Capabilities {
		if sel, ok := sels[contract]; ok && sel.Configured() {
			filtered[contract] = sel
		}
	}
	encoded, err := json.Marshal(filtered)
	if err != nil {
		return err
	}
	return r.settings.Set(SettingCapabilities, string(encoded))
}
