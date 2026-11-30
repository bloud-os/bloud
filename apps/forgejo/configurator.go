// SPDX-License-Identifier: AGPL-3.0-only

// Package forgejo integrates Forgejo with Bloud.
//
// The integration has two halves, and they run in different places. The static
// settings and the instance address go into an env file the container reads at
// startup, because Forgejo merges `FORGEJO__section__KEY` variables into its own
// app.ini. The OpenID Connect sign-in cannot go there: Forgejo keeps an OAuth2
// authentication source in its database and offers no config-file form of one,
// so PostStart creates it with the app's own admin CLI.
package forgejo

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/pkg/managedfile"
)

const (
	appName  = "forgejo"
	nodeName = "apps-forgejo"

	// defaultPort is the host-side port the app is published on, the value the
	// constructor uses when registration passes 0. It matches metadata.yaml's
	// `port`. The container listens on 3000, which is the image's own choice; the
	// host side is Bloud's to choose, and 3000 belongs to the host-agent API.
	defaultPort = 9418

	// dataDirName is the tree mounted at /var/lib/gitea: the SQLite database,
	// the repositories, the avatars, and the custom directory.
	dataDirName = "data"
	// configDirName holds the env file the runtime reads on the host. It is not
	// mounted: the values reach the container through the create call.
	configDirName = "config"
	envFileName   = "env"

	// writableDirMode is the mode of the mounted data directory. The image ends
	// in `USER 1000:1000`, and under rootless podman that uid is not the host
	// user who owns the bind mount, so the 0755 directory the orchestrator
	// creates is read-only to the process that needs it. See apps/terminus.
	writableDirMode = 0o777
)

// Configurator owns the apps-forgejo node.
type Configurator struct {
	configurator.Base
	deps   configurator.Deps
	logger *slog.Logger
}

// NewConfigurator builds the Forgejo node configurator.
func NewConfigurator(port int, deps configurator.Deps) *Configurator {
	return &Configurator{
		Base:   configurator.NewBase(port, defaultPort, nodeName),
		deps:   deps,
		logger: configurator.AppLogger(deps.Logger, appName),
	}
}

// PreStart opens the mounted data directory to the container's user and writes
// the env file the image merges into app.ini at startup. It asks for a recreate
// only when the file's bytes changed, so a steady-state resync is a read.
func (c *Configurator) PreStart(_ context.Context, state *configurator.AppState) (configurator.PreStartResult, error) {
	if err := ensureWritableDataDir(state); err != nil {
		return configurator.NoRestart(), err
	}

	path := filepath.Join(state.DataPath, configDirName, envFileName)
	changed, err := managedfile.Render(path, managedfile.ModeHostOnly, func() (string, error) {
		return renderEnvFile(state.AppExternalURL(appName)), nil
	})
	if err != nil {
		return configurator.NoRestart(), fmt.Errorf("forgejo: write %s: %w", envFileName, err)
	}
	if !changed {
		return configurator.NoRestart(), nil
	}
	// ROOT_URL is what Forgejo builds its OIDC callback URL from, so a changed
	// address is a container that would redirect to a URI the provider never
	// registered. Only a recreate re-runs the image's config merge.
	return configurator.MustRestart("forgejo: app config rewritten"), nil
}

// PostStart makes Bloud's identity provider a Forgejo sign-in option.
//
// It is a no-op while no OIDC client exists, which is the state before the
// identity provider is installed. The next convergence pass picks it up once
// Bloud provisions the client.
func (c *Configurator) PostStart(ctx context.Context, state *configurator.AppState) error {
	if state.OIDC == nil {
		c.logger.Info("no OIDC client yet, so Forgejo has no Bloud sign-in until the identity provider is installed")
		return nil
	}
	return c.ensureAuthSource(ctx, state.OIDC)
}

// ensureWritableDataDir creates the mounted data directory and opens it to the
// container's user. The image creates its own trees inside it on first boot, and
// a directory it cannot write is a container that dies at boot.
func ensureWritableDataDir(state *configurator.AppState) error {
	dir := filepath.Join(state.DataPath, dataDirName)
	if err := os.MkdirAll(dir, writableDirMode); err != nil {
		return fmt.Errorf("forgejo: create %s: %w", dataDirName, err)
	}
	// MkdirAll leaves an existing directory's mode alone, so the chmod is a
	// separate call and not a detail of creation.
	if err := managedfile.EnsureWritable(dir, writableDirMode); err != nil {
		return fmt.Errorf("forgejo: open %s to the container user: %w", dataDirName, err)
	}
	return nil
}
