// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/endpoints"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/bloud-os/bloud/services/host-agent/internal/testdb"
)

// Settings -> AI is the largest settings surface. The rules it owns are all write
// rules: which store holds an endpoint, where the credential lands, what an
// omitted key means, what a removal takes with it, and the fact that a save never
// waits on a server that is down. The page looked correct through every one of
// those bugs once already.

// modelsServer is a stand-in OpenAI-compatible server. It answers /v1/models with
// the ids a test names, and it records the bearer it was given, so a test can
// assert the stored credential is the one that got dialed.
type modelsServer struct {
	server     *httptest.Server
	models     []string
	status     int
	gotBearer  string
	dialCount  int
	requireKey bool
}

func newModelsServer(t *testing.T, models ...string) *modelsServer {
	t.Helper()
	ms := &modelsServer{models: models, status: http.StatusOK}
	ms.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ms.dialCount++
		ms.gotBearer = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if ms.requireKey && ms.gotBearer == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if ms.status != http.StatusOK {
			w.WriteHeader(ms.status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"data":[%s]}`, quotedIDs(ms.models))
	}))
	t.Cleanup(ms.server.Close)
	return ms
}

func quotedIDs(ids []string) string {
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, fmt.Sprintf(`{"id":%q}`, id))
	}
	return strings.Join(parts, ",")
}

// url is the base URL an operator would type: the OpenAI wire lives under /v1.
func (ms *modelsServer) url() string { return ms.server.URL + "/v1" }

type aiHarness struct {
	mod      *aiSettingsModule
	secrets  *fakeSecrets
	orch     *FakeOrchestrator
	appStore *FakeAppStore
	catalog  *FakeCatalogCache
	ai       *endpoints.Reader
}

func newAIHarness(t *testing.T) *aiHarness {
	t.Helper()
	db := testdb.SetupTestDB(t)
	secrets := newFakeSecrets()
	ai := endpoints.New(store.NewSettingsStore(db), store.NewExternalAppStore(db), secrets)
	h := &aiHarness{
		secrets:  secrets,
		orch:     newFakeOrchestrator(),
		appStore: NewFakeAppStore(),
		catalog:  NewFakeCatalogCache(),
		ai:       ai,
	}
	h.mod = &aiSettingsModule{
		ai:       ai,
		secrets:  secrets,
		appStore: h.appStore,
		catalog:  h.catalog,
		orch:     h.orch,
		logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	return h
}

func (h *aiHarness) router() chi.Router {
	r := chi.NewRouter()
	RegisterAIRoutes(h.mod, r)
	return r
}

func (h *aiHarness) do(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.router().ServeHTTP(w, req)
	return w
}

func (h *aiHarness) get(t *testing.T) aiSettingsResponse {
	t.Helper()
	w := h.do(t, http.MethodGet, "/settings/ai", "")
	require.Equal(t, http.StatusOK, w.Code)
	var out aiSettingsResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	return out
}

func (h *aiHarness) create(t *testing.T, body string) *httptest.ResponseRecorder {
	return h.do(t, http.MethodPost, "/settings/ai/endpoints", body)
}

func (h *aiHarness) update(t *testing.T, id, body string) *httptest.ResponseRecorder {
	return h.do(t, http.MethodPut, "/settings/ai/endpoints/"+id, body)
}

func (h *aiHarness) setCapability(t *testing.T, capability, body string) *httptest.ResponseRecorder {
	return h.do(t, http.MethodPut, "/settings/ai/capabilities/"+capability, body)
}

// endpointID returns the id of the only endpoint in the pool.
func (h *aiHarness) endpointID(t *testing.T) string {
	t.Helper()
	pool, err := h.ai.Pool()
	require.NoError(t, err)
	require.Len(t, pool, 1)
	return pool[0].ID
}

func TestCreateEndpointHandler_StoresAndDiscovers(t *testing.T) {
	h := newAIHarness(t)
	upstream := newModelsServer(t, "gpt-4o", "text-embedding-3-small")

	w := h.create(t, fmt.Sprintf(`{"name":"OpenAI","baseUrl":%q,"apiKey":"sk-abc"}`, upstream.url()))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	var got aiEndpointResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, "OpenAI", got.Name)
	assert.Equal(t, []string{"gpt-4o", "text-embedding-3-small"}, got.Models)
	assert.True(t, got.HasAPIKey)
	assert.Empty(t, got.ModelsError)
	assert.Equal(t, "sk-abc", upstream.gotBearer, "the stored credential is the one dialed")
	assert.Equal(t, 1, h.orch.IntentCount(), "a new endpoint asks for a pass so consumers re-read it")
}

// An unreachable endpoint is a fact about the server, not a reason to refuse the
// operator's save. The record lands, the reason lands, and the status is a success.
func TestCreateEndpointHandler_ASaveSurvivesAnUnreachableEndpoint(t *testing.T) {
	h := newAIHarness(t)

	w := h.create(t, `{"name":"Down","baseUrl":"http://127.0.0.1:1/v1","apiKey":"sk-x"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	var got aiEndpointResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Empty(t, got.Models)
	assert.NotEmpty(t, got.ModelsError, "the reason is stored, so a reload shows it instead of an empty list")
	assert.Equal(t, "Down", got.Name)
}

func TestCreateEndpointHandler_RejectsAnEndpointThatDoesNotParse(t *testing.T) {
	h := newAIHarness(t)

	w := h.create(t, `{"name":"Bad","baseUrl":"not a url?with=query"}`)
	assert.Equal(t, http.StatusBadRequest, w.Code)

	pool, err := h.ai.Pool()
	require.NoError(t, err)
	assert.Empty(t, pool, "a rejected write stores nothing")
}

// The credential is part of the save, not a side note. When the store refuses
// the key, the handler must not answer success: the operator would see a saved
// key that the store does not hold, and the first request would fail at the
// provider. No half-written endpoint may survive the refusal either.
func TestCreateEndpointHandler_AKeyThatFailsToStoreIsAnError(t *testing.T) {
	h := newAIHarness(t)
	upstream := newModelsServer(t, "m1")
	h.secrets.failKeys = true

	w := h.create(t, fmt.Sprintf(`{"name":"One","baseUrl":%q,"apiKey":"sk-bad"}`, upstream.url()))
	require.Equal(t, http.StatusInternalServerError, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "could not store the AI endpoint credential")

	pool, err := h.ai.Pool()
	require.NoError(t, err)
	assert.Empty(t, pool, "a failed key write leaves no half-written endpoint")
	assert.Equal(t, 0, upstream.dialCount, "nothing dials a server for an endpoint that was not stored")
}

// The same rule on edit: a refused key write answers an error and leaves the
// stored endpoint and its credential untouched.
func TestUpdateEndpointHandler_AKeyThatFailsToStoreKeepsTheEndpoint(t *testing.T) {
	h := newAIHarness(t)
	upstream := newModelsServer(t, "m1")
	require.Equal(t, http.StatusOK, h.create(t, fmt.Sprintf(`{"name":"One","baseUrl":%q,"apiKey":"sk-old"}`, upstream.url())).Code)
	id := h.endpointID(t)
	h.secrets.failKeys = true

	w := h.update(t, id, fmt.Sprintf(`{"name":"Renamed","baseUrl":%q,"apiKey":"sk-new"}`, upstream.url()))
	require.Equal(t, http.StatusInternalServerError, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "could not store the AI endpoint credential")

	got := h.mustEndpoint(t, id)
	assert.Equal(t, "One", got.Name, "the endpoint keeps its previous values")
	assert.Equal(t, "sk-old", h.ai.APIKey(id), "the stored credential is untouched")
}

func TestUpdateEndpointHandler_OmittedKeyKeepsTheStoredOne(t *testing.T) {
	h := newAIHarness(t)
	upstream := newModelsServer(t, "m1")
	require.Equal(t, http.StatusOK, h.create(t, fmt.Sprintf(`{"name":"One","baseUrl":%q,"apiKey":"sk-keep"}`, upstream.url())).Code)
	id := h.endpointID(t)

	w := h.update(t, id, fmt.Sprintf(`{"name":"Renamed","baseUrl":%q}`, upstream.url()))
	require.Equal(t, http.StatusOK, w.Code)

	assert.Equal(t, "sk-keep", h.ai.APIKey(id))
	assert.Equal(t, "Renamed", h.mustEndpoint(t, id).Name)
}

func (h *aiHarness) mustEndpoint(t *testing.T, id string) endpoints.Endpoint {
	t.Helper()
	e, found := h.ai.Find(id)
	require.True(t, found)
	return e
}

// A rename does not need the server again. A new address does, and the list from
// the address it replaces is dropped rather than left as a guess about the new one.
func TestUpdateEndpointHandler_ANewAddressRedialsAndDropsTheOldList(t *testing.T) {
	h := newAIHarness(t)
	first := newModelsServer(t, "old-model")
	second := newModelsServer(t, "new-model")
	require.Equal(t, http.StatusOK, h.create(t, fmt.Sprintf(`{"name":"One","baseUrl":%q}`, first.url())).Code)
	id := h.endpointID(t)

	require.Equal(t, http.StatusOK, h.update(t, id, fmt.Sprintf(`{"name":"One","baseUrl":%q}`, second.url())).Code)

	got := h.mustEndpoint(t, id)
	assert.Equal(t, []string{"new-model"}, got.Models)
	assert.Equal(t, 2, first.dialCount)
	assert.Equal(t, 2, second.dialCount)
}

func TestUpdateEndpointHandler_ARenameDoesNotDial(t *testing.T) {
	h := newAIHarness(t)
	upstream := newModelsServer(t, "m1")
	require.Equal(t, http.StatusOK, h.create(t, fmt.Sprintf(`{"name":"One","baseUrl":%q}`, upstream.url())).Code)
	id := h.endpointID(t)
	dials := upstream.dialCount

	require.Equal(t, http.StatusOK, h.update(t, id, fmt.Sprintf(`{"name":"Two","baseUrl":%q}`, upstream.url())).Code)
	assert.Equal(t, dials, upstream.dialCount, "nothing about the server changed, so nothing is re-read")
}

func TestUpdateEndpointHandler_UnknownIDIsNotFound(t *testing.T) {
	h := newAIHarness(t)

	assert.Equal(t, http.StatusNotFound, h.update(t, "nope", `{"name":"X","baseUrl":"http://x.test/v1"}`).Code)
}

func TestDeleteEndpointHandler_TakesTheKeyAndClearsTheCapability(t *testing.T) {
	h := newAIHarness(t)
	upstream := newModelsServer(t, "m1")
	require.Equal(t, http.StatusOK, h.create(t, fmt.Sprintf(`{"name":"One","baseUrl":%q,"apiKey":"sk"}`, upstream.url())).Code)
	id := h.endpointID(t)
	require.Equal(t, http.StatusOK, h.setCapability(t, endpoints.ContractInference,
		fmt.Sprintf(`{"endpointId":%q,"model":"m1"}`, id)).Code)

	w := h.do(t, http.MethodDelete, "/settings/ai/endpoints/"+id, "")
	require.Equal(t, http.StatusOK, w.Code)

	pool, err := h.ai.Pool()
	require.NoError(t, err)
	assert.Empty(t, pool)
	assert.Equal(t, "", h.ai.APIKey(id))
	assert.Equal(t, endpoints.Selection{}, h.ai.Selection(endpoints.ContractInference),
		"a capability must not be left naming an endpoint that is gone")
}

func TestSetCapabilityHandler_PointsACapabilityAtAnEndpoint(t *testing.T) {
	h := newAIHarness(t)
	upstream := newModelsServer(t, "whisper-1")
	require.Equal(t, http.StatusOK, h.create(t, fmt.Sprintf(`{"name":"One","baseUrl":%q}`, upstream.url())).Code)
	id := h.endpointID(t)

	w := h.setCapability(t, endpoints.ContractTranscription, fmt.Sprintf(`{"endpointId":%q,"model":"whisper-1"}`, id))
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, endpoints.Selection{EndpointID: id, Model: "whisper-1"}, h.ai.Selection(endpoints.ContractTranscription))
	assert.Equal(t, 2, h.orch.IntentCount(), "one for the endpoint, one for the capability")
}

func TestSetCapabilityHandler_EmptyEndpointClearsTheRow(t *testing.T) {
	h := newAIHarness(t)
	upstream := newModelsServer(t, "m1")
	require.Equal(t, http.StatusOK, h.create(t, fmt.Sprintf(`{"name":"One","baseUrl":%q}`, upstream.url())).Code)
	id := h.endpointID(t)
	require.Equal(t, http.StatusOK, h.setCapability(t, endpoints.ContractEmbeddings, fmt.Sprintf(`{"endpointId":%q,"model":"e"}`, id)).Code)

	require.Equal(t, http.StatusOK, h.setCapability(t, endpoints.ContractEmbeddings, `{"endpointId":"","model":""}`).Code)
	assert.Equal(t, endpoints.Selection{}, h.ai.Selection(endpoints.ContractEmbeddings))
}

func TestSetCapabilityHandler_RejectsAnUnknownCapability(t *testing.T) {
	h := newAIHarness(t)

	assert.Equal(t, http.StatusNotFound, h.setCapability(t, "telepathy", `{"endpointId":"x"}`).Code)
}

// A capability that names an endpoint the pool does not have would resolve to
// nothing, so the write is refused where the operator can see it rather than
// discovered later by an app that got no binding.
func TestSetCapabilityHandler_RejectsAnEndpointThatDoesNotExist(t *testing.T) {
	h := newAIHarness(t)

	assert.Equal(t, http.StatusBadRequest, h.setCapability(t, endpoints.ContractInference, `{"endpointId":"ghost"}`).Code)
}

func TestGetAIHandler_ReportsThePoolAndTheFourCapabilities(t *testing.T) {
	h := newAIHarness(t)
	upstream := newModelsServer(t, "m1", "m2")
	require.Equal(t, http.StatusOK, h.create(t, fmt.Sprintf(`{"name":"One","baseUrl":%q,"apiKey":"sk"}`, upstream.url())).Code)
	id := h.endpointID(t)
	require.Equal(t, http.StatusOK, h.setCapability(t, endpoints.ContractInference, fmt.Sprintf(`{"endpointId":%q,"model":"m2"}`, id)).Code)

	// One installed app that declares the chat contract, and one that does not.
	require.NoError(t, h.appStore.Install("hermes", "hermes", "1", nil, nil))
	h.catalog.AddApp(declaresApp("hermes", endpoints.ContractInference))
	require.NoError(t, h.appStore.Install("jellyfin", "jellyfin", "1", nil, nil))
	h.catalog.AddApp(declaresApp("jellyfin"))

	got := h.get(t)
	require.Len(t, got.Endpoints, 1)
	assert.Equal(t, "One", got.Endpoints[0].Name)
	assert.True(t, got.Endpoints[0].HasAPIKey)
	assert.Equal(t, []string{"m1", "m2"}, got.Endpoints[0].Models)

	require.Len(t, got.Capabilities, len(endpoints.Capabilities))
	assert.Equal(t, id, got.Capabilities[endpoints.ContractInference].EndpointID)
	assert.Equal(t, "m2", got.Capabilities[endpoints.ContractInference].Model)
	assert.Equal(t, []string{"hermes"}, got.Capabilities[endpoints.ContractInference].ServedTo)
	assert.Empty(t, got.Capabilities[endpoints.ContractSpeech].EndpointID)
	assert.Empty(t, got.Capabilities[endpoints.ContractSpeech].ServedTo)
}

// declaresApp builds catalog metadata for an installed app that declares each of
// the named contracts, which is what the "served to" list reads.
func declaresApp(id string, contracts ...string) *catalog.App {
	app := &catalog.App{CatalogID: id, Integrations: map[string]catalog.Integration{}}
	for _, contract := range contracts {
		app.Integrations[contract] = catalog.Integration{}
	}
	return app
}

func TestDiscoverHandler_ReReadsEveryEndpoint(t *testing.T) {
	h := newAIHarness(t)
	upstream := newModelsServer(t, "m1")
	require.Equal(t, http.StatusOK, h.create(t, fmt.Sprintf(`{"name":"One","baseUrl":%q}`, upstream.url())).Code)
	dials := upstream.dialCount

	w := h.do(t, http.MethodPost, "/settings/ai/discover", "")
	require.Equal(t, http.StatusNoContent, w.Code)
	assert.Equal(t, dials+2, upstream.dialCount)
}

// Selecting a capability must re-probe the endpoint's selected capability route.
// An endpoint that answered /models is not healthy for embeddings until the
// embeddings route itself answers.
func TestSetCapabilityHandler_ProbesTheSelectedCapability(t *testing.T) {
	h := newAIHarness(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"m"}]}`))
		case "/v1/embeddings":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(upstream.Close)

	require.Equal(t, http.StatusOK, h.create(t, fmt.Sprintf(`{"name":"Embedder","baseUrl":%q}`, upstream.URL+"/v1")).Code)
	id := h.endpointID(t)
	health, _ := h.ai.Health(id)
	require.Equal(t, endpoints.HealthHealthy, health)

	w := h.setCapability(t, endpoints.ContractEmbeddings, fmt.Sprintf(`{"endpointId":%q,"model":"m"}`, id))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	health, cause := h.ai.Health(id)
	assert.Equal(t, endpoints.HealthFailed, health)
	assert.Contains(t, cause, "500")
}

// A browser abort during the capability save must not paint the endpoint failed
// with a context error. The probe is detached from the request context and
// still records the server's real answer.
func TestSetCapabilityHandler_ProbeIsDetachedFromTheRequestContext(t *testing.T) {
	h := newAIHarness(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"m"}]}`))
		case "/v1/embeddings":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(upstream.Close)

	require.Equal(t, http.StatusOK, h.create(t, fmt.Sprintf(`{"name":"Embedder","baseUrl":%q}`, upstream.URL+"/v1")).Code)
	id := h.endpointID(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodPut, "/settings/ai/capabilities/embeddings",
		strings.NewReader(fmt.Sprintf(`{"endpointId":%q,"model":"m"}`, id)))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()
	h.router().ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	health, cause := h.ai.Health(id)
	assert.Equal(t, endpoints.HealthFailed, health)
	assert.Contains(t, cause, "500")
	assert.NotContains(t, cause, "context canceled")
}

// Moving a capability away re-probes the endpoint that lost it, so an old
// capability failure does not stay on the graph after nothing dials it.
func TestSetCapabilityHandler_ReProbesTheEndpointThatLostTheCapability(t *testing.T) {
	h := newAIHarness(t)
	oldServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"m"}]}`))
		case "/v1/embeddings":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(oldServer.Close)
	newServer := newModelsServer(t, "m")

	require.Equal(t, http.StatusOK, h.create(t, fmt.Sprintf(`{"name":"Old","baseUrl":%q}`, oldServer.URL+"/v1")).Code)
	oldID := h.endpointID(t)
	require.Equal(t, http.StatusOK, h.setCapability(t, endpoints.ContractEmbeddings,
		fmt.Sprintf(`{"endpointId":%q,"model":"m"}`, oldID)).Code)
	health, _ := h.ai.Health(oldID)
	require.Equal(t, endpoints.HealthFailed, health)

	require.Equal(t, http.StatusOK, h.create(t, fmt.Sprintf(`{"name":"New","baseUrl":%q}`, newServer.url())).Code)
	pool, err := h.ai.Pool()
	require.NoError(t, err)
	require.Len(t, pool, 2)
	newID := ""
	for _, e := range pool {
		if e.ID != oldID {
			newID = e.ID
		}
	}
	require.NotEmpty(t, newID)

	require.Equal(t, http.StatusOK, h.setCapability(t, endpoints.ContractEmbeddings,
		fmt.Sprintf(`{"endpointId":%q,"model":"m"}`, newID)).Code)
	health, cause := h.ai.Health(oldID)
	assert.Equal(t, endpoints.HealthHealthy, health)
	assert.Empty(t, cause)
}

// The list response reports the stored discovery failure from the endpoint
// record itself, the same value the save response carries.
func TestGetAIHandler_ReportsTheStoredModelsError(t *testing.T) {
	h := newAIHarness(t)
	require.Equal(t, http.StatusOK, h.create(t, `{"name":"Down","baseUrl":"http://127.0.0.1:1/v1"}`).Code)

	got := h.get(t)
	require.Len(t, got.Endpoints, 1)
	assert.NotEmpty(t, got.Endpoints[0].ModelsError)
}
