// SPDX-License-Identifier: AGPL-3.0-only

// Package dirs is the single definition of the on-disk layout beneath
// BLOUD_DATA_DIR. Every path the host agent computes for an app's private
// state goes through AppDataDir, so the layout has one place to change.
//
// The grouping exists so one backup rule points at one directory: apps/
// holds app state, media/ and downloads/ are a replaceable library, and
// shared-trees/ is app state two apps address by the same path. See
// docs/operations/backup-restore.md for the tree and what an archive keeps.
//
// Nothing here creates a directory: the orchestrator makes each mount source
// at 0755, and the mounting app sets the mode in its own PreStart. The
// catalog is not in this tree: BLOUD_APPS_DIR is read-only source.
package dirs

import "path/filepath"

// AppsSubdir is the directory under BLOUD_DATA_DIR holding every app's
// private tree.
const AppsSubdir = "apps"

// AppDataDir returns one app's private data directory: $dataDir/apps/<app>.
//
// Container specs resolve {{appDataDir}} here, and configurators receive
// it as AppState.DataPath, so an app's config, its bundled database, and
// anything else it declares all hang off this path. The app is named by its
// catalog ID, which is also what the io.bloud.app label carries. The caller
// passes a catalog ID that catalog.ValidID accepted, so the name is one path
// segment and cannot escape apps/.
func AppDataDir(dataDir, app string) string {
	return filepath.Join(dataDir, AppsSubdir, app)
}
