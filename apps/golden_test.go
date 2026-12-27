// SPDX-License-Identifier: AGPL-3.0-only

package apps

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/bloud-os/bloud/apps/configtest"
)

func init() {
	flag.BoolVar(&configtest.Update, "update", false, "rewrite golden files from the current output")
}

// TestConformanceGolden pins every conformance node's PreStart output under
// apps/<app>/testdata/golden/<node>/. Run with -update to regenerate the tree,
// then review the diff.
func TestConformanceGolden(t *testing.T) {
	RegisterAll()

	owned := map[string]bool{}
	for _, spec := range conformanceTable {
		spec := spec
		owned[filepath.ToSlash(filepath.Join(spec.Dir, "testdata", "golden", spec.Node))] = true
		t.Run(spec.Node, func(t *testing.T) {
			md := configtest.LoadMetadata(t, spec.Dir)
			tc := configtest.Case{
				Node:         spec.Node,
				Metadata:     md,
				State:        stateForSpec(spec),
				Preseed:      spec.Preseed,
				AllowRemover: spec.OwnsTeardown,
				GoldenNode:   filepath.Join(spec.Dir, "testdata", "golden", spec.Node),
			}
			configtest.AssertGolden(t, tc)
		})
	}

	for _, orphan := range findOrphanGoldenDirs(t, ".", owned) {
		if configtest.Update {
			if err := os.RemoveAll(orphan); err != nil {
				t.Errorf("remove orphan golden directory %s: %v", orphan, err)
			}
			continue
		}
		t.Errorf("golden directory %s does not belong to a conformance node; run\n"+
			"\tgo test . -run TestConformanceGolden -update\n"+
			"and review the diff", orphan)
	}
}

func findOrphanGoldenDirs(t *testing.T, root string, owned map[string]bool) []string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(root, "*", "testdata", "golden", "*"))
	if err != nil {
		t.Fatalf("scan golden directories: %v", err)
	}
	var orphans []string
	for _, match := range matches {
		info, err := os.Stat(match)
		if err != nil || !info.IsDir() {
			continue
		}
		rel, err := filepath.Rel(root, match)
		if err != nil {
			t.Fatalf("relative golden directory %s: %v", match, err)
		}
		if !owned[filepath.ToSlash(rel)] {
			orphans = append(orphans, match)
		}
	}
	return orphans
}

func TestFindOrphanGoldenDirs(t *testing.T) {
	root := t.TempDir()
	ownedDir := filepath.Join(root, "kept", "testdata", "golden", "apps-kept")
	orphanDir := filepath.Join(root, "removed", "testdata", "golden", "apps-removed-node")
	for _, dir := range []string{ownedDir, orphanDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	got := findOrphanGoldenDirs(t, root, map[string]bool{
		"kept/testdata/golden/apps-kept": true,
	})
	if len(got) != 1 || got[0] != orphanDir {
		t.Fatalf("orphan golden directories = %v, want [%s]", got, orphanDir)
	}
}
