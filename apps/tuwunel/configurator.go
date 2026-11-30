// SPDX-License-Identifier: AGPL-3.0-only

package tuwunel

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/pkg/managedfile"
)

// appName is the catalog id; nodeName is this app's graph node and container name.
const (
	appName  = "tuwunel"
	nodeName = "apps-tuwunel"
)

// botLocalpart is the account Bloud mints and hands to consumers. It is a bot
// account rather than a person's: it exists so an agent can be reached, and nobody
// signs into it interactively.
const botLocalpart = "bloud-bot"

// botDisplayName is the name a person sees for the bot in a client. It is not the
// localpart: a Matrix user ID cannot hold a space, and the name on screen can.
const botDisplayName = "bloud bot"

// matrixBotContract is the contract this app provides. Both of its runtime values,
// the bot's own ID and the allowlist, are published under it.
const matrixBotContract = "matrixBot"

// authentikAppName is the identity provider whose account list names Bloud's admins.
const authentikAppName = "authentik"

// defaultPort is the app's own client-server port, matching metadata.yaml's `port`.
const defaultPort = 8008

// errNoAddress stops the pass when there is nothing to freeze a server_name from.
// Starting anyway would let the server mint ids under a name Bloud never chose, and
// that name cannot be taken back.
var errNoAddress = errors.New("no public address is configured yet, so the homeserver has no server_name")

type Configurator struct {
	configurator.Base
	logger  *slog.Logger
	api     *tuwunelAPI
	http    configurator.HTTPFactory
	secrets configurator.AppSecretsProvider
}

func NewConfigurator(port int, deps configurator.Deps) *Configurator {
	c := &Configurator{
		Base:    configurator.NewBase(port, defaultPort, nodeName),
		logger:  configurator.AppLogger(deps.Logger, appName),
		http:    deps.HTTP,
		secrets: deps.Secrets,
	}
	if deps.HTTP != nil {
		c.api = newAPI(deps.HTTP, c.BaseURLFn())
	}
	return c
}

// Name is the node this configurator owns.
func (c *Configurator) Name() string { return nodeName }

// PreStart writes the configuration the container reads at boot.
//
// Tuwunel has no config reload, so everything it needs must be on disk before it
// starts, and a change means a recreate. Invariant 2 runs this on every pass, which
// is what lets a later address change or a later-installed identity provider reach
// the file.
func (c *Configurator) PreStart(_ context.Context, state *configurator.AppState) (configurator.PreStartResult, error) {
	paths := pathsFor(state)
	baseURL := state.AppExternalURL(appName)
	serverName, err := freezeServerName(paths, hostOf(baseURL), func(live, frozen string) {
		c.logger.Warn("the homeserver address no longer matches its server_name; every Matrix id on this "+
			"server keeps the frozen name, because a Matrix id cannot be renamed",
			"server_name", frozen, "address", live)
	})
	if err != nil {
		return configurator.NoRestart(), err
	}
	if serverName == "" {
		return configurator.NoRestart(), errNoAddress
	}
	if _, err := registrationSharedSecret(paths); err != nil {
		return configurator.NoRestart(), err
	}
	oidc := oidcFor(state, baseURL)
	if oidc != nil {
		if err := writeOIDCSecret(paths, oidc.ClientSecret); err != nil {
			return configurator.NoRestart(), err
		}
	}

	content := renderConfig(serverName, oidc)
	changed, err := managedfile.Write(filepath.Join(paths.configDir, configFileName),
		[]byte(content), managedfile.ModeHostOnly)
	if err != nil {
		return configurator.NoRestart(), err
	}
	if changed {
		c.logger.Info("wrote the homeserver configuration", "server_name", serverName,
			"oidc", oidc != nil)
	}
	return configurator.RestartIf(changed, "homeserver configuration rewritten"), nil
}

// PostStart registers the bot and publishes what the contract carries.
func (c *Configurator) PostStart(ctx context.Context, state *configurator.AppState) error {
	if c.api == nil {
		c.logger.Warn("no HTTP client available; the Matrix bot is not registered yet")
		return nil
	}
	if c.secrets == nil {
		c.logger.Warn("no secrets provider available; the Matrix bot is not registered yet")
		return nil
	}
	paths := pathsFor(state)
	sharedSecret, err := registrationSharedSecret(paths)
	if err != nil {
		return err
	}
	botPassword, err := c.secrets.GenerateAppAdminPassword(appName)
	if err != nil {
		return err
	}

	bot, err := c.bot(ctx, sharedSecret, botPassword)
	if err != nil {
		return err
	}
	if err := c.secrets.SetAppSecret(appName, "accessToken", bot.AccessToken); err != nil {
		return err
	}
	if err := c.secrets.SetAppContractValue(appName, matrixBotContract, "bot", bot.UserID); err != nil {
		return err
	}
	if err := c.nameBot(ctx, bot); err != nil {
		return err
	}
	c.logger.Info("published the Matrix bot", "bot", bot.UserID)
	return c.publishAllowedUsers(ctx, state, storedServerName(paths))
}

// nameBot writes the name the bot shows in a client. Tuwunel names a new account
// from its localpart, and an account Bloud registered before this name existed
// keeps the old one, so the name is written on every pass rather than trusted to
// registration. The read first keeps a steady-state pass a read, as invariant 2 asks.
func (c *Configurator) nameBot(ctx context.Context, bot botAccount) error {
	if name, err := c.api.displayName(ctx, bot.UserID); err == nil && name == botDisplayName {
		return nil
	}
	return c.api.setDisplayName(ctx, bot.AccessToken, bot.UserID, botDisplayName)
}

// bot returns a working account and token, reusing the token Bloud stored when it
// still works. A fresh login on every pass would mint a new device each time, and
// the operator would watch devices pile up in their client.
func (c *Configurator) bot(ctx context.Context, sharedSecret, botPassword string) (botAccount, error) {
	if stored := c.secrets.GetAppSecret(appName, "accessToken"); stored != "" {
		if userID, err := c.api.whoami(ctx, stored); err == nil && userID != "" {
			return botAccount{UserID: userID, AccessToken: stored}, nil
		}
	}
	if account, err := c.api.login(ctx, botLocalpart, botPassword); err == nil && account.AccessToken != "" {
		return account, nil
	}
	return c.api.registerBot(ctx, sharedSecret, botLocalpart, botPassword, false)
}

// oidcFor builds the identity provider block from what Bloud's own provider issued.
// The callback URL is not free-form: Tuwunel requires the path to carry the client
// id, and metadata.yaml declares that path so Bloud registers the redirect.
func oidcFor(state *configurator.AppState, baseURL string) *oidcProvider {
	if state == nil || !state.SSOEnabled || state.OIDC == nil || state.OIDC.ClientID == "" {
		return nil
	}
	callback := state.OIDC.RedirectURI
	if callback == "" {
		callback = strings.TrimRight(baseURL, "/") +
			"/_matrix/client/unstable/login/sso/callback/" + state.OIDC.ClientID
	}
	return &oidcProvider{
		ClientID:     state.OIDC.ClientID,
		ClientSecret: state.OIDC.ClientSecret,
		IssuerURL:    state.OIDC.IssuerURL,
		CallbackURL:  callback,
	}
}

// hostOf returns the hostname a base URL names, which is what a server_name is.
func hostOf(baseURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return ""
	}
	return parsed.Hostname()
}
