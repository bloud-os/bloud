// SPDX-License-Identifier: AGPL-3.0-only

package authentik

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestEnsureNativeOIDCPublicClient pins that an app declaring
// sso.clientType: public provisions as a public PKCE client: the provider is
// created with client_type public and no client_secret at all. A public app
// provisioned as confidential would register a credential its browser-facing
// client never presents, and some apps reject a confidential client at
// sign-in.
func TestEnsureNativeOIDCPublicClient(t *testing.T) {
	f := newFakeAuthentik(t, nil, true)
	c := NewClient(f.server.URL, "test-token")

	err := c.EnsureNativeOIDC(context.Background(), "hermes", "Hermes", "hermes-client", "", "public",
		[]string{"http://hermes.localhost:8080/auth/callback"}, "", OIDCTuning{})
	require.NoError(t, err)

	require.NotNil(t, f.created, "a provider must be created")
	assert.Equal(t, "public", f.created["client_type"])
	assert.NotContains(t, f.created, "client_secret", "a public client holds no secret")
	assertStrictRedirectURIs(t, f.created["redirect_uris"])
}

// TestEnsureNativeOIDCConfidentialClient pins the default: an app that declares
// no client type provisions as a confidential client with its derived secret.
func TestEnsureNativeOIDCConfidentialClient(t *testing.T) {
	f := newFakeAuthentik(t, nil, true)
	c := NewClient(f.server.URL, "test-token")

	err := c.EnsureNativeOIDC(context.Background(), "vaultwarden", "Vaultwarden", "client-id", "derived-secret", "confidential",
		[]string{"http://vaultwarden.localhost:8080/identity/connect/oidc-signin"}, "", OIDCTuning{})
	require.NoError(t, err)

	require.NotNil(t, f.created, "a provider must be created")
	assert.Equal(t, "confidential", f.created["client_type"])
	assert.Equal(t, "derived-secret", f.created["client_secret"])
	assertStrictRedirectURIs(t, f.created["redirect_uris"])
}

// TestEnsureNativeOIDCClientTypeReconcile pins the reconcile half of the
// client type: an existing provider whose client type no longer matches the
// app's declaration is corrected, and one that already matches is left alone
// (no client-type PATCH on the steady-state pass).
func TestEnsureNativeOIDCClientTypeReconcile(t *testing.T) {
	t.Run("corrects a changed client type", func(t *testing.T) {
		f := newFakeAuthentik(t, &fakeProvider{
			mappings:   []string{"openid-uuid", "profile-uuid", "bloud-email-uuid", "bloud-role-uuid"},
			validity:   "minutes=5",
			clientType: "confidential",
		}, true)
		c := NewClient(f.server.URL, "test-token")

		err := c.EnsureNativeOIDC(context.Background(), "vaultwarden", "Vaultwarden", "client-id", "derived-secret", "public",
			[]string{"http://vaultwarden.localhost:8080/identity/connect/oidc-signin"}, "", OIDCTuning{})
		require.NoError(t, err)

		assert.Nil(t, f.created, "the existing provider is reused")
		patch := clientTypePatch(t, f.patches)
		require.NotNil(t, patch, "a changed client type must be patched")
		assert.Equal(t, "public", patch["client_type"])
		assert.NotContains(t, patch, "client_secret", "a public provider gets no secret")
	})

	t.Run("is idempotent when the type matches", func(t *testing.T) {
		f := newFakeAuthentik(t, &fakeProvider{
			mappings:   []string{"openid-uuid", "profile-uuid", "bloud-email-uuid", "bloud-role-uuid"},
			validity:   "minutes=5",
			clientType: "public",
		}, true)
		c := NewClient(f.server.URL, "test-token")

		err := c.EnsureNativeOIDC(context.Background(), "vaultwarden", "Vaultwarden", "client-id", "", "public",
			[]string{"http://vaultwarden.localhost:8080/identity/connect/oidc-signin"}, "", OIDCTuning{})
		require.NoError(t, err)

		assert.Nil(t, clientTypePatch(t, f.patches), "a matching client type must not be patched")
	})
}

// TestDashboardRedirectURIsAreStrict is the regression guard on redirect URI
// matching: every URI the dashboard provider registers must be a strict-match
// row. A wildcard or prefix mode would let a host that is not on the registered
// list complete an authorization at the dashboard's client, which is the whole
// provider behind every SSO'd app.
func TestDashboardRedirectURIsAreStrict(t *testing.T) {
	var created map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v3/providers/oauth2/":
			switch r.Method {
			case http.MethodGet:
				_ = json.NewEncoder(w).Encode(map[string]any{"results": []any{}})
			case http.MethodPost:
				body, _ := io.ReadAll(r.Body)
				require.NoError(t, json.Unmarshal(body, &created))
				w.WriteHeader(http.StatusCreated)
				_ = json.NewEncoder(w).Encode(map[string]any{"pk": 5})
			}
		case "/api/v3/flows/instances/default-provider-authorization-implicit-consent/",
			"/api/v3/flows/instances/default-provider-invalidation-flow/":
			_ = json.NewEncoder(w).Encode(map[string]any{"pk": "flow-uuid"})
		case "/api/v3/crypto/certificatekeypairs/":
			_ = json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{{"pk": "cert-uuid"}}})
		case "/api/v3/propertymappings/provider/scope/":
			_ = json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{
				{"pk": "openid-uuid", "scope_name": "openid", "name": "OpenID 'openid'", "managed": "goauthentik.io/providers/oauth2/scope-openid"},
				{"pk": "profile-uuid", "scope_name": "profile", "name": "OpenID 'profile'", "managed": "goauthentik.io/providers/oauth2/scope-profile"},
				{"pk": "managed-email-uuid", "scope_name": "email", "name": "OpenID 'email'", "managed": "goauthentik.io/providers/oauth2/scope-email"},
				{"pk": "bloud-email-uuid", "scope_name": "email", "name": bloudEmailScopeMappingName, "managed": ""},
			}})
		case "/api/v3/core/applications/bloud/":
			// The application already exists, so only the provider is under test.
			_ = json.NewEncoder(w).Encode(map[string]any{"slug": "bloud"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	c := NewClient(server.URL, "test-token")
	cfg, err := c.EnsureBloudOAuthApp(context.Background(),
		[]string{"http://localhost:8080", "http://192.168.1.50:8080"}, "dashboard-secret")
	require.NoError(t, err)

	require.NotNil(t, created, "the dashboard provider must be created")
	assertStrictRedirectURIs(t, created["redirect_uris"])
	assert.Equal(t, "confidential", created["client_type"], "the dashboard client stays confidential")
	assert.Equal(t, server.URL+"/application/o/bloud", cfg.IssuerURL,
		"the expected issuer is the token endpoint origin plus the provider path")
}

// assertStrictRedirectURIs fails when any redirect URI row is not a strict
// match. The check reads the rendered rows, the same shape the provider stores.
func assertStrictRedirectURIs(t *testing.T, uris any) {
	t.Helper()
	rows, ok := uris.([]any)
	require.True(t, ok, "redirect_uris must be a list, got %T", uris)
	require.NotEmpty(t, rows, "the provider must register at least one redirect URI")
	for _, row := range rows {
		entry, ok := row.(map[string]any)
		require.True(t, ok, "a redirect URI row must be an object, got %T", row)
		assert.Equal(t, "strict", entry["matching_mode"], "every redirect URI must be a strict match")
		assert.NotEmpty(t, entry["url"], "every redirect URI row must name a URI")
	}
}

// clientTypePatch returns the recorded PATCH that carries a client_type, or
// nil when no recorded patch changes the client type.
func clientTypePatch(t *testing.T, patches []map[string]any) map[string]any {
	t.Helper()
	for _, patch := range patches {
		if _, ok := patch["client_type"]; ok {
			return patch
		}
	}
	return nil
}
