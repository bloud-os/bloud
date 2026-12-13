// SPDX-License-Identifier: AGPL-3.0-only

// Package arrmcp wires arr-mcp (bardesss/arr-mcp) into Bloud as an MCP tool
// server over the request and arr stack. The image serves MCP, a liveness
// endpoint and a config UI from one port, and reads its configuration from a
// mounted /config/config.yaml that Bloud writes in PreStart from the resolved
// contract bindings.
//
// The inbound side is authenticated. The listener requires a bearer named in
// the config as a sha256 hash, so Bloud generates one and publishes the
// plaintext as the `mcp` contract's httpToken. The config UI is claimed the
// same way: Bloud mints a password and writes its scrypt hash, and keeps the
// plaintext in its own store. The UI is locked, not handed over. Bloud owns
// the config file, but not every token in it: it rewrites only the bearer it
// mints and carries every other token over from disk as raw YAML nodes, and a
// rewrite that would drop a token logs the token's name.
package arrmcp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

	"github.com/bloud-os/bloud/apps/jellyfin"
	"github.com/bloud-os/bloud/apps/seerr"
	"github.com/bloud-os/bloud/pkg/appclient"
	"github.com/bloud-os/bloud/pkg/bindings"
	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/pkg/managedfile"
)

const (
	// appName is the catalog ID (and secrets/registry key) for this app.
	appName = "arr-mcp"
	// nodeName is the graph node and container name; see NodeLifecycle.Name.
	nodeName = "apps-arr-mcp"
	// defaultPort is the server's bind port and the host-published port. It
	// must match metadata.yaml's `port`. 6060 is the image's own default.
	defaultPort = 6060

	// configDir is the subdirectory of the app data tree mounted at /config in
	// the container, and configFileName the file the image reads there.
	configDir      = "config"
	configFileName = "config.yaml"

	// The image runs as a uid Bloud cannot set, so the mounted config dir must
	// be world-writable or the config UI's save cannot replace the file. Same
	// constraint and treatment as apps/seerr.
	configDirPerm = 0o777

	// The provider app ids this app's contracts name. The request manager is
	// what this app exists to serve; the Servarrs and the media server are
	// optional and wired only when installed.
	seerrAppName    = "seerr"
	jellyfinAppName = "jellyfin"
	radarrAppName   = "radarr"
	sonarrAppName   = "sonarr"
	lidarrAppName   = "lidarr"
	prowlarrAppName = "prowlarr"

	// jellyfinKeyName is the name the API key this app mints carries in
	// Jellyfin's own Security screen, so an operator can revoke the agent
	// without rotating the admin password.
	jellyfinKeyName = "arr-mcp"

	// configUIUsername is the account the config UI is claimed under. The
	// password is a published client credential; the username is a constant
	// because it is a label the operator must type, not a credential.
	configUIUsername = "bloud"

	// tokenName is the label arr-mcp's config UI shows for the bearer a
	// harness presents.
	tokenName = "bloud-hermes"

	// tokenTier is what that bearer may do. arr-mcp gates a write twice: the
	// token's tier, and a per-service permissions block (see
	// servicePermissions), and both must allow it. `write` grants the `safe`
	// tier, which is every mutation the service itself can undo: filing and
	// approving a request, adding a film, starting a search, monitoring, pausing
	// a download. It deliberately stops short of `destructive`, which is what
	// delete_media, delete_request, clean_queue and remove_queue_item need.
	//
	// This is a default, not a ceiling: the tier is one constant, and the audit
	// table records every write the agent makes under this token.
	tokenTier = "write"
)

// Configurator handles the arr-mcp node lifecycle: mint the credentials this
// app owns, write the config.yaml the container reads (PreStart), and verify
// the server is serving MCP to an authenticated client with healthy services
// behind it (PostStart).
type Configurator struct {
	configurator.Base
	secrets configurator.AppSecretsProvider
	clients configurator.HTTPFactory
	logger  *slog.Logger
	api     *mcpAPI
}

// NewConfigurator creates a new arr-mcp configurator from the host Deps.
func NewConfigurator(port int, deps configurator.Deps) *Configurator {
	c := &Configurator{
		Base:    configurator.NewBase(port, defaultPort, nodeName),
		secrets: deps.Secrets,
		clients: deps.HTTP,
		logger:  configurator.AppLogger(deps.Logger, appName),
	}
	if deps.HTTP != nil {
		c.api = newAPI(deps.HTTP, c.BaseURLFn())
	}
	return c
}

// PreStart writes the config.yaml the container reads. It carries the auth
// block (the bearer hash, the claimed UI account and its password hash) and
// one service block per resolved binding.
//
// The credentials are generated on the first pass and reused afterwards, so a
// restart does not invalidate the namespace a harness registered. The scrypt
// hash of the UI password is derived deterministically, so a steady-state
// resync writes the same bytes and reports no change rather than minting a
// fresh salt every pass.
//
// A binding that has not resolved yet is written as absent, never as an empty
// service block: the schema rejects a keyed service with no api_key, and an
// absent service is how the app tells "not wired" from "wired with nothing".
func (c *Configurator) PreStart(ctx context.Context, state *configurator.AppState) (configurator.PreStartResult, error) {
	dir := filepath.Join(state.DataPath, configDir)
	if err := os.MkdirAll(dir, configDirPerm); err != nil {
		return configurator.NoRestart(), fmt.Errorf("creating %s config directory: %w", appName, err)
	}
	if err := managedfile.EnsureWritable(dir, configDirPerm); err != nil {
		return configurator.NoRestart(), fmt.Errorf("making %s config directory writable: %w", appName, err)
	}

	bearer, err := c.ensureInboundToken()
	if err != nil {
		return configurator.NoRestart(), err
	}
	password, err := c.ensureUIPassword()
	if err != nil {
		return configurator.NoRestart(), err
	}

	// Tokens the operator minted in the config UI live only in this file, so
	// they are read back from disk and carried into the rewrite. A file that
	// cannot be parsed is not fatal: the rewrite proceeds, and the warn names
	// what the rewrite drops.
	foreign, diskNames, parseErr := readForeignTokens(filepath.Join(state.DataPath, configDir, configFileName))

	cfg, err := c.buildConfig(ctx, state, bearer, password, foreign)
	if err != nil {
		return configurator.NoRestart(), err
	}
	if parseErr != nil {
		c.logger.Warn("arr-mcp config on disk could not be read; the rewrite replaces it",
			"path", filepath.Join(state.DataPath, configDir, configFileName), "error", parseErr)
	}
	if dropped := tokenNames(diskNames, cfg.Auth.Tokens); len(dropped) > 0 {
		c.logger.Warn("arr-mcp config rewrite drops tokens the file carried",
			"tokens", dropped, "path", filepath.Join(state.DataPath, configDir, configFileName))
	}

	content, err := yaml.Marshal(cfg)
	if err != nil {
		return configurator.NoRestart(), fmt.Errorf("rendering %s config: %w", appName, err)
	}
	path := filepath.Join(state.DataPath, configDir, configFileName)
	// ModeSharedConfig, not ModeHostOnly: the container reads this file, so it
	// must be world-readable. The two live credentials it carries are hashes,
	// never the plaintext values Bloud publishes to consumers.
	result, err := configurator.WriteConfig(path, content, managedfile.ModeSharedConfig, "arr-mcp config rewritten")
	if err != nil {
		return configurator.NoRestart(), fmt.Errorf("writing %s config: %w", appName, err)
	}
	if result.RestartNeeded {
		c.logger.Info("wrote arr-mcp config", "path", path,
			"seerr", cfg.Services.Seerr != nil, "jellyfin", cfg.Services.Jellyfin != nil,
			"prowlarr", cfg.Services.Prowlarr != nil, "pvr", len(pvrBindings(state)))
	}
	return result, nil
}

// buildConfig assembles the config.yaml content from the resolved bindings
// plus the two credentials already minted. It is separate from PreStart so the
// per-binding wiring does not inflate PreStart's branch count.
//
// `foreign` are the token entries carried over from the file on disk: raw YAML
// nodes, re-emitted exactly as they were read. Bloud mints and owns only its
// own entry; everything else in the file belongs to the operator and survives
// the rewrite.
func (c *Configurator) buildConfig(ctx context.Context, state *configurator.AppState, bearer, password string, foreign []yaml.Node) (configFile, error) {
	cfg := configFile{
		Auth: configAuth{
			Username:        configUIUsername,
			AllowedHosts:    []string{},
			AllowTokenInURL: false,
			Tokens:          []yaml.Node{},
		},
		Services: configServices{},
	}
	if bearer != "" {
		cfg.Auth.Tokens = append(cfg.Auth.Tokens, tokenNode(configToken{Name: tokenName, Tier: tokenTier, Hash: sha256TokenHash(bearer)}))
	}
	cfg.Auth.Tokens = append(cfg.Auth.Tokens, foreign...)
	if password != "" {
		hash, err := scryptHash(password)
		if err != nil {
			return configFile{}, fmt.Errorf("hashing the %s config UI password: %w", appName, err)
		}
		cfg.Auth.PasswordHash = hash
	}
	if rm, ok := requestManagerBinding(state); ok {
		key, err := c.ensureSeerrAPIKey(ctx, rm)
		if err != nil {
			return configFile{}, fmt.Errorf("provisioning the %s Seerr API key: %w", appName, err)
		}
		cfg.Services.Seerr = &serviceConfig{URL: rm.BaseURL, APIKey: key, DefaultUser: rm.Username, Permissions: writableService()}
	}
	for _, pvr := range pvrBindings(state) {
		svc := &serviceConfig{URL: pvr.BaseURL, APIKey: pvr.APIKey.String(), Permissions: writableService()}
		switch pvr.App {
		case radarrAppName:
			cfg.Services.Radarr = svc
		case sonarrAppName:
			cfg.Services.Sonarr = svc
		case lidarrAppName:
			cfg.Services.Lidarr = svc
		}
	}
	if indexer, ok := prowlarrBinding(state); ok {
		cfg.Services.Prowlarr = &serviceConfig{URL: indexer.BaseURL, APIKey: indexer.APIKey.String(), Permissions: writableService()}
	}
	if server, ok := mediaServerBinding(state); ok {
		key, err := c.ensureJellyfinAPIKey(ctx, server)
		if err != nil {
			return configFile{}, fmt.Errorf("provisioning the %s Jellyfin API key: %w", appName, err)
		}
		// default_user is the account the agent acts as, and the only account
		// arr-mcp will answer for while allow_other_users is false. The
		// bootstrap admin the key was minted as is that account: it exists on
		// every provider (Bloud-booted or operator-registered), and it is the
		// identity the full-privilege key already carries.
		cfg.Services.Jellyfin = &serviceConfig{URL: server.BaseURL, APIKey: key, DefaultUser: server.AdminUsername, Permissions: writableService()}
	}
	return cfg, nil
}

// PostStart verifies the server is serving MCP to an authenticated client and
// that the services it was configured with are healthy, in that order because
// the second is only meaningful once the first holds.
//
// The handshake alone proves the config parsed and the bearer is enforced (a
// broken config answers 503 on /mcp in repair mode, and a missing or wrong
// bearer answers 401). It does not prove a service credential is correct: a
// wrong Seerr key parses fine and only shows up when a tool call reaches the
// service. stack_health is the tool that reports that, so the gate ends on it.
func (c *Configurator) PostStart(ctx context.Context, state *configurator.AppState) error {
	bearer := c.currentBearer()
	if err := c.api.waitServing(ctx, bearer); err != nil {
		c.announceIfUnreachable(err)
		return fmt.Errorf("waiting for the arr-mcp server: %w", err)
	}
	if err := c.api.waitStackHealthy(ctx, bearer); err != nil {
		c.announceIfUnreachable(err)
		return fmt.Errorf("asking arr-mcp to reach its services: %w", err)
	}
	c.logger.Info("arr-mcp is serving MCP with its services healthy")
	return nil
}

// announceIfUnreachable turns a connect-phase probe failure into a loud
// warning: the endpoint never answered at all, which is an infrastructure
// fault, and consumer tool calls will fail until it answers.
func (c *Configurator) announceIfUnreachable(err error) {
	var ue *appclient.UnreachableError
	if errors.As(err, &ue) {
		c.logger.Warn("the arr-mcp endpoint is not reachable; tool calls from consumers will fail until it answers",
			"url", ue.Transport.URL, "detail", err)
	}
}

// ensureJellyfinAPIKey returns the API key this app calls Jellyfin with,
// minting it through apps/jellyfin's shared client on the first pass and
// reusing the stored key afterwards.
func (c *Configurator) ensureJellyfinAPIKey(ctx context.Context, server bindings.MediaServerBinding) (string, error) {
	if c.secrets == nil {
		return "", nil
	}
	if server.AdminUsername == "" {
		return "", fmt.Errorf("the %s media server published no admin username, so %s cannot log in to mint a key", server.App, appName)
	}
	if stored := c.secrets.GetAppSecret(appName, jellyfinAPIKeyKey); stored != "" {
		return stored, nil
	}
	key, err := jellyfin.EnsureAPIKey(ctx, c.clients, func() string { return server.LocalURL }, server.AdminUsername, server.AdminPassword.String(), jellyfinKeyName)
	if err != nil {
		return "", err
	}
	if err := c.secrets.SetAppSecret(appName, jellyfinAPIKeyKey, key); err != nil {
		return "", fmt.Errorf("persisting the %s Jellyfin API key: %w", appName, err)
	}
	c.logger.Info("provisioned the arr-mcp Jellyfin API key", "keyName", jellyfinKeyName)
	return key, nil
}

// ensureSeerrAPIKey returns the API key this app calls Seerr with, deriving it
// through apps/seerr's shared client on the first pass and reusing the stored
// key afterwards. The credential Seerr publishes is the Jellyfin login its
// admin was created from; Seerr has no token-minting endpoint, so the only way
// to get its key is to log in with that pair and read main.apiKey out of its
// settings.
func (c *Configurator) ensureSeerrAPIKey(ctx context.Context, rm bindings.RequestManagerBinding) (string, error) {
	if c.secrets == nil {
		return "", nil
	}
	if rm.Username == "" {
		return "", fmt.Errorf("the %s request manager published no username, so %s cannot log in to derive its API key", rm.App, appName)
	}
	if stored := c.secrets.GetAppSecret(appName, seerrAPIKeyKey); stored != "" {
		return stored, nil
	}
	key, err := seerr.DeriveAPIKey(ctx, c.clients, func() string { return rm.LocalURL }, rm.Username, rm.Password.String())
	if err != nil {
		return "", err
	}
	if err := c.secrets.SetAppSecret(appName, seerrAPIKeyKey, key); err != nil {
		return "", fmt.Errorf("persisting the %s Seerr API key: %w", appName, err)
	}
	c.logger.Info("derived the arr-mcp Seerr API key", "requestManager", rm.App)
	return key, nil
}

// currentBearer reads the MCP bearer this app publishes without generating
// one. PreStart owns generation; PostStart only has to present whatever is
// current, so a rotation landing between the two phases is still picked up.
func (c *Configurator) currentBearer() string {
	if c.secrets == nil {
		return ""
	}
	return c.secrets.GetAppSecret(appName, httpTokenKey)
}

// requestManagerBinding returns the installed Seerr provider, or false when
// none is installed or it has not published its login yet.
func requestManagerBinding(state *configurator.AppState) (bindings.RequestManagerBinding, bool) {
	if state == nil {
		return bindings.RequestManagerBinding{}, false
	}
	return bindings.First(state.Integrations.RequestManagers, func(b bindings.RequestManagerBinding) bool {
		return b.App == seerrAppName && b.Installed && b.Password.Published()
	})
}

// pvrBindings returns every installed Servarr that has published its key.
func pvrBindings(state *configurator.AppState) []bindings.PVRBinding {
	if state == nil {
		return nil
	}
	var out []bindings.PVRBinding
	for _, b := range state.Integrations.PVRs {
		if b.Installed && b.APIKey.Published() {
			out = append(out, b)
		}
	}
	return out
}

// prowlarrBinding returns the installed indexer manager that has published its
// key, or false when none is installed.
func prowlarrBinding(state *configurator.AppState) (bindings.ProwlarrBinding, bool) {
	if state == nil {
		return bindings.ProwlarrBinding{}, false
	}
	return bindings.First(state.Integrations.ProwlarrServers, func(b bindings.ProwlarrBinding) bool {
		return b.App == prowlarrAppName && b.Installed && b.APIKey.Published()
	})
}

// mediaServerBinding returns the installed Jellyfin provider, or false when
// the catalog declares none or it is not installed yet.
func mediaServerBinding(state *configurator.AppState) (bindings.MediaServerBinding, bool) {
	if state == nil {
		return bindings.MediaServerBinding{}, false
	}
	return bindings.First(state.Integrations.MediaServers, func(b bindings.MediaServerBinding) bool {
		return b.App == jellyfinAppName && b.Installed && b.AdminPassword.Published()
	})
}

// configFile is the subset of arr-mcp's config.yaml Bloud owns. The schema is
// strict on unknown keys, so this shape must match the image's exactly; the
// tags are what yaml.v3 renders.
type configFile struct {
	Auth     configAuth     `yaml:"auth"`
	Services configServices `yaml:"services"`
}

// Tokens are raw YAML nodes, not a struct: the image's schema is strict on
// unknown keys, and a struct round-trip would drop every field it does not
// model (the UI's tokens carry `expires`, which configToken does not). The
// node form re-emits a carried-over token exactly as the file held it.
type configAuth struct {
	Username        string      `yaml:"username"`
	AllowedHosts    []string    `yaml:"allowed_hosts"`
	AllowTokenInURL bool        `yaml:"allow_token_in_url"`
	PasswordHash    string      `yaml:"password_hash,omitempty"`
	Tokens          []yaml.Node `yaml:"tokens"`
}

type configToken struct {
	Name string `yaml:"name"`
	Tier string `yaml:"tier"`
	Hash string `yaml:"hash"`
}

// tokenNode renders Bloud's own token entry as a YAML node, so the managed
// entry and the carried-over ones share one list type.
func tokenNode(t configToken) yaml.Node {
	var node yaml.Node
	data, err := yaml.Marshal(t)
	if err != nil {
		// configToken is three strings; a marshal failure here is a
		// programming error, and an empty node fails the image's strict
		// schema loudly instead of writing a wrong token.
		return yaml.Node{Kind: yaml.MappingNode}
	}
	if err := yaml.Unmarshal(data, &node); err != nil {
		return yaml.Node{Kind: yaml.MappingNode}
	}
	// Unmarshal yields a document node; a document cannot sit inside a
	// sequence, so the mapping it wraps is what gets embedded.
	if node.Kind == yaml.DocumentNode && len(node.Content) == 1 {
		return *node.Content[0]
	}
	return node
}

// readForeignTokens returns the token entries in the on-disk config that are
// not Bloud's managed entry, plus every token name the file carried. The
// entries come back as raw nodes so the rewrite preserves fields this package
// does not model. A missing file yields nothing and no error. A file that
// exists but cannot be parsed yields nothing and the parse error, so the
// caller can warn that the rewrite replaces content it could not read.
func readForeignTokens(path string) (foreign []yaml.Node, diskNames []string, parseErr error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, nil, err
	}
	var file struct {
		Auth struct {
			Tokens []yaml.Node `yaml:"tokens"`
		} `yaml:"auth"`
	}
	if err := doc.Decode(&file); err != nil {
		return nil, nil, err
	}
	for _, tok := range file.Auth.Tokens {
		var probe struct {
			Name string `yaml:"name"`
		}
		if tok.Decode(&probe) != nil {
			// A token entry that is not a mapping: carry it through
			// untouched, but its name is unknown, so the dropped-token
			// warn cannot see it.
			foreign = append(foreign, tok)
			continue
		}
		if probe.Name != "" {
			diskNames = append(diskNames, probe.Name)
		}
		if probe.Name == "" || probe.Name == tokenName {
			continue
		}
		foreign = append(foreign, tok)
	}
	return foreign, diskNames, nil
}

// tokenNames returns the names in `disk` that the desired token nodes do not
// carry, so a rewrite that would remove a token can name it.
func tokenNames(disk []string, desired []yaml.Node) []string {
	keep := map[string]bool{}
	for _, tok := range desired {
		var probe struct {
			Name string `yaml:"name"`
		}
		if tok.Decode(&probe) == nil && probe.Name != "" {
			keep[probe.Name] = true
		}
	}
	var dropped []string
	for _, name := range disk {
		if !keep[name] {
			dropped = append(dropped, name)
		}
	}
	return dropped
}

type configServices struct {
	Seerr    *serviceConfig `yaml:"seerr,omitempty"`
	Jellyfin *serviceConfig `yaml:"jellyfin,omitempty"`
	Radarr   *serviceConfig `yaml:"radarr,omitempty"`
	Sonarr   *serviceConfig `yaml:"sonarr,omitempty"`
	Lidarr   *serviceConfig `yaml:"lidarr,omitempty"`
	Prowlarr *serviceConfig `yaml:"prowlarr,omitempty"`
}

type serviceConfig struct {
	URL         string             `yaml:"url"`
	APIKey      string             `yaml:"api_key"`
	DefaultUser string             `yaml:"default_user,omitempty"`
	Permissions servicePermissions `yaml:"permissions"`
}

// servicePermissions is the second gate on a write, per service instance. The
// image defaults both flags to false, so leaving this block out of a rendered
// config would leave every write refused no matter what tokenTier says.
type servicePermissions struct {
	SafeWrite   bool `yaml:"safe_write"`
	Destructive bool `yaml:"destructive"`
}

// writableService is the permission block for every service Bloud wires: safe
// writes on, destructive off, matching tokenTier. A service Bloud did not
// wire gets no block at all, because it gets no entry in the config either.
func writableService() servicePermissions {
	return servicePermissions{SafeWrite: true, Destructive: false}
}
