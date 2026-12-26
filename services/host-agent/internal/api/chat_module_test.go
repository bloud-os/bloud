// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bloud-os/bloud/services/host-agent/internal/container"
	"github.com/bloud-os/bloud/services/host-agent/internal/containersvc"
	"github.com/bloud-os/bloud/services/host-agent/internal/endpoints"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/bloud-os/bloud/services/host-agent/internal/testdb"
	"github.com/go-chi/chi/v5"
)

func TestChatBaseURLNormalizes(t *testing.T) {
	if got := chatBaseURL("https://example.com/v1/"); got != "https://example.com/v1" {
		t.Errorf("got %q", got)
	}
	if got := chatBaseURL("not a url"); got != "not a url" {
		t.Errorf("got %q", got)
	}
}

func TestChatModelPrefersSelection(t *testing.T) {
	ep := endpoints.Endpoint{Models: []string{"discovered"}}
	if got := chatModel(ep, endpoints.Selection{Model: "picked"}); got != "picked" {
		t.Errorf("got %q", got)
	}
	if got := chatModel(ep, endpoints.Selection{}); got != "discovered" {
		t.Errorf("got %q", got)
	}
	if got := chatModel(endpoints.Endpoint{}, endpoints.Selection{}); got != "" {
		t.Errorf("got %q", got)
	}
}

func TestTitleFromMessage(t *testing.T) {
	if got := titleFromMessage("  hello world \n next "); got != "hello world next" {
		t.Errorf("got %q", got)
	}
	long := ""
	for i := 0; i < 60; i++ {
		long += "x"
	}
	if got := titleFromMessage(long); len([]rune(got)) != 49 {
		t.Errorf("title not truncated to 48 + ellipsis: %q", got)
	}
}

func TestToAgentMessagesFilters(t *testing.T) {
	msgs := []*store.ChatMessage{
		{Role: "user", Content: "a"},
		{Role: "system", Content: "x"},
		{Role: "assistant", Content: "b"},
	}
	out := toAgentMessages(msgs)
	if len(out) != 2 {
		t.Fatalf("expected 2, got %d", len(out))
	}
	if out[0].Role != "user" || out[1].Role != "assistant" {
		t.Errorf("roles %s, %s", out[0].Role, out[1].Role)
	}
}

func TestBestContainer(t *testing.T) {
	containers := []container.ContainerInfo{
		{Name: "apps-jellyfin"},
		{Name: "apps-authentik-server"},
		{Name: "apps-authentik-worker"},
	}
	if got := bestContainer(containers, "jellyfin"); got != "apps-jellyfin" {
		t.Errorf("bare name: got %q", got)
	}
	if got := bestContainer(containers, "authentik"); got != "apps-authentik-server" {
		t.Errorf("server match: got %q", got)
	}
	if got := bestContainer(containers, "nope"); got != "" {
		t.Errorf("missing: got %q", got)
	}
}

// TestReadAppLogsToolUsesContainerService asserts the chat log tool reads
// through the containersvc service: it lists containers, picks the app's
// container, and calls Logs with the app name and the requested tail. No
// podman client is involved.
func TestReadAppLogsToolUsesContainerService(t *testing.T) {
	fake := &containersvc.Fake{
		Containers: []container.ContainerInfo{{Name: "apps-jellyfin"}},
		LogText:    "line1\nline2\n",
	}
	mod := &chatModule{containers: fake}

	out, err := mod.readAppLogsTool(context.Background(), json.RawMessage(`{"app":"jellyfin","tail":25}`))

	if err != nil {
		t.Fatalf("readAppLogsTool: %v", err)
	}
	if len(fake.LogsCalls) != 1 || fake.LogsCalls[0].Name != "apps-jellyfin" || fake.LogsCalls[0].Tail != 25 {
		t.Errorf("expected one Logs call for apps-jellyfin with tail 25, got %+v", fake.LogsCalls)
	}
	res, ok := out.(map[string]any)
	if !ok || res["logs"] != "line1\nline2\n" {
		t.Errorf("unexpected tool output: %#v", out)
	}
}

// TestReadAppLogsToolWithoutService keeps the unavailable message when no
// container service is wired.
func TestReadAppLogsToolWithoutService(t *testing.T) {
	mod := &chatModule{}

	_, err := mod.readAppLogsTool(context.Background(), json.RawMessage(`{}`))

	if err == nil || !strings.Contains(err.Error(), "container logs are unavailable") {
		t.Errorf("expected the unavailable message, got %v", err)
	}
}

func TestErrorLines(t *testing.T) {
	got := errorLines("INFO ok\nERROR boom\na warning\nfatal crash\n")
	if len(got) != 2 {
		t.Fatalf("expected 2 error lines, got %d: %v", len(got), got)
	}
}

// TestListSessionsAnswersWithAnEmptyArray: a store with no sessions answers
// with an empty JSON array, never null. The dashboard reads the body as an
// array. A null body made the chat page's render throw, so a fresh install
// never reached the "No conversations yet." empty state.
func TestListSessionsAnswersWithAnEmptyArray(t *testing.T) {
	db := testdb.SetupTestDB(t)
	mod := &chatModule{
		chat:   store.NewChatStore(db),
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	router := chi.NewRouter()
	router.Get("/legacy/sessions", mod.ListSessionsHandler())
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)

	resp, err := http.Get(server.URL + "/legacy/sessions")
	if err != nil {
		t.Fatalf("GET /chat/sessions: %v", err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if got := strings.TrimSpace(string(body)); got != "[]" {
		t.Errorf("empty session list answered %q, want []", got)
	}
}
