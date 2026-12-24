// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/endpoints"
	"github.com/bloud-os/bloud/services/host-agent/internal/inference"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// aiSettingsModule owns the AI settings surface: the endpoint pool, the four
// capability rows that point at it, and the model discovery that fills them.
//
// It is a separate module from settingsModule rather than a few more handlers on
// it, because it reads a different set of collaborators (the secrets manager and
// the catalog, for the "served to" view) and its own request/response types.
type aiSettingsModule struct {
	secrets  configurator.AppSecretsProvider
	appStore store.AppStoreInterface
	catalog  catalog.CacheInterface
	orch     orchestratorCaller
	logger   *slog.Logger
	// ai is the pool and the selections. It owns the two stores behind them, so
	// the surface cannot write one and forget the other.
	ai *endpoints.Reader
}

// discoveryTimeout bounds one endpoint's model list call. A save that waits on a
// dead server is indistinguishable from a save that hung, so the wait is capped
// well under the router's own timeout and the failure is reported as a field.
const discoveryTimeout = 8 * time.Second

// aiEndpointResponse is one endpoint as the UI sees it. The credential is never
// included: only whether one is stored.
type aiEndpointResponse struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	BaseURL string   `json:"baseUrl"`
	Models  []string `json:"models,omitempty"`
	// HasAPIKey drives the "a key is saved" indicator. Whether the endpoint needs
	// one is not something Bloud can probe, so the operator states it and the UI
	// only ever reports what is stored.
	HasAPIKey bool `json:"hasApiKey"`
	// ModelsError carries why the last discovery failed, so a reload shows a
	// reason instead of an empty list that looks like a page still loading.
	ModelsError string `json:"modelsError,omitempty"`
}

// aiCapabilityResponse is one capability row: what it points at, and which
// installed apps the resolver would hand it to.
type aiCapabilityResponse struct {
	EndpointID string   `json:"endpointId,omitempty"`
	Model      string   `json:"model,omitempty"`
	ServedTo   []string `json:"servedTo,omitempty"`
}

type aiSettingsResponse struct {
	Endpoints    []aiEndpointResponse            `json:"endpoints"`
	Capabilities map[string]aiCapabilityResponse `json:"capabilities"`
}

// endpointWriteRequest is the body for creating or updating one endpoint. APIKey
// is a pointer so an omitted field means "keep the stored credential" and an
// explicit empty string means "clear it".
type endpointWriteRequest struct {
	Name    string  `json:"name"`
	BaseURL string  `json:"baseUrl"`
	APIKey  *string `json:"apiKey"`
}

// GetAIHandler returns the pool and the four capability rows.
func (m *aiSettingsModule) GetAIHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		pool, err := m.ai.Pool()
		if err != nil {
			respondError(w, http.StatusInternalServerError, "could not read the AI endpoints")
			return
		}
		resp := aiSettingsResponse{
			Endpoints:    make([]aiEndpointResponse, 0, len(pool)),
			Capabilities: map[string]aiCapabilityResponse{},
		}
		for _, e := range pool {
			resp.Endpoints = append(resp.Endpoints, aiEndpointResponse{
				ID:          e.ID,
				Name:        e.Name,
				BaseURL:     e.BaseURL,
				Models:      e.Models,
				HasAPIKey:   m.ai.APIKey(e.ID) != "",
				ModelsError: m.ai.ModelsError(e.ID),
			})
		}
		for _, capability := range endpoints.Capabilities {
			sel := m.ai.Selection(capability)
			resp.Capabilities[capability] = aiCapabilityResponse{
				EndpointID: sel.EndpointID,
				Model:      sel.Model,
				ServedTo:   m.servedTo(capability),
			}
		}
		respondJSON(w, http.StatusOK, resp)
	}
}

// CreateEndpointHandler adds one endpoint. Discovery runs before the response, so
// the model list the operator gets back is the one the server just read.
func (m *aiSettingsModule) CreateEndpointHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req endpointWriteRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			respondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		ep, ok := parseEndpointOr400(w, req.BaseURL, req.Name)
		if !ok {
			return
		}
		id := newEndpointID()
		// The credential lands first. A save that cannot store the key must not
		// leave an endpoint behind that has none, and rolling the endpoint back
		// with Remove cannot work either: Remove clears the secret through the
		// same store that just refused the write. A failed key write therefore
		// stores nothing at all.
		if req.APIKey != nil {
			if err := m.ai.SaveAPIKey(id, *req.APIKey); err != nil {
				m.logger.Error("failed to store an AI endpoint credential", "error", err)
				respondError(w, http.StatusInternalServerError, "could not store the AI endpoint credential; the endpoint was not saved")
				return
			}
		}
		if err := m.ai.Save(endpoints.Endpoint{ID: id, Name: strings.TrimSpace(req.Name), BaseURL: ep.String()}); err != nil {
			m.logger.Error("failed to store an AI endpoint", "error", err)
			if req.APIKey != nil {
				if clearErr := m.ai.SaveAPIKey(id, ""); clearErr != nil {
					m.logger.Error("could not roll back a stored AI endpoint credential", "error", clearErr)
				}
			}
			respondError(w, http.StatusInternalServerError, "could not store the AI endpoint")
			return
		}
		m.discover(id, derefOrEmpty(req.APIKey))
		requestConvergence(m.orch)
		m.respondEndpoint(w, id)
	}
}

// UpdateEndpointHandler changes one endpoint. A new address or a new key re-runs
// discovery, because both change what the server can answer; a rename does not.
func (m *aiSettingsModule) UpdateEndpointHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		existing, found := m.ai.Find(id)
		if !found {
			respondError(w, http.StatusNotFound, "no such AI endpoint")
			return
		}
		var req endpointWriteRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			respondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		ep, ok := parseEndpointOr400(w, req.BaseURL, req.Name)
		if !ok {
			return
		}
		oldKey := m.ai.APIKey(id)
		apiKey := oldKey
		if req.APIKey != nil {
			apiKey = *req.APIKey
		}
		redial := ep.String() != existing.BaseURL || (req.APIKey != nil && *req.APIKey != oldKey)

		// The credential lands first, for the same reason as on create: a refused
		// key write must not leave the endpoint half-changed, and the endpoint
		// write is the only one that can be rolled back when the store works.
		if req.APIKey != nil {
			if err := m.ai.SaveAPIKey(id, *req.APIKey); err != nil {
				m.logger.Error("failed to store an AI endpoint credential", "error", err)
				respondError(w, http.StatusInternalServerError, "could not store the AI endpoint credential; the endpoint keeps its previous values")
				return
			}
		}
		if err := m.ai.Save(endpoints.Endpoint{
			ID: id, Name: strings.TrimSpace(req.Name), BaseURL: ep.String(),
			// The list is dropped on a redial rather than kept: a list from the
			// address the operator just replaced is not a stale guess at the new
			// one, it is a different server's answer.
			Models:      keepOrClear(existing.Models, redial),
			Health:      existing.Health,
			HealthError: existing.HealthError,
		}); err != nil {
			m.logger.Error("failed to store an AI endpoint", "error", err)
			if req.APIKey != nil {
				if restoreErr := m.ai.SaveAPIKey(id, oldKey); restoreErr != nil {
					m.logger.Error("could not roll back a stored AI endpoint credential", "error", restoreErr)
				}
			}
			respondError(w, http.StatusInternalServerError, "could not store the AI endpoint")
			return
		}
		if redial {
			m.discover(id, apiKey)
		}
		requestConvergence(m.orch)
		m.respondEndpoint(w, id)
	}
}

// DeleteEndpointHandler removes one endpoint and clears every capability that
// pointed at it.
func (m *aiSettingsModule) DeleteEndpointHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		if _, found := m.ai.Find(id); !found {
			respondError(w, http.StatusNotFound, "no such AI endpoint")
			return
		}
		if err := m.ai.Remove(id); err != nil {
			m.logger.Error("failed to remove an AI endpoint", "error", err)
			respondError(w, http.StatusInternalServerError, "could not remove the AI endpoint")
			return
		}
		requestConvergence(m.orch)
		respondJSON(w, http.StatusOK, map[string]any{"removed": id})
	}
}

// DiscoverHandler re-reads every endpoint's model list and returns the pool.
//
// The dashboard calls it when the AI tab opens. Discovery is what makes the model
// pickers worth using, and an operator who added an endpoint days ago has no other
// way to learn that the server gained a model since.
func (m *aiSettingsModule) DiscoverHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		pool, err := m.ai.Pool()
		if err != nil {
			respondError(w, http.StatusInternalServerError, "could not read the AI endpoints")
			return
		}
		for _, e := range pool {
			m.discover(e.ID, m.ai.APIKey(e.ID))
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// capabilityWriteRequest is the body for one capability row. An empty EndpointID
// clears the row, which is how a capability is switched off without deleting the
// endpoint it was pointing at.
type capabilityWriteRequest struct {
	EndpointID string `json:"endpointId"`
	Model      string `json:"model"`
}

// SetCapabilityHandler points one capability at an endpoint and model.
func (m *aiSettingsModule) SetCapabilityHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		capability := chi.URLParam(r, "capability")
		if !endpoints.IsCapability(capability) {
			respondError(w, http.StatusNotFound, "no such capability")
			return
		}
		var req capabilityWriteRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			respondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		previous := m.ai.Selection(capability)
		sel := endpoints.Selection{EndpointID: strings.TrimSpace(req.EndpointID), Model: strings.TrimSpace(req.Model)}
		if sel.Configured() {
			if _, found := m.ai.Find(sel.EndpointID); !found {
				respondError(w, http.StatusBadRequest, "that endpoint does not exist")
				return
			}
		}
		if err := m.ai.SetSelection(capability, sel); err != nil {
			m.logger.Error("failed to store an AI capability selection", "capability", capability, "error", err)
			respondError(w, http.StatusInternalServerError, "could not store the AI capability")
			return
		}
		probeCtx := context.WithoutCancel(r.Context())
		if sel.Configured() {
			m.ai.ProbeSelections(probeCtx, sel.EndpointID)
		}
		if previous.Configured() && previous.EndpointID != sel.EndpointID {
			m.ai.ProbeSelections(probeCtx, previous.EndpointID)
		}
		requestConvergence(m.orch)
		respondJSON(w, http.StatusOK, map[string]any{"endpointId": sel.EndpointID, "model": sel.Model})
	}
}

// discover reads one endpoint's model list and stores what it found. A failure
// clears the list and records why, and never fails the request that triggered it:
// an unreachable server is a fact about the server, not a reason to refuse the
// operator's save.
func (m *aiSettingsModule) discover(id, apiKey string) {
	endpoint, found := m.ai.Find(id)
	if !found {
		return
	}
	var models []string
	errText := ""
	ep, err := inference.ParseEndpoint(endpoint.BaseURL)
	if err != nil {
		errText = err.Error()
	} else if models, err = fetchModels(ep, apiKey); err != nil {
		errText = err.Error()
	}
	if err := m.ai.SetDiscovery(id, models, errText); err != nil {
		m.logger.Warn("could not store the model list for an AI endpoint", "id", id, "error", err)
	}
}

func (m *aiSettingsModule) respondEndpoint(w http.ResponseWriter, id string) {
	e, found := m.ai.Find(id)
	if !found {
		respondError(w, http.StatusInternalServerError, "the AI endpoint did not persist")
		return
	}
	respondJSON(w, http.StatusOK, aiEndpointResponse{
		ID:          e.ID,
		Name:        e.Name,
		BaseURL:     e.BaseURL,
		Models:      e.Models,
		HasAPIKey:   m.ai.APIKey(id) != "",
		ModelsError: m.ai.ModelsError(id),
	})
}

// servedTo names each installed app that declares one capability. It reads the
// same declaration the resolver reads, so the UI cannot show a wiring the app
// does not have.
func (m *aiSettingsModule) servedTo(capability string) []string {
	out := []string{}
	if m.appStore == nil || m.catalog == nil {
		return out
	}
	apps, err := m.appStore.GetAll()
	if err != nil {
		return out
	}
	for _, app := range apps {
		if app.IsSystem {
			continue
		}
		catalogApp, err := m.catalog.Get(app.CatalogID)
		if err != nil || catalogApp == nil {
			continue
		}
		if _, declares := catalogApp.Integrations[capability]; declares {
			out = append(out, app.CatalogID)
		}
	}
	return out
}

// keepOrClear returns the old list when nothing about the endpoint's reach changed,
// and nothing when it did.
func keepOrClear(models []string, redial bool) []string {
	if redial {
		return nil
	}
	return models
}

func parseEndpointOr400(w http.ResponseWriter, baseURL, name string) (inference.Endpoint, bool) {
	ep, err := inference.ParseEndpoint(baseURL)
	if err != nil {
		respondError(w, http.StatusBadRequest, fmt.Sprintf("endpoint %q: %s", strings.TrimSpace(name), err))
		return inference.Endpoint{}, false
	}
	return ep, true
}

// newEndpointID mints an id for a new endpoint. The id is stable once written: it
// keys the stored credential and every capability selection, so a rename must
// never be able to change it.
func newEndpointID() string {
	return fmt.Sprintf("ep-%d", time.Now().UnixNano())
}

func derefOrEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// fetchModels calls the OpenAI-compatible GET /models with a bounded timeout.
func fetchModels(ep inference.Endpoint, apiKey string) ([]string, error) {
	req, err := http.NewRequest(http.MethodGet, ep.ModelsURL(), nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	req.Header.Set("Accept", "application/json")

	client := &http.Client{Timeout: discoveryTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not reach %s: %w%s", ep.ModelsURL(), err, ep.MissingAPIPrefixHint())
	}
	defer resp.Body.Close() //nolint:errcheck // read-only response body; nothing to act on

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%s returned %s%s", ep.ModelsURL(), resp.Status, ep.MissingAPIPrefixHint())
	}

	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("response is not an OpenAI model list: %w", err)
	}

	models := make([]string, 0, len(parsed.Data))
	for _, d := range parsed.Data {
		if d.ID != "" {
			models = append(models, d.ID)
		}
	}
	return models, nil
}

// RegisterAIRoutes mounts the AI settings surface on an admin router.
func RegisterAIRoutes(mod *aiSettingsModule, r chi.Router) {
	r.Get("/settings/ai", mod.GetAIHandler())
	r.Post("/settings/ai/endpoints", mod.CreateEndpointHandler())
	r.Put("/settings/ai/endpoints/{id}", mod.UpdateEndpointHandler())
	r.Delete("/settings/ai/endpoints/{id}", mod.DeleteEndpointHandler())
	r.Post("/settings/ai/discover", mod.DiscoverHandler())
	r.Put("/settings/ai/capabilities/{capability}", mod.SetCapabilityHandler())
}
