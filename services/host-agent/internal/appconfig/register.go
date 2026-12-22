// SPDX-License-Identifier: AGPL-3.0-only

// Package appconfig wires system-infrastructure configurators with the
// registry and links in the app catalog's self-registering configurators.
//
// User-app configurators are NOT registered here: the apps module owns that
// list (see apps/registry.go). Calling apps.RegisterAll() links every user-app
// factory, which each app package registers from its own init() (see
// apps/<name>/registration.go); the registry instantiates them lazily on first
// lookup. This file wires only the system configurators (Traefik, Authentik
// server, and the bloud-mcp bearer mint), which are always needed.
//
// Adding an app therefore touches apps/registry.go only: never this file.
package appconfig

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"

	"github.com/bloud-os/bloud/apps"
	"github.com/bloud-os/bloud/apps/authentik"
	"github.com/bloud-os/bloud/apps/bloud-mcp"
	"github.com/bloud-os/bloud/pkg/appasset"
	"github.com/bloud-os/bloud/pkg/appclient"
	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/services/host-agent/internal/config"
	containerruntime "github.com/bloud-os/bloud/services/host-agent/internal/container"
	"github.com/bloud-os/bloud/services/host-agent/internal/hostset"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/bloud-os/bloud/services/host-agent/web/static"
)

// RegisterSystem registers the system configurators (Traefik, Authentik server)
// as lazy factories, the same way the user app catalog registers its own, and
// links the user-app factories.
//
// A factory is only instantiated on first lookup (see
// configurator.RegisterFactory), so the Traefik configurator, which needs a
// container runtime, is not built in a mode that has none, and both system
// configurators receive the same Deps bundle the user apps do.
func RegisterSystem(
	cfg *config.Config,
	runtime containerruntime.Runtime,
	templateVars *configurator.TemplateVars,
) {
	// Link every user-app configurator factory before wiring the system ones.
	// Idempotent: the registration itself already ran in each app's init().
	apps.RegisterAll()

	configurator.RegisterFactory("apps-traefik", func(configurator.Deps) (configurator.NodeLifecycle, error) {
		if runtime == nil {
			return nil, fmt.Errorf("traefik configurator requires a container runtime")
		}
		return NewTraefikConfigurator(
			runtime,
			cfg.TraefikPort,
			cfg.Port,
			cfg.AuthentikPort,
			cfg.DataDir,
			cfg.TrustedProxyNets,
		), nil
	})

	// bloud-mcp is a system app too, but it needs no runtime: its configurator
	// only mints the bearer the /mcp listener validates.
	configurator.RegisterFactory("bloud-mcp", func(deps configurator.Deps) (configurator.NodeLifecycle, error) {
		return bloudmcp.NewConfigurator(deps), nil
	})

	configurator.RegisterFactory("apps-authentik-server", func(deps configurator.Deps) (configurator.NodeLifecycle, error) {
		return authentik.NewServerConfigurator(deps, authentik.Params{
			Port:                    cfg.AuthentikPort,
			BootstrapPassword:       cfg.AuthentikAdminPassword,
			BootstrapEmail:          cfg.AuthentikAdminEmail,
			TokenKey:                cfg.AuthentikToken,
			LDAPBindPassword:        cfg.LDAPBindPassword,
			CalDAVServicePassword:   cfg.CalDAVServicePassword,
			CalendarServicePassword: cfg.CalendarServicePassword,
			BrandingCSS:             static.AuthentikBrandingCSS,
			AppsDir:                 cfg.AppsDir,
			TemplateVars:            templateVars,
		}), nil
	})
}

// AppDeps builds the dependency set passed to app configurator factories.
// hosts may be nil (tests/CLI mode), in which case the static SSO base URL
// is used.
// restartContainer (may be nil in CLI/tests) forces a running container to
// re-exec and reload on-disk config; plumbed into Deps.Runtime.
// exec (may be nil in CLI/tests) is the host-runtime callback configurators use
// to run a command inside a container and read its output; it is plumbed
// straight into Deps.Exec.
// containerRunning (may be nil in CLI/tests) is the host-runtime callback
// configurators use to tell a stopped container from a running one; it is
// plumbed straight into Deps.ContainerRunning.
// operatorUsername (may be nil in CLI/tests) returns the first-run operator's
// login name, the principal apps that create per-user state act under.
// settings (may be nil in CLI/tests) reads the instance settings rows.
func AppDeps(cfg *config.Config, logger *slog.Logger, hosts *hostset.Resolver, restartContainer func(ctx context.Context, name string) error, exec configurator.ExecFunc, containerRunning configurator.ContainerRunningFunc, operatorUsername func() string, settings store.SettingsStoreInterface) configurator.Deps {
	primaryBaseURL := func() string {
		if hosts != nil {
			return hosts.Get().PrimaryBaseURL()
		}
		return cfg.SSOBaseURL
	}
	// One process-shared transport for every app HTTP client: connection
	// pooling across reconciliation cycles, one dial timeout, one keep-alive
	// policy for the whole runtime.
	transport := appclient.DefaultTransport()
	return configurator.Deps{
		Logger:   logger,
		Secrets:  cfg.Secrets,
		Settings: settings,
		Identity: configurator.IdentityDeps{
			OperatorEmail:    cfg.AuthentikAdminEmail,
			OperatorUsername: operatorUsername,
		},
		Address: configurator.AddressDeps{
			PrimaryBaseURL: primaryBaseURL,
			TraefikPort:    cfg.TraefikPort,
		},
		Runtime: configurator.RuntimeDeps{
			RestartContainer: restartContainer,
			Exec:             exec,
			ContainerRunning: containerRunning,
		},
		HTTP: appclient.Factory{
			Transport: transport,
			Retry:     appclient.DefaultRetry,
			Logger:    logger,
		},
		Assets: appasset.Installer{
			CacheDir: filepath.Join(cfg.DataDir, "asset-cache"),
			Retry:    appclient.DefaultRetry,
		},
	}
}
