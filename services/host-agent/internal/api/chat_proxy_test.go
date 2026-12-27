// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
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

// sseEvents parses a server-sent-events body into one map per event.
func sseEvents(t *testing.T, body string) []map[string]any {
	t.Helper()
	var events []map[string]any
	for _, line := range strings.Split(body, "\n") {
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "[DONE]" {
			continue
		}
		var evt map[string]any
		require.NoError(t, json.Unmarshal([]byte(payload), &evt))
		events = append(events, evt)
	}
	return events
}

func chatProxyFixture(t *testing.T, hermesURL string, inference bool) *chatModule {
	t.Helper()
	db := testdb.SetupTestDB(t)
	secrets := newFakeSecrets()
	require.NoError(t, secrets.SetAppSecret("hermes", "apiKey", "secret-key"))
	require.NoError(t, secrets.SetAppSecret("bloud-mcp", "httpToken", "bloud-token"))
	require.NoError(t, secrets.SetAppSecret("immich-mcp", "httpToken", "immich-token"))
	settingsStore := store.NewSettingsStore(db)
	ai := endpoints.New(settingsStore, store.NewExternalAppStore(db), secrets)
	if inference {
		require.NoError(t, ai.Save(endpoints.Endpoint{ID: "ep", Name: "Test", BaseURL: "http://127.0.0.1:1/v1", Models: []string{"m"}}))
		require.NoError(t, ai.SetSelection(endpoints.ContractInference, endpoints.Selection{EndpointID: "ep", Model: "m"}))
	}
	apps := NewFakeAppStore()
	apps.AddApp(&store.InstalledApp{CatalogID: "hermes", DisplayName: "Hermes", Status: store.AppStatusRunning})
	cat := chatProxyCatalog()
	mod := NewChatModule(ai, apps, cat, secrets, settingsStore)
	require.NoError(t, settingsStore.Set(store.SettingMCPWriteEnabled, "true"))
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
	assert.Equal(t, "http://127.0.0.1:8642", binding.GatewayURL)
	assert.Equal(t, "secret-key", binding.APIKey)
	assert.Equal(t, "v0.23.6", binding.Version)
}

func TestChatProxyURLSelectionRoutesAPIAndV1ToTheirListeners(t *testing.T) {
	mod := chatProxyFixture(t, "http://127.0.0.1:1", true)
	binding, ok := mod.proxy().resolveAgentBinding()
	require.True(t, ok)
	p := mod.proxy()
	assert.Equal(t, "http://hermes.localhost:8080/v1/capabilities", p.apiURL(binding, "/v1/capabilities"))
	assert.Equal(t, "http://hermes.localhost:8080/v1/runs/run-1/events", p.apiURL(binding, "/v1/runs/run-1/events"))
	assert.Equal(t, "http://127.0.0.1:8642/api/sessions", p.apiURL(binding, "/api/sessions"))
	assert.Equal(t, "http://127.0.0.1:8642/api/sessions/s1/messages?limit=500&order=latest", p.apiURL(binding, "/api/sessions/s1/messages?limit=500&order=latest"))
	assert.Equal(t, "http://127.0.0.1:8642/api/sessions/s1/chat/stream", p.apiURL(binding, "/api/sessions/s1/chat/stream"))
}

type recordingTransport struct {
	target   *url.URL
	requests []*url.URL
}

func (rt *recordingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	requestURL := *r.URL
	rt.requests = append(rt.requests, &requestURL)
	next := r.Clone(r.Context())
	next.URL.Scheme = rt.target.Scheme
	next.URL.Host = rt.target.Host
	return http.DefaultTransport.RoundTrip(next)
}

func TestChatProxyRequestKeepsGatewayPathAndPort(t *testing.T) {
	var gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = json.NewEncoder(w).Encode([]any{})
	}))
	defer server.Close()
	mod := chatProxyFixture(t, "http://127.0.0.1:1", true)
	transport := &recordingTransport{target: mustURL(t, server.URL)}
	mod.SetProxyHTTPClient(&http.Client{Transport: transport})
	binding, ok := mod.proxy().resolveAgentBinding()
	require.True(t, ok)
	raw, err := mod.proxy().callHermes(context.Background(), binding, http.MethodGet, "/api/sessions?source=api_server", nil)
	require.NoError(t, err)
	require.NotNil(t, raw)
	require.Len(t, transport.requests, 1)
	assert.Equal(t, "127.0.0.1:8642", transport.requests[0].Host)
	assert.Equal(t, "/api/sessions", transport.requests[0].Path)
	assert.Equal(t, "api_server", transport.requests[0].Query().Get("source"))
	assert.Equal(t, "/api/sessions", gotPath)
}

func TestChatProxyEnrichesWrapperAndBloudTools(t *testing.T) {
	mod := chatProxyFixture(t, "http://127.0.0.1:1", true)
	p := mod.proxy()
	wrapper := p.enrichTool("mcp__immich-mcp__search_photos", map[string]any{"query": "beach"})
	assert.Equal(t, "immich-mcp", wrapper.App)
	assert.Equal(t, "Immich MCP", wrapper.Display)
	assert.Equal(t, "/api/apps/immich-mcp/icon", wrapper.Icon)
	assert.Equal(t, "search_photos", wrapper.Tool)
	assert.Equal(t, "", wrapper.Tier)

	bloud := p.enrichTool("mcp__bloud__bloud_uninstall_app", map[string]any{"app": "immich"})
	assert.Equal(t, "bloud-mcp", bloud.App)
	assert.Equal(t, "Bloud MCP", bloud.Display)
	assert.Equal(t, "destructive", bloud.Tier)
	assert.Equal(t, "Removes Immich and its containers. Its data stays on disk.", bloud.Effect)

	clear := p.enrichTool("mcp__bloud__bloud_uninstall_app", map[string]any{"app": "immich", "clearData": true})
	assert.Equal(t, "Removes Immich and deletes its data.", clear.Effect)
	assert.Equal(t, "Uninstall Immich and delete its data", clear.Title)

	exec := p.enrichTool("mcp__bloud__bloud_app_exec", map[string]any{"app": "immich", "command": "ls -la"})
	assert.Equal(t, "Runs one command in the container for Immich.", exec.Effect)
	assert.Equal(t, "ls -la", exec.Command)

	missing := p.enrichTool("mcp__bloud__bloud_app_exec", nil)
	assert.Equal(t, "", missing.Effect)
	assert.Equal(t, "", missing.Command)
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
		{map[string]any{"event": "assistant.delta", "delta": "hi"}, "delta"},
		{map[string]any{"event": "assistant.commentary", "text": "looking"}, "commentary"},
		{map[string]any{"event": "tool.progress", "tool_name": "_thinking", "delta": "because"}, "reasoning"},
		{map[string]any{"event": "error", "message": "boom"}, "error"},
	}
	for _, tc := range cases {
		got := p.translateEvent(tc.event)
		raw, err := json.Marshal(got)
		require.NoError(t, err)
		var parsed map[string]any
		require.NoError(t, json.Unmarshal(raw, &parsed))
		assert.Equal(t, tc.typ, parsed["type"], tc.event["event"])
	}
	delta := p.translateEvent(map[string]any{"event": "assistant.delta", "delta": " automation"}).(chatProxyDeltaEvent)
	assert.Equal(t, " automation", delta.Text)

	started := p.translateEvent(map[string]any{
		"event": "tool.started", "tool": "mcp__bloud__bloud_uninstall_app", "tool_call_id": "c2",
		"arguments": map[string]any{"app": "immich"},
	}).(chatProxyToolEvent)
	assert.Equal(t, "destructive", started.Tier)
	assert.Equal(t, "Removes Immich and its containers. Its data stays on disk.", started.Effect)

	// Actual pinned session-stream payload: tool_name + preview + structured args.
	sessionStarted := p.translateEvent(map[string]any{
		"event": "tool.started", "tool_name": "mcp__bloud__bloud_app_exec", "preview": "ls -la",
		"args": map[string]any{"app": "immich", "command": "ls -la"},
	}).(chatProxyToolEvent)
	assert.Equal(t, "bloud-mcp", sessionStarted.App)
	assert.Equal(t, "Bloud MCP", sessionStarted.Display)
	assert.Equal(t, "destructive", sessionStarted.Tier)
	assert.Equal(t, "Runs one command in the container for Immich.", sessionStarted.Effect)
	assert.Equal(t, "ls -la", sessionStarted.Command)

	// The completed payload has no arguments; it must not reintroduce a placeholder or preview substitution.
	completed := p.translateEvent(map[string]any{
		"event": "tool.completed", "tool_name": "mcp__bloud__bloud_app_exec", "preview": "", "args": nil,
	}).(chatProxyToolEvent)
	assert.Equal(t, "", completed.Effect)
	assert.Equal(t, "", completed.Command)
	assert.NotContains(t, completed.Effect, "{{")
}

func TestChatProxyTranscriptBlocks(t *testing.T) {
	mod := chatProxyFixture(t, "http://127.0.0.1:1", true)
	p := mod.proxy()
	rows := []map[string]any{
		{"id": 1.0, "role": "user", "content": "hello"},
		{
			"id": 2.0, "role": "assistant", "content": "checking now",
			"reasoning": "because reasons",
			"tool_calls": []any{map[string]any{
				"id": "call-1", "function": map[string]any{"name": "mcp__bloud__bloud_uninstall_app", "arguments": `{"app":"immich"}`},
			}},
		},
		{
			"id": 3.0, "role": "tool", "tool_call_id": "call-1", "tool_name": "mcp__bloud__bloud_uninstall_app",
			"content": `{"output":"removed","exit_code":0,"error":null,"approval":"Command required approval (delete app) and was approved by the user."}`,
		},
		{"id": 4.0, "role": "assistant", "content": "All done."},
	}
	blocks := p.transcriptBlocks(rows)
	raw, err := json.Marshal(blocks)
	require.NoError(t, err)
	var parsed []map[string]any
	require.NoError(t, json.Unmarshal(raw, &parsed))
	require.Len(t, parsed, 7)
	assert.Equal(t, "user", parsed[0]["type"])
	assert.Equal(t, "reasoning", parsed[1]["type"])
	assert.Equal(t, "because reasons", parsed[1]["text"])
	assert.Equal(t, "commentary", parsed[2]["type"])
	assert.Equal(t, "checking now", parsed[2]["text"])
	assert.Equal(t, "tool", parsed[3]["type"])
	assert.Equal(t, "bloud-mcp", parsed[3]["app"])
	assert.Equal(t, "destructive", parsed[3]["tier"])
	assert.Equal(t, "Removes Immich and its containers. Its data stays on disk.", parsed[3]["effect"])
	assert.Equal(t, "completed", parsed[3]["status"])
	assert.Equal(t, "immich", parsed[3]["preview"])
	assert.Equal(t, "approval", parsed[4]["type"])
	assert.Equal(t, "delete app", parsed[4]["description"])
	assert.Equal(t, "approval_answered", parsed[5]["type"])
	assert.Equal(t, "once", parsed[5]["choice"])
	assert.Equal(t, "assistant", parsed[6]["type"])
	assert.Equal(t, "All done.", parsed[6]["text"])
}

func TestChatProxyTranscriptFromPinnedProjectedResponse(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "hermes_v0.23.6_messages.json"))
	require.NoError(t, err)
	var fixtures map[string]struct {
		Data []map[string]any `json:"data"`
	}
	require.NoError(t, json.Unmarshal(raw, &fixtures))
	mod := chatProxyFixture(t, "http://127.0.0.1:1", true)
	p := mod.proxy()

	approved := p.transcriptBlocks(fixtures["approved"].Data)
	types := make([]string, 0, len(approved))
	for _, block := range approved {
		types = append(types, block.Type)
	}
	assert.Equal(t, []string{"user", "reasoning", "commentary", "tool", "approval", "approval_answered", "reasoning", "assistant"}, types)
	assert.Equal(t, "I should remove the test directory after checking it.", approved[1].Text)
	assert.Equal(t, "I will remove that directory.", approved[2].Text)
	assert.Equal(t, "terminal", approved[3].Tool)
	assert.Equal(t, "delete in root path", approved[4].Description)
	assert.Equal(t, "rm -rf /tmp/bloud-hermes-approval-test", approved[4].Command)
	assert.Equal(t, "once", approved[5].Choice)
	assert.Equal(t, "The command finished. I can answer now.", approved[6].Text)
	assert.Equal(t, "All done.", approved[7].Text)

	denied := p.transcriptBlocks(fixtures["denied"].Data)
	var deniedChoice string
	var deniedApproval bool
	for _, block := range denied {
		if block.Type == "approval" {
			deniedApproval = true
		}
		if block.Type == "approval_answered" {
			deniedChoice = block.Choice
		}
	}
	assert.True(t, deniedApproval)
	assert.Equal(t, "deny", deniedChoice)
}

func TestChatProxyTranscriptApprovalDecisionIgnoresDescriptionSessionWord(t *testing.T) {
	mod := chatProxyFixture(t, "http://127.0.0.1:1", true)
	p := mod.proxy()
	rows := []map[string]any{
		{
			"id": 1.0, "role": "assistant", "content": "",
			"tool_calls": []any{map[string]any{
				"id": "call-1", "function": map[string]any{"name": "terminal", "arguments": `{"command":"ls"}`},
			}},
		},
		{
			"id": 2.0, "role": "tool", "tool_call_id": "call-1", "tool_name": "terminal",
			"content": `{"output":"","exit_code":0,"error":null,"approval":"Command required approval (start a session) and was approved by the user."}`,
		},
	}
	blocks := p.transcriptBlocks(rows)
	var choice string
	for _, block := range blocks {
		if block.Type == "approval_answered" {
			choice = block.Choice
		}
	}
	assert.Equal(t, "once", choice)

	rows[1]["content"] = `{"output":"","exit_code":0,"error":null,"approval":"Command required approval (delete in root path) and was approved for this chat."}`
	blocks = p.transcriptBlocks(rows)
	for _, block := range blocks {
		if block.Type == "approval_answered" {
			choice = block.Choice
		}
	}
	assert.Equal(t, "session", choice)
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
	var features = map[string]any{"run_events_sse": true, "run_approval_response": true, "session_resources": true, "session_chat_streaming": true}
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

func turnTestHermes(mu *sync.Mutex, streamCalls *int, releaseFirst chan struct{}) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/capabilities":
			_ = json.NewEncoder(w).Encode(map[string]any{"features": map[string]any{
				"run_events_sse": true, "run_approval_response": true, "session_resources": true, "session_chat_streaming": true,
			}})
		case r.URL.Path == "/api/sessions" && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"session": map[string]any{"id": "sess-1"}})
		case r.URL.Path == "/api/sessions/sess-1/chat/stream" && r.Method == http.MethodPost:
			mu.Lock()
			*streamCalls++
			call := *streamCalls
			mu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			flusher, _ := w.(http.Flusher)
			_, _ = fmt.Fprint(w, "event: run.started\ndata: {\"session_id\":\"sess-1\",\"run_id\":\"run-1\"}\n\n")
			if flusher != nil {
				flusher.Flush()
			}
			if call == 1 {
				select {
				case <-releaseFirst:
				case <-r.Context().Done():
					return
				}
			}
			_, _ = fmt.Fprint(w, "event: assistant.delta\ndata: {\"delta\":\"hello\"}\n\n")
			_, _ = fmt.Fprint(w, "event: run.completed\ndata: {\"output\":\"hello\"}\n\n")
			if flusher != nil {
				flusher.Flush()
			}
		default:
			http.NotFound(w, r)
		}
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

func TestChatProxySessionStreamCarriesCommentaryReasoningAndToolArgs(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/capabilities":
			_ = json.NewEncoder(w).Encode(map[string]any{"features": map[string]any{
				"run_events_sse": true, "run_approval_response": true, "session_resources": true, "session_chat_streaming": true,
			}})
		case "/api/sessions/sess-1/chat/stream":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, "event: run.started\ndata: {\"session_id\":\"sess-1\",\"run_id\":\"run-1\"}\n\n")
			_, _ = fmt.Fprint(w, "event: assistant.delta\ndata: {\"delta\":\"Looking\"}\n\n")
			_, _ = fmt.Fprint(w, "event: assistant.commentary\ndata: {\"text\":\"Looking\",\"already_streamed\":true}\n\n")
			_, _ = fmt.Fprint(w, "event: tool.started\ndata: {\"tool_name\":\"mcp__bloud__bloud_app_exec\",\"preview\":\"ls -la\",\"args\":{\"app\":\"immich\",\"command\":\"ls -la\"}}\n\n")
			_, _ = fmt.Fprint(w, "event: tool.completed\ndata: {\"tool_name\":\"mcp__bloud__bloud_app_exec\",\"preview\":null,\"args\":null}\n\n")
			_, _ = fmt.Fprint(w, "event: run.completed\ndata: {\"run_id\":\"run-1\",\"messages\":[{\"role\":\"assistant\",\"content\":\"Done\",\"reasoning\":\"because\"}]}\n\n")
			_, _ = fmt.Fprint(w, "event: done\ndata: {}\n\n")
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

	resp, err := postTurn(host.URL, "sess-1", "check immich", "key-stream")
	require.NoError(t, err)
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	_ = resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	events := sseEvents(t, string(raw))
	var kinds []string
	for _, ev := range events {
		kinds = append(kinds, fmt.Sprint(ev["type"]))
	}
	assert.Contains(t, kinds, "commentary")
	assert.Contains(t, kinds, "tool_started")
	assert.Contains(t, kinds, "reasoning")
	assert.Contains(t, kinds, "done")

	var tool map[string]any
	for _, ev := range events {
		if ev["type"] == "tool_started" {
			tool = ev
		}
	}
	require.NotNil(t, tool)
	assert.Equal(t, "bloud-mcp", tool["app"])
	assert.Equal(t, "destructive", tool["tier"])
	assert.Equal(t, "Runs one command in the container for Immich.", tool["effect"])
	assert.Equal(t, "ls -la", tool["command"])
	assert.NotContains(t, fmt.Sprint(tool["effect"]), "{{")
	for _, ev := range events {
		if ev["type"] == "tool_completed" {
			assert.NotContains(t, fmt.Sprint(ev["effect"]), "{{")
		}
		if ev["type"] == "reasoning" {
			assert.Equal(t, "because", ev["text"])
		}
		if ev["type"] == "done" {
			assert.Equal(t, "Done", ev["output"])
		}
	}
}

func TestChatProxyTurn409AndIdempotency(t *testing.T) {
	var mu sync.Mutex
	streamCalls := 0
	releaseFirst := make(chan struct{})
	server := httptest.NewServer(turnTestHermes(&mu, &streamCalls, releaseFirst))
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
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	callsWhileActive := streamCalls
	mu.Unlock()
	assert.Equal(t, 1, callsWhileActive, "a retried turn with the same key attaches instead of starting another run")
	close(releaseFirst)
	assert.Equal(t, http.StatusOK, (<-retryDone).status)
	assert.Equal(t, http.StatusOK, (<-done).status)

	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, 1, streamCalls)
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
				"run_events_sse": true, "run_approval_response": true, "session_resources": true, "session_chat_streaming": true,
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
					"event": "approval.request", "run_id": "run-1",
					"request_id": "req-1", "description": "run", "command": "ls",
					"pattern_key": "dangerous", "pattern_keys": []any{"dangerous"},
					"choices": []any{"once", "deny"},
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
	assert.Equal(t, "immich-mcp", approval["app"])
	assert.Equal(t, "Immich MCP", approval["display"])
	assert.Equal(t, "search_photos", approval["tool"])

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

	// Capabilities 4xx failure names the version.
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
				"run_events_sse": true, "run_approval_response": true, "session_resources": true, "session_chat_streaming": true,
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
			"tool_calls": []any{map[string]any{
				"id": "call-2", "function": map[string]any{"name": "mcp__immich-mcp__get_photo", "arguments": "{\"name\":\"sunset\"}"},
			}},
		},
		{
			"role": "tool", "tool_call_id": "call-2", "tool_name": "mcp__immich-mcp__get_photo",
			"content": `{"output":"","exit_code":-1,"error":"BLOCKED: Command denied by user.","status":"blocked","user_summary":"You denied this command: it did not run."}`,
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

func TestChatProxyStateRecoversFromCapabilitiesFailure(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	var auths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		call := calls
		auths = append(auths, r.Header.Get("Authorization"))
		mu.Unlock()
		if call == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": "starting"}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"features": map[string]any{
			"run_events_sse": true, "run_approval_response": true, "session_resources": true, "session_chat_streaming": true,
		}})
	}))
	defer server.Close()
	mod := chatProxyFixture(t, server.URL, true)
	state := mod.proxy().state(context.Background())
	// A 503 from Hermes capabilities must keep the page polling instead of settling on error.
	assert.Equal(t, chatStateStarting, state.State)
	assert.NotContains(t, state.Error, "v0.23.6")

	state = mod.proxy().state(context.Background())
	assert.Equal(t, chatStateReady, state.State)
	mu.Lock()
	assert.Equal(t, 2, calls)
	mu.Unlock()

	require.NoError(t, mod.secrets.(*fakeSecrets).SetAppSecret("hermes", "apiKey", "rotated-key"))
	state = mod.proxy().state(context.Background())
	assert.Equal(t, chatStateReady, state.State)
	mu.Lock()
	assert.Equal(t, 3, calls)
	assert.Equal(t, "Bearer rotated-key", auths[len(auths)-1])
	mu.Unlock()
}

func TestChatProxyStateCapabilitiesGatewayAndTransportFailuresStayStarting(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": "bad gateway"}})
	}))
	defer server.Close()
	mod := chatProxyFixture(t, server.URL, true)
	state := mod.proxy().state(context.Background())
	assert.Equal(t, chatStateStarting, state.State)
	assert.Empty(t, state.Error)

	transport := chatProxyFixture(t, "http://127.0.0.1:1", true)
	state = transport.proxy().state(context.Background())
	assert.Equal(t, chatStateStarting, state.State)
	assert.Empty(t, state.Error)
}

func TestChatProxyIdempotencyKeyReservesBeforeSessionAndAfterCompletion(t *testing.T) {
	var mu sync.Mutex
	sessionCreates, streamCalls := 0, 0
	releaseFirst := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/capabilities":
			_ = json.NewEncoder(w).Encode(map[string]any{"features": map[string]any{
				"run_events_sse": true, "run_approval_response": true, "session_resources": true, "session_chat_streaming": true,
			}})
		case r.URL.Path == "/api/sessions" && r.Method == http.MethodPost:
			mu.Lock()
			sessionCreates++
			id := fmt.Sprintf("sess-%d", sessionCreates)
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"session": map[string]any{"id": id}})
		case r.URL.Path == "/api/sessions/sess-1/chat/stream" && r.Method == http.MethodPost:
			mu.Lock()
			streamCalls++
			call := streamCalls
			mu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			flusher, _ := w.(http.Flusher)
			_, _ = fmt.Fprint(w, "event: run.started\ndata: {\"session_id\":\"sess-1\",\"run_id\":\"run-1\"}\n\n")
			if flusher != nil {
				flusher.Flush()
			}
			if call == 1 {
				select {
				case <-releaseFirst:
				case <-r.Context().Done():
					return
				}
			}
			_, _ = fmt.Fprint(w, "event: assistant.delta\ndata: {\"delta\":\"hello\"}\n\n")
			_, _ = fmt.Fprint(w, "event: run.completed\ndata: {\"output\":\"hello\"}\n\n")
			if flusher != nil {
				flusher.Flush()
			}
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

	firstDone := make(chan turnRetryResult, 1)
	go func() { firstDone <- readTurnResponse(host.URL, "", "hi", "key-empty") }()
	require.Eventually(t, func() bool {
		mod.proxy().mu.Lock()
		defer mod.proxy().mu.Unlock()
		run, ok := mod.proxy().activeRuns["sess-1"]
		return ok && run.runID == "run-1"
	}, 2*time.Second, 10*time.Millisecond)

	retryDone := make(chan turnRetryResult, 1)
	go func() { retryDone <- readTurnResponse(host.URL, "", "hi", "key-empty") }()
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	createsWhileActive := sessionCreates
	callsWhileActive := streamCalls
	mu.Unlock()
	assert.Equal(t, 1, createsWhileActive, "a retried turn with an empty session does not create another session")
	assert.Equal(t, 1, callsWhileActive, "a retried turn with the same key does not start another run")
	close(releaseFirst)
	assert.Equal(t, http.StatusOK, (<-firstDone).status)
	assert.Equal(t, http.StatusOK, (<-retryDone).status)

	resp, err := postTurn(host.URL, "", "hi", "key-empty")
	require.NoError(t, err)
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Contains(t, string(raw), "\"id\":\"sess-1\"")
	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, 1, sessionCreates, "a retry after completion reuses the stored result")
	assert.Equal(t, 1, streamCalls)
}

func TestChatProxyApprovalDerivesIdentityFromPrecedingToolStarted(t *testing.T) {
	mod := chatProxyFixture(t, "http://127.0.0.1:1", true)
	p := mod.proxy()
	p.translateEvent(map[string]any{
		"event": "tool.started", "run_id": "run-1",
		"tool_name": "mcp__bloud__bloud_app_exec", "preview": "ls -la",
		"args": map[string]any{"app": "immich", "command": "ls -la"},
	})
	got := p.translateEvent(map[string]any{
		"event": "approval.request", "run_id": "run-1",
		"request_id": "req-1", "description": "run a command", "command": "ls -la",
		"pattern_key": "dangerous", "pattern_keys": []any{"dangerous"},
		"choices": []any{"once", "session", "deny"},
	}).(chatApprovalEvent)
	assert.Equal(t, "req-1", got.RequestID)
	assert.Equal(t, "bloud-mcp", got.App)
	assert.Equal(t, "Bloud MCP", got.Display)
	assert.Equal(t, "bloud_app_exec", got.Tool)
	assert.Equal(t, "mcp__bloud__bloud_app_exec", got.Name)
	assert.Equal(t, "destructive", got.Tier)
	assert.Equal(t, "Runs one command in the container for Immich.", got.Effect)
	assert.Equal(t, "ls -la", got.Command)
}

func TestChatProxyTranscriptKeepsArgumentPreviewAndResultStatus(t *testing.T) {
	mod := chatProxyFixture(t, "http://127.0.0.1:1", true)
	p := mod.proxy()
	rows := []map[string]any{
		{
			"id": 1.0, "role": "assistant", "content": "working",
			"tool_calls": []any{map[string]any{
				"id": "call-1", "function": map[string]any{"name": "mcp__immich-mcp__get_photo", "arguments": `{"name":"sunset"}`},
			}},
		},
		{
			"id": 2.0, "role": "tool", "tool_call_id": "call-1", "tool_name": "mcp__immich-mcp__get_photo",
			"content": `{"output":"","exit_code":-1,"error":"BLOCKED: Command denied by user.","status":"blocked"}`,
		},
	}
	blocks := p.transcriptBlocks(rows)
	var tool *chatTranscriptBlock
	for i := range blocks {
		if blocks[i].Type == "tool" {
			tool = &blocks[i]
		}
	}
	require.NotNil(t, tool)
	assert.Equal(t, "sunset", tool.Preview)
	assert.Equal(t, "error", tool.Status)
	assert.True(t, tool.Error)
}

func TestChatProxyTranscriptUnwrapsHermesToolCallWrapper(t *testing.T) {
	mod := chatProxyFixture(t, "http://127.0.0.1:1", true)
	p := mod.proxy()
	rows := []map[string]any{
		{
			"id": 7.0, "role": "assistant", "content": "",
			"tool_calls": []any{map[string]any{
				"id": "call_harness_1",
				"function": map[string]any{
					"name":      "tool_call",
					"arguments": `{"calls":[{"name":"mcp__bloud__bloud_app_status","arguments":{"app":"hermes"}}]}`,
				},
			}},
		},
		{
			"id": 8.0, "role": "tool", "tool_call_id": "call_harness_1",
			"tool_name": "mcp__bloud__bloud_app_status", "content": `{"status":"ok"}`,
		},
	}
	blocks := p.transcriptBlocks(rows)
	var tool *chatTranscriptBlock
	for i := range blocks {
		if blocks[i].Type == "tool" {
			tool = &blocks[i]
		}
	}
	require.NotNil(t, tool)
	assert.Equal(t, "call_harness_1", tool.ToolCallID)
	assert.Equal(t, "bloud-mcp", tool.App)
	assert.Equal(t, "Bloud MCP", tool.Display)
	assert.Equal(t, "bloud_app_status", tool.Tool)
	assert.Equal(t, "read", tool.Tier)
	assert.Equal(t, "Reports the status of Hermes and its containers.", tool.Effect)
	assert.Equal(t, "hermes", tool.Preview)
	assert.Equal(t, "completed", tool.Status)
}

func TestChatProxySessionStreamUpdatesTruncatedReasoning(t *testing.T) {
	preview := strings.Repeat("p", 500)
	full := preview + " and the rest of the reasoning"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/capabilities":
			_ = json.NewEncoder(w).Encode(map[string]any{"features": map[string]any{
				"run_events_sse": true, "run_approval_response": true, "session_resources": true, "session_chat_streaming": true,
			}})
		case "/api/sessions/sess-1/chat/stream":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprintf(w, "event: run.started\ndata: {\"session_id\":\"sess-1\",\"run_id\":\"run-1\"}\n\n")
			_, _ = fmt.Fprintf(w, "event: reasoning.available\ndata: {\"message_id\":\"7\",\"text\":%q}\n\n", preview)
			_, _ = fmt.Fprintf(w, "event: run.completed\ndata: {\"run_id\":\"run-1\",\"messages\":[{\"id\":7,\"role\":\"assistant\",\"content\":\"Done\",\"reasoning\":%q}]}\n\n", full)
			_, _ = fmt.Fprint(w, "event: done\ndata: {}\n\n")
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

	resp, err := postTurn(host.URL, "sess-1", "check immich", "key-reasoning")
	require.NoError(t, err)
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	_ = resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	events := sseEvents(t, string(raw))
	var reasoning []map[string]any
	for _, ev := range events {
		if ev["type"] == "reasoning" {
			reasoning = append(reasoning, ev)
		}
	}
	require.Len(t, reasoning, 2)
	assert.Equal(t, preview, reasoning[0]["text"])
	assert.Equal(t, full, reasoning[1]["text"])
	assert.Equal(t, "7", reasoning[1]["message_id"])
}

func TestChatProxySessionsEscapeIDsAndQueryValues(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	var queries []url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.EscapedPath())
		queries = append(queries, r.URL.Query())
		mu.Unlock()
		switch r.URL.Path {
		case "/api/sessions":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
		case "/api/sessions/s1?x=2&y=3":
			_ = json.NewEncoder(w).Encode(map[string]any{"session": map[string]any{"id": "s1?x=2&y=3"}})
		case "/api/sessions/s1?x=2&y=3/messages":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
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

	resp, err := http.Get(host.URL + "/chat/sessions?limit=" + url.QueryEscape("10&source=devil") + "&offset=2")
	require.NoError(t, err)
	_ = resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	resp, err = http.Get(host.URL + "/chat/sessions/" + url.PathEscape("s1?x=2&y=3"))
	require.NoError(t, err)
	_ = resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	mu.Lock()
	defer mu.Unlock()
	require.Len(t, queries, 3)
	assert.Equal(t, "10&source=devil", queries[0].Get("limit"))
	assert.Equal(t, "2", queries[0].Get("offset"))
	assert.Equal(t, hermesAPIServerSrc, queries[0].Get("source"))
	assert.Equal(t, "/api/sessions", paths[0])
	for i, path := range paths[1:] {
		assert.Contains(t, path, "s1%3Fx")
		assert.Empty(t, queries[i+1].Get("x"), "an escaped session id must not become query fields")
		assert.Empty(t, queries[i+1].Get("y"), "an escaped session id must not become query fields")
	}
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

func TestChatProxySessionCreateValidatesBodyAndForcesSource(t *testing.T) {
	var forwarded map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/sessions" {
			_ = json.NewDecoder(r.Body).Decode(&forwarded)
			_ = json.NewEncoder(w).Encode(map[string]any{"session": map[string]any{"id": "s1"}})
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	mod := chatProxyFixture(t, server.URL, true)
	router := chi.NewRouter()
	NewChatRouter(mod, router)
	host := httptest.NewServer(router)
	defer host.Close()

	resp, err := http.Post(host.URL+"/chat/sessions", "application/json", strings.NewReader("{bad"))
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)

	resp, err = http.Post(host.URL+"/chat/sessions", "application/json",
		strings.NewReader(`{"title":"Mine","source":"dashboard"}`))
	require.NoError(t, err)
	_ = resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, hermesAPIServerSrc, forwarded["source"], "a browser session must appear in the list route")
	assert.Equal(t, "Mine", forwarded["title"])
}

type failingSSEReader struct {
	data string
	read bool
}

func (r *failingSSEReader) Read(p []byte) (int, error) {
	if r.read {
		return 0, errors.New("stream broke")
	}
	r.read = true
	return copy(p, r.data), nil
}

func TestChatProxySessionStreamReportsTruncatedHermesStream(t *testing.T) {
	mod := chatProxyFixture(t, "http://127.0.0.1:1", true)
	rec := httptest.NewRecorder()
	body := &failingSSEReader{data: "event: assistant.delta\ndata: {\"delta\":\"Hi\"}\n\n"}
	mod.proxy().pipeHermesSessionStream(&turnSSESink{w: rec}, body, nil)

	out := rec.Body.String()
	assert.Contains(t, out, `"type":"delta"`)
	assert.Contains(t, out, `"type":"error"`, "a cut Hermes stream must reach the page as an error")
}

func TestChatProxyRunEventsReportTruncatedHermesStream(t *testing.T) {
	mod := chatProxyFixture(t, "http://127.0.0.1:1", true)
	rec := httptest.NewRecorder()
	body := &failingSSEReader{data: "id: 1\ndata: {\"event\":\"run.started\"}\n\n"}
	mod.proxy().pipeHermesFrames(rec, body)

	out := rec.Body.String()
	assert.Contains(t, out, `"type":"run_state"`)
	assert.Contains(t, out, `"type":"error"`)
}

func TestTitleFromMessage(t *testing.T) {
	assert.Equal(t, "hello world next", titleFromMessage("  hello world \n next "))

	long := strings.Repeat("x", 60)
	got := titleFromMessage(long)
	assert.Len(t, []rune(got), 49, "title must truncate to 48 runes plus an ellipsis")
	assert.Equal(t, strings.Repeat("x", 48)+"…", got)
}
