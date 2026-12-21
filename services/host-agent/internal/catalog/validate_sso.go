// SPDX-License-Identifier: AGPL-3.0-only

package catalog

import (
	"fmt"
	"net/url"
	"strings"
)

// validateSSO checks the SSO declaration is internally consistent: each knob
// belongs to a strategy that can actually honor it, so a mistake reads as a
// validation error at load time rather than as an app that silently never
// joins the provider.
func validateSSO(app *App) error {
	if err := validateSSOStrategy(app); err != nil {
		return err
	}
	if len(app.SSO.BypassPaths) > 0 && app.SSO.Strategy != "forward-auth" {
		return fmt.Errorf("sso.bypassPaths is only valid for strategy: forward-auth (got %q)", app.SSO.Strategy)
	}
	if app.SSO.Strategy != "native-oidc" {
		if len(app.SSO.Scopes) > 0 {
			return fmt.Errorf("sso.scopes is only valid for strategy: native-oidc (got %q)", app.SSO.Strategy)
		}
		if app.SSO.AccessTokenMinutes != 0 {
			return fmt.Errorf("sso.accessTokenMinutes is only valid for strategy: native-oidc (got %q)", app.SSO.Strategy)
		}
		if len(app.SSO.ExtraCallbackPaths) > 0 {
			return fmt.Errorf("sso.extraCallbackPaths is only valid for strategy: native-oidc (got %q)", app.SSO.Strategy)
		}
		if len(app.SSO.ExtraRedirectURIs) > 0 {
			return fmt.Errorf("sso.extraRedirectURIs is only valid for strategy: native-oidc (got %q)", app.SSO.Strategy)
		}
	}
	if app.SSO.AccessTokenMinutes < 0 {
		return fmt.Errorf("sso.accessTokenMinutes must not be negative (got %d)", app.SSO.AccessTokenMinutes)
	}
	if err := validateSSOScopeNames(app); err != nil {
		return err
	}
	if err := validateSSORedirects(app); err != nil {
		return err
	}
	// The loopback issuer is http://localhost:<Traefik port>, which reaches
	// Traefik only from inside the host network namespace. Without it the
	// dashboard's provider registers and the app looks healthy, yet every
	// login fails when discovery cannot reach the issuer: catch that here.
	if app.SSO.LoopbackIssuer && !app.HasHostNetworkedContainer() {
		return fmt.Errorf("sso.loopbackIssuer requires a container with network: host " +
			"(the issuer is http://localhost:<Traefik port>, which resolves to Traefik only in the host network namespace)")
	}
	return nil
}

// validateSSOStrategy holds the strategy declaration itself to what the
// runtime can build. The strategy names the wiring; a typo or a removed
// strategy would otherwise load clean and leave the app outside the identity
// provider with no error anywhere. A native-oidc app must also name its
// callback path: the provider registers that path on every base URL, and an
// empty path would register the bare origin, which is not a callback any
// client sends.
func validateSSOStrategy(app *App) error {
	switch app.SSO.Strategy {
	case "", "none", "native-oidc", "forward-auth", "ldap":
	default:
		return fmt.Errorf("sso.strategy %q is not a known strategy (native-oidc, forward-auth, ldap, none)", app.SSO.Strategy)
	}
	if app.SSO.Strategy == "native-oidc" && strings.TrimSpace(app.SSO.CallbackPath) == "" {
		return fmt.Errorf("sso.callbackPath is required for strategy: native-oidc")
	}
	return nil
}

// validateSSOScopeNames checks each declared extra scope is a single name the
// provider will not already have sent.
func validateSSOScopeNames(app *App) error {
	for _, scope := range app.SSO.Scopes {
		if strings.TrimSpace(scope) == "" || strings.ContainsAny(scope, " \t") {
			return fmt.Errorf("sso.scopes entries must be single non-empty scope names (got %q)", scope)
		}
		switch scope {
		case "openid", "profile", "email":
			return fmt.Errorf("sso.scopes must not list %q: every native-oidc provider already carries it", scope)
		}
	}
	return nil
}

// validateSSORedirects holds each extra redirect list to its one shape. The
// loader is the only place that can: a path in sso.extraRedirectURIs registers
// verbatim and names no client, and a full URI in sso.extraCallbackPaths is
// appended to an app host that already names a host. Either mistake passes the
// provider's strict match as a URI no client ever sends, so the symptom is a
// sign-in that will not start, with no error pointing at the metadata line.
func validateSSORedirects(app *App) error {
	seenPaths := make(map[string]bool, len(app.SSO.ExtraCallbackPaths))
	for _, path := range app.SSO.ExtraCallbackPaths {
		if !strings.HasPrefix(path, "/") || strings.ContainsAny(path, " \t") || strings.Contains(path, "://") {
			return fmt.Errorf("sso.extraCallbackPaths entries must be absolute paths on the app's own host (got %q)", path)
		}
		if path == app.SSO.CallbackPath {
			return fmt.Errorf("sso.extraCallbackPaths repeats sso.callbackPath (%q)", path)
		}
		if seenPaths[path] {
			return fmt.Errorf("sso.extraCallbackPaths lists %q twice", path)
		}
		seenPaths[path] = true
	}
	seenURIs := make(map[string]bool, len(app.SSO.ExtraRedirectURIs))
	for _, uri := range app.SSO.ExtraRedirectURIs {
		if parsed, err := url.Parse(uri); err != nil || parsed.Scheme == "" {
			return fmt.Errorf("sso.extraRedirectURIs entries must be absolute URIs; a path on the app's own host "+
				"belongs in sso.extraCallbackPaths (got %q)", uri)
		}
		if seenURIs[uri] {
			return fmt.Errorf("sso.extraRedirectURIs lists %q twice", uri)
		}
		seenURIs[uri] = true
	}
	return nil
}
