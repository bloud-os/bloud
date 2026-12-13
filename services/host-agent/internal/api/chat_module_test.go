// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"testing"

	"github.com/bloud-os/bloud/services/host-agent/internal/endpoints"
	"github.com/bloud-os/bloud/services/host-agent/internal/podman"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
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
	containers := []podman.Container{
		{Names: []string{"/apps-jellyfin"}},
		{Names: []string{"/apps-authentik-server", "/apps-authentik-worker"}},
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

func TestErrorLines(t *testing.T) {
	got := errorLines("INFO ok\nERROR boom\na warning\nfatal crash\n")
	if len(got) != 2 {
		t.Fatalf("expected 2 error lines, got %d: %v", len(got), got)
	}
}
