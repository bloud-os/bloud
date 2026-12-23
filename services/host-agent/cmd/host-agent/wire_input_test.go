// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"log/slog"
	"testing"
	"time"

	"github.com/bloud-os/bloud/pkg/authentik"
	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/services/host-agent/internal/api"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/config"
	containerruntime "github.com/bloud-os/bloud/services/host-agent/internal/container"
	"github.com/bloud-os/bloud/services/host-agent/internal/eventbus"
	"github.com/bloud-os/bloud/services/host-agent/internal/hostset"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/bloud-os/bloud/services/host-agent/internal/testdb"
	"github.com/bloud-os/bloud/services/host-agent/internal/timezone"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// wireInput maps each stack collaborator into its orchestrator subsystem
// struct, and leaves the SSO provisioner nil when no Authentik client exists.
func TestWireInputComposesSubsystemConfigs(t *testing.T) {
	database := testdb.SetupTestDB(t)
	cfg := &config.Config{
		AppsDir:           "apps",
		DataDir:           "data",
		TraefikDynamicDir: "traefik",
		TraefikPort:       8443,
		ReconcileInterval: 7 * time.Second,
		ImageGCGrace:      2 * time.Hour,
		SSOBaseURL:        "https://bloud.example.com:8443",
		SSOHostSecret:     "host-secret",
		SSOAuthentikURL:   "https://bloud.example.com:8443",
		SSOIssuerURL:      "https://bloud.example.com:8443",
		LDAPHost:          "ldap.internal",
		LDAPBindPassword:  "ldap-secret",
	}
	stack := &agentStack{
		cfg:          cfg,
		database:     database,
		runtime:      containerruntime.NewPodmanRuntime(nil),
		app:          store.NewAppStore(database),
		settings:     store.NewSettingsStore(database),
		externalApps: store.NewExternalAppStore(database),
		catalog:      catalog.NewMemoryCache(),
		registry:     configurator.NewRegistry(slog.New(slog.DiscardHandler), configurator.Deps{}),
		eventsBus:    eventbus.New(),
		vars:         configurator.NewTemplateVars(nil),
		hosts:        hostset.Static(hostset.Default()),
		timezone:     timezone.Fixed("Europe/Berlin"),
		authClient:   authentik.NewClient("http://127.0.0.1:9001", "token"),
		authRef:      &api.AuthRef{},
	}

	in := stack.wireInput()

	assert.Equal(t, cfg.AppsDir, in.AppsDir)
	assert.Equal(t, cfg.DataDir, in.DataDir)
	assert.Equal(t, cfg.TraefikDynamicDir, in.TraefikDynamicDir)
	assert.Equal(t, cfg.ReconcileInterval, in.Tuning.SelfHealInterval)
	assert.Equal(t, cfg.ImageGCGrace, in.Tuning.ImageGCGrace)
	assert.Same(t, stack.eventsBus, in.Tuning.Events)
	assert.Same(t, stack.runtime, in.Runtime.Containers)
	assert.Equal(t, cfg.TraefikPort, in.Runtime.TraefikPort)
	assert.Same(t, stack.timezone, in.Runtime.Timezone)
	assert.Same(t, stack.vars, in.Runtime.TemplateVars)
	assert.Equal(t, stack.app, in.Stores.AppStore)
	assert.Equal(t, stack.settings, in.Stores.Settings)
	assert.Equal(t, cfg.Secrets, in.Stores.Secrets)
	assert.Equal(t, stack.externalApps, in.Stores.ExternalApps)
	assert.Equal(t, stack.authClient, in.SSO.SSO)
	assert.Equal(t, cfg.SSOBaseURL, in.SSO.SSOBaseURL)
	assert.Equal(t, cfg.SSOHostSecret, in.SSO.SSOHostSecret)
	assert.Equal(t, cfg.SSOAuthentikURL, in.SSO.SSOAuthentikURL)
	assert.Equal(t, cfg.SSOIssuerURL, in.SSO.SSOIssuerURL)
	require.NotNil(t, in.SSO.LDAPOutput)
	assert.Equal(t, "ldap.internal", in.SSO.LDAPOutput.Host)
	assert.Equal(t, stack.hosts, in.Hosts.Hosts)
	assert.NotNil(t, in.Hosts.OnHostsChanged)

	stack.authClient = nil
	in = stack.wireInput()
	assert.Nil(t, in.SSO.SSO, "a nil Authentik client must leave the provisioner nil")
}
