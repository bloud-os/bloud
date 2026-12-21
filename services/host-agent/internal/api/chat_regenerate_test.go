// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bloud-os/bloud/services/host-agent/internal/endpoints"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/bloud-os/bloud/services/host-agent/internal/testdb"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeChatEndpoint answers one streaming chat-completions request with the
// given content deltas, and records every request body it received so a test
// can read the history the agent sent.
func fakeChatEndpoint(t *testing.T, deltas ...string) (*httptest.Server, *[]string) {
	t.Helper()
	var requests []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		requests = append(requests, string(body))

		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		for _, delta := range deltas {
			chunk, err := json.Marshal(map[string]any{
				"choices": []any{map[string]any{"delta": map[string]any{"content": delta}}},
			})
			require.NoError(t, err)
			_, err = fmt.Fprintf(w, "data: %s\n\n", chunk)
			require.NoError(t, err)
			if flusher != nil {
				flusher.Flush()
			}
		}
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(ts.Close)
	return ts, &requests
}

// chatRegenerateFixture wires a chatModule over real stores in a test
// database, an endpoints.Reader pointed at the fake model endpoint, and the
// inference capability selected onto it.
func chatRegenerateFixture(t *testing.T, deltas ...string) (*chatModule, *store.ChatStore, *[]string) {
	t.Helper()
	ts, requests := fakeChatEndpoint(t, deltas...)

	db := testdb.SetupTestDB(t)
	chat := store.NewChatStore(db)
	secrets := newFakeSecrets()
	ai := endpoints.New(store.NewSettingsStore(db), store.NewExternalAppStore(db), secrets)
	require.NoError(t, ai.Save(endpoints.Endpoint{
		ID: "fake-ep", Name: "Fake endpoint", BaseURL: ts.URL, Models: []string{"test-model"},
	}))
	require.NoError(t, ai.SetSelection(endpoints.ContractInference,
		endpoints.Selection{EndpointID: "fake-ep", Model: "test-model"}))

	mod := &chatModule{
		ai:      ai,
		apps:    NewFakeAppStore(),
		catalog: NewFakeCatalogCache(),
		chat:    chat,
		secrets: secrets,
		logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	return mod, chat, requests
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

// TestChatRegenerateReplacesTheTrailingAnswer: regenerate deletes the trailing
// assistant message, re-runs the last user turn, and persists the new answer in
// its place. The stream carries the same events a new turn carries.
func TestChatRegenerateReplacesTheTrailingAnswer(t *testing.T) {
	mod, chat, requests := chatRegenerateFixture(t, "Hello", " again")

	sess, err := chat.CreateSession("chat-regen-1", "hello")
	require.NoError(t, err)
	_, err = chat.AddMessage(sess.ID, "user", "hello")
	require.NoError(t, err)
	_, err = chat.AddMessage(sess.ID, "assistant", "old answer")
	require.NoError(t, err)

	router := chi.NewRouter()
	NewChatRouter(mod, router)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)

	resp, err := http.Post(server.URL+"/chat/sessions/chat-regen-1/regenerate", "", nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "text/event-stream", resp.Header.Get("Content-Type"))

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	events := sseEvents(t, string(body))

	var sessionID string
	var deltas []string
	sawDone := false
	for _, evt := range events {
		switch evt["type"] {
		case "session":
			sessionID, _ = evt["id"].(string)
		case "delta":
			text, _ := evt["text"].(string)
			deltas = append(deltas, text)
		case "done":
			sawDone = true
		case "error":
			t.Fatalf("the stream reported an error event: %v", evt["message"])
		}
	}
	assert.Equal(t, "chat-regen-1", sessionID)
	assert.Equal(t, []string{"Hello", " again"}, deltas)
	assert.True(t, sawDone, "the stream ended with a done event")

	// The regenerated turn re-ran the last user turn: the history the model
	// received ends with the user message, not the deleted answer.
	require.Len(t, *requests, 1)
	var sent struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	require.NoError(t, json.Unmarshal([]byte((*requests)[0]), &sent))
	require.Len(t, sent.Messages, 2)
	assert.Equal(t, "system", sent.Messages[0].Role)
	assert.Equal(t, "user", sent.Messages[1].Role)
	assert.Equal(t, "hello", sent.Messages[1].Content)

	// The new answer replaced the old one in the session.
	messages, err := chat.GetMessages(sess.ID)
	require.NoError(t, err)
	require.Len(t, messages, 2)
	assert.Equal(t, "user", messages[0].Role)
	assert.Equal(t, "hello", messages[0].Content)
	assert.Equal(t, "assistant", messages[1].Role)
	assert.Equal(t, "Hello again", messages[1].Content)
}

// TestChatRegenerateNeedsAnAssistantTurn: an empty session, a session with no
// assistant answer, and a session that does not exist are all refused with a
// clear error before any stream opens.
func TestChatRegenerateNeedsAnAssistantTurn(t *testing.T) {
	mod, chat, _ := chatRegenerateFixture(t, "unused")

	sess, err := chat.CreateSession("chat-regen-empty", "")
	require.NoError(t, err)
	userOnly, err := chat.CreateSession("chat-regen-user-only", "question")
	require.NoError(t, err)
	_, err = chat.AddMessage(userOnly.ID, "user", "question")
	require.NoError(t, err)
	router := chi.NewRouter()
	NewChatRouter(mod, router)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)

	cases := []struct {
		name   string
		path   string
		status int
	}{
		{"an empty session", "/chat/sessions/" + sess.ID + "/regenerate", http.StatusConflict},
		{"a session with no assistant turn", "/chat/sessions/" + userOnly.ID + "/regenerate", http.StatusConflict},
		{"a session that does not exist", "/chat/sessions/chat-regen-gone/regenerate", http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := http.Post(server.URL+tc.path, "", nil)
			require.NoError(t, err)
			t.Cleanup(func() { _ = resp.Body.Close() })
			assert.Equal(t, tc.status, resp.StatusCode)

			var parsed struct {
				Error string `json:"error"`
			}
			body, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(body, &parsed))
			assert.NotEmpty(t, parsed.Error, "the refusal carries an error message")
		})
	}
}
