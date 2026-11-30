// SPDX-License-Identifier: AGPL-3.0-only

package forgejo

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/bloud-os/bloud/pkg/configurator"
)

// authSourceName is the Forgejo authentication source Bloud owns. It is also the
// path segment of Forgejo's OIDC callback URL (/user/oauth2/<name>/callback), so
// it has to match sso.callbackPath in metadata.yaml.
const authSourceName = "bloud"

// oidcScopes is the scope list sent to the provider. Forgejo reads its profile
// fields out of these, and Bloud's provider publishes preferred_username, email,
// and name under them.
const oidcScopes = "openid profile email"

// The values the CLI needs travel in the exec environment, not in the command
// line. A failing exec reports the command it ran, and that report reaches the
// log, so a credential in argv is a credential in the log.
const (
	envClientID     = "BLOUD_FJ_CLIENT_ID"
	envClientSecret = "BLOUD_FJ_CLIENT_SECRET" //nolint:gosec // the name of an env var, not a secret
	envDiscovery    = "BLOUD_FJ_DISCOVERY_URL"
	envAuthID       = "BLOUD_FJ_AUTH_ID"
)

// authSourceFlags are the settings of the Bloud sign-in, shared by the create and
// the update call. Every value is either a constant or a $VAR the container's
// shell expands.
//
// --group-claim-name and --admin-group are what make a Bloud admin a Forgejo
// admin: the provider puts bloud_role in every ID token, and Forgejo compares it
// against admin-group. Forgejo accepts a string or a list there, so the claim
// needs no reshaping on the way through the provider.
const authSourceFlags = "--name '" + authSourceName + "'" +
	" --provider openidConnect" +
	" --key \"$" + envClientID + "\"" +
	" --secret \"$" + envClientSecret + "\"" +
	" --auto-discover-url \"$" + envDiscovery + "\"" +
	" --scopes '" + oidcScopes + "'" +
	" --group-claim-name " + configurator.RoleClaimName +
	" --admin-group " + configurator.RoleAdmin

// ensureAuthSource makes the Bloud identity provider a Forgejo sign-in option,
// creating the source the first time and updating it after.
//
// It always writes, because Forgejo offers no way to read a source back: `admin
// auth list` names the sources and nothing else, and the configuration lives in a
// column the CLI never prints. Re-applying the same settings is the only diff
// available, and it costs one extra CLI call per pass.
func (c *Configurator) ensureAuthSource(ctx context.Context, oidc *configurator.OIDCOutput) error {
	if c.deps.Runtime.Exec == nil {
		return fmt.Errorf("forgejo: no container exec available (no host runtime wired)")
	}

	id, found, err := c.findAuthSource(ctx)
	if err != nil {
		return err
	}

	env := map[string]string{
		envClientID:     oidc.ClientID,
		envClientSecret: oidc.ClientSecret,
		envDiscovery:    discoveryURL(oidc.IssuerURL),
		envAuthID:       id,
	}
	if _, err := c.deps.Runtime.Exec(ctx, nodeName, env, authSourceCommand(found)); err != nil {
		return fmt.Errorf("forgejo: configure the %s sign-in: %w", authSourceName, err)
	}
	c.logger.Info("configured the Forgejo Bloud sign-in", "source", authSourceName, "created", !found)
	return nil
}

// authSourceCommand builds the CLI call. The update form takes the source's id
// rather than its name, and the id arrives through the environment like every
// other value.
func authSourceCommand(found bool) []string {
	if found {
		return []string{"sh", "-c", `forgejo admin auth update-oauth --id "$` + envAuthID + `" ` + authSourceFlags}
	}
	return []string{"sh", "-c", "forgejo admin auth add-oauth " + authSourceFlags}
}

// discoveryURL turns an issuer URL into its OpenID configuration document.
// Forgejo fetches it to build the provider and refuses a source whose issuer does
// not answer, so the issuer has to be reachable from inside the container.
func discoveryURL(issuer string) string {
	return strings.TrimSuffix(issuer, "/") + "/.well-known/openid-configuration"
}

// findAuthSource reports the id of the Bloud source, or whether it is absent.
func (c *Configurator) findAuthSource(ctx context.Context) (string, bool, error) {
	out, err := c.deps.Runtime.Exec(ctx, nodeName, nil, []string{"forgejo", "admin", "auth", "list"})
	if err != nil {
		return "", false, fmt.Errorf("forgejo: list the sign-in sources: %w", err)
	}
	id, found := findAuthSourceID(string(out))
	return id, found, nil
}

// findAuthSourceID picks the Bloud source out of `forgejo admin auth list`.
//
// The exec stream carries the app's own log lines beside the table, so a row
// counts only when its first field is a number and its second is the name.
func findAuthSourceID(out string) (string, bool) {
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[1] != authSourceName {
			continue
		}
		if _, err := strconv.ParseInt(fields[0], 10, 64); err != nil {
			continue
		}
		return fields[0], true
	}
	return "", false
}
