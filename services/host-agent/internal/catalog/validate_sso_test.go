// SPDX-License-Identifier: AGPL-3.0-only

package catalog

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestValidateSSO_RejectsUnknownStrategy pins the loader's refusal of a
// strategy string the runtime does not know. A typo would otherwise load
// clean and leave the app outside the identity provider with no error
// anywhere: the app installs, and sign-in simply never happens.
func TestValidateSSO_RejectsUnknownStrategy(t *testing.T) {
	base := func(strategy string) *App {
		return &App{CatalogID: "t", DisplayName: "T", Description: "d", Category: "c",
			SSO: SSO{Strategy: strategy, CallbackPath: "/cb"}}
	}

	for _, strategy := range []string{"", "none", "native-oidc", "forward-auth", "ldap"} {
		t.Run("accepts "+strategy, func(t *testing.T) {
			assert.NoError(t, validateSSO(base(strategy)))
		})
	}

	for _, strategy := range []string{"oidc", "Native-OIDC", "sso", "oauth2"} {
		t.Run("rejects "+strategy, func(t *testing.T) {
			err := validateSSO(base(strategy))
			require.Error(t, err)
			assert.Contains(t, err.Error(), "is not a known strategy")
		})
	}
}

// TestValidateSSO_RequiresNativeOIDCCallbackPath pins the requirement that a
// native-oidc app names its callback path. The provider registers that path on
// every base URL, and an empty path would register the bare origin, which is
// not a callback any client sends: the app would register cleanly and fail at
// sign-in with no error pointing at the metadata line.
func TestValidateSSO_RequiresNativeOIDCCallbackPath(t *testing.T) {
	tests := []struct {
		name        string
		strategy    string
		callbackPwd string
		wantErr     bool
	}{
		{name: "native-oidc with a callback path", strategy: "native-oidc", callbackPwd: "/oauth2/callback"},
		{name: "native-oidc without a callback path", strategy: "native-oidc", wantErr: true},
		{name: "native-oidc with a blank callback path", strategy: "native-oidc", callbackPwd: "   ", wantErr: true},
		{name: "forward-auth needs no callback path", strategy: "forward-auth"},
		{name: "none needs no callback path", strategy: "none"},
		{name: "ldap needs no callback path", strategy: "ldap"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := &App{CatalogID: "t", DisplayName: "T", Description: "d", Category: "c",
				SSO: SSO{Strategy: tt.strategy, CallbackPath: tt.callbackPwd}}
			err := validateSSO(app)
			if tt.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), "sso.callbackPath is required for strategy: native-oidc")
				return
			}
			assert.NoError(t, err)
		})
	}
}
