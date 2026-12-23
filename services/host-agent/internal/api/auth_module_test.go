// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/bloud-os/bloud/pkg/authentik"
	"github.com/bloud-os/bloud/services/host-agent/internal/hostset"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newAuthModule(t *testing.T, cfg *AuthConfig) (*authModule, *FakeAuthentikClient, *fakeSessionStore) {
	t.Helper()
	client := NewFakeAuthentikClient()
	sessStore := newFakeSessionStore()
	prefsStore := NewFakePreferencesStore()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	mod := NewAuthModule(client, newAuthRef(cfg), prefsStore, sessStore, logger, 0,
		hostset.Static(hostset.New(hostset.PublicURL{Scheme: hostset.SchemeHTTP, Host: "localhost", Port: 8080}).WithServedPort(8080)))
	return mod, client, sessStore
}

// authHTTPTestRouter builds a test-only router with the same auth routes the
// production router registers, so the handler tests do not depend on an
// exported production helper.
func authHTTPTestRouter(mod *authModule) chi.Router {
	r := chi.NewRouter()
	r.Get("/auth/me", mod.GetCurrentUserHandler())
	r.Get("/auth/login", mod.LoginHandler())
	r.Get("/auth/callback", mod.CallbackHandler())
	r.Post("/auth/logout", mod.LogoutHandler())
	return r
}

// ---- Unit tests (no HTTP) ----

func TestAuthModule_Login_NoConfig(t *testing.T) {
	mod, _, _ := newAuthModule(t, nil)
	handler := mod.LoginHandler()
	assert.NotNil(t, handler)
}

func TestAuthModule_Callback_NoConfig(t *testing.T) {
	mod, _, _ := newAuthModule(t, nil)
	handler := mod.CallbackHandler()
	assert.NotNil(t, handler)
}

func TestAuthModule_Logout_WithAuthentikConfig(t *testing.T) {
	cfg := &AuthConfig{
		OIDCConfig: &authentik.OIDCConfig{
			ProviderID: 1,
		},
	}
	mod, _, _ := newAuthModule(t, cfg)
	handler := mod.LogoutHandler()
	assert.NotNil(t, handler)
}

func TestAuthModule_GetCurrentUserHandler_WithConfig(t *testing.T) {
	cfg := &AuthConfig{}
	mod, _, _ := newAuthModule(t, cfg)
	handler := mod.GetCurrentUserHandler()
	assert.NotNil(t, handler)
}

func TestAuthModule_Logout_ClearsSession(t *testing.T) {
	cfg := &AuthConfig{}
	mod, _, sessStore := newAuthModule(t, cfg)

	_, _ = sessStore.Create("user1", "alice", store.RoleMember)

	handler := mod.LogoutHandler()

	req := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	req.AddCookie(&http.Cookie{Name: "bloud_session", Value: "fake-session-alice"})
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	assert.Equal(t, http.StatusFound, w.Code)

	s, _ := sessStore.Get("fake-session-alice")
	assert.Nil(t, s, "session should have been deleted")
}

func TestAuthModule_Logout_ReducesToAuthentik(t *testing.T) {
	cfg := &AuthConfig{
		OIDCConfig: &authentik.OIDCConfig{
			ProviderID: 1,
		},
	}
	mod, _, _ := newAuthModule(t, cfg)

	handler := mod.LogoutHandler()

	req := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	assert.Equal(t, http.StatusFound, w.Code)
	assert.Contains(t, w.Header().Get("Location"), "/if/flow/default-invalidation-flow/")
}

// ---- HTTP handler tests ----

func TestAuthHTTP_GetCurrentUser_NoSession(t *testing.T) {
	cfg := &AuthConfig{}
	mod, _, _ := newAuthModule(t, cfg)
	r := authHTTPTestRouter(mod)

	req := httptest.NewRequest(http.MethodGet, "/auth/me", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestAuthHTTP_GetCurrentUser_NoSessionStore(t *testing.T) {
	cfg := &AuthConfig{}
	client := NewFakeAuthentikClient()
	prefsStore := NewFakePreferencesStore()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	authMod := &authModule{
		authentikClient: client,
		authConfig:      newAuthRef(cfg),
		prefsStore:      prefsStore,
		sessionStore:    nil,
		logger:          logger,
	}
	r := authHTTPTestRouter(authMod)

	req := httptest.NewRequest(http.MethodGet, "/auth/me", nil)
	req.AddCookie(&http.Cookie{Name: "bloud_session", Value: "some-session"})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestAuthHTTP_GetCurrentUser_ValidSession(t *testing.T) {
	cfg := &AuthConfig{}
	mod, _, sessStore := newAuthModule(t, cfg)

	_, _ = sessStore.Create("user1", "bob", store.RoleAdmin)

	r := authHTTPTestRouter(mod)

	req := httptest.NewRequest(http.MethodGet, "/auth/me", nil)
	req.AddCookie(&http.Cookie{Name: "bloud_session", Value: "fake-session-bob"})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var resp map[string]any
	err := json.NewDecoder(w.Body).Decode(&resp)
	require.NoError(t, err)
	assert.Equal(t, "bob", resp["username"])
	assert.Equal(t, "admin", resp["role"])
}

func TestAuthHTTP_GetCurrentUser_InvalidSession(t *testing.T) {
	cfg := &AuthConfig{}
	mod, _, _ := newAuthModule(t, cfg)
	r := authHTTPTestRouter(mod)

	req := httptest.NewRequest(http.MethodGet, "/auth/me", nil)
	req.AddCookie(&http.Cookie{Name: "bloud_session", Value: "nonexistent-session"})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Empty(t, w.Result().Cookies(), "missing session must not clear the cookie")
}

func TestAuthHTTP_GetCurrentUser_ExpiredSessionClearsCookie(t *testing.T) {
	cfg := &AuthConfig{}
	mod, _, sessStore := newAuthModule(t, cfg)
	created, err := sessStore.Create("user1", "alice", store.RoleMember)
	require.NoError(t, err)
	created.ExpiresAt = time.Now().Add(-time.Hour)
	r := authHTTPTestRouter(mod)

	req := httptest.NewRequest(http.MethodGet, "/auth/me", nil)
	req.AddCookie(&http.Cookie{Name: "bloud_session", Value: created.ID})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	cookies := w.Result().Cookies()
	require.Len(t, cookies, 1)
	assert.Equal(t, sessionCookieName, cookies[0].Name)
	assert.True(t, cookies[0].MaxAge < 0)
}

func TestAuthMiddleware_MissingSessionClearsCookie(t *testing.T) {
	sessStore := newFakeSessionStore()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	mw := authMiddlewareFn(sessStore, logger, nil, "", nil)
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/test", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "missing"})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	cookies := w.Result().Cookies()
	require.Len(t, cookies, 1)
	assert.Equal(t, sessionCookieName, cookies[0].Name)
	assert.True(t, cookies[0].MaxAge < 0)
}

func TestAuthHTTP_Login_NoConfig(t *testing.T) {
	mod, _, _ := newAuthModule(t, nil)
	r := authHTTPTestRouter(mod)

	req := httptest.NewRequest(http.MethodGet, "/auth/login", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
}

func TestAuthHTTP_Login_DirectAgentPort(t *testing.T) {
	client := NewFakeAuthentikClient()
	mod := NewAuthModule(client, newAuthRef(&AuthConfig{OIDCConfig: &authentik.OIDCConfig{AuthURL: "/application/o/authorize/"}}), NewFakePreferencesStore(), newFakeSessionStore(), slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})), 3000, hostset.Static(hostset.New(hostset.PublicURL{Scheme: hostset.SchemeHTTP, Host: "localhost", Port: 8080}).WithServedPort(8080)))
	r := authHTTPTestRouter(mod)

	req := httptest.NewRequest(http.MethodGet, "/auth/login", nil)
	req.Host = "localhost:3000"
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestAuthHTTP_Logout_ClearsCookie(t *testing.T) {
	cfg := &AuthConfig{}
	mod, _, _ := newAuthModule(t, cfg)
	r := authHTTPTestRouter(mod)

	req := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	req.AddCookie(&http.Cookie{Name: "bloud_session", Value: "some-session-id"})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusFound, w.Code)

	cookies := w.Result().Cookies()
	var sessionCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == "bloud_session" {
			sessionCookie = c
			break
		}
	}
	require.NotNil(t, sessionCookie, "session cookie should be set")
	assert.Equal(t, "", sessionCookie.Value, "session cookie value should be empty")
	assert.True(t, sessionCookie.MaxAge < 0, "session cookie should have negative MaxAge")
}

func TestAuthHTTP_Logout_DefaultRedirect(t *testing.T) {
	cfg := &AuthConfig{}
	mod, _, _ := newAuthModule(t, cfg)
	r := authHTTPTestRouter(mod)

	req := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusFound, w.Code)
	assert.Equal(t, "/", w.Header().Get("Location"))
}

func TestAuthHTTP_Callback_MissingState(t *testing.T) {
	cfg := &AuthConfig{
		OIDCConfig: &authentik.OIDCConfig{
			ProviderID: 1,
			ClientID:   "test-client",
		},
	}
	mod, _, _ := newAuthModule(t, cfg)
	r := authHTTPTestRouter(mod)

	req := httptest.NewRequest(http.MethodGet, "/auth/callback?code=abc123&state=xyz", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestAuthHTTP_Callback_StateMismatch(t *testing.T) {
	cfg := &AuthConfig{
		OIDCConfig: &authentik.OIDCConfig{
			ProviderID: 1,
			ClientID:   "test-client",
		},
	}
	mod, _, _ := newAuthModule(t, cfg)
	r := authHTTPTestRouter(mod)

	req := httptest.NewRequest(http.MethodGet, "/auth/callback?code=abc123&state=wrong-state", nil)
	req.AddCookie(&http.Cookie{Name: "bloud_oauth_state", Value: "expected-state"})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestAuthHTTP_Callback_NoCode(t *testing.T) {
	cfg := &AuthConfig{
		OIDCConfig: &authentik.OIDCConfig{
			ProviderID: 1,
			ClientID:   "test-client",
		},
	}
	mod, _, _ := newAuthModule(t, cfg)
	r := authHTTPTestRouter(mod)

	req := httptest.NewRequest(http.MethodGet, "/auth/callback?state=correct-state", nil)
	req.AddCookie(&http.Cookie{Name: "bloud_oauth_state", Value: "correct-state"})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestAuthHTTP_Callback_WithOAuthError(t *testing.T) {
	cfg := &AuthConfig{
		OIDCConfig: &authentik.OIDCConfig{
			ProviderID: 1,
			ClientID:   "test-client",
		},
	}
	mod, _, _ := newAuthModule(t, cfg)
	r := authHTTPTestRouter(mod)

	// The state names a login this instance started, so the callback reaches
	// the provider-error branch instead of refusing the state.
	mod.pending.put("s", pendingAuth{expires: time.Now().Add(time.Minute)})

	req := httptest.NewRequest(http.MethodGet, "/auth/callback?error=access_denied&error_description=User+denied+access&state=s", nil)
	req.AddCookie(&http.Cookie{Name: "bloud_oauth_state", Value: "s"})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Contains(t, w.Body.String(), "Authentication failed")
}

// testIDToken builds an unsigned ID token for tests: the claims the dashboard
// validates, with a dummy signature. Only the payload is read.
func testIDToken(issuer, clientID, nonce string, now time.Time) string {
	return testIDTokenWithAzp(issuer, clientID, clientID, nonce, now)
}

// buildIDToken assembles the JWT from the claim map. The claim shapes here
// cannot fail to marshal; a failure is a bug in the helper, not a test result.
func buildIDToken(claims map[string]any) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	payload, err := json.Marshal(claims)
	if err != nil {
		panic(err)
	}
	return header + "." + base64.RawURLEncoding.EncodeToString(payload) + ".signature"
}

// loginForCallback drives a real login and returns the state cookie and the
// nonce the authorization request carried, the two inputs a valid callback
// needs.
func loginForCallback(t *testing.T, mod *authModule) (*http.Cookie, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/auth/login", nil)
	req.Host = "localhost:8080"
	w := httptest.NewRecorder()
	mod.LoginHandler()(w, req)
	require.Equal(t, http.StatusFound, w.Code, "login must redirect to the provider")

	var state *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == stateCookieName {
			state = c
		}
	}
	require.NotNil(t, state, "login must set the state cookie")

	loc, err := url.Parse(w.Header().Get("Location"))
	require.NoError(t, err)
	require.Equal(t, state.Value, loc.Query().Get("state"), "the cookie and the URL must carry one state")
	return state, loc.Query().Get("nonce")
}

func TestAuthHTTP_Callback_FullFlow(t *testing.T) {
	issuer := "http://localhost:9000/application/o/test-client"
	cfg := &AuthConfig{
		OIDCConfig: &authentik.OIDCConfig{
			ProviderID:   1,
			ClientID:     "test-client",
			ClientSecret: "test-secret",
			AuthURL:      "/application/o/authorize/",
			IssuerURL:    issuer,
		},
	}
	mod, client, sessStore := newAuthModule(t, cfg)
	r := authHTTPTestRouter(mod)

	state, nonce := loginForCallback(t, mod)
	client.exchangeCodeResp = &authentik.TokenResponse{
		AccessToken: "fake-access-token",
		IDToken:     testIDToken(issuer, "test-client", nonce, time.Now()),
	}

	req := httptest.NewRequest(http.MethodGet, "/auth/callback?code=auth-code-xyz&state="+state.Value, nil)
	req.AddCookie(state)
	req.Host = "localhost:8080"
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusFound, w.Code)

	assert.True(t, client.exchangeCodeCalled, "ExchangeCode should have been called")
	assert.True(t, client.getUserInfoCalled, "GetUserInfo should have been called")

	sess, err := sessStore.Get("fake-session-testuser")
	require.NoError(t, err)
	require.NotNil(t, sess, "session should have been created")
	assert.Equal(t, "testuser", sess.Username)
	assert.Equal(t, store.RoleAdmin, sess.Role)

	cookies := w.Result().Cookies()
	var stateCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == "bloud_oauth_state" {
			stateCookie = c
			break
		}
	}
	require.NotNil(t, stateCookie)
	assert.Equal(t, "", stateCookie.Value)
	assert.True(t, stateCookie.MaxAge < 0)

	var sessionCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == "bloud_session" {
			sessionCookie = c
			break
		}
	}
	require.NotNil(t, sessionCookie)
	assert.NotEmpty(t, sessionCookie.Value)
}

// ---- Issue #54: hardened dashboard OIDC flow ----

func TestAuthHTTP_Login_SendsPKCEAndNonce(t *testing.T) {
	cfg := &AuthConfig{
		OIDCConfig: &authentik.OIDCConfig{
			ProviderID: 1,
			ClientID:   "test-client",
			AuthURL:    "/application/o/authorize/",
		},
	}
	mod, _, _ := newAuthModule(t, cfg)

	req := httptest.NewRequest(http.MethodGet, "/auth/login", nil)
	req.Host = "localhost:8080"
	w := httptest.NewRecorder()
	mod.LoginHandler()(w, req)

	require.Equal(t, http.StatusFound, w.Code)
	loc, err := url.Parse(w.Header().Get("Location"))
	require.NoError(t, err)
	q := loc.Query()

	assert.NotEmpty(t, q.Get("state"), "the authorize URL must carry a state")
	assert.NotEmpty(t, q.Get("nonce"), "the authorize URL must carry a nonce")
	assert.Equal(t, "S256", q.Get("code_challenge_method"), "the challenge method must be S256")
	challenge := q.Get("code_challenge")
	require.NotEmpty(t, challenge, "the authorize URL must carry a code_challenge")

	// The state cookie carries the same state, and the pending store holds
	// the verifier and the nonce for this one callback. The challenge must be
	// the S256 of the held verifier, not of anything else.
	var state *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == stateCookieName {
			state = c
		}
	}
	require.NotNil(t, state)
	assert.Equal(t, q.Get("state"), state.Value)

	pending, ok := mod.pending.take(state.Value)
	require.True(t, ok, "the login must store the verifier and nonce under the state")
	assert.Equal(t, q.Get("nonce"), pending.nonce, "the nonce in the URL must be the held nonce")
	assert.Equal(t, challenge, pkceChallengeS256(pending.verifier), "the challenge must be S256 of the held verifier")
	assert.Len(t, pending.verifier, 43, "the verifier must be a 32-byte base64url value")
}

func TestAuthHTTP_Callback_RejectsBadIDToken(t *testing.T) {
	const issuer = "http://localhost:9000/application/o/test-client"
	const clientID = "test-client"

	tests := []struct {
		name  string
		token func(nonce string, now time.Time) string
	}{
		{"missing ID token", func(nonce string, now time.Time) string { return "" }},
		{"not a JWT", func(nonce string, now time.Time) string { return "not-a-jwt" }},
		{
			name: "wrong issuer",
			token: func(nonce string, now time.Time) string {
				return testIDToken("http://evil.example/application/o/test-client", clientID, nonce, now)
			},
		},
		{
			name: "wrong audience",
			token: func(nonce string, now time.Time) string {
				return testIDToken(issuer, "other-client", nonce, now)
			},
		},
		{
			name: "expired",
			token: func(nonce string, now time.Time) string {
				return testIDTokenAt(issuer, clientID, nonce, now.Add(-2*time.Hour), now.Add(-time.Hour))
			},
		},
		{
			name: "issued far in the future",
			token: func(nonce string, now time.Time) string {
				return testIDTokenAt(issuer, clientID, nonce, now.Add(2*time.Hour), now.Add(3*time.Hour))
			},
		},
		{
			name: "wrong nonce",
			token: func(nonce string, now time.Time) string {
				return testIDToken(issuer, clientID, "some-other-nonce", now)
			},
		},
		{
			name: "wrong authorized party",
			token: func(nonce string, now time.Time) string {
				return testIDTokenWithAzp(issuer, clientID, "other-client", nonce, now)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &AuthConfig{
				OIDCConfig: &authentik.OIDCConfig{
					ProviderID: 1,
					ClientID:   clientID,
					AuthURL:    "/application/o/authorize/",
					IssuerURL:  issuer,
				},
			}
			mod, client, sessStore := newAuthModule(t, cfg)

			state, nonce := loginForCallback(t, mod)
			client.exchangeCodeResp = &authentik.TokenResponse{
				AccessToken: "fake-access-token",
				IDToken:     tt.token(nonce, time.Now()),
			}

			req := httptest.NewRequest(http.MethodGet, "/auth/callback?code=auth-code-xyz&state="+state.Value, nil)
			req.AddCookie(state)
			req.Host = "localhost:8080"
			w := httptest.NewRecorder()
			mod.CallbackHandler()(w, req)

			assert.Equal(t, http.StatusUnauthorized, w.Code, "a bad ID token must not open a session")
			assert.False(t, client.getUserInfoCalled, "userinfo must not be read for a rejected token")
			sess, err := sessStore.Get("fake-session-testuser")
			require.NoError(t, err)
			assert.Nil(t, sess, "no session may exist for a rejected token")
		})
	}
}

func TestAuthHTTP_Callback_AcceptsValidIDToken(t *testing.T) {
	const issuer = "http://localhost:9000/application/o/test-client"
	cfg := &AuthConfig{
		OIDCConfig: &authentik.OIDCConfig{
			ProviderID: 1,
			ClientID:   "test-client",
			AuthURL:    "/application/o/authorize/",
			IssuerURL:  issuer,
		},
	}
	mod, client, sessStore := newAuthModule(t, cfg)

	state, nonce := loginForCallback(t, mod)
	client.exchangeCodeResp = &authentik.TokenResponse{
		AccessToken: "fake-access-token",
		IDToken:     testIDToken(issuer, "test-client", nonce, time.Now()),
	}

	req := httptest.NewRequest(http.MethodGet, "/auth/callback?code=auth-code-xyz&state="+state.Value, nil)
	req.AddCookie(state)
	req.Host = "localhost:8080"
	w := httptest.NewRecorder()
	mod.CallbackHandler()(w, req)

	require.Equal(t, http.StatusFound, w.Code, "a valid ID token must complete the login")
	assert.True(t, client.getUserInfoCalled, "the expected userinfo claims are still read")
	sess, err := sessStore.Get("fake-session-testuser")
	require.NoError(t, err)
	require.NotNil(t, sess)
	assert.Equal(t, "testuser", sess.Username)

	// A second login whose ID token omits azp also completes: OIDC Core
	// requires azp only for a list audience, and the live provider omits it.
	mod2, client2, _ := newAuthModule(t, cfg)
	state2, nonce2 := loginForCallback(t, mod2)
	client2.exchangeCodeResp = &authentik.TokenResponse{
		AccessToken: "fake-access-token",
		IDToken: buildIDToken(map[string]any{
			"iss": issuer, "aud": "test-client", "sub": "user-1",
			"exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(), "nonce": nonce2,
		}),
	}
	req2 := httptest.NewRequest(http.MethodGet, "/auth/callback?code=auth-code-xyz&state="+state2.Value, nil)
	req2.AddCookie(state2)
	req2.Host = "localhost:8080"
	w2 := httptest.NewRecorder()
	mod2.CallbackHandler()(w2, req2)
	require.Equal(t, http.StatusFound, w2.Code, "an ID token without azp must complete the login")
}

func TestAuthHTTP_Callback_RejectsStateReplay(t *testing.T) {
	const issuer = "http://localhost:9000/application/o/test-client"
	cfg := &AuthConfig{
		OIDCConfig: &authentik.OIDCConfig{
			ProviderID: 1,
			ClientID:   "test-client",
			AuthURL:    "/application/o/authorize/",
			IssuerURL:  issuer,
		},
	}
	mod, client, sessStore := newAuthModule(t, cfg)

	state, nonce := loginForCallback(t, mod)
	client.exchangeCodeResp = &authentik.TokenResponse{
		AccessToken: "fake-access-token",
		IDToken:     testIDToken(issuer, "test-client", nonce, time.Now()),
	}

	// The first callback consumes the state and opens the session.
	first := httptest.NewRequest(http.MethodGet, "/auth/callback?code=auth-code-xyz&state="+state.Value, nil)
	first.AddCookie(state)
	first.Host = "localhost:8080"
	w := httptest.NewRecorder()
	mod.CallbackHandler()(w, first)
	require.Equal(t, http.StatusFound, w.Code)

	// A replay of the same state, with the same cookie, must fail: the state
	// is single-use.
	replay := httptest.NewRequest(http.MethodGet, "/auth/callback?code=auth-code-xyz&state="+state.Value, nil)
	replay.AddCookie(state)
	replay.Host = "localhost:8080"
	w2 := httptest.NewRecorder()
	mod.CallbackHandler()(w2, replay)
	assert.Equal(t, http.StatusBadRequest, w2.Code, "a replayed state must be refused")

	// The replay must not have opened a second session or consumed a second
	// userinfo: the first session is the only one.
	sess, err := sessStore.Get("fake-session-testuser")
	require.NoError(t, err)
	require.NotNil(t, sess)
}

// TestAuthHTTP_Callback_TokenExchangeAuthMethod pins the client authentication
// method of the token endpoint: client_secret_basic. The exchange runs
// through the real authentik client against a recording server, so the
// assertion is on the exact request the identity provider receives.
func TestAuthHTTP_Callback_TokenExchangeAuthMethod(t *testing.T) {
	const clientID = "test-client"
	const clientSecret = "test-secret"

	var (
		gotAuthHeader string
		gotForm       url.Values
		gotPath       string
		// serverToken is the ID token the recording server hands back. It is
		// filled after the login reveals the nonce the token must carry.
		serverToken string
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/application/o/token/":
			gotPath = r.URL.Path
			gotAuthHeader = r.Header.Get("Authorization")
			if err := r.ParseForm(); err != nil {
				http.Error(w, "bad form", http.StatusBadRequest)
				return
			}
			gotForm = r.PostForm
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "server-access-token",
				"token_type":   "Bearer",
				"expires_in":   300,
				"id_token":     serverToken,
			})
		case "/application/o/userinfo/":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"preferred_username": "testuser",
				"groups":             []string{"authentik Admins"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	issuer := server.URL + "/application/o/test-client"
	cfg := &AuthConfig{
		OIDCConfig: &authentik.OIDCConfig{
			ProviderID:   1,
			ClientID:     clientID,
			ClientSecret: clientSecret,
			AuthURL:      "/application/o/authorize/",
			IssuerURL:    issuer,
		},
	}
	realClient := authentik.NewClient(server.URL, "management-token")
	mod := NewAuthModule(realClient, newAuthRef(cfg), NewFakePreferencesStore(), newFakeSessionStore(),
		slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})), 0,
		hostset.Static(hostset.New(hostset.PublicURL{Scheme: hostset.SchemeHTTP, Host: "localhost", Port: 8080}).WithServedPort(8080)))

	state, nonce := loginForCallback(t, mod)
	serverToken = testIDToken(issuer, clientID, nonce, time.Now())

	req := httptest.NewRequest(http.MethodGet, "/auth/callback?code=auth-code-xyz&state="+state.Value, nil)
	req.AddCookie(state)
	req.Host = "localhost:8080"
	w := httptest.NewRecorder()
	mod.CallbackHandler()(w, req)

	require.Equal(t, http.StatusFound, w.Code, "the exchange must complete with the Basic client auth")
	assert.Equal(t, "/application/o/token/", gotPath)

	// client_secret_basic: the credentials travel in the Authorization
	// header, and the form carries no credentials.
	expected := "Basic " + base64.StdEncoding.EncodeToString([]byte(clientID+":"+clientSecret))
	assert.Equal(t, expected, gotAuthHeader, "the token request must authenticate with client_secret_basic")
	assert.NotContains(t, gotForm, "client_secret", "the form must not carry the client secret")
	assert.Equal(t, "authorization_code", gotForm.Get("grant_type"))
	assert.Equal(t, "auth-code-xyz", gotForm.Get("code"))
	assert.Equal(t, "http://localhost:8080/auth/callback", gotForm.Get("redirect_uri"))
	assert.NotEmpty(t, gotForm.Get("code_verifier"), "the exchange must present the PKCE verifier")
}

// ---- Issue #54: cookies and current user ----

func TestAuthHTTP_CookiesSetSecureUnderHTTPS(t *testing.T) {
	issuer := "https://home.example.com/application/o/test-client"
	cfg := &AuthConfig{
		OIDCConfig: &authentik.OIDCConfig{
			ProviderID: 1,
			ClientID:   "test-client",
			AuthURL:    "/application/o/authorize/",
			IssuerURL:  issuer,
		},
	}
	heroes := hostset.New(hostset.PublicURL{Scheme: hostset.SchemeHTTPS, Host: "home.example.com", Port: 443}).WithServedPort(443)
	mod := NewAuthModule(NewFakeAuthentikClient(), newAuthRef(cfg), NewFakePreferencesStore(), newFakeSessionStore(),
		slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})), 0, hostset.Static(heroes))

	// Login: the state cookie carries Secure under a https address.
	req := httptest.NewRequest(http.MethodGet, "/auth/login", nil)
	req.Host = "home.example.com"
	w := httptest.NewRecorder()
	mod.LoginHandler()(w, req)
	require.Equal(t, http.StatusFound, w.Code)

	var state *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == stateCookieName {
			state = c
		}
	}
	require.NotNil(t, state)
	assert.True(t, state.Secure, "the state cookie must be Secure under a https public URL")
	assert.True(t, state.HttpOnly)
	assert.Equal(t, http.SameSiteLaxMode, state.SameSite)
	assert.Equal(t, "/", state.Path)
	assert.Empty(t, state.Domain, "the cookie must stay host-only")
	assert.False(t, strings.HasPrefix(state.Name, "__Host-"), "a __Host- name would be dropped on a plain-http origin")

	// Callback: the session cookie carries the same attributes.
	loc, err := url.Parse(w.Header().Get("Location"))
	require.NoError(t, err)
	nonce := loc.Query().Get("nonce")
	client := mod.authentikClient.(*FakeAuthentikClient)
	client.exchangeCodeResp = &authentik.TokenResponse{
		AccessToken: "fake-access-token",
		IDToken:     testIDToken(issuer, "test-client", nonce, time.Now()),
	}
	cb := httptest.NewRequest(http.MethodGet, "/auth/callback?code=abc&state="+state.Value, nil)
	cb.AddCookie(state)
	cb.Host = "home.example.com"
	w2 := httptest.NewRecorder()
	mod.CallbackHandler()(w2, cb)
	require.Equal(t, http.StatusFound, w2.Code)

	var session *http.Cookie
	for _, c := range w2.Result().Cookies() {
		if c.Name == sessionCookieName {
			session = c
		}
	}
	require.NotNil(t, session)
	assert.True(t, session.Secure, "the session cookie must be Secure under a https public URL")
	assert.True(t, session.HttpOnly)
	assert.Equal(t, http.SameSiteLaxMode, session.SameSite)
	assert.Equal(t, "/", session.Path)
	assert.Empty(t, session.Domain)
	assert.False(t, strings.HasPrefix(session.Name, "__Host-"))

	// Under a plain-http address the same cookies are not Secure, and the
	// names stay the compatible ones a plain-http browser keeps.
	httpMod := NewAuthModule(NewFakeAuthentikClient(), newAuthRef(cfg), NewFakePreferencesStore(), newFakeSessionStore(),
		slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})), 0,
		hostset.Static(hostset.New(hostset.PublicURL{Scheme: hostset.SchemeHTTP, Host: "localhost", Port: 8080}).WithServedPort(8080)))
	req2 := httptest.NewRequest(http.MethodGet, "/auth/login", nil)
	req2.Host = "localhost:8080"
	w3 := httptest.NewRecorder()
	httpMod.LoginHandler()(w3, req2)
	require.Equal(t, http.StatusFound, w3.Code)
	for _, c := range w3.Result().Cookies() {
		assert.False(t, c.Secure, "a plain-http deployment must not set Secure")
		assert.False(t, strings.HasPrefix(c.Name, "__Host-"), "the plain-http path must keep names a browser accepts")
	}
}

func TestAuthHTTP_Logout_ClearsCookieAttributes(t *testing.T) {
	cfg := &AuthConfig{OIDCConfig: &authentik.OIDCConfig{ProviderID: 1}}
	hers := hostset.New(hostset.PublicURL{Scheme: hostset.SchemeHTTPS, Host: "home.example.com", Port: 443}).WithServedPort(443)
	mod := NewAuthModule(NewFakeAuthentikClient(), newAuthRef(cfg), NewFakePreferencesStore(), newFakeSessionStore(),
		slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})), 0, hostset.Static(hers))

	req := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	req.Host = "home.example.com"
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "some-session"})
	w := httptest.NewRecorder()
	mod.LogoutHandler()(w, req)
	require.Equal(t, http.StatusFound, w.Code)

	var cleared *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == sessionCookieName {
			cleared = c
		}
	}
	require.NotNil(t, cleared, "logout must clear the session cookie")
	assert.Equal(t, "", cleared.Value)
	assert.Less(t, cleared.MaxAge, 0)
	// The clear repeats every attribute the set carries.
	assert.True(t, cleared.Secure, "the clear must repeat Secure from the set")
	assert.True(t, cleared.HttpOnly)
	assert.Equal(t, http.SameSiteLaxMode, cleared.SameSite)
	assert.Equal(t, "/", cleared.Path)
	assert.Empty(t, cleared.Domain)
}

func TestAuthHTTP_GetCurrentUser_ExpiredOrEmptyRole(t *testing.T) {
	cfg := &AuthConfig{}
	mod, _, sessStore := newAuthModule(t, cfg)
	r := authHTTPTestRouter(mod)

	// Expired: 401, and the row is deleted.
	_, _ = sessStore.Create("user-exp", "expired-user", store.RoleMember)
	sessStore.sessions["fake-session-expired-user"].ExpiresAt = time.Now().Add(-time.Hour)
	req := httptest.NewRequest(http.MethodGet, "/auth/me", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "fake-session-expired-user"})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	assert.Equal(t, http.StatusUnauthorized, w.Code, "an expired session must not answer as a user")
	gone, err := sessStore.Get("fake-session-expired-user")
	require.NoError(t, err)
	assert.Nil(t, gone, "the expired session row must be deleted")

	// Empty role: 401, and the row is deleted.
	_, _ = sessStore.Create("user-role", "roleless-user", "")
	req2 := httptest.NewRequest(http.MethodGet, "/auth/me", nil)
	req2.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "fake-session-roleless-user"})
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req2)
	assert.Equal(t, http.StatusUnauthorized, w2.Code, "a session with no role must not answer as a user")
	gone2, err := sessStore.Get("fake-session-roleless-user")
	require.NoError(t, err)
	assert.Nil(t, gone2, "the roleless session row must be deleted")

	// A live session with a role still answers.
	_, _ = sessStore.Create("user-ok", "live-user", store.RoleMember)
	req3 := httptest.NewRequest(http.MethodGet, "/auth/me", nil)
	req3.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "fake-session-live-user"})
	w3 := httptest.NewRecorder()
	r.ServeHTTP(w3, req3)
	assert.Equal(t, http.StatusOK, w3.Code)
}

// testIDTokenAt builds an ID token with explicit issued-at and expiry.
func testIDTokenAt(issuer, clientID, nonce string, iat, exp time.Time) string {
	return buildIDToken(map[string]any{
		"iss":   issuer,
		"aud":   clientID,
		"azp":   clientID,
		"sub":   "user-1",
		"exp":   exp.Unix(),
		"iat":   iat.Unix(),
		"nonce": nonce,
	})
}

// testIDTokenWithAzp builds an ID token whose authorized party is not the
// client the token was issued for.
func testIDTokenWithAzp(issuer, clientID, azp, nonce string, now time.Time) string {
	return buildIDToken(map[string]any{
		"iss":   issuer,
		"aud":   clientID,
		"azp":   azp,
		"sub":   "user-1",
		"exp":   now.Add(time.Hour).Unix(),
		"iat":   now.Unix(),
		"nonce": nonce,
	})
}

// ---- AuthRef shared holder ----

func TestAuthConfigRef_GetReturnsSetValue(t *testing.T) {
	cfg := &AuthConfig{}
	ref := newAuthRef(cfg)
	assert.Same(t, cfg, ref.Get())

	updated := &AuthConfig{OIDCConfig: &authentik.OIDCConfig{ClientID: "new-id"}}
	ref.Set(updated)
	assert.Same(t, updated, ref.Get())
}

func TestAuthConfigRef_GetNilWhenUnset(t *testing.T) {
	ref := newAuthRef(nil)
	assert.Nil(t, ref.Get())

	var nilRef *AuthRef
	assert.Nil(t, nilRef.Get())
}

func TestAuthConfigRef_EnsureRunsFactory(t *testing.T) {
	ref := newAuthRef(nil)

	var calls int
	cfg := &AuthConfig{OIDCConfig: &authentik.OIDCConfig{ClientID: "bootstrapped"}}
	ref.SetEnsure(func() *AuthConfig {
		calls++
		return cfg
	})

	ref.Ensure()
	assert.Equal(t, 1, calls)
	assert.Same(t, cfg, ref.Get())
}

func TestAuthConfigRef_EnsureFactoryReturningNilKeepsDisabled(t *testing.T) {
	ref := newAuthRef(nil)
	ref.SetEnsure(func() *AuthConfig {
		return nil
	})

	ref.Ensure()
	assert.Nil(t, ref.Get())
}

func TestAuthConfigRef_EnsureWithoutFactoryIsNoop(t *testing.T) {
	ref := newAuthRef(&AuthConfig{})
	ref.Ensure()
	assert.NotNil(t, ref.Get())
}

func TestServer_InitAuth_ReEnablesAuth(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	ref := newAuthRef(nil)

	cfg := &AuthConfig{OIDCConfig: &authentik.OIDCConfig{ClientID: "bootstrapped"}}
	ref.SetEnsure(func() *AuthConfig { return cfg })

	server := &Server{authConfig: ref, logger: logger}
	server.InitAuth()
	assert.Same(t, cfg, ref.Get())
}

func TestServer_InitAuth_NilRefIsNoop(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	server := &Server{authConfig: nil, logger: logger}
	server.InitAuth()
}

// ---- Router registration ----

func TestAuthRouter_RegistersRoutes(t *testing.T) {
	cfg := &AuthConfig{}
	mod, _, _ := newAuthModule(t, cfg)
	r := authHTTPTestRouter(mod)

	routes := []struct {
		method string
		path   string
	}{
		{"GET", "/auth/me"},
		{"GET", "/auth/login"},
		{"GET", "/auth/callback"},
		{"POST", "/auth/logout"},
	}

	for _, route := range routes {
		req := httptest.NewRequest(route.method, route.path, nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		assert.NotEqual(t, http.StatusNotFound, w.Code,
			"route %s %s should not return 404", route.method, route.path)
	}
}

// ---- Interface contract ----

var _ AuthentikClientInterface = (*FakeAuthentikClient)(nil)
var _ = io.EOF
var _ store.PreferencesStoreInterface = (*FakePreferencesStore)(nil)
var _ = time.Now
var _ = chi.NewRouter

// errorSessionStore returns a store failure from Get, for the shared session
// lookup's error path.
type errorSessionStore struct{ err error }

func (s errorSessionStore) Create(userID, username string, role store.Role) (*store.Session, error) {
	return nil, s.err
}
func (s errorSessionStore) Get(string) (*store.Session, error) { return nil, s.err }
func (s errorSessionStore) Delete(string) error                { return nil }

type deleteFailSessionStore struct {
	*fakeSessionStore
	err error
}

func (s deleteFailSessionStore) Delete(string) error { return s.err }

func testLogger(buf *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelWarn}))
}

func TestLookupValidSession(t *testing.T) {
	t.Run("valid session is returned", func(t *testing.T) {
		fake := newFakeSessionStore()
		created, err := fake.Create("u1", "alice", store.RoleMember)
		require.NoError(t, err)

		got, err := lookupValidSession(fake, created.ID, slog.New(slog.NewTextHandler(io.Discard, nil)))
		require.NoError(t, err)
		require.NotNil(t, got)
		assert.Equal(t, created.ID, got.ID)
	})

	t.Run("missing session is not found", func(t *testing.T) {
		got, err := lookupValidSession(newFakeSessionStore(), "missing", slog.New(slog.NewTextHandler(io.Discard, nil)))
		assert.Nil(t, got)
		assert.ErrorIs(t, err, errSessionNotFound)
		assert.NotErrorIs(t, err, errSessionExpired)
	})

	t.Run("expired session is deleted", func(t *testing.T) {
		fake := newFakeSessionStore()
		created, err := fake.Create("u1", "alice", store.RoleMember)
		require.NoError(t, err)
		created.ExpiresAt = time.Now().Add(-time.Hour)

		got, err := lookupValidSession(fake, created.ID, slog.New(slog.NewTextHandler(io.Discard, nil)))
		assert.Nil(t, got)
		assert.ErrorIs(t, err, errSessionExpired)
		remaining, getErr := fake.Get(created.ID)
		require.NoError(t, getErr)
		assert.Nil(t, remaining)
	})

	t.Run("roleless session is deleted", func(t *testing.T) {
		fake := newFakeSessionStore()
		created, err := fake.Create("u1", "alice", "")
		require.NoError(t, err)

		got, err := lookupValidSession(fake, created.ID, slog.New(slog.NewTextHandler(io.Discard, nil)))
		assert.Nil(t, got)
		assert.ErrorIs(t, err, errSessionExpired)
		remaining, getErr := fake.Get(created.ID)
		require.NoError(t, getErr)
		assert.Nil(t, remaining)
	})

	t.Run("delete failure is warned", func(t *testing.T) {
		fake := newFakeSessionStore()
		created, err := fake.Create("u1", "alice", store.RoleMember)
		require.NoError(t, err)
		created.ExpiresAt = time.Now().Add(-time.Hour)
		var buf bytes.Buffer
		store := deleteFailSessionStore{fakeSessionStore: fake, err: errors.New("disk full")}

		got, err := lookupValidSession(store, created.ID, testLogger(&buf))
		assert.Nil(t, got)
		assert.ErrorIs(t, err, errSessionExpired)
		assert.Contains(t, buf.String(), "failed to delete refused session")
	})

	t.Run("store error is returned", func(t *testing.T) {
		boom := errors.New("store down")
		got, err := lookupValidSession(errorSessionStore{err: boom}, "any", slog.New(slog.NewTextHandler(io.Discard, nil)))
		assert.Nil(t, got)
		assert.ErrorIs(t, err, boom)
	})
}
