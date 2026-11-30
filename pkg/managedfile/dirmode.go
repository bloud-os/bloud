// SPDX-License-Identifier: AGPL-3.0-only

package managedfile

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

// ForeignOwner describes a directory whose mode Bloud could not set because a
// different uid owns it. Callers log it: a directory left short of the world bits is a
// directory the sibling container cannot read, and the uid names which app owns it.
type ForeignOwner struct {
	UID  int
	Mode os.FileMode
}

// EnsureDirMode creates dir and sets it to exactly mode, sticky bit included. It
// returns a *ForeignOwner, and no error, when a container owns the directory: rootless
// podman maps a container uid onto a subordinate host uid, POSIX permits chmod only by
// the owner or by CAP_FOWNER, so the refusal is permanent rather than something a later
// pass wins. The caller warns instead of failing the pass. See AGENTS.md, "The chmod
// tolerance", and apps/hermes/INTEGRATION.md for the worked example.
//
// EnsureWritable carries the same tolerance and cannot serve here: it asks for at least
// the permissions in mode and compares only .Perm(), so it returns early on a directory
// already at 0777 and never adds the sticky bit a shared inbox needs. Idempotent once
// the mode is right, so a resync stays a read-only diff.
func EnsureDirMode(dir string, mode os.FileMode) (*ForeignOwner, error) {
	if err := os.MkdirAll(dir, mode); err != nil {
		return nil, err
	}
	info, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	if sameMode(info.Mode(), mode) {
		return nil, nil
	}
	if err := os.Chmod(dir, mode); err != nil {
		if errors.Is(err, fs.ErrPermission) && containerOwned(info) {
			return foreignOwnerOf(info), nil
		}
		return nil, err
	}
	return nil, nil
}

// sameMode compares modes including the sticky bit, which Perm() masks away, so a 1777
// directory would otherwise look already correct against a 1777 target.
func sameMode(have, want os.FileMode) bool {
	return have.Perm() == want.Perm() && have&os.ModeSticky == want&os.ModeSticky
}

func foreignOwnerOf(info fs.FileInfo) *ForeignOwner {
	foreign := &ForeignOwner{Mode: info.Mode()}
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		foreign.UID = int(st.Uid)
	}
	return foreign
}
