// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/bloud-os/bloud/services/host-agent/internal/hostset"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// publicURLResponse is the API representation of the address setting.
//
// URL is the configured origin: scheme, host, and the port the proxy is
// dialed on, all in one string.
type publicURLResponse struct {
	URL string `json:"url"`
}

func (m *settingsModule) currentPublicURL() publicURLResponse {
	return publicURLResponse{URL: m.liveHostSet().PrimaryBaseURL()}
}

// CurrentAddress returns the live public URL, the same read the address
// handler serves. The MCP control-plane tool calls it, so both surfaces
// report one address.
func (m *settingsModule) CurrentAddress() string {
	return m.currentPublicURL().URL
}

// liveHostSet returns the live address state, or the default address when the
// orchestrator never installed one.
func (m *settingsModule) liveHostSet() hostset.HostSet {
	if m.hostState != nil {
		return m.hostState.Get()
	}
	hs, err := hostset.ParsePublicURL(hostset.DefaultPublicURL)
	if err != nil {
		return hostset.HostSet{}
	}
	return hostset.New(hs)
}

// GetPublicURLHandler returns the address this Bloud is reachable at.
func (m *settingsModule) GetPublicURLHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		respondJSON(w, http.StatusOK, m.currentPublicURL())
	}
}

// setPublicURLRequest is the request body for PUT /api/settings/public-url.
type setPublicURLRequest struct {
	URL string `json:"url"`
}

// SetPublicURLHandler validates the address, stores it, and asks for a
// convergence pass.
//
// The write is the whole change. The orchestrator reads this row when a pass
// runs, so there is no second copy to update and no step that can fail after the
// row landed. What a pass does with a new address is a diff it takes itself: the
// nodes whose rendered spec, config file, or route now differ get re-driven, and
// the identity provider is re-provisioned when the address it holds is not this
// one.
//
// The value is parsed here because the API owes the operator a 400 naming what is
// wrong with the string they just typed. The origin is re-rendered from the
// parsed value, so the store keeps the canonical form: a save of
// "bloud.example.com" is stored as "http://bloud.example.com".
func (m *settingsModule) SetPublicURLHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req setPublicURLRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			respondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		origin, err := m.SetPublicURL(req.URL)
		if err != nil {
			switch {
			case errors.Is(err, errSettingsUnavailable):
				respondError(w, http.StatusServiceUnavailable, err.Error())
			case errors.Is(err, errSettingStoreFailed):
				respondError(w, http.StatusInternalServerError, "could not store the address")
			default:
				respondError(w, http.StatusBadRequest, err.Error())
			}
			return
		}

		// The canonical origin comes back so the caller can compare what it typed
		// against what is stored without re-implementing the parser. It reports
		// "saved": the apps reach the new address when the pass finishes.
		respondJSON(w, http.StatusOK, map[string]string{"url": origin})
	}
}

// SetPublicURL validates the address, stores it, and asks for a convergence
// pass. It returns the canonical stored origin. The MCP set-setting tool
// calls it, so the dashboard and MCP write the row the same way.
func (m *settingsModule) SetPublicURL(raw string) (string, error) {
	public, err := hostset.ParsePublicURL(raw)
	if err != nil {
		return "", err
	}
	// Checked before the write: a stored address nothing will apply is worse
	// than a refused save, because the UI then reports a setting that is not
	// in force.
	if m.orch == nil || m.settingsStore == nil {
		return "", errSettingsUnavailable
	}
	if err := m.settingsStore.Set(store.SettingPublicURL, public.Origin()); err != nil {
		m.logger.Error("failed to store the public url", "error", err)
		return "", fmt.Errorf("%w: %w", errSettingStoreFailed, err)
	}
	requestConvergence(m.orch)
	return public.Origin(), nil
}

// ---- Setup Wizard ----

// requestScheme reports the scheme the client reached this request over.
//
// TLS on the socket is definitive. Behind a TLS-terminating proxy the socket
// is plain http and X-Forwarded-Proto is the only signal that exists at
// all, so it is read here. That is safe in this one place because the value
// only ever lands on the host this same request is adopting, on a first-run
// request made by whoever is creating the admin account; it is never read
// from anonymous traffic, and the login path has no orchestrator to submit
// the change with even if it tried.
func requestScheme(r *http.Request) hostset.Scheme {
	if r.TLS != nil {
		return hostset.SchemeHTTPS
	}
	if fwd := r.Header.Get("X-Forwarded-Proto"); fwd != "" {
		// The first entry is the client-facing scheme; later ones are hops
		// appended downstream.
		if s := hostset.NormalizeScheme(strings.Split(fwd, ",")[0]); s != "" {
			return s
		}
	}
	return hostset.SchemeHTTP
}
