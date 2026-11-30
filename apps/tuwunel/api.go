// SPDX-License-Identifier: AGPL-3.0-only

package tuwunel

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/bloud-os/bloud/pkg/appclient"
	"github.com/bloud-os/bloud/pkg/configurator"
)

const (
	registerPath = "/_synapse/admin/v1/register"
	loginPath    = "/_matrix/client/v3/login"
	whoamiPath   = "/_matrix/client/v3/account/whoami"
	// profilePathPrefix serves an account's public profile. It is how Bloud learns
	// that an account exists without holding server-admin rights.
	profilePathPrefix = "/_matrix/client/v3/profile"
	// displayNameSuffix is the profile sub-resource that carries the name a client
	// shows for an account.
	displayNameSuffix = "/displayname"
)

// tuwunelAPI is the typed surface over the homeserver's HTTP API. Tuwunel serves
// the Synapse admin endpoints it implements rather than inventing its own, and the
// shared-secret registration handshake is Synapse's, byte for byte.
type tuwunelAPI struct {
	cl *appclient.Client
}

func newAPI(f configurator.HTTPFactory, baseURLFn func() string) *tuwunelAPI {
	return &tuwunelAPI{cl: f.New(appclient.Spec{Name: appName, BaseURLFn: baseURLFn})}
}

// botAccount is what registration hands back: the identity and the token that
// proves it.
type botAccount struct {
	UserID      string `json:"user_id"`
	AccessToken string `json:"access_token"`
	DeviceID    string `json:"device_id"`
}

// nonceResponse is the first half of the shared-secret handshake.
type nonceResponse struct {
	Nonce string `json:"nonce"`
}

// registerBot creates an account through the registration shared secret.
//
// The MAC covers nonce, username, password, and the admin flag joined by NUL, in
// that order, hashed with the shared secret. Verified against a live Tuwunel 1.9.4:
// the admin flag is the literal "admin" or "notadmin", and the request field is
// named `mac`. Sending "false" there fails the check with no hint of why, and
// naming the field `user_id`, which is what Synapse's own documentation calls the
// same value in prose, fails with "missing field mac".
func (a *tuwunelAPI) registerBot(ctx context.Context, sharedSecret, username, password string, admin bool) (botAccount, error) {
	var nonce nonceResponse
	body, err := a.cl.GET(registerPath).OK(http.StatusOK).Do(ctx)
	if err != nil {
		return botAccount{}, fmt.Errorf("requesting a registration nonce: %w", err)
	}
	if err := json.Unmarshal(body, &nonce); err != nil {
		return botAccount{}, fmt.Errorf("decoding the registration nonce: %w", err)
	}

	flag := "notadmin"
	if admin {
		flag = "admin"
	}
	req := map[string]any{
		"nonce":    nonce.Nonce,
		"username": username,
		"password": password,
		"admin":    admin,
		"mac":      registrationMAC(sharedSecret, nonce.Nonce, username, password, flag),
	}

	var out botAccount
	raw, err := a.cl.POST(registerPath).JSON(req).OK(http.StatusOK).
		AlreadyDone(http.StatusForbidden).Do(ctx)
	if err != nil {
		return botAccount{}, fmt.Errorf("registering %q: %w", username, err)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return botAccount{}, fmt.Errorf("decoding the registration result: %w", err)
	}
	if out.UserID == "" || out.AccessToken == "" {
		return botAccount{}, fmt.Errorf("registering %q: the homeserver returned no identity", username)
	}
	return out, nil
}

// registrationMAC computes the HMAC the homeserver checks. The parts are joined by
// NUL with no trailing separator; a trailing one fails the check silently.
func registrationMAC(sharedSecret, nonce, username, password, adminFlag string) string {
	mac := hmac.New(sha1.New, []byte(sharedSecret))
	mac.Write([]byte(strings.Join([]string{nonce, username, password, adminFlag}, "\x00")))
	return hex.EncodeToString(mac.Sum(nil))
}

// login exchanges the bot's password for a fresh access token.
func (a *tuwunelAPI) login(ctx context.Context, username, password string) (botAccount, error) {
	req := map[string]any{
		"type":       "m.login.password",
		"identifier": map[string]string{"type": "m.id.user", "user": username},
		"password":   password,
	}
	var out botAccount
	raw, err := a.cl.POST(loginPath).JSON(req).Anonymous().OK(http.StatusOK).Do(ctx)
	if err != nil {
		return botAccount{}, fmt.Errorf("signing in as %q: %w", username, err)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return botAccount{}, fmt.Errorf("decoding the sign-in result: %w", err)
	}
	return out, nil
}

// userExists asks the homeserver whether an account with this Matrix ID exists.
//
// The profile endpoint answers without server-admin rights, and that is the whole
// reason this is the probe. The bot's token is the credential a consumer holds, and
// an account that can enumerate or deactivate users must not be the one handed to an
// agent. Verified against a live Tuwunel v1.9.4: 200 for an account that exists, 404
// for one that does not, and no authorization needed for either. The admin user list
// (`/_synapse/admin/v2/users`) answers 403 to a non-admin token.
func (a *tuwunelAPI) userExists(ctx context.Context, userID string) (bool, error) {
	_, err := a.cl.GET(profilePathPrefix + "/" + url.PathEscape(userID)).Anonymous().
		OK(http.StatusOK).Do(ctx)
	if err != nil {
		var httpErr *appclient.HTTPError
		if errors.As(err, &httpErr) && httpErr.Status == http.StatusNotFound {
			return false, nil
		}
		return false, fmt.Errorf("asking the homeserver about %q: %w", userID, err)
	}
	return true, nil
}

// displayName reads the name a profile shows. The dedicated sub-resource answers
// rather than the whole profile, so a client cannot ask for a name and get an
// avatar instead. An account with no display name answers with no field.
func (a *tuwunelAPI) displayName(ctx context.Context, userID string) (string, error) {
	raw, err := a.cl.GET(profilePathPrefix + "/" + url.PathEscape(userID) + displayNameSuffix).Anonymous().
		OK(http.StatusOK).Do(ctx)
	if err != nil {
		return "", fmt.Errorf("reading the profile of %q: %w", userID, err)
	}
	var out struct {
		DisplayName string `json:"displayname"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("decoding the profile of %q: %w", userID, err)
	}
	return out.DisplayName, nil
}

// setDisplayName writes the name a profile shows. The token names the account, so
// a token can only rename its own.
func (a *tuwunelAPI) setDisplayName(ctx context.Context, token, userID, name string) error {
	_, err := a.cl.PUT(profilePathPrefix+"/"+url.PathEscape(userID)+displayNameSuffix).
		Header("Authorization", "Bearer "+token).JSON(map[string]string{"displayname": name}).
		Anonymous().OK(http.StatusOK).Do(ctx)
	if err != nil {
		return fmt.Errorf("setting the display name of %q: %w", userID, err)
	}
	return nil
}

// whoami asks the homeserver which account a token belongs to. This is how the bot's
// Matrix ID is read rather than guessed: the localpart is whatever the identity
// provider's claims produced, and Bloud does not author that mapping.
func (a *tuwunelAPI) whoami(ctx context.Context, token string) (string, error) {
	raw, err := a.cl.GET(whoamiPath).Header("Authorization", "Bearer "+token).
		Anonymous().OK(http.StatusOK).Do(ctx)
	if err != nil {
		return "", fmt.Errorf("asking who the bot token belongs to: %w", err)
	}
	var out struct {
		UserID string `json:"user_id"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("decoding the whoami result: %w", err)
	}
	return out.UserID, nil
}
