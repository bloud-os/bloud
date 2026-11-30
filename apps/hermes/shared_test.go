// SPDX-License-Identifier: AGPL-3.0-only

package hermes

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/bloud-os/bloud/pkg/appclient"
	"github.com/bloud-os/bloud/pkg/configurator"
)

// foreignOwnedDir makes dir belong to a uid the host agent is not, at a mode short of
// what Bloud asks for, and returns it. Under rootless podman a container uid lands on
// a subordinate host uid, so the agent is neither the owner nor a group member and
// chmod stays refused forever rather than settling on a later pass. No single-uid test
// can manufacture that: an owner may always chmod its own directory, so a second uid is
// required, hence the container.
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

func warnRecorder() (*Configurator, *bytes.Buffer) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn}))
	return NewConfigurator(0, configurator.Deps{Logger: logger, HTTP: appclient.Factory{}}), &buf
}

// TestPrepareSharedDirsSurvivesAContainerOwnedScratch is the regression test for the
// failure an operator reads as "prepare shared browser scratch: chmod ...: operation
// not permitted". The harness creates its own scratch directory inside the shared cache
// tree, and after a reboot podman's restart policy brings the container up before the
// first pass runs, so the directory is the container's by the time Bloud asks for 0777.
// A bare os.Chmod there fails the pass, and prepareSharedDirs runs before the config
// write, so one scratch directory took the whole app's config down.
func TestPrepareSharedDirsSurvivesAContainerOwnedScratch(t *testing.T) {
	root := t.TempDir()
	scratch := foreignOwnedDir(t, filepath.Join(root, sharedBrowserTmpRel), 0o750)
	cfg, logs := warnRecorder()

	if err := cfg.prepareSharedDirs(&configurator.AppState{BloudDataPath: root}); err != nil {
		t.Fatalf("prepareSharedDirs() = %v, want the takeover tolerated", err)
	}

	// The tolerance must not come from fighting the takeover: the directory stays the
	// container's, at the mode the container chose.
	info, err := os.Stat(scratch)
	if err != nil {
		t.Fatalf("stat scratch: %v", err)
	}
	if info.Mode().Perm() != 0o750 {
		t.Errorf("scratch mode = %v, want it left at 0750", info.Mode().Perm())
	}
	// The rest of the pass still ran, so the trees Bloud does own are still widened.
	for _, rel := range []string{sharedWorkspaceRel, sharedCacheRel} {
		got, err := os.Stat(filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("stat %s: %v", rel, err)
		}
		if got.Mode().Perm() != sharedDirMode.Perm() {
			t.Errorf("%s mode = %v, want %v", rel, got.Mode().Perm(), sharedDirMode.Perm())
		}
	}
	if !bytes.Contains(logs.Bytes(), []byte("browser scratch")) {
		t.Errorf("no warning about the takeover; log was %q", logs.String())
	}
}

// TestPrepareInboxSurvivesAContainerOwnedInbox covers the sticky-bit tree. The web UI
// writes uploads there, so an inbox the agent cannot widen is a real problem, and it is
// still a warning rather than a node parked in ERROR over a directory the sibling
// container owns.
func TestPrepareInboxSurvivesAContainerOwnedInbox(t *testing.T) {
	root := t.TempDir()
	inbox := foreignOwnedDir(t, filepath.Join(root, sharedInboxRel), 0o770)
	cfg, logs := warnRecorder()

	if err := cfg.prepareInbox(&configurator.AppState{BloudDataPath: root}); err != nil {
		t.Fatalf("prepareInbox() = %v, want the takeover tolerated", err)
	}
	info, err := os.Stat(inbox)
	if err != nil {
		t.Fatalf("stat inbox: %v", err)
	}
	if info.Mode()&os.ModeSticky != 0 {
		t.Errorf("inbox gained a sticky bit it cannot own; mode = %v", info.Mode())
	}
	if !bytes.Contains(logs.Bytes(), []byte("attachment inbox")) {
		t.Errorf("no warning about the takeover; log was %q", logs.String())
	}
}
