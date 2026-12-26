// SPDX-License-Identifier: AGPL-3.0-only

package wire

import (
	"context"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bloud-os/bloud/pkg/authentik"
	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	containerruntime "github.com/bloud-os/bloud/services/host-agent/internal/container"
	"github.com/bloud-os/bloud/services/host-agent/internal/eventbus"
	"github.com/bloud-os/bloud/services/host-agent/internal/hostset"
	"github.com/bloud-os/bloud/services/host-agent/internal/secrets"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/bloud-os/bloud/services/host-agent/internal/testdb"
	"github.com/bloud-os/bloud/services/host-agent/internal/timezone"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/services/host-agent/internal/engine/orchestrator"
)

// recordingRuntime is a container runtime that records every call. Build must
// not touch it: constructing an orchestrator is not the same as driving one.
type recordingRuntime struct {
	calls []string
}

func (r *recordingRuntime) EnsureNetwork(_ context.Context, name string) error {
	r.calls = append(r.calls, "EnsureNetwork:"+name)
	return nil
}

func (r *recordingRuntime) Ensure(_ context.Context, _ containerruntime.Spec) (containerruntime.EnsureResult, error) {
	r.calls = append(r.calls, "Ensure")
	return containerruntime.EnsureResult{}, nil
}

func (r *recordingRuntime) Remove(_ context.Context, name string) error {
	r.calls = append(r.calls, "Remove:"+name)
	return nil
}

func (r *recordingRuntime) RemoveNetwork(_ context.Context, name string) error {
	r.calls = append(r.calls, "RemoveNetwork:"+name)
	return nil
}

func (r *recordingRuntime) Inspect(_ context.Context, name string) (containerruntime.State, error) {
	r.calls = append(r.calls, "Inspect:"+name)
	return containerruntime.State{}, nil
}

func (r *recordingRuntime) Exec(_ context.Context, name string, _ []string) error {
	r.calls = append(r.calls, "Exec:"+name)
	return nil
}

func (r *recordingRuntime) ListContainers(_ context.Context) ([]containerruntime.ContainerInfo, error) {
	r.calls = append(r.calls, "ListContainers")
	return nil, nil
}

// baseInput returns a fully populated Input: every required field set, and
// every optional collaborator present so a test that removes one is asserting
// a deliberate difference rather than an accident.
func baseInput(t *testing.T) Input {
	t.Helper()

	db := testdb.SetupTestDB(t)
	appsDir := t.TempDir()

	return Input{
		Logger:            slog.New(slog.DiscardHandler),
		DB:                db,
		CatalogCache:      catalog.NewMemoryCache(),
		Registry:          configurator.NewRegistry(slog.New(slog.DiscardHandler), configurator.Deps{}),
		AppsDir:           appsDir,
		DataDir:           t.TempDir(),
		TraefikDynamicDir: t.TempDir(),
		Tuning: orchestrator.TuningConfig{
			Events: eventbus.New(),
		},
		Runtime: orchestrator.RuntimeConfig{
			Containers:   &recordingRuntime{},
			TemplateVars: configurator.NewTemplateVars(map[string]string{"postgresPassword": "pw"}),
			TraefikPort:  80,
			AgentPort:    3000,
			// An empty state, not nil: the clock is always wired in the product
			// path, and the completeness guard must keep failing a build that
			// forgot it.
			Timezone: timezone.Fixed(""),
		},
		Stores: orchestrator.StoresConfig{
			AppStore:     store.NewAppStore(db),
			Settings:     store.NewSettingsStore(db),
			Secrets:      secrets.NewManager(filepath.Join(t.TempDir(), "secrets.json")),
			ExternalApps: store.NewExternalAppStore(db),
		},
		SSO: orchestrator.SSOConfig{
			SSO:             authentik.NewClient("http://127.0.0.1:9999", "test-token"),
			LDAPOutput:      &configurator.LDAPOutput{Host: "127.0.0.1", Port: 3389},
			SSOBaseURL:      "http://localhost:8080",
			SSOHostSecret:   "host-secret",
			SSOAuthentikURL: "http://sso.localhost:8080",
			SSOIssuerURL:    "http://sso.localhost:8080",
		},
		Hosts: orchestrator.HostsConfig{
			Hosts:          hostset.Static(hostset.Default()),
			OnHostsChanged: func() {},
		},
	}
}

func TestBuildReturnsAWiredOrchestrator(t *testing.T) {
	out, err := Build(baseInput(t))

	require.NoError(t, err)
	require.NotNil(t, out)
	require.NotNil(t, out.Orchestrator, "Build must return an orchestrator")
}

// Build must not drive anything. A builder that converged on its way out would
// start containers before the caller is ready, and would make the
// completeness assertions below race a live loop.
func TestBuildHasNoRuntimeSideEffects(t *testing.T) {
	rt := &recordingRuntime{}
	in := baseInput(t)
	in.Runtime.Containers = rt

	out, err := Build(in)
	require.NoError(t, err)

	assert.Empty(t, rt.calls, "Build must not call the container runtime")
	assert.True(t, out.Orchestrator.LastConverged().IsZero(),
		"Build must not run a convergence pass")
}

// The identity provider is optional: a runtime with no Authentik still boots,
// it just cannot provision SSO. Both SSO-facing config fields must go nil
// together, or a half-disabled provisioner is worse than an absent one.
func TestBuildWithoutAuthentikDisablesBothSSOProvisioners(t *testing.T) {
	in := baseInput(t)
	in.SSO.SSO = nil

	out, err := Build(in)
	require.NoError(t, err)

	assert.Nil(t, out.Config.SSO.SSO, "no identity provider means no SSO provisioner")
}

func TestBuildWithAuthentikWiresTheSSOProvisioner(t *testing.T) {
	out, err := Build(baseInput(t))
	require.NoError(t, err)

	assert.NotNil(t, out.Config.SSO.SSO)
}

// The supplied runtime wins over the podman fallback, so a caller that owns
// its runtime keeps ownership.
func TestBuildUsesTheSuppliedRuntime(t *testing.T) {
	rt := &recordingRuntime{}
	in := baseInput(t)
	in.Runtime.Containers = rt

	out, err := Build(in)
	require.NoError(t, err)

	assert.Same(t, rt, out.Config.Runtime.Containers)
}

// A host-change callback is how the API layer re-ensures its OAuth app after
// an admin changes hosts. If it were dropped, host changes would silently stop
// updating redirect URIs.
func TestBuildPassesTheHostChangeCallback(t *testing.T) {
	called := false
	in := baseInput(t)
	in.Hosts.OnHostsChanged = func() { called = true }

	out, err := Build(in)
	require.NoError(t, err)

	require.NotNil(t, out.Config.Hosts.OnHostsChanged)
	out.Config.Hosts.OnHostsChanged()
	assert.True(t, called, "the callback must reach the orchestrator config intact")
}

func TestBuildRejectsMissingRequiredFields(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(*Input)
		wantErr string
	}{
		{"logger", func(in *Input) { in.Logger = nil }, "Logger is required"},
		{"db", func(in *Input) { in.DB = nil }, "DB is required"},
		{"registry", func(in *Input) { in.Registry = nil }, "Registry is required"},
		{"catalog cache", func(in *Input) { in.CatalogCache = nil }, "CatalogCache is required"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := baseInput(t)
			tc.mutate(&in)

			out, err := Build(in)

			require.Error(t, err, "a missing required field must fail the build")
			assert.Nil(t, out)
			assert.Contains(t, err.Error(), tc.wantErr)
			assert.True(t, strings.HasPrefix(err.Error(), "wire:"),
				"the error should name the package that rejected it")
		})
	}
}

// Build passes each subsystem struct through to the orchestrator config, so a
// field added inside a subsystem is not lost in a field-by-field copy here.
func TestBuildPassesSubsystemConfigThrough(t *testing.T) {
	in := baseInput(t)
	in.Tuning.Events = eventbus.New()
	in.Tuning.ImageGCGrace = 12 * time.Hour
	in.Runtime.TraefikPort = 8443
	in.Runtime.AgentPort = 3100
	in.SSO.SSOBaseURL = "https://bloud.example.com:8443"
	in.SSO.SSOHostSecret = "specific-host-secret"
	in.Hosts.OnHostsChanged = nil

	out, err := Build(in)
	require.NoError(t, err)

	assert.Same(t, in.Tuning.Events, out.Config.Tuning.Events)
	assert.Equal(t, 12*time.Hour, out.Config.Tuning.ImageGCGrace)
	assert.Equal(t, 8443, out.Config.Runtime.TraefikPort)
	assert.Equal(t, 3100, out.Config.Runtime.AgentPort)
	assert.Same(t, in.Runtime.Timezone, out.Config.Runtime.Timezone)
	assert.Equal(t, in.Runtime.TemplateVars, out.Config.Runtime.TemplateVars)
	assert.Equal(t, in.Stores.AppStore, out.Config.Stores.AppStore)
	assert.Equal(t, in.Stores.Settings, out.Config.Stores.Settings)
	assert.Equal(t, in.Stores.Secrets, out.Config.Stores.Secrets)
	assert.Equal(t, in.Stores.ExternalApps, out.Config.Stores.ExternalApps)
	assert.Equal(t, in.SSO.SSO, out.Config.SSO.SSO)
	assert.Equal(t, in.SSO.SSOBaseURL, out.Config.SSO.SSOBaseURL)
	assert.Equal(t, in.SSO.SSOHostSecret, out.Config.SSO.SSOHostSecret)
	assert.Equal(t, in.Hosts.Hosts, out.Config.Hosts.Hosts)
	assert.Nil(t, out.Config.Hosts.OnHostsChanged)
	assert.NotNil(t, out.Config.Runtime.TraefikGen)
	assert.NotNil(t, out.Config.Stores.Operations)
	assert.NotNil(t, out.Config.Stores.Positions)
	assert.NotNil(t, out.Config.Stores.Revisions)
}

func TestResolveSelfHealInterval(t *testing.T) {
	// Unset means the framework default, never "off": a deployment that
	// forgot the environment variable must still self-heal.
	assert.Equal(t, orchestrator.DefaultSelfHealInterval, resolveSelfHealInterval(0))

	// An explicit interval is honored verbatim.
	assert.Equal(t, 15*time.Second, resolveSelfHealInterval(15*time.Second))

	// A negative value is the deliberate disable and must not be replaced
	// by the default on the way through.
	assert.Negative(t, resolveSelfHealInterval(-1))
}

func TestBuildSetsSelfHealInterval(t *testing.T) {
	in := baseInput(t)
	in.Tuning.SelfHealInterval = 7 * time.Second

	out, err := Build(in)
	require.NoError(t, err)
	assert.Equal(t, 7*time.Second, out.Config.Tuning.SelfHealInterval)
}
