// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"net/http"
	"strings"
	"sync"

	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/go-chi/chi/v5"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/endpoints"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// chatModule proxies the chat page over the installed Hermes agent. It keeps no
// agent loop and no chat store.
type chatModule struct {
	ai            *endpoints.Reader
	apps          store.AppStoreInterface
	catalog       catalog.CacheInterface
	secrets       configurator.AppSecretsProvider
	settingsStore store.SettingsStoreInterface
	// proxy holds the Hermes chat proxy state. It is built on first use so
	// tests that construct chatModule directly keep working.
	proxyOnce  sync.Once
	proxyState *chatProxy
}

// NewChatModule wires a chatModule over the endpoint pool, the stores the proxy
// reads, and the published secret store.
func NewChatModule(
	ai *endpoints.Reader,
	apps store.AppStoreInterface,
	cat catalog.CacheInterface,
	secrets configurator.AppSecretsProvider,
	settings ...store.SettingsStoreInterface,
) *chatModule {
	return &chatModule{ai: ai, apps: apps, catalog: cat, secrets: secrets,
		settingsStore: firstSettings(settings)}
}

// NewChatRouter registers the proxy routes for chat turns, runs, approvals,
// and sessions.
func NewChatRouter(mod *chatModule, r chi.Router) {
	r.Get("/chat/state", mod.ChatStateHandler())
	r.Post("/chat/turns", mod.ChatTurnHandler())
	r.Get("/chat/runs/{run_id}", mod.ChatRunStatusHandler())
	r.Get("/chat/runs/{run_id}/events", mod.ChatRunEventsHandler())
	r.Post("/chat/runs/{run_id}/approval", mod.ChatRunApprovalHandler())
	r.Post("/chat/runs/{run_id}/stop", mod.ChatRunStopHandler())
	r.Get("/chat/sessions", mod.ProxyListSessionsHandler())
	r.Post("/chat/sessions", mod.ProxyCreateSessionHandler())
	r.Get("/chat/sessions/{id}", mod.ProxyGetSessionHandler())
	r.Patch("/chat/sessions/{id}", mod.ProxyRenameSessionHandler())
	r.Delete("/chat/sessions/{id}", mod.ProxyDeleteSessionHandler())
}

// setSSEHeaders writes the server-sent-events response headers. It reports
// false when the ResponseWriter cannot flush, so the caller answers before any
// event is written.
func setSSEHeaders(w http.ResponseWriter) bool {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	_, ok := w.(http.Flusher)
	return ok
}

// titleFromMessage derives a short session title from the first message.
func titleFromMessage(msg string) string {
	msg = strings.Join(strings.Fields(msg), " ")
	runes := []rune(msg)
	if len(runes) > 48 {
		return string(runes[:48]) + "…"
	}
	return msg
}
