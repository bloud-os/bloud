// SPDX-License-Identifier: AGPL-3.0-only

// Package wire builds the host-agent runtime's orchestrator. It owns the whole
// dependency set: the lifecycle graph, the catalog dependency graph, the
// container runtime, the Traefik route generator, the durable operation
// store, and the SSO provisioner.
//
// This is the only place a fully wired orchestrator is constructed. The API
// layer receives one instead of building its own, so there is no second copy
// of this wiring that can drift from the first. An earlier CLI path kept such
// a copy and set three of the twenty-odd fields here; it was deleted for
// having no caller.
//
// Build does not start the orchestrator loop. The caller starts it, under a
// context its shutdown path cancels, so construction stays a pure step that a
// test can run without a live goroutine racing its assertions.
package wire

import (
	"database/sql"
	"fmt"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	containerruntime "github.com/bloud-os/bloud/services/host-agent/internal/container"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/graph"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/orchestrator"
	"github.com/bloud-os/bloud/services/host-agent/internal/podman"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/bloud-os/bloud/services/host-agent/internal/traefikgen"
)

// Input is everything Build needs to construct a fully wired orchestrator.
//
// The subsystem values pass through to the orchestrator, so each field has one
// definition instead of a mirror here. Build fills only the pieces it owns: the
// operation and position stores from DB, the Traefik generator from
// TraefikDynamicDir, the Podman runtime when Runtime.Containers is nil, and the
// self-heal interval default when Tuning.SelfHealInterval is zero.
//
// The zero value is not usable: Logger, DB, Registry, and CatalogCache are
// required. Optional collaborators disable the subsystem that reads them
// rather than failing the build, which is how a runtime without an identity
// provider still comes up.
type Input struct {
	// Logger is where construction and the orchestrator's own lifecycle log.
	Logger *slog.Logger

	// DB is the open SQLite handle. The operation and position stores are built
	// on it inside Build, so callers need not know which stores the orchestrator
	// owns.
	DB *sql.DB

	// Registry resolves a graph node name to its configurator.
	Registry configurator.RegistryInterface

	// CatalogCache is the in-memory app catalog. Required: without it the
	// orchestrator cannot resolve an app's container definitions, so it
	// cannot create the containers it is meant to converge.
	CatalogCache catalog.CacheInterface

	// AppsDir is the catalog directory on disk.
	AppsDir string
	// DataDir is the Bloud data root (BLOUD_DATA_DIR).
	DataDir string
	// TraefikDynamicDir is where the generated app route file is written.
	TraefikDynamicDir string

	// Tuning carries the orchestrator's tunable parameters and event bus.
	Tuning orchestrator.TuningConfig
	// Runtime carries the container runtime, template vars, Traefik port, and
	// live timezone. Nil Runtime.Containers builds a Podman runtime here.
	Runtime orchestrator.RuntimeConfig
	// Stores carries the persisted-state collaborators. Operations and Positions
	// are built here from DB.
	Stores orchestrator.StoresConfig
	// SSO carries the identity-provider provisioner and SSO outputs. Nil SSO
	// disables provisioning.
	SSO orchestrator.SSOConfig
	// Hosts carries the live address resolver and its change callback.
	Hosts orchestrator.HostsConfig
}

// Output is what Build hands back.
type Output struct {
	// Orchestrator is fully wired but not started. The caller starts it.
	Orchestrator *orchestrator.Orchestrator

	// Config is the exact OrchestratorConfig the orchestrator was built
	// with. It is exposed so a test can assert that every field the type
	// declares was deliberately set, which is the guard that keeps a newly
	// added subsystem from being declared in the config type and forgotten
	// here. The built config is otherwise unreachable from outside the
	// orchestrator, and the alternative is a test-only accessor on the
	// orchestrator itself.
	Config orchestrator.OrchestratorConfig
}

// validateInput refuses a half-wired Build. Every field here is something the
// orchestrator cannot recover from at runtime, so a missing one is a
// programming error caught at startup rather than a nil deref mid-reconcile.
func validateInput(in Input) error {
	switch {
	case in.Logger == nil:
		return fmt.Errorf("wire: Logger is required")
	case in.DB == nil:
		return fmt.Errorf("wire: DB is required")
	case in.Registry == nil:
		return fmt.Errorf("wire: Registry is required")
	case in.CatalogCache == nil:
		return fmt.Errorf("wire: CatalogCache is required")
	}
	return nil
}

// Build constructs the orchestrator and everything it owns.
func Build(in Input) (*Output, error) {
	if err := validateInput(in); err != nil {
		return nil, err
	}

	logger := in.Logger
	traefikConfigPath := filepath.Join(in.TraefikDynamicDir, "apps-routes.yml")
	logger.Info("orchestrator paths", "traefikConfigPath", traefikConfigPath)

	runtime, err := resolveRuntime(in.Runtime.Containers)
	if err != nil {
		return nil, err
	}

	config := buildOrchestratorConfig(in, runtime, loadCatalogGraph(in, logger), traefikConfigPath)

	orch := orchestrator.NewOrchestrator(
		graph.New(graph.NewMapRepository()),
		in.Registry,
		in.CatalogCache,
		in.DataDir,
		logger,
		config,
	)
	logger.Info("lifecycle orchestrator initialized")

	return &Output{
		Orchestrator: orch,
		Config:       config,
	}, nil
}

// resolveRuntime picks the container runtime: the one supplied, or a Podman
// runtime built here. An appliance that cannot start a container has nothing
// to converge, so a failure here is fatal rather than degraded.
func resolveRuntime(supplied containerruntime.Runtime) (containerruntime.Runtime, error) {
	if supplied != nil {
		return supplied, nil
	}
	client, err := podman.NewClient()
	if err != nil {
		return nil, fmt.Errorf("wire: container runtime unavailable: %w", err)
	}
	return containerruntime.NewPodmanRuntime(client), nil
}

// loadCatalogGraph builds the dependency graph the install and uninstall
// planners use to resolve integrations and auto-install required providers. A
// load failure leaves it nil, which makes those intents unable to plan rather
// than plan against a stale graph.
func loadCatalogGraph(in Input, logger *slog.Logger) *catalog.AppGraph {
	g, err := catalog.NewLoader(in.AppsDir).LoadGraph()
	if err != nil {
		logger.Error("failed to build catalog graph", "error", err)
		return nil
	}
	logger.Info("catalog dependency graph built", "apps", len(g.GetApps()))
	return g
}

// buildOrchestratorConfig passes the subsystem values through to the
// orchestrator and fills only the collaborators Build constructs itself.
func buildOrchestratorConfig(
	in Input,
	runtime containerruntime.Runtime,
	catalogGraph *catalog.AppGraph,
	traefikConfigPath string,
) orchestrator.OrchestratorConfig {
	tuning := in.Tuning
	tuning.SelfHealInterval = resolveSelfHealInterval(tuning.SelfHealInterval)

	runtimeCfg := in.Runtime
	runtimeCfg.Containers = runtime
	runtimeCfg.TraefikGen = traefikgen.NewGenerator(traefikConfigPath)

	stores := in.Stores
	stores.Operations = store.NewOperationStore(in.DB)
	stores.Positions = store.NewPositionStore(in.DB)

	return orchestrator.OrchestratorConfig{
		Tuning:       tuning,
		Runtime:      runtimeCfg,
		Stores:       stores,
		SSO:          in.SSO,
		Hosts:        in.Hosts,
		CatalogGraph: catalogGraph,
	}
}

// resolveSelfHealInterval turns the configured reconcile interval into the
// value the orchestrator runs with. Zero means the caller had no opinion, so
// the framework default applies. A negative value is a deliberate "no
// periodic pass" and passes straight through: the zero value cannot carry
// both meanings, and silently disabling the feature because nobody set an
// environment variable is the worse failure by a wide margin.
func resolveSelfHealInterval(in time.Duration) time.Duration {
	if in == 0 {
		return orchestrator.DefaultSelfHealInterval
	}
	return in
}
