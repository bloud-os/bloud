// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"net/http"
	"net/url"
	"time"

	"github.com/bloud-os/bloud/pkg/authentik"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// LoginHandler initiates the OIDC login flow. The authorization request
// carries a PKCE S256 challenge and a nonce; the verifier and the nonce are
// held server-side under the state, and the callback consumes them once.
func (m *authModule) LoginHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if isDirectAgentRequest(r, m.selfPort) {
			http.Error(w, "Login isn't available on this port. Use the app's Traefik URL (e.g. http://localhost:8080) instead.", http.StatusBadRequest)
			return
		}

		cfg := m.getAuthConfig()
		if cfg == nil || cfg.OIDCConfig == nil {
			m.logger.Error("auth not configured")
			http.Error(w, "Authentication not configured", http.StatusServiceUnavailable)
			return
		}

		baseURL := m.oauthBaseURL(r)
		if baseURL == "" {
			m.logger.Error("cannot build OAuth redirect URI: no host set or SSO base URL configured")
			http.Error(w, "Authentication not configured", http.StatusServiceUnavailable)
			return
		}

		state, verifier, nonce, err := m.newLoginTokens()
		if err != nil {
			m.logger.Error("failed to generate login tokens", "error", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		// The verifier and nonce live exactly as long as the state cookie:
		// one login, one callback, then they are consumed.
		m.pending.put(state, pendingAuth{
			verifier: verifier,
			nonce:    nonce,
			expires:  time.Now().Add(stateCookieMaxAge * time.Second),
		})

		secure := m.cookieSecure()
		http.SetCookie(w, stateCookie(state, secure))

		// Redirect URIs are registered for every configured host up front
		// (initAuthHelper → EnsureBloudOAuthApp). Nothing is registered from a
		// request: an unauthenticated caller must not be able to widen the OAuth
		// client's redirect-URI allowlist, which is what the previous lazy
		// AddRedirectURI call allowed via a spoofed Host/X-Forwarded-Host.
		authURL, err := buildAuthorizeURL(baseURL, cfg.OIDCConfig.AuthURL, cfg.OIDCConfig.ClientID,
			baseURL+"/auth/callback", state, pkceChallengeS256(verifier), nonce)
		if err != nil {
			m.logger.Error("failed to build the authorize URL", "error", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		http.Redirect(w, r, authURL, http.StatusFound)
	}
}

// newLoginTokens generates the three random values one login carries: the
// state (the CSRF guard and the pending-store key), the PKCE verifier, and
// the nonce the ID token must echo.
func (m *authModule) newLoginTokens() (state, verifier, nonce string, err error) {
	state, err = generateState()
	if err != nil {
		return "", "", "", err
	}
	verifier, err = generatePKCEVerifier()
	if err != nil {
		return "", "", "", err
	}
	nonce, err = generateState()
	if err != nil {
		return "", "", "", err
	}
	return state, verifier, nonce, nil
}

// buildAuthorizeURL renders the provider's authorization URL. The request
// carries the PKCE S256 challenge and the nonce next to the state: the
// verifier never travels in the URL, only its challenge, and the nonce binds
// the ID token the callback accepts to this login.
func buildAuthorizeURL(baseURL, authPath, clientID, redirectURI, state, challenge, nonce string) (string, error) {
	authURL, err := url.Parse(baseURL + authPath)
	if err != nil {
		return "", err
	}
	q := authURL.Query()
	q.Set("client_id", clientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("response_type", "code")
	q.Set("scope", "openid profile email")
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	q.Set("nonce", nonce)
	authURL.RawQuery = q.Encode()
	return authURL.String(), nil
}

// ---- Callback ----

func (m *authModule) CallbackHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfg := m.getAuthConfig()
		if cfg == nil || cfg.OIDCConfig == nil {
			m.logger.Error("auth not configured")
			http.Error(w, "Authentication not configured", http.StatusServiceUnavailable)
			return
		}

		pending, ok := m.verifyCallbackState(w, r)
		if !ok {
			return
		}

		if m.reportProviderError(w, r) {
			return
		}

		userInfo, ok := m.exchangeCallbackCode(w, r, cfg, pending)
		if !ok {
			return
		}

		username := userInfo.PreferredUsername
		if err := m.prefsStore.EnsureUser(username); err != nil {
			m.logger.Error("failed to ensure local user", "error", err)
			http.Error(w, "Failed to create user", http.StatusInternalServerError)
			return
		}

		session, ok := m.createCallbackSession(w, username, userInfo.Groups)
		if !ok {
			return
		}

		m.issueSessionCookie(w, session)
		m.logger.Info("user logged in", "username", username)

		// Redirect to home
		http.Redirect(w, r, "/", http.StatusFound)
	}
}

// verifyCallbackState checks the state query param against the state cookie
// and consumes the login the state names, clearing the cookie either way.
// The state is the CSRF guard: it must have come from the login this browser
// started, so a callback minted elsewhere fails here. Consuming the pending
// entry makes the state single-use: a replay of the same state, or of the
// whole callback URL, finds no entry to consume and fails here too.
func (m *authModule) verifyCallbackState(w http.ResponseWriter, r *http.Request) (pendingAuth, bool) {
	stateCookie, err := r.Cookie(stateCookieName)
	if err != nil {
		m.logger.Warn("missing state cookie")
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return pendingAuth{}, false
	}

	state := r.URL.Query().Get("state")
	if state == "" || state != stateCookie.Value {
		m.logger.Warn("state mismatch", "expected", stateCookie.Value, "got", state)
		http.Error(w, "Invalid state", http.StatusBadRequest)
		return pendingAuth{}, false
	}

	pending, ok := m.pending.take(state)
	if !ok {
		m.logger.Warn("state is unknown, expired, or already used", "state", state)
		http.Error(w, "Invalid state", http.StatusBadRequest)
		return pendingAuth{}, false
	}

	// Clear state cookie
	http.SetCookie(w, clearStateCookie(m.cookieSecure()))
	return pending, true
}

// reportProviderError answers the callback with the provider's own error, if it
// sent one, and reports whether it did.
func (m *authModule) reportProviderError(w http.ResponseWriter, r *http.Request) bool {
	errParam := r.URL.Query().Get("error")
	if errParam == "" {
		return false
	}
	errDesc := r.URL.Query().Get("error_description")
	m.logger.Warn("OAuth error", "error", errParam, "description", errDesc)
	http.Error(w, "Authentication failed: "+errDesc, http.StatusUnauthorized)
	return true
}

// exchangeCallbackCode trades the authorization code for the identity behind
// it. The redirect URI must be byte-identical to the one the authorization
// request carried, so it is rebuilt from the same oauthBaseURL the login used.
// The PKCE verifier of the login proves the exchange belongs to this browser,
// and the returned ID token must carry the login's nonce, the right issuer,
// audience, authorized party, and a live lifetime before the userinfo behind
// it opens a session.
func (m *authModule) exchangeCallbackCode(w http.ResponseWriter, r *http.Request, cfg *AuthConfig, pending pendingAuth) (*authentik.UserInfo, bool) {
	code := r.URL.Query().Get("code")
	if code == "" {
		m.logger.Warn("missing authorization code")
		http.Error(w, "Missing authorization code", http.StatusBadRequest)
		return nil, false
	}

	baseURL := m.oauthBaseURL(r)
	if baseURL == "" {
		m.logger.Error("cannot build OAuth redirect URI: no host set or SSO base URL configured")
		http.Error(w, "Authentication not configured", http.StatusServiceUnavailable)
		return nil, false
	}

	tokenResp, err := m.authentikClient.ExchangeCode(
		r.Context(),
		code,
		baseURL+"/auth/callback",
		cfg.OIDCConfig.ClientID,
		cfg.OIDCConfig.ClientSecret,
		pending.verifier,
	)
	if err != nil {
		m.logger.Error("failed to exchange code", "error", err)
		http.Error(w, "Failed to authenticate", http.StatusInternalServerError)
		return nil, false
	}

	if err := validateIDToken(tokenResp.IDToken, cfg.OIDCConfig.IssuerURL, cfg.OIDCConfig.ClientID, pending.nonce, time.Now()); err != nil {
		m.logger.Error("ID token validation failed", "error", err)
		http.Error(w, "Failed to authenticate", http.StatusUnauthorized)
		return nil, false
	}

	userInfo, err := m.authentikClient.GetUserInfo(r.Context(), tokenResp.AccessToken)
	if err != nil {
		m.logger.Error("failed to get user info", "error", err)
		http.Error(w, "Failed to get user info", http.StatusInternalServerError)
		return nil, false
	}
	return userInfo, true
}

// createCallbackSession opens a session for the signed-in identity, with the
// admin role if Authentik says they are in the admins group.
func (m *authModule) createCallbackSession(w http.ResponseWriter, username string, groups []string) (*store.Session, bool) {
	role := store.RoleMember
	for _, group := range groups {
		if group == "authentik Admins" {
			role = store.RoleAdmin
			break
		}
	}

	session, err := m.sessionStore.Create(username, username, role)
	if err != nil {
		m.logger.Error("failed to create session", "error", err)
		http.Error(w, "Failed to create session", http.StatusInternalServerError)
		return nil, false
	}
	return session, true
}

// issueSessionCookie sets the session cookie the rest of the API reads.
func (m *authModule) issueSessionCookie(w http.ResponseWriter, session *store.Session) {
	http.SetCookie(w, sessionCookie(session.ID, session.ExpiresAt, m.cookieSecure()))
}

// ---- Logout ----
