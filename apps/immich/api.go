// SPDX-License-Identifier: AGPL-3.0-only

package immich

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/bloud-os/bloud/pkg/appclient"
	"github.com/bloud-os/bloud/pkg/configurator"
)

// immichAPI is the typed surface over Immich's HTTP API. Each method reads as
// declared intent; transport, retry, and timeouts live in appclient.
type immichAPI struct {
	cl *appclient.Client
}

// newAPI builds the typed client against a base-URL resolver using the shared
// HTTP factory.
func newAPI(f configurator.HTTPFactory, baseURLFn func() string) *immichAPI {
	return &immichAPI{cl: f.New(appclient.Spec{Name: "immich", BaseURLFn: baseURLFn})}
}

// waitServer polls /api/server/ping until the server answers 200. The first
// boot runs database migrations, which can take a while.
func (a *immichAPI) waitServer(ctx context.Context) error {
	return a.cl.GET("/api/server/ping").
		Wait(appclient.StatusIs(http.StatusOK)).
		Interval(2 * time.Second).
		Within(4 * time.Minute).
		Do(ctx)
}

// createAdmin registers the first admin. Only works while no admin exists;
// Immich rejects it with 400 otherwise (which is fine: an admin is present).
func (a *immichAPI) createAdmin(ctx context.Context, name, email, password string) error {
	_, err := a.cl.POST("/api/auth/admin-sign-up").
		JSON(map[string]string{"name": name, "email": email, "password": password}).
		OK(http.StatusCreated).
		// Immich has no dedicated code for "admin already exists"; it returns
		// 400 with a message. Declared here so the idempotency is explicit and
		// logged as already-converged rather than string-guessed at the call site.
		//
		// The message is not stable across releases: older builds answer "already
		// has an admin", newer ones "admin setup is not available". Both mean an
		// admin exists, which is exactly the state this call wants, so both are
		// already-done. Matching only the older wording is what left every
		// reconcile after the first install parking Immich in ERROR (#183).
		AlreadyDoneFunc(func(s int, b []byte) bool {
			if s != http.StatusBadRequest {
				return false
			}
			msg := strings.ToLower(string(b))
			return strings.Contains(msg, "already has an admin") ||
				strings.Contains(msg, "admin setup is not available")
		}).
		Ensure(ctx)
	return err
}

// login exchanges credentials for an access token. Immich answers 201,
// which is NestJS's default for POST; 200 is accepted too so a future release
// that narrows the code does not silently un-verify the bootstrap admin.
func (a *immichAPI) login(ctx context.Context, email, password string) (string, error) {
	var out struct {
		AccessToken string `json:"accessToken"`
	}
	err := a.cl.POST("/api/auth/login").
		Anonymous().
		JSON(map[string]string{"email": email, "password": password}).
		OK(http.StatusOK, http.StatusCreated).
		DoInto(ctx, &out)
	if err != nil {
		return "", err
	}
	if out.AccessToken == "" {
		return "", fmt.Errorf("empty token")
	}
	return out.AccessToken, nil
}

// createApiKey mints an API key for the session user. The path carries the
// global /api prefix plus the controller's own name: Immich mounts this
// controller at /api/api-keys, and /api-keys answers 404. The secret is
// returned exactly once: Immich stores only its hash, so a lost secret is a
// lost key and the caller must store what comes back here. The name and the
// permission set are this app's one key policy (companion.go), not a choice
// of the caller.
func (a *immichAPI) createApiKey(ctx context.Context, sessionToken string) (id, secret string, err error) {
	var out struct {
		ID     string `json:"id"`
		Secret string `json:"secret"`
	}
	err = a.cl.POST("/api/api-keys").
		Header("Authorization", "Bearer "+sessionToken).
		JSON(map[string]any{"name": companionKeyName, "permissions": companionKeyPermissions}).
		OK(http.StatusCreated).
		DoInto(ctx, &out)
	if err != nil {
		return "", "", err
	}
	if out.Secret == "" {
		return "", "", fmt.Errorf("the API key payload from Immich carried no secret")
	}
	return out.ID, out.Secret, nil
}

// apiKeyValid reports whether an API key still authenticates. GET
// /api/api-keys/me answers with the key used to access it: 200 means the key
// exists and is accepted, 401 means it was deleted or revoked in Immich.
func (a *immichAPI) apiKeyValid(ctx context.Context, key string) (valid bool, err error) {
	_, callErr := a.cl.GET("/api/api-keys/me").
		Header("x-api-key", key).
		NoRetry().
		Timeout(15 * time.Second).
		Do(ctx)
	if callErr == nil {
		return true, nil
	}
	if appclient.StatusOf(callErr) == http.StatusUnauthorized {
		return false, nil
	}
	return false, callErr
}

// adminUser is one row of GET /api/admin/users, narrowed to the fields the
// legacy-admin migration reads. Immich excludes deleted users from that list
// unless the caller asks for them, which the migration never does.
type adminUser struct {
	ID      string `json:"id"`
	Email   string `json:"email"`
	IsAdmin bool   `json:"isAdmin"`
}

// listAdminUsers returns the users the server knows. The session must
// belong to an admin account; Immich rejects anyone else.
func (a *immichAPI) listAdminUsers(ctx context.Context, sessionToken string) ([]adminUser, error) {
	var out []adminUser
	err := a.cl.GET("/api/admin/users").
		Header("Authorization", "Bearer "+sessionToken).
		OK(http.StatusOK).
		DoInto(ctx, &out)
	return out, err
}

// setMyEmail changes the session user's email. It reports false, nil when
// Immich refuses the address because another account holds it: the migration
// then converges the account that holds it instead of forcing the change.
// Any other failure is an error.
func (a *immichAPI) setMyEmail(ctx context.Context, sessionToken, email string) (bool, error) {
	err := a.cl.PUT("/api/users/me").
		Header("Authorization", "Bearer "+sessionToken).
		JSON(map[string]string{"email": email}).
		OK(http.StatusOK).
		Exec(ctx)
	if err == nil {
		return true, nil
	}
	if appclient.StatusOf(err) == http.StatusBadRequest {
		return false, nil
	}
	return false, err
}

// setUserPassword sets a password on an existing user. Only an admin session
// may call it, and the account then carries a second credential next to its
// SSO identity. Immich hashes the password before it stores it.
func (a *immichAPI) setUserPassword(ctx context.Context, sessionToken, userID, password string) error {
	return a.cl.PUT("/api/admin/users/"+userID).
		Header("Authorization", "Bearer "+sessionToken).
		JSON(map[string]string{"password": password}).
		OK(http.StatusOK).
		Exec(ctx)
}

// apiKeyID returns the id of the key an API key authenticates with, the id
// DELETE /api/api-keys/:id needs. The key must still be accepted.
func (a *immichAPI) apiKeyID(ctx context.Context, key string) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	err := a.cl.GET("/api/api-keys/me").
		Header("x-api-key", key).
		NoRetry().
		Timeout(15*time.Second).
		DoInto(ctx, &out)
	if err != nil {
		return "", err
	}
	return out.ID, nil
}

// deleteApiKey revokes a key. The caller authenticates with the key itself,
// because Immich only lets a key be deleted by the account that owns it.
func (a *immichAPI) deleteApiKey(ctx context.Context, key, keyID string) error {
	return a.cl.DELETE("/api/api-keys/"+keyID).
		Header("x-api-key", key).
		NoRetry().
		Timeout(15 * time.Second).
		OK(http.StatusNoContent).
		Exec(ctx)
}
