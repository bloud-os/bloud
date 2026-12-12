// SPDX-License-Identifier: AGPL-3.0-only

package immich

import (
	"context"
	"fmt"
)

// The companion API key: an Immich API key that Bloud mints from the internal
// admin account, so a machine companion (the immich-mcp wrapper today) can
// call the Immich API without holding the admin password.
//
// Immich has a REST endpoint for this: POST /api/api-keys mints a key for the
// session user, and the secret is returned exactly once. The key appears in the
// admin's API Keys screen, which is the revocation path.
//
// The key is minted once and reused: a mint per pass would leave a new row on
// the admin's key list every reconciliation cycle. A stored key that stopped
// being accepted is replaced. See INTEGRATION.md for the full rules.
const (
	// companionKeySecret is the secret name published to consumers. It is the
	// `appApi` contract's secret name, not an Immich term: the contract
	// carries one credential and calls it `password`.
	companionKeySecret = "password"

	// companionKeyName is what the key is labelled as in Immich's API Keys
	// screen. An operator should be able to tell which integration holds the
	// key and delete it by hand.
	companionKeyName = "Bloud immich-mcp"
)

// companionKeyPermissions is the permission set the key carries. "all" is
// Immich's own recommendation for a first key, and the companion's tool
// surface spans the whole API, so a narrower set would be a list to keep
// in step with the companion's next release rather than a boundary anyone
// drew. The key stays revocable, which is the boundary that matters.
var companionKeyPermissions = []string{"all"}

// ensureCompanionKey returns the API key published to companion consumers,
// minting one only when none is stored or the stored one has stopped working.
//
// It is called from PostStart, where the server is already answering and the
// bootstrap admin's session token is in hand. A failure is the caller's to
// weigh: the key is only useful to a consumer, so an Immich install with no
// companion must not fail its own install over one.
func (c *Configurator) ensureCompanionKey(ctx context.Context, sessionToken string) (string, error) {
	if c.secrets == nil {
		return "", fmt.Errorf("no secrets provider available to store the Immich companion key")
	}
	if c.api == nil {
		return "", fmt.Errorf("no API client available to mint the Immich companion key")
	}

	if stored := c.secrets.GetAppSecret(appName, companionKeySecret); stored != "" {
		valid, err := c.api.apiKeyValid(ctx, stored)
		if err != nil {
			// Inconclusive: keep the key rather than minting a replacement
			// for every pass while Immich is briefly unreachable.
			c.logger.Warn("could not verify the stored Immich companion key; keeping it", "error", err)
			return stored, nil
		}
		if valid {
			return stored, nil
		}
		c.logger.Info("stored Immich companion key is no longer accepted; minting a new one")
	}

	if sessionToken == "" {
		return "", fmt.Errorf("no verified Immich admin session to mint the companion key with")
	}
	_, secret, err := c.api.createApiKey(ctx, sessionToken, companionKeyName, companionKeyPermissions)
	if err != nil {
		return "", err
	}
	if err := c.secrets.SetAppSecret(appName, companionKeySecret, secret); err != nil {
		return "", fmt.Errorf("failed to publish the Immich companion key: %w", err)
	}
	c.logger.Info("minted an Immich companion API key", "name", companionKeyName)
	return secret, nil
}
