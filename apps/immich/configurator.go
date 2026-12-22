// SPDX-License-Identifier: AGPL-3.0-only

package immich

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/bloud-os/bloud/pkg/bootstrap"
	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/pkg/managedfile"
)

const appName = "immich"

// bootstrapAdmin is the internal-only admin account the configurator creates
// so the server is "initialized" (login page instead of the first-admin
// registration page). End users authenticate via SSO; this account is never
// exposed and its password is not shared.
const (
	bootstrapAdminEmail = "bloud-admin@localhost"
	bootstrapAdminName  = "Bloud Admin"
)

// configFileName is the Immich config file written in PreStart and mounted
// into the server container at /config/immich/immich-config.yaml.
const configFileName = "immich-config.yaml"

// mountFolders are Immich's system-integrity check folders (the values of
// the server's StorageFolder enum, v3.1.x).
var mountFolders = []string{"thumbs", "upload", "backups", "library", "profile", "encoded-video"}

// Configurator handles Immich configuration: it writes the OAuth config file
// before the server starts (PreStart) and bootstraps the server admin after
// it starts (PostStart) so SSO login is possible from the first boot.
type Configurator struct {
	configurator.Base
	secrets  configurator.AppSecretsProvider
	settings configurator.SettingsReader
	logger   *slog.Logger
	api      *immichAPI
}

// nodeName is this app's graph node and container name; see NodeLifecycle.Name.
const nodeName = "apps-immich-server"

// mlNodeName is the machine learning node's graph and container name. The
// server dials it by that name on the app's internal network.
//
// Immich cannot guess it. The server's own default is
// http://immich-machine-learning:3003, which names the service in Immich's
// upstream compose file, not the container Bloud creates. Left to the default,
// the name does not resolve, every machine learning job fails, and no model is
// ever downloaded into the cache volume. See INTEGRATION.md.
const mlNodeName = "apps-immich-ml"

// mlPort is the port the machine learning image listens on. Immich reads no
// config key for it, so the address Bloud writes must carry it literally.
const mlPort = 3003

// defaultPort is the app's own web port, the value the constructor uses
// when registration passes 0. It matches metadata.yaml's `port`.
const defaultPort = 2283

// operatorKeySetting is the settings key holding the operator's Immich API
// key, the one created from the account that owns the photos. It mirrors
// store.SettingImmichAPIKey in the host-agent module, which this module
// cannot import (invariant 14: the app SDK and the apps module stay free of
// host-agent internals).
const operatorKeySetting = "immich_api_key"

// NewConfigurator creates a new Immich configurator from the host Deps.
func NewConfigurator(port int, deps configurator.Deps) *Configurator {
	c := &Configurator{
		Base:     configurator.NewBase(port, defaultPort, nodeName),
		secrets:  deps.Secrets,
		settings: deps.Settings,
		logger:   configurator.AppLogger(deps.Logger, appName),
	}
	if deps.HTTP != nil {
		c.api = newAPI(deps.HTTP, c.BaseURLFn())
	}
	return c
}

// PreStart writes the Immich config file, then returns configChanged=true when
// the file content changed so the orchestrator recreates the container.
//
// The file is always written. Immich reads IMMICH_CONFIG_FILE unconditionally
// (metadata.yaml sets it for every install), so a pass that skipped the write
// would point the server at a file that does not exist. The OAuth section is the
// part that depends on SSO; the machine learning section is not.
func (c *Configurator) PreStart(_ context.Context, state *configurator.AppState) (configurator.PreStartResult, error) {
	// Immich v3.1 crash-loops at startup when a .immich mount marker is
	// missing: the startup check only re-verifies (reads) markers whose pass
	// was already recorded in its database and never recreates missing ones.
	// Ensure them here: PreStart runs on every reconciliation cycle, so
	// this is idempotent and self-healing after any data-dir wipe.
	if err := ensureMountMarkers(state.DataPath, c.logger); err != nil {
		return configurator.NoRestart(), err
	}

	dir := filepath.Join(state.DataPath, "config")
	path := filepath.Join(dir, configFileName)
	content := renderConfigFile(state.OIDC)

	changed, err := managedfile.Write(path, []byte(content), managedfile.ModeSharedConfig)
	if err != nil {
		return configurator.NoRestart(), fmt.Errorf("writing config file: %w", err)
	}
	if changed {
		c.logger.Info("wrote Immich config file", "path", path)
	}
	return configurator.RestartIf(changed, "Immich config rewritten"), nil
}

// PostStart bootstraps the server admin. Immich shows a first-admin
// registration page until an admin exists, so SSO login would be unreachable
// without this step. The sequence and the failure policy live in
// pkg/bootstrap; this only maps them onto Immich's API, after the server is
// reachable. With a verified admin session it also mints the companion API
// key a machine companion authenticates with (companion.go); that step is a
// warning, not a failure, because the key serves consumers and nothing here.
func (c *Configurator) PostStart(ctx context.Context, _ *configurator.AppState) error {
	if err := c.api.waitServer(ctx); err != nil {
		return fmt.Errorf("waiting for immich server: %w", err)
	}

	token, _, err := bootstrap.Ensure(ctx, c.logger, appName, c.secrets,
		bootstrap.Account{FullName: bootstrapAdminName, Email: bootstrapAdminEmail},
		bootstrap.Ops{
			Login: func(ctx context.Context, acct bootstrap.Account, password string) (string, error) {
				return c.api.login(ctx, acct.Email, password)
			},
			Create: func(ctx context.Context, acct bootstrap.Account, password string) error {
				return c.api.createAdmin(ctx, acct.FullName, acct.Email, password)
			},
		})
	if err != nil {
		return err
	}

	// The token is empty when the admin account could not be verified: the
	// bootstrap policy reports that as a retry, not a failure, and there is no
	// session to mint a key with. The next reconciliation pass retries both.
	if _, err := c.ensureCompanionKey(ctx, token); err != nil {
		c.logger.Warn("the Immich companion key is not available yet; a consumer that needs it stays unresolved", "error", err)
	} else {
		c.warnIfNoOperatorKey()
	}
	return nil
}

// warnIfNoOperatorKey logs why the asset tools see an empty library when no
// operator key is stored. The minted companion key belongs to the internal
// bootstrap admin, an account that never signs in and owns no photos, and
// Immich scopes asset reads to the requesting user. There is no admin bypass:
// only a key created from the account that owns the photos sees the library,
// and only that account's own session can create one. The warning names the
// repair: save an operator key in Settings.
func (c *Configurator) warnIfNoOperatorKey() {
	if c.settings == nil {
		return
	}
	key, err := c.settings.Get(operatorKeySetting)
	if err != nil {
		c.logger.Warn("could not read the operator Immich API key setting", "error", err)
		return
	}
	if key == "" {
		c.logger.Warn("no operator Immich API key is stored: the bootstrap admin owns no assets, " +
			"so the asset tools see an empty library until an operator key is saved in Settings " +
			"(Immich -> Account Settings -> API Keys, from the account that owns the photos)")
	}
}

// ensureMountMarkers creates the upload subfolders and .immich marker files
// when absent (Immich writes the current timestamp into the marker; any
// content satisfies its read-back verification).
func ensureMountMarkers(dataPath string, logger *slog.Logger) error {
	for _, folder := range mountFolders {
		dir := filepath.Join(dataPath, "upload", folder)
		if err := os.MkdirAll(dir, 0755); err != nil {
			return fmt.Errorf("creating mount folder %s: %w", folder, err)
		}
		marker := filepath.Join(dir, ".immich")
		if _, err := os.Stat(marker); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			return fmt.Errorf("checking mount marker %s: %w", marker, err)
		}
		//nolint:forbidigo // create-only-if-absent marker; managedfile.Write
		// compares content and would rewrite (and report a change) every pass.
		if err := os.WriteFile(marker, []byte(strconv.FormatInt(time.Now().UnixMilli(), 10)), 0644); err != nil {
			return fmt.Errorf("writing mount marker %s: %w", marker, err)
		}
		logger.Info("created Immich mount marker", "folder", folder, "path", marker)
	}
	return nil
}

// --- Config file ---

// configHeader is the first two lines of every file this writes. Immich reads
// them as comments.
const configHeader = `# Generated by Bloud - DO NOT EDIT MANUALLY
# Managed by the Bloud host agent (immich configurator).
`

// renderConfigFile renders the Immich YAML config file. Only keys that
// override defaults are set; Immich merges the file over its built-in defaults.
// A nil oidc means no identity provider is wired, and the file then carries the
// machine learning wiring and nothing else.
func renderConfigFile(oidc *configurator.OIDCOutput) string {
	machineLearning := fmt.Sprintf(`machineLearning:
  # Immich defaults this to http://immich-machine-learning:3003, the service
  # name in its own compose file. That host is not this container.
  urls: ["http://%s:%d"]
`, mlNodeName, mlPort)
	if oidc == nil {
		return configHeader + machineLearning
	}

	return configHeader + machineLearning + fmt.Sprintf(`oauth:
  enabled: true
  autoLaunch: true
  autoRegister: true
  # The issuer is served over plain HTTP in dev environments; openid-client
  # refuses insecure issuers unless this is enabled.
  allowInsecureRequests: true
  issuerUrl: %q
  clientId: %q
  clientSecret: %q
  scope: "openid email profile"
  # The default claim (preferred_username) collides with the bootstrap
  # admin, whose storage label is hardcoded to "admin". Derive the label
  # from the email instead so every SSO user gets a unique label.
  storageLabelClaim: email
  # The Immich admin flag follows the account's Bloud role. Every native-oidc
  # provider reports that role as "admin" or "user" in this claim, so an
  # operator who is an admin in Bloud is an admin in Immich after one sign-in.
  roleClaim: %q
# Password login stays at Immich's default (enabled). The companion API key
# mint authenticates as the internal admin over /api/auth/login, the only
# programmatic sign-in path Immich has. The internal admin is the only
# account with a password: SSO users are created by the provider and sign in
# through it.
`, oidc.IssuerURL, oidc.ClientID, oidc.ClientSecret, configurator.RoleClaimName)
}
