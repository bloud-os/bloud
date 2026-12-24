// SPDX-License-Identifier: AGPL-3.0-only

package sso

import (
	"context"

	"github.com/bloud-os/bloud/pkg/authentik"
)

// GetLDAPOutpostToken queries Authentik API to get the auto-generated LDAP outpost token.
// Authentik auto-generates a token with identifier "ak-outpost-{uuid}-api" when an outpost is created.
// The Authentik client owns the outpost and token lookups, so this helper only supplies the connection.
func (g *BlueprintGenerator) GetLDAPOutpostToken(ctx context.Context, authentikURL, apiToken string) (string, error) {
	return authentik.NewClient(authentikURL, apiToken).GetLDAPOutpostToken(ctx)
}
