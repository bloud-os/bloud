// SPDX-License-Identifier: AGPL-3.0-only

package managedfile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

// foreignOwnedDir makes dir belong to a uid the test user is not, at a mode short of
// what the caller asks for. Under rootless podman a container uid lands on a
// subordinate host uid, so the caller is neither owner nor group member and chmod stays
// refused forever. No single-uid test can manufacture that: an owner may always chmod
// its own directory, so a second uid is required, hence the container.
//
// Skips rather than fails when podman or the image is unavailable.
func foreignOwnedDir(t *testing.T, dir string, mode os.FileMode) string {
	t.Helper()
	if _, err := exec.LookPath("podman"); err != nil {
		t.Skip("podman unavailable: cannot create a cross-uid directory to reproduce EPERM")
	}
	if err := os.MkdirAll(dir, 0o777); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	cmd := exec.Command("podman", "run", "--rm", "-u", "0",
		"-v", dir+":/host:z", "alpine",
		"sh", "-c", fmt.Sprintf("chown 1000:1000 /host && chmod %04o /host", mode))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("podman cannot create a cross-uid directory (%v): %s", err, out)
	}

	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("stat %s: %v", dir, err)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatalf("no Stat_t behind %s", dir)
	}
	if st.Uid == uint32(os.Getuid()) {
		t.Skip("podman mapped the container uid onto our own; no cross-uid condition to test")
	}
	if err := os.Chmod(dir, 0o777); err == nil {
		t.Skip("the host user could chmod the foreign directory; no EPERM to tolerate")
	} else if !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("expected a permission error from the foreign chmod, got %v", err)
	}
	return dir
}

func TestEnsureDirModeSetsTheModeItIsAskedFor(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode os.FileMode
	}{
		{"world-writable", 0o777},
		{"sticky", os.FileMode(0o777) | os.ModeSticky},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "d")
			foreign, err := EnsureDirMode(dir, tc.mode)
			if err != nil {
				t.Fatalf("EnsureDirMode() = %v", err)
			}
			if foreign != nil {
				t.Fatalf("EnsureDirMode() reported %v for a directory we own", foreign)
			}
			info, err := os.Stat(dir)
			if err != nil {
				t.Fatalf("stat: %v", err)
			}
			if info.Mode().Perm() != tc.mode.Perm() || info.Mode()&os.ModeSticky != tc.mode&os.ModeSticky {
				t.Errorf("mode = %v, want %v", info.Mode(), tc.mode)
			}
			// Idempotent: a second call changes nothing, so a resync stays a read.
			if _, err := EnsureDirMode(dir, tc.mode); err != nil {
				t.Fatalf("second EnsureDirMode() = %v", err)
			}
		})
	}
}

// TestEnsureDirModeReportsAForeignOwner is the takeover a container performs on a
// shared tree: it creates the directory first, so the mode Bloud asks for is impossible
// and stays impossible. It is reported, not returned as an error, because a caller that
// failed here would park a node in ERROR over a directory the container owns and writes.
func TestEnsureDirModeReportsAForeignOwner(t *testing.T) {
	dir := foreignOwnedDir(t, filepath.Join(t.TempDir(), "d"), 0o750)

	foreign, err := EnsureDirMode(dir, os.FileMode(0o777)|os.ModeSticky)
	if err != nil {
		t.Fatalf("EnsureDirMode() = %v, want no error", err)
	}
	if foreign == nil {
		t.Fatal("EnsureDirMode() reported no foreign owner over a directory we do not own")
	}
	if foreign.Mode.Perm() != 0o750 {
		t.Errorf("reported mode = %v, want the container's own 0750", foreign.Mode)
	}
	if foreign.UID == os.Getuid() {
		t.Errorf("reported uid = %d, want the container's uid", foreign.UID)
	}
	// The tolerance must not come from fighting the takeover.
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if info.Mode().Perm() != 0o750 || info.Mode()&os.ModeSticky != 0 {
		t.Errorf("mode = %v, want it left at 0750 with no sticky bit", info.Mode())
	}
}
