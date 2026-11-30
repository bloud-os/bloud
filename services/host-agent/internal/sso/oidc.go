// SPDX-License-Identifier: AGPL-3.0-only

package sso

import (
	"fmt"
	"net"
	"net/url"
	"strings"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
)

// OIDCInputs holds the deterministic inputs for an app's native OIDC
// integration: client credentials, the registered redirect URIs, the issuer
// (discovery) URL, and the launch URL.
type OIDCInputs struct {
	ClientID     string
	ClientSecret string
	ClientType   string // "public" (PKCE, no secret) or "confidential"
	IssuerURL    string
	RedirectURIs []string
	LaunchURL    string

	// ExtraScopes and AccessTokenMinutes are the app's optional sso.scopes and
	// sso.accessTokenMinutes; zero values keep the provider defaults.
	ExtraScopes        []string
	AccessTokenMinutes int
}

// OIDCInputsForApp computes the deterministic OIDC inputs for a native-oidc app.
// A confidential client's secret is derived from the host secret so every Bloud
// host derives the same value without a shared store; a public PKCE client
// (app.SSO.clientType: public) carries no secret. appRedirectURIs builds the
// redirect URI list. Returns nil when the app does not use the native-oidc
// strategy.
func (g *BlueprintGenerator) OIDCInputsForApp(app *catalog.App) *OIDCInputs {
	if app == nil || app.SSO.Strategy != "native-oidc" {
		return nil
	}

	clientID := g.generateClientID(app.CatalogID)
	public := app.SSO.PublicClient()
	clientType := "confidential"
	var clientSecret string
	if public {
		// Public PKCE clients are browser-facing and carry no client secret;
		// some apps (the Hermes dashboard) reject a confidential client.
		clientType = "public"
	} else {
		// Confidential clients carry a deterministic secret derived from the
		// host secret, so every Bloud host derives the same value without a
		// shared store.
		clientSecret = g.generateClientSecret(app.CatalogID)
	}

	redirectURIs := g.appRedirectURIs(app)

	return &OIDCInputs{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		ClientType:   clientType,
		IssuerURL:    strings.TrimSuffix(g.issuerBaseURL(), "/") + "/application/o/" + app.CatalogID + "/",
		RedirectURIs: redirectURIs,
		LaunchURL:    appSubdomainURL(g.primaryBaseURL(), app.CatalogID),

		ExtraScopes:        app.SSO.Scopes,
		AccessTokenMinutes: app.SSO.AccessTokenMinutes,
	}
}

// appRedirectURIs builds the redirect URI list for one native-oidc app. The
// provider matches these strictly, so the list must name every URI any client of
// the app sends. It covers three groups:
//
//   - sso.callbackPath and every sso.extraCallbackPaths entry, against every
//     base URL (the configured host plus the detected addresses), so a sign-in
//     works from whichever name the visitor used;
//   - sso.callbackPath on the app's own port, for a browser on the forwarded
//     debug port;
//   - every sso.extraRedirectURIs entry verbatim, for a client no base URL
//     builds: the Immich mobile app signs in with app.immich:///oauth-callback.
//
// Duplicates collapse and the order is stable, because the reconciler rewrites
// the whole list on every pass and a repeated entry is noise an operator reads in
// the provider. The first entry is the primary base URL's callback path, and the
// API hands that one to the app.
func (g *BlueprintGenerator) appRedirectURIs(app *catalog.App) []string {
	var uris []string
	seen := make(map[string]bool, len(g.baseURLs))
	add := func(uri string) {
		if seen[uri] {
			return
		}
		seen[uri] = true
		uris = append(uris, uri)
	}
	for _, baseURL := range g.baseURLs {
		appURL := appSubdomainURL(baseURL, app.CatalogID)
		add(appURL + app.SSO.CallbackPath)
		for _, path := range app.SSO.ExtraCallbackPaths {
			add(appURL + path)
		}
	}
	if app.Port > 0 {
		if parsed, err := url.Parse(g.primaryBaseURL()); err == nil {
			debugURL := &url.URL{
				Scheme: parsed.Scheme,
				Host:   net.JoinHostPort(parsed.Hostname(), fmt.Sprintf("%d", app.Port)),
			}
			add(debugURL.String() + app.SSO.CallbackPath)
		}
	}
	for _, uri := range app.SSO.ExtraRedirectURIs {
		add(uri)
	}
	return uris
}
