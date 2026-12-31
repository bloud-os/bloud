// SPDX-License-Identifier: AGPL-3.0-only

package catalog

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/bloud-os/bloud/pkg/slug"
)

// Loader handles loading app definitions from YAML files
type Loader struct {
	appsDir string
}

// NewLoader creates a new catalog loader
// appsDir should be the path to the apps/ directory containing app subdirectories
func NewLoader(appsDir string) *Loader {
	return &Loader{
		appsDir: appsDir,
	}
}

// NewestModTime returns the newest modification time among the apps directory,
// the app directories, and every metadata.yaml under it. It is the freshness
// signal a cache compares against its load time to notice that an update
// changed the catalog on disk. An app directory without a metadata.yaml still
// counts: creating or removing one changes the catalog even when no metadata
// file remains to be stat'ed.
func (l *Loader) NewestModTime() (time.Time, error) {
	info, err := os.Stat(l.appsDir)
	if err != nil {
		return time.Time{}, fmt.Errorf("failed to stat apps directory: %w", err)
	}
	newest := info.ModTime()

	entries, err := os.ReadDir(l.appsDir)
	if err != nil {
		return time.Time{}, fmt.Errorf("failed to read apps directory: %w", err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if info, err := entry.Info(); err == nil && info.ModTime().After(newest) {
			newest = info.ModTime()
		}
		metadataPath := filepath.Join(l.appsDir, entry.Name(), "metadata.yaml")
		if info, err := os.Stat(metadataPath); err == nil && info.ModTime().After(newest) {
			newest = info.ModTime()
		}
	}
	return newest, nil
}

// LoadAll loads all app definitions from the apps directory
// Each app has its own subdirectory with a metadata.yaml file
func (l *Loader) LoadAll() (map[string]*App, error) {
	apps := make(map[string]*App)

	entries, err := os.ReadDir(l.appsDir)
	if err != nil {
		return nil, fmt.Errorf("failed to read apps directory: %w", err)
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		metadataPath := filepath.Join(l.appsDir, entry.Name(), "metadata.yaml")
		if _, err := os.Stat(metadataPath); os.IsNotExist(err) {
			continue
		}

		app, err := l.loadAppFromFile(metadataPath)
		if err != nil {
			return nil, fmt.Errorf("failed to load %s: %w", entry.Name(), err)
		}

		apps[app.CatalogID] = app
	}

	if err := validateSharedNamespaces(apps); err != nil {
		return nil, err
	}
	if err := validateAgentToolsFor(apps); err != nil {
		return nil, err
	}

	resolveIntegrationRelations(apps)

	return apps, nil
}

// validateSharedNamespaces catches the collisions that only exist once more
// than one app is on the table. An icsFeed `calendarName` names one
// collection in one shared CalDAV tree, so two providers that pick the same
// name read at runtime as one feed absorbing another's events.
func validateSharedNamespaces(apps map[string]*App) error {
	owners := map[string]string{}
	for _, id := range slices.Sorted(maps.Keys(apps)) {
		name, ok := apps[id].Provides["icsFeed"].Values["calendarName"]
		if !ok || name == "" {
			continue // runtime-supplied, or this app provides no feed at all
		}
		if prev, taken := owners[name]; taken {
			return fmt.Errorf("apps %q and %q both declare icsFeed calendarName %q, which names a single collection in the shared calendar tree", prev, id, name)
		}
		owners[name] = id
	}
	return nil
}

// loadAppFromFile loads a single app definition from a YAML file
func (l *Loader) loadAppFromFile(filePath string) (*App, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read file: %w", err)
	}

	var app App
	if err := yaml.Unmarshal(data, &app); err != nil {
		return nil, fmt.Errorf("failed to parse YAML: %w", err)
	}
	if err := validateAgentToolsForPresence(data); err != nil {
		return nil, fmt.Errorf("validation failed: %w", err)
	}

	if err := l.validateApp(&app); err != nil {
		return nil, fmt.Errorf("validation failed: %w", err)
	}

	return &app, nil
}

// validateApp validates that an app definition has all required fields
func (l *Loader) validateApp(app *App) error {
	if err := validateIdentity(app); err != nil {
		return err
	}
	if err := validateSSO(app); err != nil {
		return err
	}
	if err := validateE2EEnv(app); err != nil {
		return err
	}
	if err := validateExtraPorts(app); err != nil {
		return err
	}
	if err := validateProvides(app); err != nil {
		return err
	}
	if err := validateConfig(app); err != nil {
		return err
	}
	if err := validateContainers(app); err != nil {
		return err
	}
	return validateIntegrations(app)
}

// knownE2EEnvKeys is the set of dev switches the host-agent reads, and so the
// only names an app's e2e.env may declare. Add a switch here when the
// host-agent learns to read it.
var knownE2EEnvKeys = []string{
	"BLOUD_DEV_VAULTWARDEN_ALLOW_HTTP",
}

// validateE2EEnv rejects an e2e.env name the host-agent does not read, so a
// typo fails the load instead of being forwarded and dropped.
func validateE2EEnv(app *App) error {
	for key := range app.E2E.Env {
		if !slices.Contains(knownE2EEnvKeys, key) {
			return fmt.Errorf("e2e.env names %q, which is not a dev switch the host-agent reads (known: %s)",
				key, strings.Join(knownE2EEnvKeys, ", "))
		}
	}
	return nil
}

// validateIdentity checks the fields every catalog entry must carry to render.
func validateIdentity(app *App) error {
	if app.CatalogID == "" {
		return fmt.Errorf("app name is required")
	}
	if !ValidID(app.CatalogID) {
		return fmt.Errorf("app name %q does not match the catalog ID shape", app.CatalogID)
	}
	if app.DisplayName == "" {
		return fmt.Errorf("displayName is required")
	}
	if app.Description == "" {
		return fmt.Errorf("description is required")
	}
	if app.Category == "" {
		return fmt.Errorf("category is required")
	}
	return nil
}

// validateContainers checks the per-container fields the runtime cannot
// recover from later. shmSize is the one that matters: podman ignores a field
// it does not understand rather than failing the create, so a malformed size
// ships as a container quietly left on the 64 MB default.
func validateContainers(app *App) error {
	for _, c := range app.Containers {
		if _, err := c.ShmSizeBytes(); err != nil {
			return fmt.Errorf("container %q: shmSize: %w", c.Name, err)
		}
	}
	return nil
}

// validateIntegrations checks that what an app says it reads is something its
// contract carries. A name the contract does not define leaves the app with
// an empty field it misreads as "the provider has not published yet".
func validateIntegrations(app *App) error {
	for name, integration := range app.Integrations {
		for _, compatible := range integration.Compatible {
			if err := validateCompatibleProvider(name, compatible); err != nil {
				return err
			}
		}
		if err := validateRequiredDefault(name, integration); err != nil {
			return err
		}
		if len(integration.Requires) == 0 {
			continue
		}
		contract, known := ContractFor(name)
		if !known {
			return fmt.Errorf("integrations.%s.requires needs a contract the framework knows (known: %s)",
				name, strings.Join(ContractNames(), ", "))
		}
		for _, want := range integration.Requires {
			if !slices.Contains(contract.Secrets, want) {
				return fmt.Errorf("integrations.%s.requires lists %q, which this contract does not carry (it carries %v)",
					name, want, contract.Secrets)
			}
		}
	}
	return nil
}

// validateRequiredDefault enforces that a required integration names exactly
// one default provider: the one the install plan installs when nothing is
// installed yet. Required with no default installs with no dependency and
// resolves an empty credential forever, which puts the symptom nowhere near
// the cause. Two defaults make the install ambiguous.
func validateRequiredDefault(name string, integration Integration) error {
	if !integration.Required {
		return nil
	}
	defaults := make([]string, 0, 1)
	for _, compatible := range integration.Compatible {
		if compatible.Default {
			defaults = append(defaults, providerLabel(compatible))
		}
	}
	switch len(defaults) {
	case 1:
		return nil
	case 0:
		return fmt.Errorf("integrations.%s is required but declares no `default: true` compatible entry; it would install with no dependency and resolve an empty credential forever", name)
	default:
		return fmt.Errorf("integrations.%s is required but declares %d `default: true` entries (%s); exactly one is allowed",
			name, len(defaults), strings.Join(defaults, ", "))
	}
}

// providerLabel renders a compatible entry for an error message, covering both
// the catalog-app and instance-source forms.
func providerLabel(compatible CompatibleApp) string {
	if compatible.Source != "" {
		return "source:" + compatible.Source
	}
	return compatible.App
}

// validateCompatibleProvider checks that exactly one of `app` and `source`
// names the provider: both is ambiguous, and neither resolves to nothing,
// which the consumer reads as "no provider available" rather than a typo.
func validateCompatibleProvider(contract string, compatible CompatibleApp) error {
	hasApp := strings.TrimSpace(compatible.App) != ""
	hasSource := strings.TrimSpace(compatible.Source) != ""
	switch {
	case hasApp && hasSource:
		return fmt.Errorf("integrations.%s compatible entry names both app %q and source %q; exactly one must be set",
			contract, compatible.App, compatible.Source)
	case !hasApp && !hasSource:
		return fmt.Errorf("integrations.%s compatible entry names neither app nor source", contract)
	case hasSource && compatible.Source != SettingProviderSource:
		return fmt.Errorf("integrations.%s compatible entry has source %q; the only source is %q (use app: to name a catalog app)",
			contract, compatible.Source, SettingProviderSource)
	}
	return nil
}

// validateExtraPorts checks the named non-UI ports an app declares: a name is
// the handle a contract binds to, so a duplicate makes an offer resolve to
// whichever entry the map yielded. The collision check against the app's own
// `port` matters most: two surfaces on one port means Traefik installs a
// router for a service that answers with the other surface's bytes.
func validateExtraPorts(app *App) error {
	seen := make(map[string]bool, len(app.ExtraPorts))
	for _, ep := range app.ExtraPorts {
		if ep.Name == "" {
			return fmt.Errorf("extraPorts entries need a name (%s)", app.CatalogID)
		}
		if seen[ep.Name] {
			return fmt.Errorf("extraPorts lists %q twice (%s)", ep.Name, app.CatalogID)
		}
		seen[ep.Name] = true
		if ep.Port <= 0 || ep.Port > 65535 {
			return fmt.Errorf("extraPorts.%s.port must be a valid TCP port (got %d) (%s)", ep.Name, ep.Port, app.CatalogID)
		}
		if ep.Port == app.Port {
			return fmt.Errorf("extraPorts.%s.port %d collides with the app's own port (%s)", ep.Name, ep.Port, app.CatalogID)
		}
		// A prefix is required: the route to a second port is keyed on it, and
		// the app's host itself already belongs to its UI.
		if ep.PathPrefix == "" {
			return fmt.Errorf("extraPorts.%s needs a pathPrefix: the route to a second port is keyed on it, and the app's host itself already belongs to its UI (%s)", ep.Name, app.CatalogID)
		}
		if !strings.HasPrefix(ep.PathPrefix, "/") {
			return fmt.Errorf("extraPorts.%s.pathPrefix must be an absolute path (got %q) (%s)", ep.Name, ep.PathPrefix, app.CatalogID)
		}
		if ep.PathPrefix == "/" {
			return fmt.Errorf("extraPorts.%s.pathPrefix must not be the root: that is the app's UI (got %q) (%s)", ep.Name, ep.PathPrefix, app.CatalogID)
		}
	}
	return nil
}

// validateProvides checks the provider-side declarations against the contract
// registry. Each rule is a cross-file agreement no compiler sees, and each
// one fails the load instead of reaching a consumer as a half-empty binding.
func validateProvides(app *App) error {
	for name, offer := range app.Provides {
		contract, known := ContractFor(name)
		if !known {
			return fmt.Errorf("provides.%s is not a known contract (known: %s)",
				name, strings.Join(ContractNames(), ", "))
		}

		if err := validateContractSecrets(name, contract, offer); err != nil {
			return err
		}
		if err := validateSecretAnnotations(name, offer); err != nil {
			return err
		}
		if err := validateClientAccess(name, offer); err != nil {
			return err
		}
		// A revealable credential needs a reveal surface in the dashboard. The
		// surface used to be only the tile's context menu, and headless apps drew
		// no tile, so the loader refused a revealable credential on one: arr-mcp
		// once shipped that way, a named password with a disclosure and nothing to
		// click. Surfaces are no longer only tiles: bloud-mcp's agent bearer is
		// revealed from the chat page's connection panel. The loader cannot see
		// the dashboard, so this is now a review obligation instead: a revealable
		// clientAccess on a headless app must name a surface that renders it.
		resolvedPort, err := resolveOfferPort(app, name, offer)
		if err != nil {
			return err
		}
		if err := validateContractValues(name, contract, offer, resolvedPort, len(app.Containers) > 0); err != nil {
			return err
		}
	}
	return nil
}

// resolveOfferPort turns a contract offer's `port:` name into the number the
// address is composed from. Empty means the app's main port. A name that does
// not resolve is a hard failure, not a fallback: falling back would hand every
// consumer an address that connects, speaks the wrong protocol, and points at
// an app that did nothing wrong.
func resolveOfferPort(app *App, contract string, offer ContractProvides) (int, error) {
	if offer.Port == "" {
		return app.Port, nil
	}
	ep := app.ExtraPort(offer.Port)
	if ep == nil {
		return 0, fmt.Errorf("provides.%s.port names %q, which this app does not declare in extraPorts (its UI port is %d)",
			contract, offer.Port, app.Port)
	}
	return ep.Port, nil
}

// validateContractSecrets checks an offer's credentials against what its
// contract names. A missing required name leaves every consumer with an empty
// field it reads as "not published yet"; an extra name can never reach a
// consumer at all.
func validateContractSecrets(name string, contract Contract, offer ContractProvides) error {
	// slices.Compact keeps the validation outcome this validator has always had:
	// a non-adjacent repeat passes. A stricter rule changes the metadata format.
	if len(slices.Compact(slices.Clone(offer.Secrets))) != len(offer.Secrets) {
		return fmt.Errorf("provides.%s.secrets lists a name twice (%v)", name, offer.Secrets)
	}
	for _, key := range offer.Secrets {
		if key == "" || strings.ContainsAny(key, " \t\n") {
			return fmt.Errorf("provides.%s.secrets entries must be single non-empty names (got %q)", name, key)
		}
		if !slices.Contains(contract.Secrets, key) {
			return fmt.Errorf("provides.%s publishes %q, which this contract does not carry (it carries %v)",
				name, key, contract.Secrets)
		}
	}
	for _, want := range contract.Secrets {
		if !slices.Contains(offer.Secrets, want) {
			return fmt.Errorf("provides.%s must publish the %q secret this contract carries (got %v)",
				name, want, offer.Secrets)
		}
	}
	return nil
}

// validateSecretAnnotations checks the label and the help sentence an offer
// attaches to its own secrets. Both rules are no-op guards: an annotation on
// a secret this offer does not publish, or a blank one, changes nothing, so it
// fails the load rather than going stale in place.
func validateSecretAnnotations(name string, offer ContractProvides) error {
	annotations := []struct {
		kind  string
		value map[string]string
	}{
		{"secretLabels", offer.SecretLabels},
		{"secretHelp", offer.SecretHelp},
	}
	for _, annotation := range annotations {
		for _, key := range slices.Sorted(maps.Keys(annotation.value)) {
			if !slices.Contains(offer.Secrets, key) {
				return fmt.Errorf("provides.%s.%s names %q, which this offer does not publish (it publishes %v)",
					name, annotation.kind, key, offer.Secrets)
			}
			if strings.TrimSpace(annotation.value[key]) == "" {
				return fmt.Errorf("provides.%s.%s.%s must not be blank; an empty annotation changes nothing",
					name, annotation.kind, key)
			}
		}
	}
	return nil
}

// validateClientAccess checks a provider's claim that one of its published
// credentials is meant for a client a human holds. The bar is higher than the
// rest of the offer: a misconfigured machine credential breaks an integration,
// and a misconfigured human-facing one prints a secret with no truthful
// sentence about what it opens.
func validateClientAccess(name string, offer ContractProvides) error {
	access := offer.ClientAccess
	if access == nil {
		return nil
	}

	// A client credential is a credential: a block on an offer that publishes
	// nothing would reveal an empty string.
	if len(offer.Secrets) == 0 {
		return fmt.Errorf("provides.%s.clientAccess declares a client credential, but this offer publishes no secrets to reveal", name)
	}

	if access.Secret == "" {
		if len(offer.Secrets) > 1 {
			return fmt.Errorf("provides.%s.clientAccess must name which secret it describes with `secret:`; this offer publishes %v", name, offer.Secrets)
		}
	} else if !slices.Contains(offer.Secrets, access.Secret) {
		return fmt.Errorf("provides.%s.clientAccess.secret names %q, which this offer does not publish (it publishes %v)",
			name, access.Secret, offer.Secrets)
	}

	switch access.Reveal {
	case ClientRevealNever, ClientRevealOnce, ClientRevealAlways, "":
	default:
		return fmt.Errorf("provides.%s.clientAccess.reveal must be one of %q, %q, %q (got %q)",
			name, ClientRevealNever, ClientRevealOnce, ClientRevealAlways, access.Reveal)
	}

	switch access.Rotate {
	case ClientRotateBloud, ClientRotateProvider, ClientRotateNone, "":
	default:
		return fmt.Errorf("provides.%s.clientAccess.rotate must be one of %q, %q, %q (got %q)",
			name, ClientRotateBloud, ClientRotateProvider, ClientRotateNone, access.Rotate)
	}

	switch access.Snippet {
	case SnippetURLAndPassword, SnippetURLAndKey, SnippetConfigBlock, "":
	default:
		return fmt.Errorf("provides.%s.clientAccess.snippet must be one of %q, %q, %q, or empty (got %q)",
			name, SnippetURLAndPassword, SnippetURLAndKey, SnippetConfigBlock, access.Snippet)
	}

	// The disclosure is not optional once something can be shown: a reveal
	// surface with no `reaches` renders a secret and no explanation of it.
	if access.Revealable() && strings.TrimSpace(access.Reaches) == "" {
		return fmt.Errorf("provides.%s.clientAccess.reaches must say what holding this credential grants when reveal is not %q",
			name, ClientRevealNever)
	}

	return nil
}

// validateContractValues checks the non-secret values an offer declares
// against its contract: that each required one has exactly one declared
// source, that a value concatenated onto an address is an absolute path, and
// that every `operatorValues` entry changes what a remote install asks for.
func validateContractValues(name string, contract Contract, offer ContractProvides, port int, hasContainers bool) error {
	for _, runtimeKey := range offer.RuntimeValues {
		if runtimeKey == "" || strings.ContainsAny(runtimeKey, " \t\n") {
			return fmt.Errorf("provides.%s.runtimeValues entries must be single non-empty names (got %q)", name, runtimeKey)
		}
		if !declaresValue(contract, runtimeKey) {
			return fmt.Errorf("provides.%s.runtimeValues names %q, which this contract does not carry (it carries %s)",
				name, runtimeKey, valueKeys(contract))
		}
		if _, static := offer.Values[runtimeKey]; static {
			return fmt.Errorf("provides.%s declares %q both in values and in runtimeValues; a value needs exactly one source",
				name, runtimeKey)
		}
	}
	if err := validateOperatorValues(name, contract, offer); err != nil {
		return err
	}
	for _, want := range contract.Values {
		if slices.Contains(offer.RuntimeValues, want.Key) {
			continue // supplied at runtime, so metadata cannot be the authority on it
		}
		value, ok := offer.Values[want.Key]
		if !ok || value == "" {
			if want.Optional {
				continue // an optional value a provider has no fact for is omitted
			}
			return fmt.Errorf("provides.%s.values must declare %q, which this contract carries (or list it under runtimeValues if the app mints it at runtime)", name, want.Key)
		}
		if err := checkValueShape(name, want, value); err != nil {
			return err
		}
	}
	// The port rule exists so a consumer can dial the app's own address. A
	// container-less app has none: its endpoint is host-agent's listener, so
	// the declared values need no port of their own (the bloud-mcp shape).
	if needsOwnPort(port, len(offer.Values) > 0, hasContainers) {
		return fmt.Errorf("provides.%s declares values that are resolved against the app's address, so the app needs a port", name)
	}
	return nil
}

// needsOwnPort reports whether an offer's values must resolve against an
// address the app owns. Only a container app has one.
func needsOwnPort(port int, hasValues, hasContainers bool) bool {
	return port <= 0 && hasValues && hasContainers
}

// validateOperatorValues holds every `operatorValues` entry to the one shape
// where a static default exists and is wrong for a remote copy. An entry
// outside it asks nothing new of the operator, so it fails the load instead
// of sitting in the metadata until it goes stale.
func validateOperatorValues(name string, contract Contract, offer ContractProvides) error {
	// slices.Compact keeps the validation outcome this validator has always had:
	// a non-adjacent repeat passes. A stricter rule changes the metadata format.
	if len(slices.Compact(slices.Clone(offer.OperatorValues))) != len(offer.OperatorValues) {
		return fmt.Errorf("provides.%s.operatorValues lists a name twice (%v)", name, offer.OperatorValues)
	}
	for _, key := range offer.OperatorValues {
		if key == "" || strings.ContainsAny(key, " \t\n") {
			return fmt.Errorf("provides.%s.operatorValues entries must be single non-empty names (got %q)", name, key)
		}
		spec, known := valueSpec(contract, key)
		if !known {
			return fmt.Errorf("provides.%s.operatorValues names %q, which this contract does not carry (it carries %s)",
				name, key, valueKeys(contract))
		}
		if slices.Contains(offer.RuntimeValues, key) {
			return fmt.Errorf("provides.%s lists %q in both runtimeValues and operatorValues; a runtime value has no static default to override",
				name, key)
		}
		if _, static := offer.Values[key]; !static {
			return fmt.Errorf("provides.%s.operatorValues names %q, which this offer does not declare in values; a value with no static default is already asked of the operator",
				name, key)
		}
		if spec.Optional {
			return fmt.Errorf("provides.%s.operatorValues names %q, which this contract marks optional; an optional value stays out of the remote-install form either way",
				name, key)
		}
	}
	return nil
}

// checkValueShape applies one ValueSpec's constraints to a declared value.
// The shape rules live together so a new one lands where a reader looking for
// "what may a contract value be" already ends up.
func checkValueShape(name string, want ValueSpec, value string) error {
	if want.AbsolutePath && !strings.HasPrefix(value, "/") {
		return fmt.Errorf("provides.%s.values.%s must be an absolute path (got %q)", name, want.Key, value)
	}
	if want.PathSegment && !slug.IsPathSegment(value) {
		return fmt.Errorf("provides.%s.values.%s must be usable as a single path segment: no separator, whitespace, or traversal (got %q)",
			name, want.Key, value)
	}
	return nil
}

// declaresValue reports whether the contract carries the named value.
func declaresValue(contract Contract, key string) bool {
	_, ok := valueSpec(contract, key)
	return ok
}

// valueSpec finds the spec for one value key a contract carries.
func valueSpec(contract Contract, key string) (ValueSpec, bool) {
	for _, spec := range contract.Values {
		if spec.Key == key {
			return spec, true
		}
	}
	return ValueSpec{}, false
}

// valueKeys lists a contract's value names for an error message.
func valueKeys(contract Contract) string {
	names := make([]string, 0, len(contract.Values))
	for _, spec := range contract.Values {
		names = append(names, spec.Key)
	}
	return strings.Join(names, ", ")
}

// hasDuplicate reports whether values contains the same string more than once.
// A map is used rather than slices.Compact, which removes only adjacent runs
// and lets [a, b, a] pass.
func hasDuplicate(values []string) bool {
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		if seen[value] {
			return true
		}
		seen[value] = true
	}
	return false
}

// LoadGraph loads every catalog app and builds the dependency graph the
// install and remove planners read. It wraps LoadAll rather than walking a
// second time, so the planner and the reconciler cannot disagree by accident.
func (l *Loader) LoadGraph() (*AppGraph, error) {
	apps, err := l.LoadAll()
	if err != nil {
		return nil, err
	}
	list := make([]*App, 0, len(apps))
	for _, app := range apps {
		list = append(list, app)
	}
	return NewGraph(list), nil
}
