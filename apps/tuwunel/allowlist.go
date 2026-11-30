// SPDX-License-Identifier: AGPL-3.0-only

package tuwunel

import (
	"context"
	"sort"
	"strings"

	"github.com/bloud-os/bloud/pkg/authentik"
	"github.com/bloud-os/bloud/pkg/bindings"
	"github.com/bloud-os/bloud/pkg/configurator"
)

// publishAllowedUsers publishes the Matrix IDs allowed to drive a consumer's agent.
//
// The homeserver does not own that decision. Which accounts exist is the server's
// business; which accounts may operate an agent that holds the operator's tools is
// Bloud's, and the contract is only the wire that carries the difference. So the
// answer comes from Bloud's own grant, read live through the `sso` contract, and the
// server is asked only whether the resulting ID names an account.
//
// A directory that cannot be read leaves the last published value in place. An outage
// of the identity provider is not a reason to lock every admin out of the agent, and
// the next pass retries.
func (c *Configurator) publishAllowedUsers(ctx context.Context, state *configurator.AppState, serverName string) error {
	if serverName == "" {
		// PreStart freezes the name before the container starts, so an empty value here
		// means the node never got that far. Nothing on the server has a name to match.
		return nil
	}
	idp, bound := identityProvider(state)
	if !bound {
		c.logger.Info("matrix allowlist: no identity provider is bound, so the allowlist keeps its last value")
		return nil
	}
	// LocalURL, not BaseURL: this call is made by the host-agent process, which is
	// not on the app's container network, while the provider's port is published to
	// the host.
	ak := authentik.NewClient(idp.LocalURL, idp.APIToken.String())
	if c.http != nil {
		ak = ak.WithClientFactory(c.http)
	}
	users, err := ak.ListUsers(ctx)
	if err != nil {
		c.logger.Warn("matrix allowlist: could not read the identity provider's accounts; the allowlist keeps its last value",
			"provider", idp.App, "err", err)
		return nil
	}

	ids, waiting, err := allowedUserIDs(ctx, adminUsernames(users), serverName, c.api.userExists)
	if err != nil {
		c.logger.Warn("matrix allowlist: could not check the accounts against the homeserver; the allowlist keeps its last value",
			"server_name", serverName, "err", err)
		return nil
	}
	if len(waiting) > 0 {
		// Not an error: a Bloud admin gets a Matrix account the first time she signs
		// in through Bloud, and this pass runs again on its own.
		c.logger.Info("matrix allowlist: these Bloud admins have no Matrix account yet, so they cannot drive the agent yet",
			"accounts", strings.Join(waiting, ", "))
	}
	if len(ids) == 0 {
		// A consumer reads an empty allowlist as "do not enable the platform", which
		// is the right reading of an instance where nobody has signed in yet.
		c.logger.Warn("matrix allowlist: no Bloud admin has a Matrix account on this server yet, "+
			"so no consumer can enable its chat gateway until one signs in", "server_name", serverName)
	}

	csv := strings.Join(ids, ",")
	if c.secrets.GetAppContractValue(appName, matrixBotContract, "allowedUsers") == csv {
		return nil
	}
	if err := c.secrets.SetAppContractValue(appName, matrixBotContract, "allowedUsers", csv); err != nil {
		return err
	}
	c.logger.Info("published the matrix allowlist", "allowed", len(ids), "waiting", len(waiting))
	return nil
}

// allowedUserIDs turns the usernames that hold the grant into Matrix IDs, and keeps
// only the ones the homeserver answers for.
//
// A Matrix ID is `@localpart:server_name`, and the localpart is whatever the identity
// provider's claims produced. Bloud authors the email and role scope mappings, not
// the managed profile mapping that supplies the username, so the localpart is checked
// against the server rather than assumed. A wrong guess would lock an admin out of
// her own agent with nothing to show for it.
func allowedUserIDs(ctx context.Context, usernames []string, serverName string,
	exists func(context.Context, string) (bool, error)) (ids, waiting []string, err error) {
	for _, username := range usernames {
		// Tuwunel mints the localpart lowercased, verified on a live v1.9.4 server.
		id := "@" + strings.ToLower(username) + ":" + serverName
		ok, err := exists(ctx, id)
		if err != nil {
			return nil, nil, err
		}
		if ok {
			ids = append(ids, id)
			continue
		}
		waiting = append(waiting, username)
	}
	// Sorted so a pass that changed nothing produces the same bytes as the last one.
	sort.Strings(ids)
	sort.Strings(waiting)
	return ids, waiting, nil
}

// adminUsernames picks the accounts that hold Bloud's admin grant out of the
// directory's list. `IsAdmin` is membership of the identity provider's admins group,
// which is the group Bloud adds an operator to. An inactive account is not a person,
// and a blank username cannot name one.
func adminUsernames(users []authentik.ManagedUserInfo) []string {
	names := make([]string, 0, len(users))
	seen := make(map[string]bool, len(users))
	for _, u := range users {
		name := strings.TrimSpace(u.Username)
		if !u.IsAdmin || !u.IsActive || name == "" || seen[strings.ToLower(name)] {
			continue
		}
		seen[strings.ToLower(name)] = true
		names = append(names, name)
	}
	return names
}

// identityProvider returns the resolved `sso` binding that carries an API token,
// which is the directory of Bloud's own accounts. The bool separates "there is no
// identity provider" from "the directory is empty".
func identityProvider(state *configurator.AppState) (bindings.SSOBinding, bool) {
	if state == nil {
		return bindings.SSOBinding{}, false
	}
	for _, s := range state.Integrations.SSO {
		if s.App == authentikAppName && s.APIToken.Published() {
			return s, true
		}
	}
	return bindings.SSOBinding{}, false
}
