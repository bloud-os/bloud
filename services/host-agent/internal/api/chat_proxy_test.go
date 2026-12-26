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
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/endpoints"
	"github.com/bloud-os/bloud/services/host-agent/internal/hostset"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/bloud-os/bloud/services/host-agent/internal/testdb"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func chatProxyCatalog() *FakeCatalogCache {
	cat := NewFakeCatalogCache()
	cat.AddApp(&catalog.App{
		CatalogID:   "hermes",
		DisplayName: "Hermes",
		Version:     "v0.23.6",
		Port:        9119,
		ExtraPorts:  []catalog.ExtraPort{{Name: "gateway", Port: 8642, PathPrefix: "/v1"}},
		Provides: catalog.Provides{"agentApi": catalog.ContractProvides{
			Port:          "gateway",
			Secrets:       []string{"apiKey"},
			RuntimeValues: []string{"modelName"},
			Values:        map[string]string{"path": "/v1"},
		}},
		Containers: []catalog.ContainerDef{{Name: "apps-hermes", Image: hermesPinnedImage}},
	})
	cat.AddApp(&catalog.App{
		CatalogID:   "immich-mcp",
		DisplayName: "Immich MCP",
		Port:        5001,
		Provides: catalog.Provides{"mcp": catalog.ContractProvides{
			Secrets: []string{"httpToken"},
			Values:  map[string]string{"serverName": "immich-mcp", "path": "/mcp"},
		}},
	})
	cat.AddApp(&catalog.App{
		CatalogID:   "bloud-mcp",
		DisplayName: "Bloud MCP",
		IsSystem:    true,
		Provides: catalog.Provides{"mcp": catalog.ContractProvides{
			Secrets: []string{"httpToken"},
			Values:  map[string]string{"serverName": "bloud", "path": "/mcp"},
		}},
	})
	cat.AddApp(&catalog.App{CatalogID: "immich", DisplayName: "Immich", Port: 2283})
	return cat
}

func chatProxyFixture(t *testing.T, hermesURL string, inference bool) *chatModule {
	t.Helper()
	db := testdb.SetupTestDB(t)
	secrets := newFakeSecrets()
	require.NoError(t, secrets.SetAppSecret("hermes", "apiKey", "secret-key"))
	require.NoError(t, secrets.SetAppSecret("bloud-mcp", "httpToken", "bloud-token"))
	require.NoError(t, secrets.SetAppSecret("immich-mcp", "httpToken", "immich-token"))
	ai := endpoints.New(store.NewSettingsStore(db), store.NewExternalAppStore(db), secrets)
	if inference {
		require.NoError(t, ai.Save(endpoints.Endpoint{ID: "ep", Name: "Test", BaseURL: "http://127.0.0.1:1/v1", Models: []string{"m"}}))
		require.NoError(t, ai.SetSelection(endpoints.ContractInference, endpoints.Selection{EndpointID: "ep", Model: "m"}))
	}
	apps := NewFakeAppStore()
	apps.AddApp(&store.InstalledApp{CatalogID: "hermes", DisplayName: "Hermes", Status: store.AppStatusRunning})
	cat := chatProxyCatalog()
	mod := NewChatModule(ai, apps, cat, nil, secrets, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	mod.SetProxyHosts(hostset.Static(hostset.New(hostset.PublicURL{Scheme: hostset.SchemeHTTP, Host: "localhost", Port: 8080}).WithServedPort(8080)))
	// Redirect every host to the fake Hermes server so the resolved routed
	// origin is still exercised without binding hermes.localhost:8080.
	parsed, err := url.Parse(hermesURL)
	require.NoError(t, err)
	mod.SetProxyHTTPClient(&http.Client{Transport: &redirectTransport{target: parsed}})
	return mod
}

type redirectTransport struct{ target *url.URL }

func (rt *redirectTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	next := r.Clone(r.Context())
	next.URL.Scheme = rt.target.Scheme
	next.URL.Host = rt.target.Host
	return http.DefaultTransport.RoundTrip(next)
}

func TestChatProxyResolveAgentBinding(t *testing.T) {
	mod := chatProxyFixture(t, "http://127.0.0.1:1", true)
	binding, ok := mod.proxy().resolveAgentBinding()
	require.True(t, ok)
	assert.Equal(t, "http://hermes.localhost:8080/v1", binding.Endpoint)
	assert.Equal(t, "secret-key", binding.APIKey)
	assert.Equal(t, "v0.23.6", binding.Version)
}

func TestChatProxyEnrichesWrapperAndBloudTools(t *testing.T) {
	mod := chatProxyFixture(t, "http://127.0.0.1:1", true)
	p := mod.proxy()
	wrapper := p.enrichTool("mcp__immich-mcp__search_photos", map[string]any{"query": "beach"}, "beach")
	assert.Equal(t, "immich-mcp", wrapper.App)
	assert.Equal(t, "Immich MCP", wrapper.Display)
	assert.Equal(t, "/api/apps/immich-mcp/icon", wrapper.Icon)
	assert.Equal(t, "search_photos", wrapper.Tool)
	assert.Equal(t, "", wrapper.Tier)

	bloud := p.enrichTool("mcp__bloud__bloud_uninstall_app", map[string]any{"app": "immich"}, "")
	assert.Equal(t, "bloud-mcp", bloud.App)
	assert.Equal(t, "Bloud MCP", bloud.Display)
	assert.Equal(t, "destructive", bloud.Tier)
	assert.Equal(t, "Removes Immich and its containers. Its data stays on disk.", bloud.Effect)

	clear := p.enrichTool("mcp__bloud__bloud_uninstall_app", map[string]any{"app": "immich", "clearData": true}, "")
	assert.Equal(t, "Removes Immich and deletes its data.", clear.Effect)

	exec := p.enrichTool("mcp__bloud__bloud_app_exec", map[string]any{"app": "immich", "command": "ls -la"}, "")
	assert.Equal(t, "Runs one command in the container for Immich.", exec.Effect)
	assert.Equal(t, "ls -la", exec.Command)
}

func TestChatProxyTranslatesEvents(t *testing.T) {
	mod := chatProxyFixture(t, "http://127.0.0.1:1", true)
	p := mod.proxy()
	cases := []struct {
		event map[string]any
		typ   string
	}{
		{map[string]any{"event": "run.started"}, "run_state"},
		{map[string]any{"event": "message.delta", "delta": "hi"}, "delta"},
		{map[string]any{"event": "message.interim", "text": "thinking about it"}, "commentary"},
		{map[string]any{"event": "reasoning.available", "text": "because"}, "reasoning"},
		{map[string]any{"event": "tool.started", "tool": "mcp__immich-mcp__search_photos", "tool_call_id": "c1", "preview": "beach"}, "tool_started"},
		{map[string]any{"event": "tool.completed", "tool": "mcp__immich-mcp__search_photos", "tool_call_id": "c1", "duration": 0.4, "error": false}, "tool_completed"},
		{map[string]any{"event": "approval.request", "request_id": "r1", "description": "run", "command": "ls", "choices": []any{"once", "deny"}}, "approval"},
		{map[string]any{"event": "approval.responded", "request_id": "r1", "choice": "once"}, "approval_answered"},
		{map[string]any{"event": "run.completed", "output": "done", "usage": map[string]any{"input_tokens": 1.0}}, "done"},
		{map[string]any{"event": "run.failed", "error": "boom"}, "error"},
		{map[string]any{"event": "run.cancelled"}, "done"},
		{map[string]any{"event": "replay.truncated"}, "resync"},
	}
	for _, tc := range cases {
		got := p.translateEvent(tc.event)
		raw, err := json.Marshal(got)
		require.NoError(t, err)
		var parsed map[string]any
		require.NoError(t, json.Unmarshal(raw, &parsed))
		assert.Equal(t, tc.typ, parsed["type"], tc.event["event"])
	}
	started := p.translateEvent(map[string]any{
		"event": "tool.started", "tool": "mcp__bloud__bloud_uninstall_app", "tool_call_id": "c2",
		"arguments": map[string]any{"app": "immich"},
	}).(chatProxyToolEvent)
	assert.Equal(t, "destructive", started.Tier)
	assert.Equal(t, "Removes Immich and its containers. Its data stays on disk.", started.Effect)
}

func TestChatProxyTranscriptBlocks(t *testing.T) {
	mod := chatProxyFixture(t, "http://127.0.0.1:1", true)
	p := mod.proxy()
	rows := []map[string]any{
		{"id": 1.0, "role": "user", "content": "hello"},
		{
			"id": 2.0, "role": "assistant", "content": "",
			"reasoning": "because reasons",
			"codex_message_items": []any{map[string]any{
				"type": "message", "role": "assistant", "phase": "commentary",
				"content": []any{map[string]any{"type": "output_text", "text": "checking now"}},
			}},
			"tool_calls": []any{map[string]any{
				"id": "call-1", "function": map[string]any{"name": "mcp__bloud__bloud_uninstall_app", "arguments": `{"app":"immich"}`},
			}},
		},
		{"id": 3.0, "role": "tool", "tool_call_id": "call-1", "tool_name": "mcp__bloud__bloud_uninstall_app", "content": "removed"},
		{"id": 4.0, "role": "assistant", "content": "All done."},
	}
	blocks := p.transcriptBlocks(rows)
	raw, err := json.Marshal(blocks)
	require.NoError(t, err)
	var parsed []map[string]any
	require.NoError(t, json.Unmarshal(raw, &parsed))
	require.Len(t, parsed, 5)
	assert.Equal(t, "user", parsed[0]["type"])
	assert.Equal(t, "reasoning", parsed[1]["type"])
	assert.Equal(t, "because reasons", parsed[1]["text"])
	assert.Equal(t, "commentary", parsed[2]["type"])
	assert.Equal(t, "checking now", parsed[2]["text"])
	assert.Equal(t, "tool", parsed[3]["type"])
	assert.Equal(t, "bloud-mcp", parsed[3]["app"])
	assert.Equal(t, "destructive", parsed[3]["tier"])
	assert.Equal(t, "Removes Immich and its containers. Its data stays on disk.", parsed[3]["effect"])
	assert.Equal(t, "removed", parsed[3]["preview"])
	assert.Equal(t, "completed", parsed[3]["status"])
	assert.Equal(t, "assistant", parsed[4]["type"])
	assert.Equal(t, "All done.", parsed[4]["text"])
}

func TestChatProxyStateNeedsAI(t *testing.T) {
	mod := chatProxyFixture(t, "http://127.0.0.1:1", false)
	router := chi.NewRouter()
	NewChatRouter(mod, router)
	server := httptest.NewServer(router)
	defer server.Close()
	resp, err := http.Get(server.URL + "/chat/state")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	var state chatStateResponse
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&state))
	assert.Equal(t, chatStateNeedsAI, state.State)
}

func TestChatProxyStateReadyAndMissingCapabilityNamesVersion(t *testing.T) {
	var features = map[string]any{"run_events_sse": true, "run_approval_response": true, "session_resources": true}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/capabilities" {
			_ = json.NewEncoder(w).Encode(map[string]any{"features": features})
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	mod := chatProxyFixture(t, server.URL, true)
	state := mod.proxy().state(context.Background())
	assert.Equal(t, chatStateReady, state.State)

	delete(features, "session_resources")
	missing := chatProxyFixture(t, server.URL, true)
	state = missing.proxy().state(context.Background())
	assert.Equal(t, chatStateError, state.State)
	assert.Contains(t, state.Error, "v0.23.6")
	assert.Contains(t, state.Error, "session_resources")
}

func TestChatProxyStateStartingWithoutBinding(t *testing.T) {
	mod := chatProxyFixture(t, "http://127.0.0.1:1", true)
	_ = mod.secrets.(*fakeSecrets)
	mod.secrets = newFakeSecrets()
	state := mod.proxy().state(context.Background())
	assert.Equal(t, chatStateStarting, state.State)
}

func TestChatProxySessionsFilterAndPassAuth(t *testing.T) {
	var requests []string
	var auths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		auths = append(auths, r.Header.Get("Authorization"))
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/sessions":
			_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": []any{
				map[string]any{"id": "s1", "source": "api_server", "title": "Mine"},
				map[string]any{"id": "s2", "source": "dashboard", "title": "Other"},
			}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/sessions":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"session": map[string]any{"id": "new", "source": "api_server", "title": "New"}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/sessions/s1":
			_ = json.NewEncoder(w).Encode(map[string]any{"session": map[string]any{"id": "s1", "title": "Mine"}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/sessions/s1/messages":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]any{"id": 1, "role": "user", "content": "hi"}}})
		case r.Method == http.MethodPatch && r.URL.Path == "/api/sessions/s1":
			_ = json.NewEncoder(w).Encode(map[string]any{"session": map[string]any{"id": "s1", "title": "Renamed"}})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/sessions/s1":
			_ = json.NewEncoder(w).Encode(map[string]any{"deleted": true})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	mod := chatProxyFixture(t, server.URL, true)
	router := chi.NewRouter()
	NewChatRouter(mod, router)
	host := httptest.NewServer(router)
	defer host.Close()

	resp, err := http.Get(host.URL + "/chat/sessions")
	require.NoError(t, err)
	var sessions []ChatSession
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&sessions))
	_ = resp.Body.Close()
	require.Len(t, sessions, 1)
	assert.Equal(t, "s1", sessions[0].ID)
	assert.Contains(t, requests[0], "source=api_server")
	assert.Equal(t, "Bearer secret-key", auths[0])

	body := strings.NewReader(`{"title":"New"}`)
	resp, err = http.Post(host.URL+"/chat/sessions", "application/json", body)
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	resp, err = http.Get(host.URL + "/chat/sessions/s1")
	require.NoError(t, err)
	var detail chatSessionResponse
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&detail))
	_ = resp.Body.Close()
	assert.Equal(t, "s1", detail.Session.ID)
	require.NotEmpty(t, detail.Blocks)
	assert.Equal(t, "hi", detail.Blocks[0].Text)

	req, _ := http.NewRequest(http.MethodPatch, host.URL+"/chat/sessions/s1", strings.NewReader(`{"title":"Renamed"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	require.NoError(t, err)
	var renamed chatSessionResponse
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&renamed))
	_ = resp.Body.Close()
	assert.Equal(t, "Renamed", renamed.Session.Title)

	req, _ = http.NewRequest(http.MethodDelete, host.URL+"/chat/sessions/s1", nil)
	resp, err = http.DefaultClient.Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
}

type turnRetryResult struct {
	status int
	err    error
}

func turnTestHermes(mu *sync.Mutex, runCalls *int, releaseFirst chan struct{}) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/capabilities":
			_ = json.NewEncoder(w).Encode(map[string]any{"features": map[string]any{
				"run_events_sse": true, "run_approval_response": true, "session_resources": true,
			}})
		case r.URL.Path == "/api/sessions" && r.Method == http.MethodPost:
			_ = json.NewEncoder(w).Encode(map[string]any{"session": map[string]any{"id": "sess-1"}})
		case r.URL.Path == "/v1/runs" && r.Method == http.MethodPost:
			mu.Lock()
			*runCalls++
			call := *runCalls
			mu.Unlock()
			runID := fmt.Sprintf("run-%d", call)
			if call > 1 {
				runID = "run-1"
			}
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]any{"run_id": runID, "status": "started"})
		case r.URL.Path == "/v1/runs/run-1/events":
			serveTurnEvents(w, r, releaseFirst)
		default:
			http.NotFound(w, r)
		}
	}
}

func serveTurnEvents(w http.ResponseWriter, r *http.Request, releaseFirst chan struct{}) {
	flusher, _ := w.(http.Flusher)
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	select {
	case <-releaseFirst:
	case <-r.Context().Done():
		return
	}
	_, _ = fmt.Fprint(w, "id: 1\ndata: {\"event\":\"run.started\"}\n\n")
	_, _ = fmt.Fprint(w, "id: 2\ndata: {\"event\":\"message.delta\",\"delta\":\"hello\"}\n\n")
	_, _ = fmt.Fprint(w, "id: 3\ndata: {\"event\":\"run.completed\",\"output\":\"hello\"}\n\n")
	if flusher != nil {
		flusher.Flush()
	}
}

func postTurn(host, sessionID, message, key string) (*http.Response, error) {
	body := fmt.Sprintf(`{"session_id":%q,"message":%q}`, sessionID, message)
	req, _ := http.NewRequest(http.MethodPost, host+"/chat/turns", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	return http.DefaultClient.Do(req)
}

func readTurnResponse(host, sessionID, message, key string) turnRetryResult {
	resp, err := postTurn(host, sessionID, message, key)
	if err != nil {
		return turnRetryResult{err: err}
	}
	_, readErr := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return turnRetryResult{status: resp.StatusCode, err: readErr}
}

func TestChatProxyTurn409AndIdempotency(t *testing.T) {
	var mu sync.Mutex
	runCalls := 0
	releaseFirst := make(chan struct{})
	server := httptest.NewServer(turnTestHermes(&mu, &runCalls, releaseFirst))
	defer server.Close()
	mod := chatProxyFixture(t, server.URL, true)
	router := chi.NewRouter()
	NewChatRouter(mod, router)
	host := httptest.NewServer(router)
	defer host.Close()

	done := make(chan turnRetryResult, 1)
	go func() {
		done <- readTurnResponse(host.URL, "sess-1", "hi", "key-1")
	}()
	require.Eventually(t, func() bool {
		mod.proxy().mu.Lock()
		defer mod.proxy().mu.Unlock()
		run, ok := mod.proxy().activeRuns["sess-1"]
		return ok && run.runID == "run-1"
	}, 2*time.Second, 10*time.Millisecond)

	conflict, err := postTurn(host.URL, "sess-1", "again", "")
	require.NoError(t, err)
	_ = conflict.Body.Close()
	assert.Equal(t, http.StatusConflict, conflict.StatusCode)

	retryDone := make(chan turnRetryResult, 1)
	go func() {
		retryDone <- readTurnResponse(host.URL, "sess-1", "hi", "key-1")
	}()
	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return runCalls >= 2
	}, 2*time.Second, 10*time.Millisecond)
	close(releaseFirst)
	assert.Equal(t, http.StatusOK, (<-retryDone).status)
	assert.Equal(t, http.StatusOK, (<-done).status)

	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, 2, runCalls)
}

func TestChatProxyTurnWithoutInferenceStartsNoRun(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("Hermes must not be called without inference: %s %s", r.Method, r.URL.Path)
		http.Error(w, "unexpected", http.StatusInternalServerError)
	}))
	defer server.Close()
	mod := chatProxyFixture(t, server.URL, false)
	router := chi.NewRouter()
	NewChatRouter(mod, router)
	host := httptest.NewServer(router)
	defer host.Close()
	resp, err := http.Post(host.URL+"/chat/turns", "application/json", strings.NewReader(`{"message":"hi"}`))
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusConflict, resp.StatusCode)
}

func TestChatProxyRunEventsAndStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/capabilities":
			_ = json.NewEncoder(w).Encode(map[string]any{"features": map[string]any{
				"run_events_sse": true, "run_approval_response": true, "session_resources": true,
			}})
		case "/v1/runs/run-1/events":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, ": open\n\n")
			_, _ = fmt.Fprint(w, "id: 1\ndata: {\"event\":\"tool.started\",\"tool\":\"mcp__immich-mcp__search_photos\",\"tool_call_id\":\"c1\",\"preview\":\"beach\"}\n\n")
			_, _ = fmt.Fprint(w, "id: 2\ndata: {\"event\":\"run.completed\",\"output\":\"ok\",\"usage\":{\"input_tokens\":2}}\n\n")
		case "/v1/runs/run-1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"run_id": "run-1", "status": "waiting_for_approval",
				"approval": map[string]any{
					"request_id": "req-1", "tool": "mcp__bloud__bloud_uninstall_app",
					"arguments": map[string]any{"app": "immich"}, "choices": []any{"once", "deny"},
				},
			})
		case "/v1/runs/missing":
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": "Run not found: missing"}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	mod := chatProxyFixture(t, server.URL, true)
	router := chi.NewRouter()
	NewChatRouter(mod, router)
	host := httptest.NewServer(router)
	defer host.Close()

	req, _ := http.NewRequest(http.MethodGet, host.URL+"/chat/runs/run-1/events", nil)
	req.Header.Set("Last-Event-ID", "0")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	events := sseEvents(t, string(raw))
	require.Len(t, events, 2)
	assert.Equal(t, "tool_started", events[0]["type"])
	assert.Equal(t, "immich-mcp", events[0]["app"])
	assert.Equal(t, "done", events[1]["type"])
	assert.Equal(t, "ok", events[1]["output"])

	resp, err = http.Get(host.URL + "/chat/runs/run-1")
	require.NoError(t, err)
	var status map[string]any
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&status))
	_ = resp.Body.Close()
	approval, ok := status["approval"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "bloud-mcp", approval["app"])
	assert.Equal(t, "Removes Immich and its containers. Its data stays on disk.", approval["effect"])

	resp, err = http.Get(host.URL + "/chat/runs/missing")
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
}

func TestChatProxyStateErrorsAndStartingStates(t *testing.T) {
	mod := chatProxyFixture(t, "http://127.0.0.1:1", true)
	// App still installing.
	_ = mod.apps.(*FakeAppStore).UpdateStatus("hermes", store.AppStatusInstalling)
	state := mod.proxy().state(context.Background())
	assert.Equal(t, chatStateStarting, state.State)
	assert.Equal(t, "installing", state.Status)

	// App in error.
	_ = mod.apps.(*FakeAppStore).SetLastError("hermes", "gateway crashed")
	_ = mod.apps.(*FakeAppStore).UpdateStatus("hermes", store.AppStatusError)
	state = mod.proxy().state(context.Background())
	assert.Equal(t, chatStateError, state.State)
	assert.Equal(t, "gateway crashed", state.Error)
	assert.Equal(t, hermesLogsURL, state.LogsURL)

	// App missing.
	_ = mod.apps.(*FakeAppStore).Uninstall("hermes")
	state = mod.proxy().state(context.Background())
	assert.Equal(t, chatStateStarting, state.State)
	assert.Equal(t, "installing", state.Status)

	// Capabilities HTTP failure names the version.
	mod = chatProxyFixture(t, "http://127.0.0.1:1", true)
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": "bad key"}})
	}))
	defer bad.Close()
	mod.SetProxyHTTPClient(&http.Client{Transport: &redirectTransport{target: mustURL(t, bad.URL)}})
	state = mod.proxy().state(context.Background())
	assert.Equal(t, chatStateError, state.State)
	assert.Contains(t, state.Error, "v0.23.6")
	assert.Contains(t, state.Error, "bad key")
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	parsed, err := url.Parse(raw)
	require.NoError(t, err)
	return parsed
}

func TestChatProxyTurnValidationAndErrors(t *testing.T) {
	mod := chatProxyFixture(t, "http://127.0.0.1:1", true)
	router := chi.NewRouter()
	NewChatRouter(mod, router)
	host := httptest.NewServer(router)
	defer host.Close()

	resp, err := http.Post(host.URL+"/chat/turns", "application/json", strings.NewReader(`{}`))
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)

	// State starting because Hermes is not answering capabilities.
	resp, err = http.Post(host.URL+"/chat/turns", "application/json", strings.NewReader(`{"message":"hi"}`))
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)

	// Hermes returns a run admission error.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/capabilities":
			_ = json.NewEncoder(w).Encode(map[string]any{"features": map[string]any{
				"run_events_sse": true, "run_approval_response": true, "session_resources": true,
			}})
		case "/api/sessions":
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": "bad session"}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	mod = chatProxyFixture(t, server.URL, true)
	router = chi.NewRouter()
	NewChatRouter(mod, router)
	host = httptest.NewServer(router)
	defer host.Close()
	resp, err = http.Post(host.URL+"/chat/turns", "application/json", strings.NewReader(`{"message":"hi"}`))
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

func TestChatProxyTranscriptEdgeCases(t *testing.T) {
	mod := chatProxyFixture(t, "http://127.0.0.1:1", true)
	p := mod.proxy()
	rows := []map[string]any{
		{"role": "system", "content": "skip"},
		{"role": "user", "content": []any{map[string]any{"type": "text", "text": "hello"}}},
		{
			"id": "a1", "role": "assistant", "content": "working",
			"codex_message_items": `[{"type":"message","role":"assistant","phase":"commentary","content":[{"type":"output_text","text":"looking"}]}]`,
			"tool_calls": []any{map[string]any{
				"id": "call-2", "function": map[string]any{"name": "mcp__immich-mcp__get_photo", "arguments": "{\"name\":\"sunset\"}"},
			}},
			"approval": map[string]any{"request_id": "req-9", "description": "run command", "command": "ls", "choices": []any{"once"}},
			"choice":   "once",
		},
		{"role": "tool", "tool_call_id": "other", "tool_name": "read_file", "content": strings.Repeat("x", 600)},
		{"role": "assistant", "content": "done"},
	}
	blocks := p.transcriptBlocks(rows)
	var kinds []string
	for _, block := range blocks {
		kinds = append(kinds, block.Type)
	}
	assert.Contains(t, kinds, "approval")
	assert.Contains(t, kinds, "approval_answered")
	assert.Contains(t, kinds, "commentary")
	assert.Contains(t, kinds, "tool")
	assert.Contains(t, kinds, "assistant")

	// Event argument parsing and native tool identity.
	ev := p.translateEvent(map[string]any{
		"event": "tool.started", "tool": "terminal", "tool_call_id": "t1",
		"args": `{"command":"ls"}`, "preview": "ls",
	}).(chatProxyToolEvent)
	assert.Equal(t, "terminal", ev.Tool)
	assert.Equal(t, "running", p.translateEvent(map[string]any{"event": "run.started"}).(chatRunStateEvent).Status)
	assert.Equal(t, "queued", p.translateEvent(map[string]any{"event": "run.queued"}).(chatRunStateEvent).Status)
	assert.Equal(t, "cancelled", p.translateEvent(map[string]any{"event": "run.cancelled"}).(chatProxyDoneEvent).Status)
	assert.Equal(t, "interrupted", p.translateEvent(map[string]any{"event": "run.interrupted"}).(chatProxyDoneEvent).Status)
	assert.Nil(t, p.translateEvent(map[string]any{"event": "unknown"}))
}

func TestChatProxySessionErrorPaths(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/sessions/missing":
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": "Session not found"}})
		case "/api/sessions/bad":
			_ = json.NewEncoder(w).Encode(map[string]any{"session": map[string]any{"id": "bad"}})
		case "/api/sessions/bad/messages":
			_ = json.NewEncoder(w).Encode([]any{map[string]any{"id": 1, "role": "user", "content": "hi"}})
		case "/api/sessions":
			_ = json.NewEncoder(w).Encode([]any{map[string]any{"id": "s1", "source": "api_server"}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	mod := chatProxyFixture(t, server.URL, true)
	router := chi.NewRouter()
	NewChatRouter(mod, router)
	host := httptest.NewServer(router)
	defer host.Close()

	resp, err := http.Get(host.URL + "/chat/sessions/missing")
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)

	resp, err = http.Get(host.URL + "/chat/sessions/bad")
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	resp, err = http.Get(host.URL + "/chat/sessions")
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	req, _ := http.NewRequest(http.MethodPatch, host.URL+"/chat/sessions/bad", strings.NewReader("{bad"))
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)

	// Session routes are unavailable when Hermes has no binding.
	mod2 := chatProxyFixture(t, server.URL, true)
	mod2.secrets = newFakeSecrets()
	router2 := chi.NewRouter()
	NewChatRouter(mod2, router2)
	host2 := httptest.NewServer(router2)
	defer host2.Close()
	resp, err = http.Get(host2.URL + "/chat/sessions")
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
}

func TestChatProxyHelpers(t *testing.T) {
	assert.Equal(t, "v0.23.6", imageTag("docker.io/nousresearch/hermes-agent:v0.23.6"))
	assert.Equal(t, "", imageTag("docker.io/nousresearch/hermes-agent"))
	assert.Equal(t, "http://app.example.com:8080", buildAppSubdomainURL("http://example.com:8080", "app"))
	assert.Equal(t, "://bad", buildAppSubdomainURL("://bad", "app"))
	assert.Equal(t, "Hermes answered 500", hermesErrorText([]byte("plain"), 500))
	assert.Equal(t, "boom", hermesErrorText([]byte(`{"error":"boom"}`), 400))
	assert.Equal(t, "oops", hermesErrorText([]byte(`{"error":{"message":"oops"}}`), 400))
	assert.Equal(t, "trimmed...", truncatePreview("trimmed text", 10))
	assert.Equal(t, "...", truncatePreview("abcdef", 3))
}
