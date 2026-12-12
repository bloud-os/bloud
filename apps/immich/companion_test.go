// SPDX-License-Identifier: AGPL-3.0-only

package immich

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/bloud-os/bloud/pkg/appclient"
	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/stretchr/testify/require"
)

// companionSecrets is the in-memory secrets provider the mint flow needs.
type companionSecrets struct {
	mu     sync.Mutex
	values map[string]string
}

func newCompanionSecrets() *companionSecrets {
	return &companionSecrets{values: map[string]string{}}
}

func (s *companionSecrets) GenerateAppAdminPassword(string) (string, error) {
	return "bootstrap-password", nil
}
func (s *companionSecrets) GetAppSecret(_, key string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.values[key]
}
func (s *companionSecrets) SetAppSecret(_, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.values[key] = value
	return nil
}
func (s *companionSecrets) SetAppContractValue(_, _, _, _ string) error { return nil }
func (s *companionSecrets) GetAppContractValue(_, _, _ string) string   { return "" }
func (s *companionSecrets) DeleteAppSecrets(string) error               { return nil }

// newCompanionConfigurator wires a configurator whose API client points at
// the fake Immich server and whose logger stays out of the test output.
func newCompanionConfigurator(t *testing.T, handler http.HandlerFunc, secrets *companionSecrets) *Configurator {
	t.Helper()
	c := NewConfigurator(0, configurator.Deps{Secrets: secrets, HTTP: appclient.Factory{}})
	c.api = newTestAPI(t, handler)
	c.logger = quietLogger()
	return c
}

// mintHandler answers the two endpoints the mint flow drives: the key
// validity check and the mint itself. It records the mint payloads so the
// test can assert them after the call, from the test's own goroutine.
type mintHandler struct {
	mu       sync.Mutex
	mints    int
	keyValid bool
	secret   string
	lastBody map[string]any
}

func (h *mintHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/api/api-keys/me":
		if h.keyValid && r.Header.Get("x-api-key") != "" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"id":"key-1","name":"` + companionKeyName + `"}`))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	case "/api/api-keys":
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		h.mu.Lock()
		h.mints++
		h.lastBody = body
		h.mu.Unlock()
		h.keyValid = true
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]string{"id": "key-1", "secret": h.secret})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// TestEnsureCompanionKeyMintsOnce is the whole point of the feature: the
// first pass mints over the REST API and stores the result, and a later pass
// reads the stored key instead of minting a second one. A mint per
// reconciliation pass would leave a new row on the admin's key list every
// minute.
func TestEnsureCompanionKeyMintsOnce(t *testing.T) {
	fake := &mintHandler{secret: "immich-key-1"}
	secrets := newCompanionSecrets()
	c := newCompanionConfigurator(t, fake.ServeHTTP, secrets)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	key, err := c.ensureCompanionKey(ctx, "session-token")
	require.NoError(t, err)
	require.Equal(t, "immich-key-1", key)
	require.Equal(t, "immich-key-1", secrets.GetAppSecret(appName, companionKeySecret))

	fake.mu.Lock()
	require.Equal(t, companionKeyName, fake.lastBody["name"])
	require.Equal(t, []any{"all"}, fake.lastBody["permissions"])
	fake.mu.Unlock()

	again, err := c.ensureCompanionKey(ctx, "session-token")
	require.NoError(t, err)
	require.Equal(t, key, again)

	fake.mu.Lock()
	defer fake.mu.Unlock()
	require.Equal(t, 1, fake.mints, "a second pass must read the stored key, not mint again")
}

// TestEnsureCompanionKeyRemintsWhenRevoked covers the operator who deleted
// the key in Immich: the stored secret stops authenticating, and the next pass
// replaces it instead of leaving a consumer pointing at a dead credential.
func TestEnsureCompanionKeyRemintsWhenRevoked(t *testing.T) {
	fake := &mintHandler{secret: "immich-key-2"}
	secrets := newCompanionSecrets()
	require.NoError(t, secrets.SetAppSecret(appName, companionKeySecret, "dead-key"))
	c := newCompanionConfigurator(t, fake.ServeHTTP, secrets)

	key, err := c.ensureCompanionKey(context.Background(), "session-token")
	require.NoError(t, err)
	require.Equal(t, "immich-key-2", key)
	require.Equal(t, "immich-key-2", secrets.GetAppSecret(appName, companionKeySecret))
}

// TestEnsureCompanionKeyKeepsStoredWhenUnreachable pins the "inconclusive is
// not invalid" rule: a server that cannot answer the validity check must not
// trigger a replacement mint on every pass.
func TestEnsureCompanionKeyKeepsStoredWhenUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)

	secrets := newCompanionSecrets()
	require.NoError(t, secrets.SetAppSecret(appName, companionKeySecret, "stored-key"))
	c := NewConfigurator(0, configurator.Deps{Secrets: secrets, HTTP: appclient.Factory{}})
	c.api = newAPI(appclient.Factory{}, func() string { return srv.URL })
	c.logger = quietLogger()

	key, err := c.ensureCompanionKey(context.Background(), "session-token")
	require.NoError(t, err)
	require.Equal(t, "stored-key", key)
}

// TestEnsureCompanionKeyNoSessionNoKey is the shape of a first pass where the
// admin account could not be verified: there is nothing to mint with, and the
// caller decides what the empty answer means (PostStart warns and retries).
func TestEnsureCompanionKeyNoSessionNoKey(t *testing.T) {
	fake := &mintHandler{secret: "immich-key-1"}
	secrets := newCompanionSecrets()
	c := newCompanionConfigurator(t, fake.ServeHTTP, secrets)

	_, err := c.ensureCompanionKey(context.Background(), "")
	require.Error(t, err)

	fake.mu.Lock()
	defer fake.mu.Unlock()
	require.Equal(t, 0, fake.mints)
}

// TestCreateApiKey_SendsTheDeclaredPayload pins the request shape: the mint
// must carry the session credential and the permission set the catalog
// documents, because Immich refuses a key that grants permissions the session
// does not hold.
func TestCreateApiKey_SendsTheDeclaredPayload(t *testing.T) {
	var gotBody map[string]any
	api := newTestAPI(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/api/api-keys", r.URL.Path)
		require.Equal(t, "Bearer session-token", r.Header.Get("Authorization"))
		require.NoError(t, json.NewDecoder(r.Body).Decode(&gotBody))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"key-9","secret":"the-secret"}`))
	})

	id, secret, err := api.createApiKey(context.Background(), "session-token", companionKeyName, companionKeyPermissions)
	require.NoError(t, err)
	require.Equal(t, "key-9", id)
	require.Equal(t, "the-secret", secret)
	require.Equal(t, companionKeyName, gotBody["name"])
	require.Equal(t, []any{"all"}, gotBody["permissions"])
}

// TestCreateApiKey_MissingSecretIsAnError keeps a malformed payload from
// becoming an empty stored secret that every consumer reads as "no credential".
func TestCreateApiKey_MissingSecretIsAnError(t *testing.T) {
	api := newTestAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"key-9"}`))
	})

	_, _, err := api.createApiKey(context.Background(), "session-token", companionKeyName, companionKeyPermissions)
	require.Error(t, err)
}

// TestApiKeyValid_Statuses pins the three answers the validity check can
// give: accepted, refused, and inconclusive. The last two must not be
// confused with each other by the caller.
func TestApiKeyValid_Statuses(t *testing.T) {
	t.Run("accepted", func(t *testing.T) {
		api := newTestAPI(t, func(w http.ResponseWriter, r *http.Request) {
			require.Equal(t, "the-key", r.Header.Get("x-api-key"))
			w.WriteHeader(http.StatusOK)
		})
		valid, err := api.apiKeyValid(context.Background(), "the-key")
		require.NoError(t, err)
		require.True(t, valid)
	})

	t.Run("refused", func(t *testing.T) {
		api := newTestAPI(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
		})
		valid, err := api.apiKeyValid(context.Background(), "the-key")
		require.NoError(t, err)
		require.False(t, valid)
	})

	t.Run("inconclusive", func(t *testing.T) {
		api := newTestAPI(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		})
		valid, err := api.apiKeyValid(context.Background(), "the-key")
		require.Error(t, err)
		require.False(t, valid)
	})
}
