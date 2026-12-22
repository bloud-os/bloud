// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/bloud-os/bloud/pkg/appclient"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// The operator's Immich API key: the key the account that owns the photos
// created in Immich. Bloud cannot mint it: POST /api/api-keys mints a key for
// the session user only, and the session Bloud holds belongs to the internal
// admin, which owns no assets. Only the owner's own session can create a key
// that sees the library, so the operator pastes one in here and the `appApi`
// binder hands it to the Immich MCP wrapper in place of the minted key.

// immichKeyTimeout bounds one validation call. A save that waits on a dead
// Immich is indistinguishable from a save that hung, so the wait is capped
// and the failure is stored rather than refused: an unreachable server is
// inconclusive, not a bad key.
const immichKeyTimeout = 15 * time.Second

// immichAPIKeyResponse is the API representation of the Immich key setting.
// The key itself never appears in a response: only whether one is stored.
type immichAPIKeyResponse struct {
	Configured bool `json:"configured"`
}

// setImmichAPIKeyRequest is the request body for PUT
// /api/settings/immich-api-key.
type setImmichAPIKeyRequest struct {
	APIKey string `json:"apiKey"`
}

// GetImmichAPIKeyHandler reports whether an operator key is stored. The key
// never leaves the store: the response is a single boolean.
func (m *settingsModule) GetImmichAPIKeyHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		configured := false
		if m.settingsStore != nil {
			key, err := m.settingsStore.Get(store.SettingImmichAPIKey)
			if err != nil {
				m.logger.Error("failed to read the Immich API key setting", "error", err)
				respondError(w, http.StatusInternalServerError, "could not read the Immich API key setting")
				return
			}
			configured = key != ""
		}
		respondJSON(w, http.StatusOK, immichAPIKeyResponse{Configured: configured})
	}
}

// SetImmichAPIKeyHandler validates the key, stores it, and asks for a
// convergence pass.
//
// The write is the whole change, the same shape as the address setting: the
// `appApi` binder reads this row when a pass runs, so there is no second copy
// to update. What a pass does with the new key is a diff it takes itself: the
// wrapper's env file changes bytes, and the container is recreated.
//
// The value is checked here because the API owes the operator a 400 naming
// what is wrong with the key they just pasted. An empty value is refused: PUT
// is the save path, and an empty save would be a silent clear. The revocation
// path is DELETE.
func (m *settingsModule) SetImmichAPIKeyHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req setImmichAPIKeyRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			respondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		key := strings.TrimSpace(req.APIKey)
		if key == "" {
			respondError(w, http.StatusBadRequest, "the Immich API key cannot be empty; use Clear to remove the stored key")
			return
		}
		// The wrapper renders the key into an env file, where a line break
		// would end the variable and start a new one. Control characters have
		// no place in a credential.
		if immichKeyHasControlChars(key) {
			respondError(w, http.StatusBadRequest, "the Immich API key cannot contain control characters")
			return
		}
		// Checked before the write: a stored key nothing will apply is worse
		// than a refused save.
		if m.settingsStore == nil || m.orch == nil {
			respondError(w, http.StatusServiceUnavailable, "settings cannot be applied right now")
			return
		}
		if err := m.checkImmichKey(r.Context(), key); err != nil {
			respondError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := m.settingsStore.Set(store.SettingImmichAPIKey, key); err != nil {
			m.logger.Error("failed to store the Immich API key", "error", err)
			respondError(w, http.StatusInternalServerError, "could not store the Immich API key")
			return
		}
		requestConvergence(m.orch)
		respondJSON(w, http.StatusOK, immichAPIKeyResponse{Configured: true})
	}
}

// ClearImmichAPIKeyHandler clears the stored key and asks for a convergence
// pass. This is the revocation path, because PUT refuses an empty key. The
// next pass hands the consumers the minted companion key again.
func (m *settingsModule) ClearImmichAPIKeyHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if m.settingsStore == nil || m.orch == nil {
			respondError(w, http.StatusServiceUnavailable, "settings cannot be applied right now")
			return
		}
		if err := m.settingsStore.Set(store.SettingImmichAPIKey, ""); err != nil {
			m.logger.Error("failed to clear the Immich API key", "error", err)
			respondError(w, http.StatusInternalServerError, "could not clear the Immich API key")
			return
		}
		requestConvergence(m.orch)
		respondJSON(w, http.StatusOK, immichAPIKeyResponse{Configured: false})
	}
}

// checkImmichKey validates a key before it is stored. An injected validator
// replaces the whole check, so a test does not need a live HTTP server. The
// default refuses only a key Immich actively rejects.
func (m *settingsModule) checkImmichKey(ctx context.Context, key string) error {
	if m.validateImmichKey != nil {
		return m.validateImmichKey(ctx, key)
	}
	return m.defaultValidateImmichKey(ctx, key)
}

// defaultValidateImmichKey checks the key against the installed Immich:
// GET /api/api-keys/me with the key answers 200 while the key is accepted and
// 401 once it was deleted or is wrong.
//
// Only that 401 refuses the save. A transport error, a 5xx, or no installed
// Immich is inconclusive, and the key is stored anyway: refusing a save over
// a brief outage would strand the operator's paste, and the next pass's mint
// verification replaces a key that stopped working.
func (m *settingsModule) defaultValidateImmichKey(ctx context.Context, key string) error {
	if m.appStore == nil {
		return nil
	}
	app, err := m.appStore.GetByCatalogID("immich")
	if err != nil || app == nil || app.Port <= 0 {
		return nil
	}
	cl := appclient.New(appclient.Spec{
		Name:    "immich-settings",
		BaseURL: fmt.Sprintf("http://localhost:%d", app.Port),
		Timeout: immichKeyTimeout,
	})
	_, callErr := cl.GET("/api/api-keys/me").
		Header("x-api-key", key).
		NoRetry().
		Do(ctx)
	if callErr == nil {
		return nil
	}
	if appclient.StatusOf(callErr) == http.StatusUnauthorized {
		return errors.New("the API key was rejected by Immich")
	}
	return nil
}

// immichKeyHasControlChars reports whether a value carries a control
// character: anything below the printable range, plus DEL.
func immichKeyHasControlChars(v string) bool {
	return strings.ContainsFunc(v, func(r rune) bool {
		return r < 0x20 || r == 0x7f
	})
}
