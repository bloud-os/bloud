// SPDX-License-Identifier: AGPL-3.0-only

// Package coder integrates Coder with Bloud.
//
// Coder reads every setting that differs per install from its environment at
// startup: the access URL it builds its sign-in and workspace routes from,
// and the OIDC client the identity provider mints for this install. The image
// has no config file and its entrypoint is `coder server`, so none of it can
// reach a running container: the configurator writes an env file the runtime
// reads on the host and passes into the container at create time, and a
// changed file asks for the recreate that re-reads it.
package coder

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/pkg/managedfile"
)

const (
	// appName is the log and URL identity for Coder.
	appName = "coder"

	// nodeName is the graph node this configurator owns.
	nodeName = "apps-coder"

	// defaultPort is the host-side port the app is published on, the value the
	// constructor uses when registration passes 0. It matches metadata.yaml's
	// `port`. The container listens on 3000, the image's own choice; the host
	// side is Bloud's to choose, and 3000 belongs to the host-agent API.
	defaultPort = 7080

	// configDirName holds the env file the runtime reads on the host. It is
	// not mounted into the container: the values reach it through the create
	// call.
	configDirName = "config"
	envFileName   = "env"
)

// Configurator owns the apps-coder node.
type Configurator struct {
	configurator.Base
}

// NewConfigurator builds the Coder node configurator.
func NewConfigurator(port int) *Configurator {
	return &Configurator{Base: configurator.NewBase(port, defaultPort, nodeName)}
}

// PreStart writes the env file the container is created from. It asks for a
// recreate only when the file's bytes changed, so a steady-state resync is a
// read.
func (c *Configurator) PreStart(_ context.Context, state *configurator.AppState) (configurator.PreStartResult, error) {
	path := filepath.Join(state.DataPath, configDirName, envFileName)
	changed, err := managedfile.Render(path, managedfile.ModeHostOnly, func() (string, error) {
		return renderEnvFile(state), nil
	})
	if err != nil {
		return configurator.NoRestart(), fmt.Errorf("coder: write %s: %w", envFileName, err)
	}
	if !changed {
		return configurator.NoRestart(), nil
	}
	// The env file is read at container create time. A moved address or a
	// late-arriving OIDC client only reaches a recreated container.
	return configurator.MustRestart("coder: app config rewritten"), nil
}

// PostStart has nothing to do: every setting Coder reads is an environment
// variable, and the env file carries all of them. There is no setup wizard to
// complete and no API to call.
func (c *Configurator) PostStart(_ context.Context, _ *configurator.AppState) error {
	return nil
}

// renderEnvFile renders the env file from the current state. The access URL
// is read on every pass, so an address change in Settings reaches the file
// without re-registering the configurator. The OIDC block appears once the
// identity provider has provisioned a client, which can be a pass after the
// first start: Authentik may be installed after Coder.
func renderEnvFile(state *configurator.AppState) string {
	var b strings.Builder
	fmt.Fprintf(&b, "CODER_ACCESS_URL=%s\n", state.AppExternalURL(appName))
	if state.OIDC != nil {
		fmt.Fprintf(&b, "CODER_OIDC_ISSUER_URL=%s\n", state.OIDC.IssuerURL)
		fmt.Fprintf(&b, "CODER_OIDC_CLIENT_ID=%s\n", state.OIDC.ClientID)
		fmt.Fprintf(&b, "CODER_OIDC_CLIENT_SECRET=%s\n", state.OIDC.ClientSecret)
	}
	return b.String()
}
