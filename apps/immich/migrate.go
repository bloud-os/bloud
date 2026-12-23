// SPDX-License-Identifier: AGPL-3.0-only

package immich

import (
	"context"
	"net/http"
	"strings"

	"github.com/bloud-os/bloud/pkg/appclient"
)

// The legacy-admin migration: an install created before the bootstrap admin
// carried the operator email keeps its admin at the synthetic address, and
// the companion key minted from that session belongs to an account that owns
// no photos, so the Immich MCP tools see an empty library. migrateLegacyAdmin
// converges the key onto the account that carries the operator email, in one
// idempotent behavior: adopt the synthetic admin by changing its email when
// no account holds the operator address, or converge the account that holds
// it. Nothing here deletes a user, a photo, or any other user data.
// INTEGRATION.md carries the full rules and the upgrade story.

// legacyAdminMarker is the app secret that records the migration as done.
// It is not a contract secret and no consumer reads it; it stays private to
// this app. Uninstall deletes every app secret, so a reinstall starts clean.
const legacyAdminMarker = "legacyAdminMigrated"

// migrationResult is what one migration pass reports. The token is a verified
// session for the account that should own the companion key, empty when
// there is no session to hand over. Done says the migration has nothing left
// to do and the marker may be set; a false Done leaves it unset so the next
// reconciliation pass retries.
type migrationResult struct {
	token string
	done  bool
}

// migrateLegacyAdmin converges an install whose bootstrap admin predates the
// operator email. It is called from PostStart only when the bootstrap did not
// produce a verified session, or when the marker is missing, and it never
// fails the node: an install whose migration cannot run yet stays usable for
// SSO users, and the next pass retries.
func (c *Configurator) migrateLegacyAdmin(ctx context.Context) migrationResult {
	// Without an operator email there is no address to converge onto, and a
	// bootstrap admin already at the fallback address is the state the
	// migration exists to replace, not a legacy one.
	if c.adminEmail == "" || c.adminEmail == fallbackAdminEmail {
		return migrationResult{done: true}
	}

	password, err := c.secrets.GenerateAppAdminPassword(appName)
	if err != nil {
		c.logger.Warn("legacy Immich admin migration: could not read the bootstrap password", "error", err)
		return migrationResult{}
	}

	// The synthetic admin is the only account the stored password opens on a
	// legacy install. A 401 means there is nothing legacy to migrate (a fresh
	// install, or an admin whose password is no longer the stored one); any
	// other failure is worth a retry.
	adminToken, err := c.api.login(ctx, fallbackAdminEmail, password)
	if err != nil {
		if appclient.StatusOf(err) == http.StatusUnauthorized {
			c.logger.Info("no legacy Immich bootstrap admin at the synthetic address; nothing to migrate",
				"email", fallbackAdminEmail)
			return migrationResult{done: true}
		}
		c.logger.Warn("legacy Immich admin migration: signing in as the synthetic admin failed", "error", err)
		return migrationResult{}
	}

	users, err := c.api.listAdminUsers(ctx, adminToken)
	if err != nil {
		c.logger.Warn("legacy Immich admin migration: listing users failed", "error", err)
		return migrationResult{}
	}

	for _, user := range users {
		if strings.EqualFold(user.Email, c.adminEmail) {
			return c.convergeLegacyAdmin(ctx, adminToken, password, user)
		}
	}

	adopted, err := c.api.setMyEmail(ctx, adminToken, c.adminEmail)
	if err != nil {
		c.logger.Warn("legacy Immich admin migration: changing the admin email failed", "error", err)
		return migrationResult{}
	}
	if !adopted {
		// The address became taken between the list and the change. The next
		// pass sees the account in the list and converges it.
		c.logger.Warn("legacy Immich admin migration: the operator email is held by another account; the next pass converges it",
			"email", c.adminEmail)
		return migrationResult{}
	}

	// The adopted account answers to the operator email now. A session for it
	// is what the companion key step needs when no key is stored yet.
	token, err := c.api.login(ctx, c.adminEmail, password)
	if err != nil {
		c.logger.Warn("legacy Immich admin migration: verifying the adopted admin failed", "error", err)
		return migrationResult{}
	}
	c.logger.Info("adopted the legacy Immich bootstrap admin onto the operator email", "email", c.adminEmail)
	return migrationResult{token: token, done: true}
}

// convergeLegacyAdmin makes the account that already holds the operator
// email the owner of the companion key. The account keeps its email, its
// OAuth id, and its library; it gains the bootstrap password so the session
// the key needs can exist, and the key is minted from that session.
func (c *Configurator) convergeLegacyAdmin(ctx context.Context, adminToken, password string, operatorUser adminUser) migrationResult {
	if err := c.api.setUserPassword(ctx, adminToken, operatorUser.ID, password); err != nil {
		c.logger.Warn("legacy Immich admin migration: setting the password on the operator account failed",
			"email", c.adminEmail, "error", err)
		return migrationResult{}
	}

	token, err := c.api.login(ctx, c.adminEmail, password)
	if err != nil {
		c.logger.Warn("legacy Immich admin migration: signing in as the operator account failed",
			"email", c.adminEmail, "error", err)
		return migrationResult{}
	}

	// Mint the replacement key before anything else is recorded. A failure
	// here must leave the marker unset: the password is already set, so the
	// bootstrap fast path succeeds on later passes, and the absent marker is
	// the only thing that brings the migration back to replace the key.
	oldKey := c.secrets.GetAppSecret(appName, companionKeySecret)
	_, secret, err := c.api.createApiKey(ctx, token)
	if err != nil {
		c.logger.Warn("legacy Immich admin migration: minting the companion key for the operator account failed",
			"error", err)
		return migrationResult{}
	}
	if err := c.secrets.SetAppSecret(appName, companionKeySecret, secret); err != nil {
		c.logger.Warn("legacy Immich admin migration: storing the companion key failed", "error", err)
		return migrationResult{}
	}

	// Revoke the key the synthetic admin held, so no valid credential is left
	// on an account that owns no photos. Best effort: the replacement key is
	// already stored, and a failed revoke must not rerun this branch, which
	// would mint a second key.
	if oldKey != "" {
		c.revokeKey(ctx, oldKey)
	}

	c.logger.Info("converged the legacy Immich companion key onto the operator account", "email", c.adminEmail)
	return migrationResult{token: token, done: true}
}

// revokeKey deletes a companion key through the API, authenticated with the
// key itself. It reports through the log only; the caller has already stored
// the replacement.
func (c *Configurator) revokeKey(ctx context.Context, key string) {
	id, err := c.api.apiKeyID(ctx, key)
	if err != nil {
		c.logger.Warn("legacy Immich admin migration: could not look up the old companion key to revoke it", "error", err)
		return
	}
	if err := c.api.deleteApiKey(ctx, key, id); err != nil {
		c.logger.Warn("legacy Immich admin migration: could not revoke the old companion key", "error", err)
	}
}
