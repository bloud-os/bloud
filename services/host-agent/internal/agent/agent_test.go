// SPDX-License-Identifier: AGPL-3.0-only

package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeModel is a stand-in OpenAI-compatible endpoint. Each entry is one
// response the server hands back, in order; the last entry repeats.
type fakeModel struct {
	t         *testing.T
	responses []string
	calls     int
	bodies    []map[string]any
}

func (f *fakeModel) handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			f.t.Fatalf("decode request: %v", err)
		}
		f.bodies = append(f.bodies, body)
		f.calls++
		resp := f.responses[min(f.calls-1, len(f.responses)-1)]
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(resp))
	}
}

func toolCallResponse(id, name, args string) string {
	// The OpenAI shape carries arguments as a JSON string, not a raw object,
	// so the object text is marshalled into a string value here.
	encodedArgs, _ := json.Marshal(args)
	return `{"choices":[{"message":{"role":"assistant","content":null,"tool_calls":[` +
		`{"id":"` + id + `","type":"function","function":{"name":"` + name + `","arguments":` + string(encodedArgs) + `}}]}}]}`
}

func textResponse(text string) string {
	escaped, _ := json.Marshal(text)
	return `{"choices":[{"message":{"role":"assistant","content":` + string(escaped) + `}}]}`
}

func TestRunReturnsTextWithoutTools(t *testing.T) {
	fm := &fakeModel{
		t:         t,
		responses: []string{textResponse("nine apps are running")},
	}
	srv := httptest.NewServer(fm.handler())
	defer srv.Close()

	c := NewClient(srv.URL, "", "m", nil)
	got, err := c.Run(context.Background(), "sys", []Message{{Role: "user", Content: "how many apps?"}})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got != "nine apps are running" {
		t.Errorf("got %q", got)
	}
}

func TestRunExecutesToolAndCarriesResultBack(t *testing.T) {
	var gotArgs json.RawMessage
	tools := []Tool{{
		Name:        "list_installed_apps",
		Description: "list",
		InputSchema: map[string]any{"type": "object"},
		Fn: func(_ context.Context, args json.RawMessage) (any, error) {
			gotArgs = args
			return []map[string]string{{"name": "jellyfin", "status": "running"}}, nil
		},
	}}

	fm := &fakeModel{
		t: t,
		responses: []string{
			toolCallResponse("call_1", "list_installed_apps", `{"limit":5}`),
			textResponse("jellyfin is running"),
		},
	}
	srv := httptest.NewServer(fm.handler())
	defer srv.Close()

	c := NewClient(srv.URL, "key", "m", tools)
	got, err := c.Run(context.Background(), "sys", []Message{{Role: "user", Content: "status?"}})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got != "jellyfin is running" {
		t.Errorf("got %q", got)
	}
	if string(gotArgs) != `{"limit":5}` {
		t.Errorf("tool got args %s", gotArgs)
	}
	if fm.calls != 2 {
		t.Fatalf("expected 2 model calls, got %d", fm.calls)
	}

	// The second request must carry the assistant's tool call and the tool
	// result, keyed by the call id.
	msgs, _ := fm.bodies[1]["messages"].([]any)
	if len(msgs) != 4 {
		t.Fatalf("expected 4 messages in the second request, got %d", len(msgs))
	}
	toolMsg, _ := msgs[3].(map[string]any)
	if toolMsg["role"] != "tool" || toolMsg["tool_call_id"] != "call_1" {
		t.Errorf("third message is not the tool result: %v", toolMsg)
	}
	if !strings.Contains(toolMsg["content"].(string), "jellyfin") {
		t.Errorf("tool result does not carry the tool output: %v", toolMsg["content"])
	}
}

func TestRunReportsToolErrorToModel(t *testing.T) {
	tools := []Tool{{
		Name:        "boom",
		Description: "fails",
		Fn:          func(context.Context, json.RawMessage) (any, error) { return nil, context.DeadlineExceeded },
	}}

	fm := &fakeModel{
		t: t,
		responses: []string{
			toolCallResponse("call_1", "boom", `{}`),
			textResponse("the tool failed"),
		},
	}
	srv := httptest.NewServer(fm.handler())
	defer srv.Close()

	c := NewClient(srv.URL, "", "m", tools)
	got, err := c.Run(context.Background(), "sys", nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got != "the tool failed" {
		t.Errorf("got %q", got)
	}
}

func TestRunUnknownToolIsReportedNotFatal(t *testing.T) {
	fm := &fakeModel{
		t: t,
		responses: []string{
			toolCallResponse("call_1", "nope", `{}`),
			textResponse("ok"),
		},
	}
	srv := httptest.NewServer(fm.handler())
	defer srv.Close()

	c := NewClient(srv.URL, "", "m", nil)
	got, err := c.Run(context.Background(), "sys", nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got != "ok" {
		t.Errorf("got %q", got)
	}
}

func TestRunGivesUpAfterMaxIterations(t *testing.T) {
	fm := &fakeModel{
		t:         t,
		responses: []string{toolCallResponse("call_x", "t", `{}`)},
	}
	srv := httptest.NewServer(fm.handler())
	defer srv.Close()

	c := NewClient(srv.URL, "", "m", []Tool{{
		Name: "t",
		Fn:   func(context.Context, json.RawMessage) (any, error) { return "ok", nil },
	}})
	_, err := c.Run(context.Background(), "sys", nil)
	if err == nil || !strings.Contains(err.Error(), "did not converge") {
		t.Fatalf("expected a convergence error, got %v", err)
	}
}

func TestRunSurfacesEndpointError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"message":"upstream exploded"}}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "", "m", nil)
	_, err := c.Run(context.Background(), "sys", nil)
	if err == nil || !strings.Contains(err.Error(), "upstream exploded") {
		t.Fatalf("expected the endpoint error, got %v", err)
	}
}
func writeSSE(w http.ResponseWriter, data string) {
	_, _ = w.Write([]byte("data: " + data + "\n\n"))
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}

func chunkJSON(delta map[string]any) string {
	b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": delta}}})
	return string(b)
}

func TestRunStreamForwardsDeltasAndToolCalls(t *testing.T) {
	round := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		round++
		if round == 1 {
			writeSSE(w, chunkJSON(map[string]any{
				"tool_calls": []any{map[string]any{
					"index": 0, "id": "call_1",
					"function": map[string]any{"name": "list_installed_apps", "arguments": `{"limit":5}`},
				}},
			}))
		} else {
			writeSSE(w, chunkJSON(map[string]any{"content": "hello "}))
			writeSSE(w, chunkJSON(map[string]any{"content": "world"}))
		}
		writeSSE(w, "[DONE]")
	}))
	defer srv.Close()

	var deltas []string
	tools := []Tool{{Name: "list_installed_apps", Fn: func(_ context.Context, args json.RawMessage) (any, error) {
		if string(args) != `{"limit":5}` {
			t.Errorf("tool got args %s", args)
		}
		return "ok", nil
	}}}
	c := NewClient(srv.URL, "", "m", tools)
	got, err := c.RunStream(context.Background(), "sys", nil, func(s string) { deltas = append(deltas, s) }, func(string) {})
	if err != nil {
		t.Fatalf("RunStream: %v", err)
	}
	if got != "hello world" {
		t.Errorf("final %q", got)
	}
	if strings.Join(deltas, "") != "hello world" {
		t.Errorf("deltas %v", deltas)
	}
	if len(deltas) != 2 {
		t.Errorf("expected 2 deltas, got %d", len(deltas))
	}
}

func TestRunStreamReportsToolCallsAndCarriesResults(t *testing.T) {
	round := 0
	var gotToolResult string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		round++
		w.Header().Set("Content-Type", "text/event-stream")
		if round == 1 {
			writeSSE(w, chunkJSON(map[string]any{
				"tool_calls": []any{map[string]any{
					"index": 0, "id": "call_1",
					"function": map[string]any{"name": "echo", "arguments": `{"value":"hi"}`},
				}},
			}))
		} else {
			var body struct {
				Messages []Message `json:"messages"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if len(body.Messages) > 0 {
				gotToolResult = body.Messages[len(body.Messages)-1].Content
			}
			writeSSE(w, chunkJSON(map[string]any{"content": "done"}))
		}
		writeSSE(w, "[DONE]")
	}))
	defer srv.Close()

	var reported []string
	tools := []Tool{{
		Name: "echo",
		Fn: func(_ context.Context, args json.RawMessage) (any, error) {
			if string(args) != `{"value":"hi"}` {
				t.Errorf("tool got args %s", args)
			}
			return "echoed", nil
		},
	}}
	c := NewClient(srv.URL, "", "m", tools)
	got, err := c.RunStream(context.Background(), "sys", nil,
		func(string) {},
		func(name string) { reported = append(reported, name) },
	)
	if err != nil {
		t.Fatalf("RunStream: %v", err)
	}
	if got != "done" {
		t.Errorf("final %q", got)
	}
	if len(reported) != 1 || reported[0] != "echo" {
		t.Errorf("reported tool calls %v", reported)
	}
	if gotToolResult != `"echoed"` {
		t.Errorf("tool result %q", gotToolResult)
	}
}
