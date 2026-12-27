// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

// The per-app config path: the declared defaults merge with the operator's
// stored values, and the result reaches the configurator on every pass. These
// cover the merge rules and the resync pass that carries a stored value the
// operator changed after the app was already running.

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	containerruntime "github.com/bloud-os/bloud/services/host-agent/internal/container"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/graph"
)

const (
	configNode = "apps-config-target"
	configApp  = "config-target"
)

// configSchema is the declared config block the fixtures use: one field with
// a default of each type, and one field per type with no default.
func configSchema() map[string]catalog.ConfigField {
	return map[string]catalog.ConfigField{
		"mode":  {Type: "string", Default: "fast"},
		"limit": {Type: "int", Default: 60},
		"debug": {Type: "bool"},
		"label": {Type: "string"},
	}
}

func TestBuildAppConfig_DefaultsWithoutStoredValues(t *testing.T) {
	app := &catalog.App{CatalogID: configApp, Config: configSchema()}

	got := BuildAppConfig(app, nil)

	assert.Equal(t, map[string]any{
		"mode":  "fast",
		"limit": 60,
		"debug": false,
		"label": "",
	}, got, "declared defaults stand, and an undeclared default is the type's zero value")
}

func TestBuildAppConfig_StoredValuesOverrideDefaults(t *testing.T) {
	app := &catalog.App{CatalogID: configApp, Config: configSchema()}

	got := BuildAppConfig(app, map[string]any{
		"mode":  "slow",
		"limit": float64(30), // stored values arrive from JSON, where a number is a float64
		"debug": true,
	})

	assert.Equal(t, "slow", got["mode"])
	assert.Equal(t, 30, got["limit"], "an int field normalizes the JSON number")
	assert.Equal(t, true, got["debug"])
	assert.Equal(t, "", got["label"], "a field the operator never set keeps its default")
}

func TestBuildAppConfig_InvalidStoredValueIsIgnored(t *testing.T) {
	app := &catalog.App{CatalogID: configApp, Config: configSchema()}

	got := BuildAppConfig(app, map[string]any{
		"mode":  5,      // a number where a string is declared
		"limit": "soon", // a string where an int is declared
		"ghost": true,   // a key the app does not declare
	})

	assert.Equal(t, "fast", got["mode"], "the default stands when the stored value does not match the type")
	assert.Equal(t, 60, got["limit"])
	assert.NotContains(t, got, "ghost", "an undeclared key never reaches the configurator")
}

// A fractional number does not carry the int type. Truncating it would hand
// the app a number the operator never stored, so the default stands.
func TestBuildAppConfig_FractionalStoredIntIsIgnored(t *testing.T) {
	app := &catalog.App{CatalogID: configApp, Config: configSchema()}

	got := BuildAppConfig(app, map[string]any{"limit": 30.5})

	assert.Equal(t, 60, got["limit"], "a stored 30.5 does not match the int type")
}

// recordingConfigurator captures the AppState every PreStart receives, which
// is how a test reads what the pass handed the app.
type recordingConfigurator struct {
	mu     sync.Mutex
	node   string
	states []*configurator.AppState
}

func (c *recordingConfigurator) Name() string { return c.node }

func (c *recordingConfigurator) PreStart(_ context.Context, state *configurator.AppState) (configurator.PreStartResult, error) {
	c.mu.Lock()
	c.states = append(c.states, state)
	c.mu.Unlock()
	return configurator.NoRestart(), nil
}

func (c *recordingConfigurator) PostStart(_ context.Context, _ *configurator.AppState) error {
	return nil
}

func (c *recordingConfigurator) recorded() []*configurator.AppState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]*configurator.AppState(nil), c.states...)
}

// The whole path in one pass: a running node with a stored config value gets
// it through AppState.Config, and a later store change reaches the next
// pass's PreStart without recreating the container, because PreStart reports
// no restart.
func TestResync_PassHandsStoredConfigToPreStart(t *testing.T) {
	g := graph.New(graph.NewMapRepository())
	require.NoError(t, g.AddNode(configNode))
	require.NoError(t, g.SetTargetStatus(configNode, graph.StatusRunning))
	require.NoError(t, g.SetActualStatus(configNode, graph.StatusRunning, ""))

	apps := NewFakeAppStore()
	require.NoError(t, apps.Install(configApp, "Config Target", "1", nil, nil))
	require.NoError(t, apps.SetAppConfig(configApp, map[string]any{"mode": "slow"}))

	cat := NewFakeCatalogCache()
	cat.AddApp(&catalog.App{
		CatalogID:  configApp,
		Config:     configSchema(),
		Containers: []catalog.ContainerDef{{Name: configNode, Image: "example/config-target:1.0"}},
	})

	rt := newLiveRuntime()
	rt.set(configNode, containerruntime.State{Exists: true, Running: true})

	cfg := &recordingConfigurator{node: configNode}
	registry := new(MockConfiguratorRegistry)
	registry.On("Get", mock.Anything).Return(cfg).Maybe()

	orch := NewOrchestrator(g, registry, cat, t.TempDir(), newTestLogger(), OrchestratorConfig{
		Tuning:  TuningConfig{HealthCheckTimeout: 100 * time.Millisecond},
		Runtime: RuntimeConfig{Containers: rt},
		Stores:  StoresConfig{AppStore: apps},
	})
	orch.registerContainerOwner(configNode, configApp)

	require.NoError(t, orch.Reconcile(context.Background()))

	states := cfg.recorded()
	require.Len(t, states, 1, "the resync pass ran PreStart once")
	assert.Equal(t, map[string]any{
		"mode":  "slow",
		"limit": 60,
		"debug": false,
		"label": "",
	}, states[0].Config, "the stored value overrides its default, the rest stand")

	// The operator changes the value after the app is already running.
	require.NoError(t, apps.SetAppConfig(configApp, map[string]any{"mode": "medium", "debug": true}))
	rt.resetCounts()
	require.NoError(t, orch.Reconcile(context.Background()))

	states = cfg.recorded()
	require.Len(t, states, 2, "the next pass ran PreStart again")
	assert.Equal(t, "medium", states[1].Config["mode"])
	assert.Equal(t, true, states[1].Config["debug"])

	ensures, removes, _ := rt.counts()
	assert.Equal(t, 0, ensures, "no restart was reported, so no container was created")
	assert.Equal(t, 0, removes, "no restart was reported, so no container was removed")
	assert.Equal(t, graph.StatusRunning, func() graph.NodeStatus {
		node, err := g.GetNode(configNode)
		require.NoError(t, err)
		return node.ActualStatus
	}())
}

// An app that declares no config keeps a nil Config: there is nothing to
// merge, and a configurator for such an app never reads the field.
func TestBuildAppState_AppWithNoConfigDeclaresNone(t *testing.T) {
	g := graph.New(graph.NewMapRepository())
	apps := NewFakeAppStore()
	cat := NewFakeCatalogCache()
	cat.AddApp(&catalog.App{CatalogID: "plain-app"})

	orch := NewOrchestrator(g, new(MockConfiguratorRegistry), cat, t.TempDir(), newTestLogger(), OrchestratorConfig{
		Stores: StoresConfig{AppStore: apps},
	})

	state := orch.buildAppState("plain-app")
	assert.Nil(t, state.Config)
}

// SSOEnabled tells a configurator to write its SSO configuration, so it stays
// off when a native-oidc or ldap app has no provider output to configure with.
// Forward-auth needs no provider output and stays enabled.
func TestBuildAppState_SSOEnabledRequiresResolvedProvider(t *testing.T) {
	hosted := SSOConfig{
		SSOHostSecret:   "test-host-secret",
		SSOBaseURL:      "http://localhost:8080",
		SSOAuthentikURL: "http://sso.localhost:8080",
	}
	cases := []struct {
		name     string
		strategy string
		sso      SSOConfig
		want     bool
	}{
		{name: "native-oidc without provider output", strategy: "native-oidc", want: false},
		{name: "native-oidc with provider output", strategy: "native-oidc", sso: hosted, want: true},
		{name: "ldap without provider output", strategy: "ldap", want: false},
		{name: "ldap with provider output", strategy: "ldap", sso: SSOConfig{
			LDAPOutput: &configurator.LDAPOutput{Host: "apps-authentik-ldap", Port: 3389, BaseDN: "dc=example"},
		}, want: true},
		{name: "forward-auth needs no provider output", strategy: "forward-auth", want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			const appID = "sso-app"
			g := graph.New(graph.NewMapRepository())
			cat := NewFakeCatalogCache()
			cat.AddApp(&catalog.App{CatalogID: appID, SSO: catalog.SSO{Strategy: tc.strategy}})

			orch := NewOrchestrator(g, new(MockConfiguratorRegistry), cat, t.TempDir(), newTestLogger(), OrchestratorConfig{
				SSO:    tc.sso,
				Stores: StoresConfig{AppStore: NewFakeAppStore()},
			})

			state := orch.buildAppState(appID)
			assert.Equal(t, tc.want, state.SSOEnabled)
			if tc.strategy == "native-oidc" {
				assert.Equal(t, tc.want, state.OIDC != nil)
			}
			if tc.strategy == "ldap" {
				assert.Equal(t, tc.want, state.LDAP != nil)
			}
		})
	}
}
