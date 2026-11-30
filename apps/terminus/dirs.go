// SPDX-License-Identifier: AGPL-3.0-only

package terminus

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/pkg/managedfile"
)

// writableDirMode is the mode of every directory a Terminus container writes to.
//
// The image ends in `USER 1000:1000`, and under rootless podman that uid is not
// the host user who owns the bind mount, so the 0755 directory the orchestrator
// creates is read-only to the process that needs it. Terminus then fails at boot
// creating its own scratch directory. Authentik is in the same position and does
// the same thing; see apps/authentik/server_configurator.go.
const writableDirMode = 0o777

// writableDirs are the app's own trees the web and worker containers write into.
// postgres and valkey are absent on purpose: both images start as root and set up
// their own directory before they drop privileges.
var writableDirs = []string{"uploads", "fonts", "log", "tmp"}

// ensureWritableDirs creates each writable tree and opens it to the container's
// user. It runs in PreStart, because a directory the app cannot write is a
// container that dies at boot rather than a container that degrades.
func ensureWritableDirs(state *configurator.AppState) error {
	for _, name := range writableDirs {
		dir := filepath.Join(state.DataPath, name)
		if err := os.MkdirAll(dir, writableDirMode); err != nil {
			return fmt.Errorf("terminus: create %s: %w", name, err)
		}
		// MkdirAll leaves an existing directory's mode alone, so the chmod is a
		// separate call and not a detail of creation.
		if err := managedfile.EnsureWritable(dir, writableDirMode); err != nil {
			return fmt.Errorf("terminus: open %s to the container user: %w", name, err)
		}
	}
	return nil
}
