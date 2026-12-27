// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChatProxyApprovalChoicesAndTitleFollowTier(t *testing.T) {
	mod := chatProxyFixture(t, "http://127.0.0.1:1", true)
	p := mod.proxy()
	p.translateEvent(map[string]any{
		"event": "tool.started", "run_id": "run-1",
		"tool_name": "mcp__bloud__bloud_uninstall_app",
		"args":      map[string]any{"app": "immich"},
	})
	got := p.translateEvent(map[string]any{
		"event": "approval.request", "run_id": "run-1",
		"request_id": "req-1", "description": "delete app",
		"choices": []any{"once", "session", "always", "deny"},
	}).(chatApprovalEvent)
	assert.Equal(t, []string{"once", "deny"}, got.Choices)
	assert.Equal(t, "Uninstall Immich", got.Title)
	assert.Equal(t, "destructive", got.Tier)
	assert.Equal(t, "bloud-mcp", got.App)
	assert.Contains(t, got.Effect, "Immich")

	p.translateEvent(map[string]any{
		"event": "tool.started", "run_id": "run-2",
		"tool_name": "mcp__bloud__bloud_install_app",
		"args":      map[string]any{"app": "immich"},
	})
	change := p.translateEvent(map[string]any{
		"event": "approval.request", "run_id": "run-2",
		"request_id": "req-2", "choices": []any{"once", "session", "always", "deny"},
	}).(chatApprovalEvent)
	assert.Equal(t, []string{"once", "session", "deny"}, change.Choices)
	assert.Equal(t, "Install Immich", change.Title)

	wrapper := p.translateApproval(map[string]any{
		"event": "approval.request", "run_id": "run-3", "tool": "mcp__immich-mcp__search_photos",
		"request_id": "req-3", "choices": []any{"once", "session", "always", "deny"},
	})
	assert.Equal(t, []string{"once", "session", "deny"}, wrapper.Choices)
	assert.Equal(t, "Immich MCP wants to run search photos", wrapper.Title)
}

func TestChatProxyApprovalRouteForwardsChoiceAndRejectsUnavailableRequests(t *testing.T) {
	var mu sync.Mutex
	var forwarded []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/capabilities":
			_ = json.NewEncoder(w).Encode(map[string]any{"features": map[string]any{
				"run_events_sse": true, "run_approval_response": true, "session_resources": true, "session_chat_streaming": true,
			}})
		case r.URL.Path == "/v1/runs/run-1/approval" && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			forwarded = append(forwarded, body)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		case r.URL.Path == "/v1/runs/run-1" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"run_id": "run-1", "status": "waiting_for_approval",
				"approval": map[string]any{
					"event": "approval.request", "run_id": "run-1", "request_id": "req-1",
					"description": "run", "command": "rm -rf /tmp/x",
					"choices": []any{"once", "session", "always", "deny"},
				},
			})
		case r.URL.Path == "/v1/runs/run-1/stop" && r.Method == http.MethodPost:
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "cancelled"})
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

	post := func(path, body string) *http.Response {
		req, err := http.NewRequest(http.MethodPost, host.URL+path, strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		return resp
	}

	resp := post("/chat/runs/run-1/approval", `{"request_id":"req-1","choice":"always"}`)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	mu.Lock()
	assert.Empty(t, forwarded)
	mu.Unlock()

	resp = post("/chat/runs/run-1/approval", `{"request_id":"req-1","choice":"once"}`)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	resp = post("/chat/runs/run-1/approval", `{"request_id":"req-other","choice":"deny"}`)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusConflict, resp.StatusCode)

	resp = post("/chat/runs/run-1/stop", ``)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	mu.Lock()
	defer mu.Unlock()
	require.Len(t, forwarded, 1)
	assert.Equal(t, "req-1", forwarded[0]["request_id"])
	assert.Equal(t, "once", forwarded[0]["choice"])
}

func TestChatProxyCapabilityOffDeniesBloudWriteInProxy(t *testing.T) {
	var mu sync.Mutex
	var answered []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/capabilities":
			_ = json.NewEncoder(w).Encode(map[string]any{"features": map[string]any{
				"run_events_sse": true, "run_approval_response": true, "session_resources": true, "session_chat_streaming": true,
			}})
		case "/api/sessions/sess-1/chat/stream":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, "event: run.started\ndata: {\"session_id\":\"sess-1\",\"run_id\":\"run-1\"}\n\n")
			_, _ = fmt.Fprint(w, "event: tool.started\ndata: {\"tool_name\":\"mcp__bloud__bloud_install_app\",\"args\":{\"app\":\"immich\"}}\n\n")
			_, _ = fmt.Fprint(w, "event: approval.request\ndata: {\"run_id\":\"run-1\",\"request_id\":\"req-1\",\"choices\":[\"once\",\"session\",\"deny\"]}\n\n")
			_, _ = fmt.Fprint(w, "event: run.completed\ndata: {\"run_id\":\"run-1\"}\n\n")
			_, _ = fmt.Fprint(w, "event: done\ndata: {}\n\n")
		case "/v1/runs/run-1/approval":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			answered = append(answered, body)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	mod := chatProxyFixture(t, server.URL, true)
	require.NoError(t, mod.settingsStore.Set(store.SettingMCPWriteEnabled, "false"))
	router := chi.NewRouter()
	NewChatRouter(mod, router)
	host := httptest.NewServer(router)
	defer host.Close()

	resp, err := postTurn(host.URL, "sess-1", "install immich", "key-off")
	require.NoError(t, err)
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	_ = resp.Body.Close()
	text := string(raw)
	events := sseEvents(t, text)
	var approval map[string]any
	for _, ev := range events {
		if ev["type"] == "approval" {
			approval = ev
		}
	}
	require.NotNil(t, approval)
	assert.Equal(t, true, approval["capability_off"])
	assert.Equal(t, mcpWriteOffReason, approval["reason"])

	mu.Lock()
	defer mu.Unlock()
	require.Len(t, answered, 1)
	assert.Equal(t, "req-1", answered[0]["request_id"])
	assert.Equal(t, "deny", answered[0]["choice"])
}

func TestChatProxyApprovalRouteDeniesWhenCapabilityOff(t *testing.T) {
	var forwarded map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/capabilities":
			_ = json.NewEncoder(w).Encode(map[string]any{"features": map[string]any{
				"run_events_sse": true, "run_approval_response": true, "session_resources": true, "session_chat_streaming": true,
			}})
		case "/v1/runs/run-1/approval":
			_ = json.NewDecoder(r.Body).Decode(&forwarded)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	mod := chatProxyFixture(t, server.URL, true)
	mod.proxy().translateEvent(map[string]any{
		"event": "tool.started", "run_id": "run-1",
		"tool_name": "mcp__bloud__bloud_install_app", "args": map[string]any{"app": "immich"},
	})
	mod.proxy().translateEvent(map[string]any{
		"event": "approval.request", "run_id": "run-1", "request_id": "req-1",
		"choices": []any{"once", "session", "deny"},
	})
	require.NoError(t, mod.settingsStore.Set(store.SettingMCPWriteEnabled, "false"))
	router := chi.NewRouter()
	NewChatRouter(mod, router)
	host := httptest.NewServer(router)
	defer host.Close()

	req, _ := http.NewRequest(http.MethodPost, host.URL+"/chat/runs/run-1/approval",
		strings.NewReader(`{"request_id":"req-1","choice":"once"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	var body chatApprovalAnswerResponse
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "deny", forwarded["choice"])
	assert.Equal(t, "deny", body.Choice)
	assert.True(t, body.CapabilityOff)
	assert.Equal(t, mcpWriteOffReason, body.Reason)
}

func TestChatProxyAutoDenyUsesCurrentSettingPerTarget(t *testing.T) {
	mod := chatProxyFixture(t, "http://127.0.0.1:1", true)
	p := mod.proxy()
	p.translateEvent(map[string]any{
		"event": "tool.started", "run_id": "run-1",
		"tool_name": "mcp__bloud__bloud_app_exec", "args": map[string]any{"app": "immich", "command": "ls"},
	})
	require.NoError(t, mod.settingsStore.Set(store.SettingMCPWriteEnabled, "false"))
	got := p.translateEvent(map[string]any{
		"event": "approval.request", "run_id": "run-1", "request_id": "req-1",
		"choices": []any{"once", "session", "deny"},
	}).(chatApprovalEvent)
	assert.True(t, got.CapabilityOff)
	assert.Equal(t, "req-1", got.RequestID)
	assert.Equal(t, "ls", got.Command)
	// The cache keeps the request by run_id and request_id for a later answer.
	block, ok := p.cachedApproval("run-1", "req-1")
	require.True(t, ok)
	assert.Equal(t, "req-1", block.RequestID)
}

func TestChatProxyApprovalForwardsExecutionGenerationAndReadsPendingControls(t *testing.T) {
	var forwarded map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/capabilities":
			_ = json.NewEncoder(w).Encode(map[string]any{"features": map[string]any{
				"run_events_sse": true, "run_approval_response": true, "session_resources": true, "session_chat_streaming": true,
			}})
		case "/v1/runs/run-1/approval":
			_ = json.NewDecoder(r.Body).Decode(&forwarded)
			_ = json.NewEncoder(w).Encode(map[string]any{"choice": "once"})
		case "/v1/runs/run-1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"run_id": "run-1", "status": "waiting_for_approval",
				"pending_controls": []any{map[string]any{
					"kind": "approval", "prompt_id": "prompt-1", "execution_generation": 3.0,
					"command": "rm -rf /tmp/x", "description": "delete in root path",
					"choices": []any{"once", "session", "always", "deny"},
				}},
			})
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

	resp, err := http.Get(host.URL + "/chat/runs/run-1")
	require.NoError(t, err)
	var status map[string]any
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&status))
	_ = resp.Body.Close()
	approval, ok := status["approval"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "prompt-1", approval["request_id"])
	assert.Equal(t, []any{"once", "session", "deny"}, approval["choices"])

	req, _ := http.NewRequest(http.MethodPost, host.URL+"/chat/runs/run-1/approval",
		strings.NewReader(`{"request_id":"prompt-1","choice":"once"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "prompt-1", forwarded["request_id"])
	assert.Equal(t, "once", forwarded["choice"])
	assert.Equal(t, float64(3), forwarded["execution_generation"])
}

func TestChatProxyApprovalRouteReadsPendingControlsWithoutPriorStatusRead(t *testing.T) {
	var forwarded map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/capabilities":
			_ = json.NewEncoder(w).Encode(map[string]any{"features": map[string]any{
				"run_events_sse": true, "run_approval_response": true, "session_resources": true, "session_chat_streaming": true,
			}})
		case "/v1/runs/run-1/approval":
			_ = json.NewDecoder(r.Body).Decode(&forwarded)
			_ = json.NewEncoder(w).Encode(map[string]any{"choice": "once"})
		case "/v1/runs/run-1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"run_id": "run-1", "status": "waiting_for_approval",
				"pending_controls": []any{map[string]any{
					"kind": "approval", "prompt_id": "prompt-1", "execution_generation": 2.0,
					"command": "ls -la", "description": "run a command",
					"choices": []any{"once", "session", "always", "deny"},
				}},
			})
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

	req, _ := http.NewRequest(http.MethodPost, host.URL+"/chat/runs/run-1/approval",
		strings.NewReader(`{"request_id":"prompt-1","choice":"once"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "prompt-1", forwarded["request_id"])
	assert.Equal(t, "once", forwarded["choice"])
	assert.Equal(t, float64(2), forwarded["execution_generation"])
}

func TestChatProxyStoredApprovalResolvesIdentityFromSessionMessages(t *testing.T) {
	var forwarded []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/capabilities":
			_ = json.NewEncoder(w).Encode(map[string]any{"features": map[string]any{
				"run_events_sse": true, "run_approval_response": true, "session_resources": true, "session_chat_streaming": true,
			}})
		case "/v1/runs/run-1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"run_id": "run-1", "status": "waiting_for_approval", "session_id": "sess-1",
				"approval": map[string]any{
					"event": "approval.request", "run_id": "run-1", "request_id": "req-1",
					"description": "run a command", "command": "ls -la",
					"choices": []any{"once", "session", "always", "deny"},
				},
			})
		case "/api/sessions/sess-1/messages":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"object": "list", "data": []any{
					map[string]any{
						"id": 1, "role": "assistant", "content": "",
						"tool_calls": []any{map[string]any{
							"id": "call-1",
							"function": map[string]any{
								"name":      "mcp__bloud__bloud_uninstall_app",
								"arguments": `{"app":"immich"}`,
							},
						}},
					},
				},
			})
		case "/v1/runs/run-1/approval":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			forwarded = append(forwarded, body)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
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

	resp, err := http.Get(host.URL + "/chat/runs/run-1")
	require.NoError(t, err)
	var status map[string]any
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&status))
	_ = resp.Body.Close()
	approval, ok := status["approval"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "Uninstall Immich", approval["title"])
	assert.Equal(t, "bloud-mcp", approval["app"])
	assert.Equal(t, "destructive", approval["tier"])
	assert.Equal(t, []any{"once", "deny"}, approval["choices"])

	req, _ := http.NewRequest(http.MethodPost, host.URL+"/chat/runs/run-1/approval",
		strings.NewReader(`{"request_id":"req-1","choice":"session"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)

	req, _ = http.NewRequest(http.MethodPost, host.URL+"/chat/runs/run-1/approval",
		strings.NewReader(`{"request_id":"req-1","choice":"deny"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	require.Len(t, forwarded, 1)
	assert.Equal(t, "deny", forwarded[0]["choice"])
}

func TestChatProxyStoredApprovalCapabilityOffAfterCacheReset(t *testing.T) {
	var forwarded map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/capabilities":
			_ = json.NewEncoder(w).Encode(map[string]any{"features": map[string]any{
				"run_events_sse": true, "run_approval_response": true, "session_resources": true, "session_chat_streaming": true,
			}})
		case "/v1/runs/run-1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"run_id": "run-1", "status": "waiting_for_approval", "session_id": "sess-1",
				"approval": map[string]any{
					"event": "approval.request", "run_id": "run-1", "request_id": "req-1",
					"description": "install an app",
					"choices":     []any{"once", "session", "always", "deny"},
				},
			})
		case "/api/sessions/sess-1/messages":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"object": "list", "data": []any{
					map[string]any{
						"id": 1, "role": "assistant", "content": "",
						"tool_calls": []any{map[string]any{
							"id": "call-1",
							"function": map[string]any{
								"name":      "mcp__bloud__bloud_install_app",
								"arguments": `{"app":"immich"}`,
							},
						}},
					},
				},
			})
		case "/v1/runs/run-1/approval":
			_ = json.NewDecoder(r.Body).Decode(&forwarded)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	mod := chatProxyFixture(t, server.URL, true)
	require.NoError(t, mod.settingsStore.Set(store.SettingMCPWriteEnabled, "false"))
	router := chi.NewRouter()
	NewChatRouter(mod, router)
	host := httptest.NewServer(router)
	defer host.Close()

	resp, err := http.Get(host.URL + "/chat/runs/run-1")
	require.NoError(t, err)
	var status map[string]any
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&status))
	_ = resp.Body.Close()
	approval, ok := status["approval"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, true, approval["capability_off"])
	assert.Equal(t, mcpWriteOffReason, approval["reason"])
	assert.Equal(t, "Install Immich", approval["title"])
	assert.Equal(t, "change", approval["tier"])
	assert.Equal(t, "deny", forwarded["choice"])
}

func TestChatProxyPreviewsNeverIncludeToolSecrets(t *testing.T) {
	mod := chatProxyFixture(t, "http://127.0.0.1:1", true)
	p := mod.proxy()
	cases := []struct {
		name    string
		tool    string
		args    map[string]any
		secrets []string
	}{
		{
			name:    "create user",
			tool:    "mcp__bloud__bloud_create_user",
			args:    map[string]any{"username": "alice", "password": "pw-secret-123", "role": "member"},
			secrets: []string{"pw-secret-123"},
		},
		{
			name:    "add external app",
			tool:    "mcp__bloud__bloud_add_external_app",
			args:    map[string]any{"kind": "launcher", "name": "Photos", "url": "https://photos.example.com", "secrets": map[string]any{"apiKey": "ext-secret-456"}},
			secrets: []string{"ext-secret-456"},
		},
		{
			name:    "add external app without name",
			tool:    "mcp__bloud__bloud_add_external_app",
			args:    map[string]any{"kind": "launcher", "values": map[string]any{"tenant": "acme"}, "secrets": map[string]any{"apiKey": "ext-secret-789"}},
			secrets: []string{"ext-secret-789"},
		},
	}
	for i, tc := range cases {
		runID := fmt.Sprintf("run-secret-%d", i)
		started := p.translateEvent(map[string]any{
			"event": "tool.started", "run_id": runID,
			"tool_name": tc.tool, "args": tc.args,
		})
		startedJSON, err := json.Marshal(started)
		require.NoError(t, err)
		approval := p.translateEvent(map[string]any{
			"event": "approval.request", "run_id": runID,
			"request_id": fmt.Sprintf("req-secret-%d", i),
			"choices":    []any{"once", "session", "deny"},
		})
		approvalJSON, err := json.Marshal(approval)
		require.NoError(t, err)

		argsJSON, err := json.Marshal(tc.args)
		require.NoError(t, err)
		transcript := p.transcriptBlocks([]map[string]any{{
			"id": 1.0, "role": "assistant", "content": "",
			"tool_calls": []any{map[string]any{
				"id": "call-secret", "function": map[string]any{
					"name": tc.tool, "arguments": string(argsJSON),
				},
			}},
		}})
		transcriptJSON, err := json.Marshal(transcript)
		require.NoError(t, err)

		for _, secret := range tc.secrets {
			assert.NotContains(t, string(startedJSON), secret, tc.name+": tool preview leaks a secret")
			assert.NotContains(t, string(approvalJSON), secret, tc.name+": approval preview leaks a secret")
			assert.NotContains(t, string(transcriptJSON), secret, tc.name+": transcript preview leaks a secret")
		}
	}
}

func TestChatProxyStatusApprovalNeverLeaksSecretsFromSessionMessages(t *testing.T) {
	const password = "reload-secret-pw"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/capabilities":
			_ = json.NewEncoder(w).Encode(map[string]any{"features": map[string]any{
				"run_events_sse": true, "run_approval_response": true, "session_resources": true, "session_chat_streaming": true,
			}})
		case "/v1/runs/run-1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"run_id": "run-1", "status": "waiting_for_approval", "session_id": "sess-1",
				"approval": map[string]any{
					"event": "approval.request", "run_id": "run-1", "request_id": "req-1",
					"description": "create a user",
					"choices":     []any{"once", "session", "deny"},
				},
			})
		case "/api/sessions/sess-1/messages":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"object": "list", "data": []any{
					map[string]any{
						"id": 1, "role": "assistant", "content": "",
						"tool_calls": []any{map[string]any{
							"id": "call-1",
							"function": map[string]any{
								"name":      "mcp__bloud__bloud_create_user",
								"arguments": `{"username":"alice","password":"` + password + `","role":"member"}`,
							},
						}},
					},
				},
			})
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

	resp, err := http.Get(host.URL + "/chat/runs/run-1")
	require.NoError(t, err)
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	_ = resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.NotContains(t, string(raw), password)
	var status map[string]any
	require.NoError(t, json.Unmarshal(raw, &status))
	approval, ok := status["approval"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "Create user alice", approval["title"])
	assert.NotContains(t, fmt.Sprint(approval["preview"]), password)
}
