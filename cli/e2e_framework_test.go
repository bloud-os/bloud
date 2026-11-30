// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// e2eSpecExceptions names the spec files that no CI leg runs. Every entry
// carries its reason, and an entry that no longer matches a file fails the
// test, for the same reason an image-pin exception that matches nothing fails:
// an exemption that guards nothing is worse than no exemption.
var e2eSpecExceptions = map[string]string{
	"diagnose.spec.ts":          "a manual diagnostic probe, not a regression gate",
	"install-streaming.spec.ts": "the install lifecycle exceeds the app-leg timeout on slow runners, so the jellyfin spec and the lifecycle run cover it",
}

// TestEveryE2ESpecIsSelected is the guard that would have caught the specs CI
// silently stopped running.
//
// Every app leg selects its tests with `--grep <app name>`, so a spec whose
// title names no app is selected by no leg. The address, time-zone, launcher,
// waiting-page, and accessibility specs sat in that gap while their own
// comments described them as the gate. A spec file must therefore be exactly
// one of:
//
//   - `<app>.spec.ts` for a user app in the catalog, which its own leg greps,
//   - a file in validation.yaml's e2e.framework list, which the framework leg
//     passes to Playwright by name,
//   - a declared exception above, with a reason.
func TestEveryE2ESpecIsSelected(t *testing.T) {
	root := filepath.Join("..")
	manifest, err := loadManifest(root)
	if err != nil {
		t.Fatalf("load the manifest: %v", err)
	}

	specDir := filepath.Join(root, "e2e", "tests")
	entries, err := os.ReadDir(specDir)
	if err != nil {
		t.Fatalf("read %s: %v", specDir, err)
	}

	owners := specFiles(entries)
	claimProjectSpecs(t, manifest, owners)
	checkSpecExceptions(t, owners)
	reportSpecOwners(t, owners)
}

// specFiles maps every spec file to its owner, which is empty until a leg
// claims it.
func specFiles(entries []os.DirEntry) map[string]string {
	owners := map[string]string{}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".spec.ts") {
			continue
		}
		owners[name] = ""
	}
	return owners
}

// claimProjectSpecs gives each file to the matrix leg that runs it.
func claimProjectSpecs(t *testing.T, manifest *validationManifest, owners map[string]string) {
	t.Helper()
	for _, project := range e2eProjects(manifest) {
		if project == e2eFrameworkProject {
			for _, spec := range manifest.E2E.Framework {
				claimSpec(t, owners, spec, "the framework project")
			}
			continue
		}
		claimSpec(t, owners, project+".spec.ts", fmt.Sprintf("the %s leg", project))
	}
}

// claimSpec records one owner, and fails the cases that make the mapping
// ambiguous: a named file that does not exist, and a second owner for a file
// that already has one.
func claimSpec(t *testing.T, owners map[string]string, file, owner string) {
	t.Helper()
	previous, ok := owners[file]
	if !ok {
		t.Errorf("e2e/tests/%s is named by %s, but the file does not exist", file, owner)
		return
	}
	if previous != "" {
		t.Errorf("e2e/tests/%s is selected by both %s and %s", file, previous, owner)
		return
	}
	owners[file] = owner
}

// checkSpecExceptions fails an exception whose file is gone, so the table
// cannot outlive the spec it excused.
func checkSpecExceptions(t *testing.T, owners map[string]string) {
	t.Helper()
	for file := range e2eSpecExceptions {
		if _, ok := owners[file]; !ok {
			t.Errorf("e2eSpecExceptions lists %q, but e2e/tests/%s does not exist", file, file)
		}
	}
}

// reportSpecOwners prints the whole mapping on every run, then fails every file
// that no leg selects and no exception covers.
func reportSpecOwners(t *testing.T, owners map[string]string) {
	t.Helper()
	files := make([]string, 0, len(owners))
	for file := range owners {
		files = append(files, file)
	}
	sort.Strings(files)

	for _, file := range files {
		switch {
		case owners[file] != "":
			t.Logf("%-34s %s", file, owners[file])
		case e2eSpecExceptions[file] != "":
			t.Logf("%-34s excluded: %s", file, e2eSpecExceptions[file])
		default:
			t.Errorf("e2e/tests/%s is selected by no CI leg: it is not <app>.spec.ts for a catalog app, and it is not in validation.yaml's e2e.framework list", file)
		}
	}
}
