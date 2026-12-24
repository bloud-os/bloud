// SPDX-License-Identifier: AGPL-3.0-only

package appconfig

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/bloud-os/bloud/services/host-agent/internal/hostset"
)

type staticEntrypoint struct {
	Address          string         `yaml:"address"`
	ForwardedHeaders map[string]any `yaml:"forwardedHeaders"`
}

// forwardedTrustedIPs returns the entrypoint's forwardedHeaders.trustedIPs as
// strings, or nil when the block is absent. It also pins that every entry
// decoded as a quoted string: an unquoted scalar could be misread as a number
// or a sexagesimal, which would silently change which traffic is trusted.
func (e staticEntrypoint) forwardedTrustedIPs(t *testing.T) []string {
	t.Helper()
	raw, ok := e.ForwardedHeaders["trustedIPs"]
	if !ok {
		return nil
	}
	list, ok := raw.([]any)
	require.True(t, ok, "trustedIPs must decode as a list, got %T", raw)
	ips := make([]string, 0, len(list))
	for _, item := range list {
		s, ok := item.(string)
		require.True(t, ok, "each trustedIPs entry must be a quoted string, got %T (%v)", item, item)
		ips = append(ips, s)
	}
	return ips
}

type staticConfigShape struct {
	EntryPoints map[string]staticEntrypoint `yaml:"entryPoints"`
	Ping        struct {
		ManualRouting bool   `yaml:"manualRouting"`
		EntryPoint    string `yaml:"entryPoint"`
	} `yaml:"ping"`
}

func parseStaticConfig(t *testing.T, c *TraefikConfigurator) staticConfigShape {
	t.Helper()
	var cfg staticConfigShape
	require.NoError(t, yaml.Unmarshal([]byte(c.staticConfig()), &cfg),
		"the generated static config must be valid YAML")
	return cfg
}

// The static config decides whether Traefik trusts client-supplied
// X-Forwarded-* headers. `forwardedHeaders.insecure: true` made Traefik skip
// its own DeleteXForwardedHeaders, so a client could assert any source address
// it liked, which is how the host-agent's loopback-admin rule became
// remotely forgeable (PR 4 removed the rule; this pins the other half).
// Trust is only ever expressed as trustedIPs, including when proxies are set.
func TestTraefikStaticConfig_DoesNotTrustClientForwardedHeaders(t *testing.T) {
	for _, nets := range [][]string{
		nil,
		{},
		{"192.168.1.7"},
		{"10.0.0.0/8", "172.16.0.0/12"},
	} {
		cfg := parseStaticConfig(t, NewTraefikConfigurator(nil, 80, 3000, 9001, t.TempDir(), nets))
		require.NotEmpty(t, cfg.EntryPoints)
		for name, ep := range cfg.EntryPoints {
			require.NotContains(t, ep.ForwardedHeaders, "insecure",
				"insecure: true trusts a client's X-Forwarded-*/X-Real-Ip verbatim (entrypoint %s)", name)
		}
		require.NotContains(t, staticConfigOf(t, nets), "insecure",
			"the word must never appear in the generated static config")
	}
}

func staticConfigOf(t *testing.T, nets []string) string {
	t.Helper()
	return NewTraefikConfigurator(nil, 80, 3000, 9001, t.TempDir(), nets).staticConfig()
}

// An empty trusted-proxy list is not "trust nobody": it selects the
// private-range default. This replaces the earlier contract, which emitted no
// forwardedHeaders block at all and left every LAN-terminated https deployment
// rewriting X-Forwarded-Proto to http.
//
// What still holds from the old contract: a nil list and an empty list render
// byte-identically, so there is no third state.
func TestTraefikStaticConfig_EmptyListSelectsTheDefault(t *testing.T) {
	for _, nets := range [][]string{nil, {}} {
		cfg := parseStaticConfig(t, NewTraefikConfigurator(nil, 80, 3000, 9001, t.TempDir(), nets))
		require.Len(t, publicEntrypoints(cfg), 2)
		for name, ep := range publicEntrypoints(cfg) {
			require.Equal(t, defaultTrustedProxyNets, ep.forwardedTrustedIPs(t),
				"an empty trusted-proxy list must select the private-range default (entrypoint %s)", name)
		}
	}

	// A nil list and an empty list render the same bytes.
	require.Equal(t, staticConfigOf(t, nil), staticConfigOf(t, []string{}))
}

// EffectiveTrustedProxyNets is the rule the startup diagnostic depends on. The
// diagnostic read the raw config and so reported a broken login flow on every
// https install whose terminator the private-range default already covers.
func TestEffectiveTrustedProxyNets(t *testing.T) {
	assert.Equal(t, defaultTrustedProxyNets, EffectiveTrustedProxyNets(nil))
	assert.Equal(t, defaultTrustedProxyNets, EffectiveTrustedProxyNets([]string{}))

	named := []string{"192.168.1.7"}
	assert.Equal(t, named, EffectiveTrustedProxyNets(named),
		"an explicit list replaces the default rather than widening it")
}

// TestProxyConsistencyIsSilentWhenTheDefaultCoversTheHTTPSAddress pins the false
// positive end to end: an https address with no operator list must produce no
// issue, because Traefik trusts the private ranges whether or not the operator
// named them.
func TestProxyConsistencyIsSilentWhenTheDefaultCoversTheHTTPSAddress(t *testing.T) {
	pub, err := hostset.ParsePublicURL("https://home.example.com")
	require.NoError(t, err)

	codes := []string{}
	for _, issue := range hostset.New(pub).ProxyConsistency(EffectiveTrustedProxyNets(nil), false) {
		codes = append(codes, issue.Code)
	}
	assert.Empty(t, codes,
		"an empty operator list selects the private-range default, so the startup diagnostic must stay silent")
}

// When the operator names the proxy in front of Bloud, every entrypoint Traefik
// gets must carry the list: a single entrypoint left untrusted is enough to keep
// the login flow broken, so partial coverage is a bug rather than a partial fix.
func TestTraefikStaticConfig_TrustedProxyNetsOnEveryEntrypoint(t *testing.T) {
	nets := []string{"192.168.1.7", "10.0.0.0/8"}

	t.Run("canonical port plus compat entrypoint", func(t *testing.T) {
		cfg := parseStaticConfig(t, NewTraefikConfigurator(nil, 80, 3000, 9001, t.TempDir(), nets))
		require.Equal(t, []string{"internal", "web", "web-local"}, sortedEntrypointNames(cfg))
		for name, ep := range publicEntrypoints(cfg) {
			require.Equal(t, nets, ep.forwardedTrustedIPs(t),
				"every entrypoint must trust the same upstream proxies (%s)", name)
		}
	})

	t.Run("collapsed single entrypoint", func(t *testing.T) {
		cfg := parseStaticConfig(t, NewTraefikConfigurator(nil, 8080, 3000, 9001, t.TempDir(), nets))
		require.Equal(t, []string{"internal", "web"}, sortedEntrypointNames(cfg))
		require.Equal(t, nets, cfg.EntryPoints["web"].forwardedTrustedIPs(t),
			"the native backend's single entrypoint must also trust the upstream proxy")
	})
}

func sortedEntrypointNames(cfg staticConfigShape) []string {
	names := make([]string, 0, len(cfg.EntryPoints))
	for name := range cfg.EntryPoints {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// The canonical entrypoint honors Config.TraefikPort; the compat entrypoint
// stays on 8080 so app containers keep reaching Traefik for OIDC discovery
// (`sso.localhost:8080`) even when the canonical port is 80.
func TestTraefikStaticConfig_Entrypoints(t *testing.T) {
	t.Run("canonical port adds the 8080 compat entrypoint", func(t *testing.T) {
		cfg := parseStaticConfig(t, NewTraefikConfigurator(nil, 80, 3000, 9001, t.TempDir(), nil))
		require.Equal(t, ":80", cfg.EntryPoints["web"].Address)
		require.Equal(t, ":8080", cfg.EntryPoints["web-local"].Address,
			"the compat entrypoint keeps in-container OIDC discovery on 8080")
		require.Equal(t, "127.0.0.1:18081", cfg.EntryPoints["internal"].Address,
			"the control-plane entrypoint is loopback-only")
		require.True(t, cfg.Ping.ManualRouting,
			"base.yml owns /ping so it answers on the internal entrypoint")
	})

	t.Run("non-default canonical port is honored", func(t *testing.T) {
		cfg := parseStaticConfig(t, NewTraefikConfigurator(nil, 9090, 3000, 9001, t.TempDir(), nil))
		require.Equal(t, ":9090", cfg.EntryPoints["web"].Address,
			"the configured Traefik port must be honored")
		require.Equal(t, ":8080", cfg.EntryPoints["web-local"].Address)
	})

	t.Run("8080 canonical collapses to a single entrypoint", func(t *testing.T) {
		cfg := parseStaticConfig(t, NewTraefikConfigurator(nil, 8080, 3000, 9001, t.TempDir(), nil))
		require.Equal(t, ":8080", cfg.EntryPoints["web"].Address)
		require.NotContains(t, cfg.EntryPoints, "web-local",
			"a backend that cannot bind :80 (native, CI) must not emit a duplicate entrypoint")
	})
}

// RED: a home-server deployment behind a TLS terminator on the LAN must work
// without the operator naming the terminator.
//
// Today, with no BLOUD_TRUSTED_PROXY_NETS, Traefik trusts nobody and rewrites
// X-Forwarded-Proto to its own entrypoint scheme. Measured on a real proxied
// install: 55 of 55 requests from the terminator arrived at Authentik as
// "scheme": "http", and the authentication flow would not advance past the
// identification stage.
//
// The default therefore has to be that private/internal ranges are trusted as
// potential terminators. An explicit BLOUD_TRUSTED_PROXY_NETS still overrides
// the default entirely, so an operator can narrow it.
func TestTraefikStaticConfig_DefaultTrustsPrivateRanges(t *testing.T) {
	for _, port := range []int{80, 8080} {
		cfg := parseStaticConfig(t, NewTraefikConfigurator(nil, port, 3000, 9001, t.TempDir(), nil))
		require.NotEmpty(t, cfg.EntryPoints)

		for name, ep := range publicEntrypoints(cfg) {
			trusted := ep.forwardedTrustedIPs(t)
			require.NotEmpty(t, trusted,
				"entrypoint %s must trust private ranges by default, or a LAN TLS terminator "+
					"rewrites X-Forwarded-Proto to http and Authentik reads https requests as http", name)

			for _, want := range []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "127.0.0.0/8"} {
				assert.Contains(t, trusted, want, "entrypoint %s (port %d) must trust %s", name, port, want)
			}
		}
	}
}

// An explicit setting replaces the default rather than adding to it, so an
// operator who names one terminator trusts exactly that one.
func TestTraefikStaticConfig_ExplicitOverridesDefault(t *testing.T) {
	nets := []string{"10.0.0.20/32"}
	cfg := parseStaticConfig(t, NewTraefikConfigurator(nil, 8080, 3000, 9001, t.TempDir(), nets))

	trusted := cfg.EntryPoints["web"].forwardedTrustedIPs(t)
	require.Equal(t, []string{"10.0.0.20/32"}, trusted,
		"an explicit trusted-proxy list must be the whole list, not a widening of the default")
}

// A JDK HttpClient offers an h2c upgrade on every request it makes and writes
// the body in its own segment after the headers. Authentik's ASGI server reads
// that offer as a protocol switch and never hands the body to Django, so
// Penpot's OAuth2 token exchange arrives with no client_id at all and fails as
// invalid_client while its credential is correct. The route has to delete the
// offer, and it has to do it only where a machine client posts: Authentik's own
// live-update websockets need the upgrade to survive.
func TestAuthentikRoutes_StripTheH2CUpgradeFromTheOIDCEndpoints(t *testing.T) {
	c := NewTraefikConfigurator(nil, 80, 3000, 9001, t.TempDir(), nil)

	var cfg struct {
		HTTP struct {
			Routers map[string]struct {
				Rule        string   `yaml:"rule"`
				Middlewares []string `yaml:"middlewares"`
			} `yaml:"routers"`
			Middlewares map[string]struct {
				Headers struct {
					CustomRequestHeaders map[string]string `yaml:"customRequestHeaders"`
				} `yaml:"headers"`
			} `yaml:"middlewares"`
		} `yaml:"http"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(c.authentikRoutes()), &cfg),
		"the generated Authentik routes must be valid YAML")

	mw := cfg.HTTP.Middlewares["authentik-oidc-plain-http"]
	for _, header := range []string{"Connection", "Upgrade", "HTTP2-Settings"} {
		value, ok := mw.Headers.CustomRequestHeaders[header]
		require.True(t, ok, "%s must be deleted on the OIDC endpoints", header)
		require.Empty(t, value, "%s must be deleted, not rewritten", header)
	}

	require.Contains(t, cfg.HTTP.Routers["authentik-application"].Middlewares,
		"authentik-oidc-plain-http",
		"/application is where a client exchanges an authorization code")
	require.Contains(t, cfg.HTTP.Routers["authentik-ws"].Rule, "/ws",
		"Authentik's websockets are their own route, which is what makes the strip safe")

	for name, router := range cfg.HTTP.Routers {
		if name == "authentik-application" {
			continue
		}
		require.NotContains(t, router.Middlewares, "authentik-oidc-plain-http",
			"%s must keep whatever upgrade its client offers", name)
	}
}

// ── Public exposure contracts (issue #53) ──────────────────────────────────
//
// The generated base config must not put the Traefik control plane or the MCP
// endpoint on the public origin. The app routes and the Authentik routes keep
// their priority contract: base routes stay below the app routers at 200, and
// the 300-priority routers stay above everything.

type baseRouter struct {
	Rule        string   `yaml:"rule"`
	Service     string   `yaml:"service"`
	EntryPoints []string `yaml:"entryPoints"`
	Priority    int      `yaml:"priority"`
}

type dynamicConfigShape struct {
	HTTP struct {
		Routers map[string]baseRouter `yaml:"routers"`
	} `yaml:"http"`
}

func parseBaseConfig(t *testing.T, c *TraefikConfigurator) dynamicConfigShape {
	t.Helper()
	var cfg dynamicConfigShape
	require.NoError(t, yaml.Unmarshal([]byte(c.baseDynamicConfig()), &cfg),
		"the generated base config must be valid YAML")
	return cfg
}

// publicEntrypoints returns the entrypoints that serve the public origin, so a
// contract about public exposure does not re-exclude the loopback-only
// internal entrypoint in every test.
func publicEntrypoints(cfg staticConfigShape) map[string]staticEntrypoint {
	public := map[string]staticEntrypoint{}
	for name, ep := range cfg.EntryPoints {
		if name != "internal" {
			public[name] = ep
		}
	}
	return public
}

// The Traefik dashboard is an unauthenticated view of the proxy's own state.
// No public router may serve api@internal.
func TestBaseDynamicConfig_DoesNotExposeTraefikDashboard(t *testing.T) {
	c := NewTraefikConfigurator(nil, 80, 3000, 9001, t.TempDir(), nil)
	cfg := parseBaseConfig(t, c)

	for name, router := range cfg.HTTP.Routers {
		require.NotEqual(t, "api@internal", router.Service,
			"router %s serves the Traefik API on a public origin", name)
		require.NotContains(t, router.Rule, "/dashboard",
			"router %s routes the dashboard path on a public origin", name)
	}
}

// The ping service may stay for the container health check and a local
// operator, but only on the loopback-only internal entrypoint: no public
// router may serve ping@internal, and the internal entrypoint must not carry
// the public entrypoints.
func TestBaseDynamicConfig_DoesNotExposePublicPing(t *testing.T) {
	c := NewTraefikConfigurator(nil, 80, 3000, 9001, t.TempDir(), nil)
	cfg := parseBaseConfig(t, c)

	static := parseStaticConfig(t, c)
	require.Equal(t, "127.0.0.1:18081", static.EntryPoints["internal"].Address,
		"the control-plane entrypoint must be loopback-only")

	pingRouters := 0
	for name, router := range cfg.HTTP.Routers {
		if router.Service != "ping@internal" {
			continue
		}
		pingRouters++
		require.Equal(t, []string{"internal"}, router.EntryPoints,
			"router %s serves ping@internal outside the internal entrypoint", name)
		for _, ep := range router.EntryPoints {
			require.NotContains(t, publicEntrypoints(static), ep,
				"router %s serves ping@internal on a public entrypoint", name)
		}
	}
	require.Positive(t, pingRouters, "the health check needs a ping route on the internal entrypoint")
}

// The MCP endpoint is direct-only on the agent port behind its bearer. The
// base catch-all must exclude /mcp so the public origin does not forward to
// it; a request there then matches no router and Traefik answers 404.
func TestBaseDynamicConfig_DoesNotExposeMCP(t *testing.T) {
	c := NewTraefikConfigurator(nil, 80, 3000, 9001, t.TempDir(), nil)
	cfg := parseBaseConfig(t, c)

	for name, router := range cfg.HTTP.Routers {
		if router.Service != "host-agent" {
			continue
		}
		if strings.Contains(router.Rule, "PathPrefix(`/`)") {
			require.Contains(t, router.Rule, "!PathPrefix(`/mcp`)",
				"the %s catch-all must exclude /mcp from the public origin", name)
		}
	}
}

// The priority contract: base routes stay below the app routers at 200, so an
// app route always beats a base route, and the 300-priority routers in the
// app config stay above both.
func TestBaseAndAuthentikRoutesStayBelowAppRoutes(t *testing.T) {
	c := NewTraefikConfigurator(nil, 80, 3000, 9001, t.TempDir(), nil)
	for _, doc := range []string{c.baseDynamicConfig(), c.authentikRoutes()} {
		var cfg dynamicConfigShape
		require.NoError(t, yaml.Unmarshal([]byte(doc), &cfg))
		for name, router := range cfg.HTTP.Routers {
			require.Less(t, router.Priority, 200,
				"router %s must stay below the app routers at priority 200", name)
		}
	}
}

func TestPreStartWritesConfigAndRecreatesOnlyOnChange(t *testing.T) {
	dir := t.TempDir()
	c := NewTraefikConfigurator(nil, 80, 3000, 9001, dir, nil)

	first, err := c.PreStart(context.Background(), nil)
	require.NoError(t, err)
	require.True(t, first.RestartNeeded, "the first pass creates the config files")

	paths := []string{
		filepath.Join(dir, "traefik", "traefik.yml"),
		filepath.Join(dir, "traefik", "dynamic", "base.yml"),
		filepath.Join(dir, "traefik", "dynamic", "authentik-routes.yml"),
	}
	before := make(map[string]time.Time, len(paths))
	for _, name := range paths {
		info, err := os.Stat(name)
		require.NoError(t, err, "PreStart must create %s", name)
		before[name] = info.ModTime()
	}

	time.Sleep(50 * time.Millisecond)
	second, err := c.PreStart(context.Background(), nil)
	require.NoError(t, err)
	require.False(t, second.RestartNeeded, "an unchanged pass must not rewrite the files")
	for _, name := range paths {
		info, err := os.Stat(name)
		require.NoError(t, err)
		require.Equal(t, before[name], info.ModTime(), "an unchanged pass must leave %s untouched", name)
	}

	changed := NewTraefikConfigurator(nil, 9090, 3000, 9001, dir, nil)
	third, err := changed.PreStart(context.Background(), nil)
	require.NoError(t, err)
	require.True(t, third.RestartNeeded, "a changed static config must report a rewrite")
}
