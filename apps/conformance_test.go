// SPDX-License-Identifier: AGPL-3.0-only

package apps

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/bloud-os/bloud/apps/configtest"
	"github.com/bloud-os/bloud/pkg/bindings"
	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/stretchr/testify/require"
)

// appSpec is one row of the conformance table: what the harness needs to
// exercise one user app.
type appSpec struct {
	// Dir is the app's directory under apps/.
	Dir string
	// Node is the graph node its configurator registers under.
	Node string
	// WithSSO says whether to hand the configurator SSO enabled with an OIDC
	// output. Apps whose PreStart requires OIDC need this to reach the code
	// path that writes their config.
	WithSSO bool
	// WithLDAP says to hand the configurator a populated LDAP provider output.
	// Apps whose config is LDAP-backed (Radicale) need it to reach the path
	// that renders their real config rather than the locked-down no-provider
	// fallback the same code produces.
	WithLDAP bool
	// WithAgent says to hand the configurator a wired agentApi provider. Apps
	// that are front ends for an agent have no useful config to write without
	// one, so the harness has to supply the binding their PreStart requires.
	WithAgent bool
	// OwnsTeardown says the configurator implements configurator.Remover
	// because it leaves something behind outside its own container and data
	// (Home Assistant's minted long-lived token, for example). The harness
	// fails a Remover that is not declared, so this is the declaration.
	OwnsTeardown bool
	// WithAppAPI hands the configurator a wired appApi provider: an installed
	// target publishing an account and a credential. A wrapper's config is that
	// credential plus the address it belongs to, so without a binding the
	// harness would only ever exercise the "not ready" shape.
	WithAppAPI bool
	// WithMediaServer hands the configurator a wired mediaServer provider: an
	// installed music server publishing an account and its password. Same reason
	// as WithAppAPI: that pair is the wrapper's whole configuration.
	WithMediaServer bool
	// Preseed runs against a fresh data dir before each pass.
	Preseed func(dataDir string) error
	// PostStartException is a non-empty reason this node's PostStart may make
	// HTTP calls on every pass. An empty value means the second PostStart pass
	// must make no call. The reason is required so an exception is a recorded
	// decision, not a missing check.
	PostStartException string
}

// conformanceTable covers every user app the catalog registers. Adding an app
// to NodeNames() without adding it here fails TestConformanceTableIsComplete,
// so coverage cannot silently shrink.
var conformanceTable = []appSpec{
	{Dir: "affine", Node: "apps-affine", WithSSO: true, PostStartException: "PostStart reconciles the live owner, workspace, members, inference provider, and OIDC provider every pass, and restarts when the calendar config changes"},
	{Dir: "affine-mcp", Node: "apps-affine-mcp", PostStartException: "PostStart polls the live /readyz endpoint on every pass, because the configured AFFiNE binding can stop working without a config change"},
	{Dir: "arr-mcp", Node: "apps-arr-mcp", PostStartException: "PostStart proves the MCP handshake and get_stack_health on every pass, because a wired service credential can stop working without a config change"},
	{Dir: "cinny", Node: "apps-cinny"},
	{Dir: "coder", Node: "apps-coder", WithSSO: true},
	{Dir: "dav-mcp", Node: "apps-dav-mcp", PostStartException: "PostStart probes the live MCP handshake on every pass, because the wired CalDAV credential can stop working without a config change"},
	{Dir: "forgejo", Node: "apps-forgejo", WithSSO: true, PostStartException: "PostStart re-applies the Bloud OIDC sign-in source on every pass, because Forgejo cannot read the source back to diff it"},
	{Dir: "hermes", Node: "apps-hermes", WithSSO: true, PostStartException: "PostStart verifies the live dashboard and OIDC provider, re-reads the app's agent API key for rotation, and repairs the memory plugin every pass"},
	{Dir: "hermes-webui", Node: "apps-hermes-webui", WithSSO: true, WithAgent: true},
	// Both halves of the split front door. The server node writes the env file its
	// container is created from and the gate writes the nginx config it mounts, and
	// the two share the credentials the server node mints, so both are held to the
	// same idempotency rule. Only the gate publishes the app port, so only it
	// reports one.
	{Dir: "hindsight", Node: "apps-hindsight"},
	{Dir: "hindsight", Node: "apps-hindsight-gate", PostStartException: "PostStart verifies the live memory API on every pass, because the wired bearer can stop working without a config change"},
	{Dir: "homeassistant", Node: "apps-homeassistant", WithSSO: true, OwnsTeardown: true, Preseed: preseedHAComponent, PostStartException: "PostStart confirms the proxy read-back contract and reconciles onboarding, trust, companion token, and OIDC on every pass"},
	{Dir: "ha-mcp", Node: "apps-ha-mcp", WithAppAPI: true},
	{Dir: "ha-mcp", Node: "apps-ha-mcp-gate", WithAppAPI: true, PostStartException: "PostStart probes the live MCP handshake on every pass, because the wired Home Assistant token can stop working without a config change"},
	{Dir: "immich", Node: "apps-immich-server", WithSSO: true, PostStartException: "PostStart verifies the live admin login, runs the legacy migration until its marker is set, and validates the companion key every pass"},
	// Both halves of the MCP wrapper. The server node writes the env file its
	// container is created from and mints the bearer; the gate writes the nginx
	// config it mounts and proves the endpoint. Only the gate publishes the app
	// port, so only it reports one.
	{Dir: "immich-mcp", Node: "apps-immich-mcp", WithAppAPI: true},
	{Dir: "immich-mcp", Node: "apps-immich-mcp-gate", WithAppAPI: true, PostStartException: "PostStart probes the live MCP handshake on every pass, because the wired Immich key can stop working without a config change"},
	{Dir: "jellyfin", Node: "apps-jellyfin", PostStartException: "PostStart reconciles the setup wizard, libraries, and LDAP settings against the live instance every pass"},
	{Dir: "lidarr", Node: "apps-lidarr", Preseed: preseedServarr, PostStartException: "PostStart repairs external-auth drift a UI settings save can introduce, and reconciles root folders and the download client every pass"},
	{Dir: "tuwunel", Node: "apps-tuwunel", WithSSO: true, Preseed: preseedTuwunel, PostStartException: "PostStart checks the live bot token, display name, and admin allowlist every pass so changed matrix state is repaired"},
	{Dir: "navidrome", Node: "apps-navidrome", PostStartException: "PostStart verifies the admin login and syncs Authentik users into the live instance every pass"},
	{Dir: "navidrome-mcp", Node: "apps-navidrome-mcp", WithMediaServer: true, PostStartException: "PostStart probes the live MCP handshake on every pass, because the wired Navidrome credential can stop working without a config change"},
	{Dir: "paperless-ngx", Node: "apps-paperless-ngx", WithSSO: true, Preseed: preseedPaperless, PostStartException: "PostStart confirms the sso read-back contract, repairs baseline-group drift, and verifies the live provider redirect every pass"},
	// The env file is written by the backend node and read by the frontend node,
	// so both are held to the same idempotency rule. The frontend publishes the
	// app port, so only its configurator reports one.
	{Dir: "penpot", Node: "apps-penpot-backend", WithSSO: true, Preseed: preseedPenpot},
	{Dir: "penpot", Node: "apps-penpot-frontend", WithSSO: true, Preseed: preseedPenpot, PostStartException: "PostStart checks the live frontend flags and boot probe, and reads the operator's MCP key from the running database every pass"},
	{Dir: "podly", Node: "apps-podly", Preseed: preseedPodly, PostStartException: "PostStart reads the live user list every pass so a deleted sign-in account is recreated, and reconciles transcription and inference settings"},
	{Dir: "prowlarr", Node: "apps-prowlarr", Preseed: preseedServarr, PostStartException: "PostStart repairs external-auth drift and reconciles PVR links and stale entries against the live instance every pass"},
	{Dir: "qbittorrent", Node: "apps-qbittorrent", PostStartException: "PostStart confirms the proxy read-back contract and reconciles queueing_enabled against the live app every pass"},
	{Dir: "radarr", Node: "apps-radarr", Preseed: preseedServarr, PostStartException: "PostStart repairs external-auth drift a UI settings save can introduce, and reconciles root folders and the download client every pass"},
	{Dir: "radicale", Node: "apps-radicale", WithSSO: true, WithLDAP: true, PostStartException: "PostStart ensures calendars over DAV and probes live credential enforcement every pass"},
	// The feed-sync sidecar shares the radicale directory, and the server
	// publishes the app port, so only the server reports one.
	{Dir: "radicale", Node: "apps-radicale-pimsync"},
	{Dir: "seerr", Node: "apps-seerr", PostStartException: "PostStart reads the live initialization state and reconciles PVR and Jellyfin coupling every pass"},
	{Dir: "sonarr", Node: "apps-sonarr", Preseed: preseedServarr, PostStartException: "PostStart repairs external-auth drift a UI settings save can introduce, and reconciles root folders and the download client every pass"},
	// The web node writes the env file both containers are created from and owns the
	// account step. The worker needs only the recreate signal for its own container,
	// and only the web node publishes the app port, so only it reports one.
	{Dir: "terminus", Node: "apps-terminus", Preseed: preseedTerminus},
	{Dir: "terminus", Node: "apps-terminus-worker", Preseed: preseedTerminus},
	{Dir: "vaultwarden", Node: "apps-vaultwarden", WithSSO: true, PostStartException: "PostStart verifies the live SSO prevalidation and authorization redirect on every pass, because the provider can drift without an env-file change"},
}

// TestConformanceTableIsComplete pins the table against the registry, so a new
// app that registers a configurator but is not added here fails rather than
// going untested.
func TestConformanceTableIsComplete(t *testing.T) {
	RegisterAll()

	covered := map[string]bool{}
	for _, spec := range conformanceTable {
		require.False(t, covered[spec.Node], "duplicate node %q in the conformance table", spec.Node)
		covered[spec.Node] = true
	}

	for _, node := range NodeNames() {
		if !covered[node] {
			t.Errorf("node %q is registered but not in the conformance table", node)
		}
	}
	for node := range covered {
		if !contains(NodeNames(), node) {
			t.Errorf("conformance table lists %q which is not a registered node", node)
		}
	}
}

// TestConformanceCoverageIsCatalogDriven walks the catalog instead of
// NodeNames(), so an app that declares registration.go and metadata.yaml
// cannot land without a conformance table row.
func TestConformanceCoverageIsCatalogDriven(t *testing.T) {
	RegisterAll()

	covered := map[string]bool{}
	for _, spec := range conformanceTable {
		covered[spec.Node] = true
	}
	issues, err := catalogConformanceCoverage(".", covered)
	require.NoError(t, err)
	for _, issue := range issues {
		t.Error(issue)
	}
}

func TestCatalogConformanceCoverageNamesMissingApp(t *testing.T) {
	root := t.TempDir()
	appDir := filepath.Join(root, "foo")
	require.NoError(t, os.MkdirAll(appDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(appDir, "metadata.yaml"), []byte("name: foo\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(appDir, "registration.go"), []byte(`package foo

import "github.com/bloud-os/bloud/pkg/configurator"

const nodeName = "apps-foo"

func init() {
	configurator.MustRegisterFactory(nodeName, nil)
}
`), 0o644))

	issues, err := catalogConformanceCoverage(root, map[string]bool{})
	require.NoError(t, err)
	require.Equal(t, []string{`app "foo" declares configurators [apps-foo] but has no conformance table row`}, issues)
}

func catalogConformanceCoverage(root string, covered map[string]bool) ([]string, error) {
	metadataPaths, err := filepath.Glob(filepath.Join(root, "*", "metadata.yaml"))
	if err != nil {
		return nil, err
	}
	var issues []string
	for _, metadataPath := range metadataPaths {
		dir := filepath.Dir(metadataPath)
		if _, err := os.Stat(filepath.Join(dir, "registration.go")); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return nil, err
		}
		nodes, err := registeredNodesInDir(dir)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", dir, err)
		}
		var missing []string
		for _, node := range nodes {
			if !covered[node] {
				missing = append(missing, node)
			}
		}
		if len(missing) > 0 {
			issues = append(issues, fmt.Sprintf("app %q declares configurators %v but has no conformance table row", filepath.Base(dir), missing))
		}
	}
	return issues, nil
}

func registeredNodesInDir(dir string) ([]string, error) {
	files, decls, err := parseNodeSources(dir)
	if err != nil {
		return nil, err
	}
	reg, ok := files["registration.go"]
	if !ok {
		return nil, fmt.Errorf("registration.go is missing")
	}
	nodes, err := registeredNodes(reg, decls)
	if err != nil {
		return nil, err
	}
	if len(nodes) == 0 {
		return nil, fmt.Errorf("registration.go registers no node")
	}
	return nodes, nil
}

func parseNodeSources(dir string) (map[string]*ast.File, map[string]ast.Expr, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	fset := token.NewFileSet()
	files := map[string]*ast.File{}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, 0)
		if err != nil {
			return nil, nil, err
		}
		files[name] = f
	}
	decls := map[string]ast.Expr{}
	for _, f := range files {
		collectNodeDecls(f, decls)
	}
	return files, decls, nil
}

func collectNodeDecls(f *ast.File, decls map[string]ast.Expr) {
	for _, decl := range f.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || (gen.Tok != token.CONST && gen.Tok != token.VAR) {
			continue
		}
		for _, spec := range gen.Specs {
			if vs, ok := spec.(*ast.ValueSpec); ok {
				collectValueSpec(vs, decls)
			}
		}
	}
}

func collectValueSpec(vs *ast.ValueSpec, decls map[string]ast.Expr) {
	for i, name := range vs.Names {
		if len(vs.Values) == 0 {
			continue
		}
		if len(vs.Values) != len(vs.Names) && len(vs.Values) != 1 {
			continue
		}
		expr := vs.Values[0]
		if len(vs.Values) == len(vs.Names) {
			expr = vs.Values[i]
		}
		decls[name.Name] = expr
	}
}

func registeredNodes(reg *ast.File, decls map[string]ast.Expr) ([]string, error) {
	var nodes []string
	var evalErr error
	ast.Inspect(reg, func(n ast.Node) bool {
		if evalErr != nil {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "MustRegisterFactory" {
			return true
		}
		if len(call.Args) == 0 {
			evalErr = fmt.Errorf("MustRegisterFactory call has no node name")
			return false
		}
		node, ok := evalStringExpr(call.Args[0], decls, map[string]bool{})
		if !ok {
			evalErr = fmt.Errorf("cannot evaluate the registered node name; use a string literal or a package constant")
			return false
		}
		nodes = append(nodes, node)
		return true
	})
	return nodes, evalErr
}

func evalStringExpr(e ast.Expr, decls map[string]ast.Expr, visiting map[string]bool) (string, bool) {
	switch v := e.(type) {
	case *ast.BasicLit:
		return evalStringLit(v)
	case *ast.Ident:
		return evalIdent(v, decls, visiting)
	case *ast.ParenExpr:
		return evalStringExpr(v.X, decls, visiting)
	case *ast.BinaryExpr:
		return evalConcat(v, decls, visiting)
	case *ast.CallExpr:
		return evalNodeNameCall(v, decls, visiting)
	}
	return "", false
}

func evalStringLit(v *ast.BasicLit) (string, bool) {
	if v.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(v.Value)
	return s, err == nil
}

func evalIdent(v *ast.Ident, decls map[string]ast.Expr, visiting map[string]bool) (string, bool) {
	expr, ok := decls[v.Name]
	if !ok || visiting[v.Name] {
		return "", false
	}
	visiting[v.Name] = true
	defer delete(visiting, v.Name)
	return evalStringExpr(expr, decls, visiting)
}

func evalConcat(v *ast.BinaryExpr, decls map[string]ast.Expr, visiting map[string]bool) (string, bool) {
	if v.Op != token.ADD {
		return "", false
	}
	left, ok := evalStringExpr(v.X, decls, visiting)
	if !ok {
		return "", false
	}
	right, ok := evalStringExpr(v.Y, decls, visiting)
	return left + right, ok
}

// evalNodeNameCall handles pkg/servarr.PVRApp.NodeName, which derives the node
// from the app's Name field.
func evalNodeNameCall(v *ast.CallExpr, decls map[string]ast.Expr, visiting map[string]bool) (string, bool) {
	sel, ok := v.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "NodeName" || len(v.Args) != 0 {
		return "", false
	}
	recv, ok := sel.X.(*ast.Ident)
	if !ok {
		return "", false
	}
	literal, ok := decls[recv.Name].(*ast.CompositeLit)
	if !ok {
		return "", false
	}
	for _, elt := range literal.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok || key.Name != "Name" {
			continue
		}
		name, ok := evalStringExpr(kv.Value, decls, visiting)
		if !ok {
			return "", false
		}
		return "apps-" + name, true
	}
	return "", false
}

// providerVariant is one SSO-provider condition a conformance row runs under.
// Rows for native-oidc and ldap apps run both variants: once with the provider
// present and once with it absent, so the real wiring and the fallback are both
// pinned.
type providerVariant struct {
	Name    string
	Present bool
}

func providerVariants(md configtest.Metadata) []providerVariant {
	switch md.SSO.Strategy {
	case "native-oidc", "ldap":
		return []providerVariant{
			{Name: "with-provider", Present: true},
			{Name: "without-provider", Present: false},
		}
	default:
		return []providerVariant{{Present: false}}
	}
}

// TestConformance runs the shared harness over every user app and over both
// provider variants for every native-oidc or ldap app.
func TestConformance(t *testing.T) {
	RegisterAll()

	for _, spec := range conformanceTable {
		spec := spec
		t.Run(spec.Node, func(t *testing.T) {
			md := configtest.LoadMetadata(t, spec.Dir)
			for _, variant := range providerVariants(md) {
				variant := variant
				run := func(t *testing.T) {
					// The harness builds the configurator from the global factory
					// registry, so Cfg is resolved inside it; the table only has to
					// say which node to build.
					state := stateForSpecVariant(spec, md, variant)
					if variant.Name == "" {
						state = stateForSpec(spec)
					}
					tc := configtest.Case{
						Node:                spec.Node,
						Metadata:            md,
						State:               state,
						Preseed:             spec.Preseed,
						AllowRemover:        spec.OwnsTeardown,
						AllowPostStartCalls: spec.PostStartException != "",
					}
					configtest.Run(t, tc)
				}
				if variant.Name == "" {
					run(t)
					return
				}
				t.Run(variant.Name, run)
			}
		})
	}
}

// stateForSpec builds the AppState the harness passes to PreStart. With SSO off
// the configurator sees no provider, which is the shape it handles when
// Authentik is not installed.
func stateForSpec(spec appSpec) func(dataDir, bloudDataDir string) *configurator.AppState {
	return stateForSpecVariant(spec, configtest.Metadata{}, providerVariant{Present: spec.WithSSO || spec.WithLDAP})
}

// stateForSpecVariant builds the AppState for one provider variant of a row.
// The metadata's SSO strategy decides which provider the present variant
// carries: OIDC for native-oidc, LDAP for ldap. The absent variant carries
// neither and leaves SSO off.
func stateForSpecVariant(spec appSpec, md configtest.Metadata, variant providerVariant) func(dataDir, bloudDataDir string) *configurator.AppState {
	return func(dataDir, bloudDataDir string) *configurator.AppState {
		st := &configurator.AppState{
			DataPath:      dataDir,
			BloudDataPath: bloudDataDir,
		}
		if variant.Present {
			switch md.SSO.Strategy {
			case "ldap":
				st.SSOEnabled = true
				st.LDAP = &configurator.LDAPOutput{
					Host:         "apps-authentik-ldap",
					Port:         3389,
					BaseDN:       "dc=ldap,dc=goauthentik,dc=io",
					BindUser:     "cn=ldap-service,ou=users,dc=ldap,dc=goauthentik,dc=io",
					BindPassword: "conformance-ldap-reader-secret",
				}
			case "native-oidc":
				st.SSOEnabled = true
				st.OIDC = &configurator.OIDCOutput{
					ClientID:     "conformance-client",
					ClientSecret: "conformance-secret",
					IssuerURL:    "http://sso.localhost:8080/application/o/app/",
					RedirectURI:  "http://app.localhost:8080/mCallback",
				}
			default:
				if spec.WithSSO {
					st.SSOEnabled = true
					st.OIDC = &configurator.OIDCOutput{
						ClientID:     "conformance-client",
						ClientSecret: "conformance-secret",
						IssuerURL:    "http://sso.localhost:8080/application/o/app/",
						RedirectURI:  "http://app.localhost:8080/mCallback",
					}
				}
			}
			if md.SSO.Strategy == "" && spec.WithLDAP {
				st.SSOEnabled = true
				st.LDAP = &configurator.LDAPOutput{
					Host:         "apps-authentik-ldap",
					Port:         3389,
					BaseDN:       "dc=ldap,dc=goauthentik,dc=io",
					BindUser:     "cn=ldap-service,ou=users,dc=ldap,dc=goauthentik,dc=io",
					BindPassword: "conformance-ldap-reader-secret",
				}
			}
		}
		if spec.WithAgent {
			st.Integrations.AgentAPIs = []bindings.AgentAPIBinding{
				{
					Endpoint:  "http://hermes.localhost:8080/v1",
					APIKey:    "conformance-agent-key",
					ModelName: "hermes",
				},
			}
		}
		if spec.WithAppAPI {
			st.Integrations.AppAPIs = []bindings.AppAPIBinding{
				{
					ProviderRef: bindings.ProviderRef{
						App:       "homeassistant",
						Installed: true,
						BaseURL:   "http://apps-homeassistant:8123",
					},
					Username: "conformance-owner",
					Password: "conformance-long-lived-token",
				},
			}
		}
		if spec.WithMediaServer {
			st.Integrations.MediaServers = []bindings.MediaServerBinding{
				{
					ProviderRef: bindings.ProviderRef{
						App:       "navidrome",
						Installed: true,
						BaseURL:   "http://apps-navidrome:4533",
					},
					AdminUsername: "conformance-admin",
					AdminPassword: "conformance-music-password",
				},
			}
		}
		return st
	}
}

func writePreseed(dataDir, rel, content string) error {
	path := filepath.Join(dataDir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

// preseedServarr supplies the API key the instance would already have written
// to config.xml. The key is random on a fresh install, so the snapshot fixes
// the input and pins everything PreStart writes around it.
func preseedServarr(dataDir string) error {
	return writePreseed(dataDir, "config/config.xml",
		"<Config>\n  <ApiKey>0123456789abcdef0123456789abcdef</ApiKey>\n</Config>\n")
}

// preseedPenpot supplies the signing key Penpot keeps in its env file. A fresh
// install mints one, so the snapshot fixes it before PreStart reads it back.
func preseedPenpot(dataDir string) error {
	return writePreseed(dataDir, "config/penpot.env", "PENPOT_SECRET_KEY=conformance-penpot-secret\n")
}

// preseedPodly supplies the session-signing key Podly keeps in its env file.
func preseedPodly(dataDir string) error {
	return writePreseed(dataDir, "config/env", "PODLY_SECRET_KEY=conformance-podly-secret\n")
}

// preseedPaperless supplies the secret key Paperless-ngx keeps in its config.
func preseedPaperless(dataDir string) error {
	return writePreseed(dataDir, "config/paperless.conf", "PAPERLESS_SECRET_KEY=conformance-paperless-secret\n")
}

// preseedTerminus supplies the app secret Terminus keeps in its env file.
func preseedTerminus(dataDir string) error {
	return writePreseed(dataDir, "config/terminus.env", "APP_SECRET=conformance-terminus-secret\n")
}

// preseedTuwunel supplies the registration shared secret the homeserver keeps
// in its config directory. A fresh install mints one on first PreStart.
func preseedTuwunel(dataDir string) error {
	return writePreseed(dataDir, "config/.reg_shared_secret",
		"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef\n")
}

func contains(haystack []string, needle string) bool {
	for _, s := range haystack {
		if s == needle {
			return true
		}
	}
	return false
}

// preseedHAComponent drops the hass-oidc-auth manifest where the configurator
// looks for it, so its pinned-asset install short-circuits instead of
// reaching the network. The manifest carries the same version the configurator
// compares against; that comparison is itself under test here, and getting it
// wrong is what made Home Assistant re-download and re-request a recreate on
// every pass.
func preseedHAComponent(dataDir string) error {
	dir := filepath.Join(dataDir, "config", "custom_components", "auth_oidc")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	manifest := `{"domain": "auth_oidc", "name": "OpenID Connect/SSO Authentication", "version": "1.2.1"}`
	return os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0o644)
}

// TestConformanceNodeBelongsToTheCatalog keeps a configurator's node name inside
// the catalog that declares its container.
//
// The orchestrator answers app-level capability questions from the catalog rather
// than from the graph, because those questions arrive on an API goroutine and the
// graph is written by the orchestrator's own. It asks the registry about each node
// the app declares, so a configurator registered under any other name would be
// invisible to that lookup: the app would silently report that it cannot do
// something it can, which is how a working control disappears from the dashboard.
func TestConformanceNodeBelongsToTheCatalog(t *testing.T) {
	RegisterAll()

	for _, spec := range conformanceTable {
		spec := spec
		t.Run(spec.Node, func(t *testing.T) {
			md := configtest.LoadMetadata(t, spec.Dir)

			if len(md.Containers) == 0 {
				require.Equal(t, spec.Dir, spec.Node,
					"an app that declares no container is its own graph node")
				return
			}

			names := make([]string, 0, len(md.Containers))
			for _, c := range md.Containers {
				names = append(names, c.Name)
			}
			require.Contains(t, names, spec.Node,
				"a configurator's node must be a container %s declares", spec.Dir)
		})
	}
}
