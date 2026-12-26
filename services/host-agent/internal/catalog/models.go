// SPDX-License-Identifier: AGPL-3.0-only

package catalog

import (
	"fmt"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// App represents an application in the catalog
type App struct {
	CatalogID   string   `yaml:"name" json:"catalogId"`
	DisplayName string   `yaml:"displayName" json:"displayName"`
	Description string   `yaml:"description" json:"description"`
	Category    string   `yaml:"category" json:"category"`
	Icon        string   `yaml:"icon" json:"icon"`
	Screenshots []string `yaml:"screenshots" json:"screenshots"`
	Version     string   `yaml:"version" json:"version"`
	Port        int      `yaml:"port" json:"port"`
	// EstimatedSizeMB is the approximate total image download size, so the
	// catalog can set expectations before a long pull. Zero when unknown; the
	// API falls back to local `podman image inspect` sizes when available.
	EstimatedSizeMB int                    `yaml:"estimatedSizeMB,omitempty" json:"estimatedSizeMB,omitempty"`
	IsSystem        bool                   `yaml:"isSystem" json:"isSystem"`
	Dependencies    []string               `yaml:"dependencies" json:"dependencies"`
	Resources       Resources              `yaml:"resources" json:"resources"`
	SSO             SSO                    `yaml:"sso" json:"sso"`
	DefaultConfig   map[string]any         `yaml:"defaultConfig" json:"defaultConfig"`
	Docs            Docs                   `yaml:"docs" json:"docs"`
	Tags            []string               `yaml:"tags" json:"tags"`
	Routing         *Routing               `yaml:"routing,omitempty" json:"routing,omitempty"`
	Integrations    map[string]Integration `yaml:"integrations" json:"integrations"`
	Provides        Provides               `yaml:"provides,omitempty" json:"provides,omitempty"`
	// UsedBy lists the non-system catalog apps that consume a contract this app
	// provides, sorted by catalog ID. Resolved from metadata on load.
	UsedBy []string `yaml:"-" json:"usedBy"`
	// WorksWith lists the non-system catalog apps this app depends on through
	// its declared integrations, sorted by catalog ID. Resolved from metadata on
	// load.
	WorksWith  []string       `yaml:"-" json:"worksWith"`
	Containers []ContainerDef `yaml:"containers,omitempty" json:"containers,omitempty"`
	// ExtraPorts are the non-UI ports an app exposes for other apps to connect
	// to. `port` is the UI: the dashboard opens it and Traefik routes the app's
	// root to it. An extra port is reached through a routed path prefix, never
	// published to the host. See ExtraPort and docs/features/agent-api.md.
	ExtraPorts []ExtraPort `yaml:"extraPorts,omitempty" json:"extraPorts,omitempty"`
	// Headless marks an app with no browser UI, so the dashboard draws no tile
	// for it. It is otherwise ordinary: in the catalog, in every API read, and
	// in the graph. Absent means the app has a UI worth a tile.
	Headless bool `yaml:"headless,omitempty" json:"headless,omitempty"`
	// AgentRuntime marks the app Bloud installs automatically while the
	// inference setting resolves.
	AgentRuntime bool `yaml:"agentRuntime,omitempty" json:"agentRuntime,omitempty"`
	// AgentToolsFor lists the catalog apps whose presence derives this app
	// while the inference setting resolves.
	AgentToolsFor []string `yaml:"agentToolsFor,omitempty" json:"agentToolsFor,omitempty"`
	// E2E declares the environment a dev or e2e run of this app needs. The keys
	// are validated against the switches the host-agent reads, so a typo fails
	// the load instead of being silently ignored.
	E2E E2EConfig `yaml:"e2e,omitempty" json:"e2e,omitempty"`
	// Config declares the typed settings an operator can set for this app.
	// The orchestrator merges the declared defaults with the stored operator
	// values and hands the result to the configurator through
	// configurator.AppState.Config. See ConfigField.
	Config map[string]ConfigField `yaml:"config,omitempty" json:"config,omitempty"`
}

// ConfigField is one entry of an app's `config:` block: a named setting the
// operator may set, with the type it carries and the value it takes when the
// operator has not set it. The loader validates every entry at load time, so a
// mis-typed block fails the catalog load instead of reaching a configurator as
// a wrong value.
type ConfigField struct {
	// Type is the value's type: one of "bool", "string", "int".
	Type string `yaml:"type" json:"type"`
	// Default is the value the setting takes when the operator has not set it.
	// A missing default is allowed and means the zero value for the type.
	Default any `yaml:"default,omitempty" json:"default,omitempty"`
	// Enum narrows a string setting to a fixed list of values. Allowed only
	// for type "string"; when a default is declared it must be one of them.
	Enum []string `yaml:"enum,omitempty" json:"enum,omitempty"`
	// Description is a short sentence about the setting, for the surface that
	// presents it to the operator.
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
}

// configFieldKeys are the only keys a config field definition may carry.
var configFieldKeys = []string{"type", "default", "enum", "description"}

// UnmarshalYAML rejects an unknown key inside a field definition. The
// decoder drops unknown keys silently, so without this a typo like `deafult:`
// would load as a field with no default and no signal.
func (f *ConfigField) UnmarshalYAML(node *yaml.Node) error {
	var raw map[string]any
	if err := node.Decode(&raw); err != nil {
		return err
	}
	for key := range raw {
		if !slices.Contains(configFieldKeys, key) {
			return fmt.Errorf("config field definition has unknown key %q (known: %s)",
				key, strings.Join(configFieldKeys, ", "))
		}
	}
	// Decode through an alias: decoding into *ConfigField would re-enter
	// this method forever.
	var alias configFieldAlias
	if err := node.Decode(&alias); err != nil {
		return err
	}
	*f = ConfigField(alias)
	return nil
}

// configFieldAlias mirrors ConfigField without its UnmarshalYAML, so the
// node decode inside UnmarshalYAML lands on the struct, not back into the
// unmarshaler.
type configFieldAlias ConfigField

// E2EConfig is the e2e block of an app's metadata: the environment a dev or
// e2e run of that app needs. See App.E2E.
type E2EConfig struct {
	Env map[string]string `yaml:"env,omitempty" json:"env,omitempty"`
}

// ContainerDef describes one container in a multi-container app.
type ContainerDef struct {
	Name  string `yaml:"name" json:"name"`
	Image string `yaml:"image" json:"image"`
	// Entrypoint replaces the image's own entrypoint. It is not Command, which
	// only replaces the argument list the entrypoint receives: an image whose
	// entrypoint is a supervision script cannot be redirected by arguments.
	Entrypoint    []string `yaml:"entrypoint,omitempty" json:"entrypoint,omitempty"`
	Command       []string `yaml:"command,omitempty" json:"command,omitempty"`
	Network       string   `yaml:"network,omitempty" json:"network,omitempty"`
	Networks      []string `yaml:"networks,omitempty" json:"networks,omitempty"`
	RestartPolicy string   `yaml:"restartPolicy,omitempty" json:"restartPolicy,omitempty"`
	// StopTimeout is how long the runtime waits after SIGTERM before it sends
	// SIGKILL. It is a correctness limit for an app that flushes on shutdown: a
	// store killed mid-write comes back corrupt, and the operator loses data
	// rather than uptime. Zero leaves the runtime default of 10 seconds.
	StopTimeout int `yaml:"stopTimeout,omitempty" json:"stopTimeout,omitempty"`
	// ShmSize raises the container's /dev/shm tmpfs above podman's 64 MB
	// default. That default is a correctness limit: a full tmpfs sends a mapping
	// process SIGBUS without killing the container, so no restart policy fires.
	// Written as a size string ("256m", "1g"). See docs/specs/app-spec.md.
	ShmSize     string            `yaml:"shmSize,omitempty" json:"shmSize,omitempty"`
	Environment map[string]string `yaml:"environment,omitempty" json:"environment,omitempty"`
	// EnvFile names a host path holding additional `KEY=value` lines for the
	// container's environment. It exists for an image configured wholly through
	// env vars where some values are resolved contract bindings, which
	// `environment:` cannot render. See docs/specs/app-spec.md.
	EnvFile     string                `yaml:"envFile,omitempty" json:"envFile,omitempty"`
	ExtraHosts  []string              `yaml:"extraHosts,omitempty" json:"extraHosts,omitempty"` // host:ip entries (e.g. "sso.localhost:host-gateway")
	Ports       []ContainerPort       `yaml:"ports,omitempty" json:"ports,omitempty"`
	Volumes     []ContainerVolume     `yaml:"volumes,omitempty" json:"volumes,omitempty"`
	DependsOn   []string              `yaml:"dependsOn,omitempty" json:"dependsOn,omitempty"`
	HealthCheck *ContainerHealthCheck `yaml:"healthCheck,omitempty" json:"healthCheck,omitempty"`
}

// ContainerHealthCheck defines a container-level health check command.
type ContainerHealthCheck struct {
	Test     []string `yaml:"test" json:"test"`
	Interval int      `yaml:"interval" json:"interval"` // seconds between checks
	Timeout  int      `yaml:"timeout" json:"timeout"`   // seconds before check is considered failed
	Retries  int      `yaml:"retries" json:"retries"`   // consecutive failures before marking unhealthy
}

// ShmSizeBytes renders the declared shmSize as the byte count the runtime
// takes. An undeclared size is 0, which means "leave the runtime default".
func (c ContainerDef) ShmSizeBytes() (int64, error) {
	if strings.TrimSpace(c.ShmSize) == "" {
		return 0, nil
	}
	return ParseByteSize(c.ShmSize)
}

// ContainerDefs returns the app's container definitions.
// Returns nil if no containers are defined.
func (a *App) ContainerDefs() []ContainerDef {
	return a.Containers
}

// IsDerived reports whether Bloud installs this app automatically from the
// inference setting and the installed app set.
func (a *App) IsDerived() bool {
	return a != nil && (a.AgentRuntime || len(a.AgentToolsFor) > 0)
}

// DerivedCondition describes the condition that controls this app's automatic
// install and removal, or empty when Bloud never derives it.
func (a *App) DerivedCondition() string {
	if a == nil {
		return ""
	}
	switch {
	case a.AgentRuntime:
		return "while an inference endpoint is configured"
	case len(a.AgentToolsFor) > 0:
		return "while an inference endpoint is configured and one of these apps is installed: " + strings.Join(a.AgentToolsFor, ", ")
	default:
		return ""
	}
}

// HasHostNetworkedContainer reports whether any container shares the host
// network namespace. Only there does the loopback issuer
// (http://localhost:<Traefik port>) resolve to Traefik, which is what
// sso.loopbackIssuer depends on (enforced by Loader.validateApp).
func (a *App) HasHostNetworkedContainer() bool {
	for _, c := range a.Containers {
		if c.Network == "host" {
			return true
		}
		for _, n := range c.Networks {
			if n == "host" {
				return true
			}
		}
	}
	return false
}

// HasClientAccess reports whether any contract this app provides carries a
// clientAccess block. The dashboard uses it to offer the reveal surface, so
// an app that never declared the pattern does not grow a dead menu item.
func (a *App) HasClientAccess() bool {
	for _, offer := range a.Provides {
		if offer.ClientAccess != nil {
			return true
		}
	}
	return false
}

// ExtraPort is one non-UI port an app exposes for other apps to connect to.
// It is not a container `ports:` entry: that publishes to the host, which is
// the last thing an agent API with terminal access needs. An ExtraPort is
// reached through the app's own routed origin, so it gains no reach it was
// not declared to have. The name is the handle a contract binds to.
type ExtraPort struct {
	// Name is how a contract offer refers to this port. A single lowercase
	// word, unique within the app.
	Name string `yaml:"name" json:"name"`
	// Port is the TCP port the app listens on.
	Port int `yaml:"port" json:"port"`
	// PathPrefix is the URL prefix Traefik routes to this port on the app's own
	// subdomain, e.g. `/v1`. It is stated once here rather than also on the
	// contract, because the route and the consumer's path are one fact.
	PathPrefix string `yaml:"pathPrefix,omitempty" json:"pathPrefix,omitempty"`
}

// ExtraPort returns the named extra port, or nil when the app declares no
// such port. The loader rejects an unresolvable name up front.
func (a *App) ExtraPort(name string) *ExtraPort {
	for i := range a.ExtraPorts {
		if a.ExtraPorts[i].Name == name {
			return &a.ExtraPorts[i]
		}
	}
	return nil
}

// ContainerPort maps a host port to a container port.
type ContainerPort struct {
	Host      int    `yaml:"host" json:"host"`
	Container int    `yaml:"container" json:"container"`
	Protocol  string `yaml:"protocol,omitempty" json:"protocol,omitempty"`
}

// ContainerVolume mounts a host path into a container.
type ContainerVolume struct {
	Source      string   `yaml:"source" json:"source"`
	Destination string   `yaml:"destination" json:"destination"`
	Options     []string `yaml:"options,omitempty" json:"options,omitempty"`
}

// Resources defines resource requirements for an app
type Resources struct {
	MinRam  int  `yaml:"minRam" json:"minRam"`   // MB
	MinDisk int  `yaml:"minDisk" json:"minDisk"` // GB
	GPU     bool `yaml:"gpu" json:"gpu"`
}

type SSO struct {
	Strategy     string   `yaml:"strategy" json:"strategy"`                           // native-oidc, forward-auth, none
	BypassPaths  []string `yaml:"bypassPaths,omitempty" json:"bypassPaths,omitempty"` // Paths exempt from forward-auth (forward-auth only)
	CallbackPath string   `yaml:"callbackPath" json:"callbackPath"`                   // e.g. /oauth2/oidc/callback
	ProviderName string   `yaml:"providerName" json:"providerName"`                   // e.g. "Bloud SSO"
	UserCreation bool     `yaml:"userCreation" json:"userCreation"`                   // Auto-create users on first login
	LaunchPath   string   `yaml:"launchPath" json:"launchPath,omitempty"`             // Initial path to open when launching the app (overrides root)
	// Scopes lists OIDC scopes the app needs beyond the openid, profile and email
	// every native-oidc provider carries (e.g. offline_access for apps that
	// refresh tokens). native-oidc only.
	Scopes []string `yaml:"scopes,omitempty" json:"scopes,omitempty"`
	// AccessTokenMinutes overrides the provider's access token lifetime (the
	// default is 5 minutes). native-oidc only; 0 keeps the default.
	AccessTokenMinutes int `yaml:"accessTokenMinutes,omitempty" json:"accessTokenMinutes,omitempty"`
	// ClientType is the OAuth2 client type for native-oidc apps: "public"
	// (authorization-code + PKCE, no client secret) or "confidential", the
	// default. Public clients are required by apps whose OIDC integration
	// rejects a client_secret.
	ClientType string `yaml:"clientType,omitempty" json:"clientType,omitempty"`
	// LoopbackIssuer serves this app's OIDC issuer from the host loopback
	// (http://localhost:<Traefik port>) instead of the shared issuer host. An
	// app sets it when its OIDC client accepts http only on a literal loopback
	// hostname, so it runs in the host network namespace and browser access
	// works only from the machine running Bloud.
	LoopbackIssuer bool `yaml:"loopbackIssuer,omitempty" json:"loopbackIssuer,omitempty"`
	// ExtraCallbackPaths lists app paths that receive an authorization code
	// besides callbackPath, each registered against every base URL. Needed when
	// a second page of the app's own starts a sign-in. native-oidc only.
	ExtraCallbackPaths []string `yaml:"extraCallbackPaths,omitempty" json:"extraCallbackPaths,omitempty"`
	// ExtraRedirectURIs lists absolute redirect URIs no base URL builds, such
	// as a mobile client's custom scheme. A provider refuses a URI it never
	// registered. An entry must name a scheme. native-oidc only.
	ExtraRedirectURIs []string `yaml:"extraRedirectURIs,omitempty" json:"extraRedirectURIs,omitempty"`
}

// PublicClient reports whether this app's native-oidc client is a public
// PKCE client (no client secret). Anything other than "public", including
// the empty default, is confidential.
func (s SSO) PublicClient() bool {
	return strings.EqualFold(strings.TrimSpace(s.ClientType), "public")
}

type Docs struct {
	Homepage string `yaml:"homepage" json:"homepage"`
	Source   string `yaml:"source" json:"source"`
}

// Routing defines custom routing configuration for Traefik
type Routing struct {
	Headers map[string]string `yaml:"headers,omitempty" json:"headers,omitempty"` // Custom response headers
}
