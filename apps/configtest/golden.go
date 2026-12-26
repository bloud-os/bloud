// SPDX-License-Identifier: AGPL-3.0-only

package configtest

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/pkg/managedfile"
)

// Update rewrites golden files from the current PreStart output instead of
// comparing them. The -update flag sets the same behavior.
var Update bool

// emptyGoldenMarker records a variant whose PreStart writes no files, so the
// absence of output is itself a committed golden entry.
const emptyGoldenMarker = ".empty"

// goldenSecrets is a deterministic AppSecretsProvider for golden snapshots.
// Every read returns a fixed value, so a PreStart pass that writes a secret
// writes the same bytes on every run.
type goldenSecrets struct{}

var _ configurator.AppSecretsProvider = goldenSecrets{}

func (goldenSecrets) GenerateAppAdminPassword(string) (string, error) {
	return "conformance-admin-password", nil
}

func (goldenSecrets) GetAppSecret(string, string) string { return "conformance-secret" }

func (goldenSecrets) SetAppSecret(string, string, string) error { return nil }

func (goldenSecrets) SetAppContractValue(string, string, string, string) error { return nil }

func (goldenSecrets) GetAppContractValue(string, string, string) string {
	return "conformance-contract-value"
}

func (goldenSecrets) DeleteAppSecrets(string) error { return nil }

// AssertGolden runs PreStart with a deterministic secrets provider and compares
// every written file with the golden tree in tc.GoldenNode.
func AssertGolden(t *testing.T, tc Case) {
	t.Helper()
	if tc.GoldenNode == "" {
		t.Fatalf("%s: Case.GoldenNode is empty", tc.Node)
	}
	// Pin the one environment variable a configurator reads, so a dev shell
	// or root .env cannot change the golden output.
	t.Setenv("BLOUD_DEV_VAULTWARDEN_ALLOW_HTTP", "")

	cfg := tc.Cfg
	if cfg == nil {
		deps, _ := OfflineDeps(t)
		deps.Secrets = goldenSecrets{}
		built, err := buildConfigurator(tc.Node, deps)
		if err != nil {
			t.Fatalf("%s: %v", tc.Node, err)
		}
		cfg = built
	}

	dir := t.TempDir()
	bloud := t.TempDir()
	if tc.Preseed != nil {
		if err := tc.Preseed(dir); err != nil {
			t.Fatalf("preseed %s: %v", tc.Node, err)
		}
	}

	baseline, err := collectGoldenFiles(dir, bloud)
	if err != nil {
		t.Fatalf("%s: %v", tc.Node, err)
	}

	if _, err := cfg.PreStart(context.Background(), tc.State(dir, bloud)); err != nil {
		t.Fatalf("%s: PreStart: %v", tc.Node, err)
	}

	actual, err := collectGoldenFiles(dir, bloud)
	if err != nil {
		t.Fatalf("%s: %v", tc.Node, err)
	}
	actual = filterPreStartOutput(baseline, actual)

	if Update {
		if err := writeGoldenTree(tc.GoldenNode, actual); err != nil {
			t.Fatalf("%s: update golden tree: %v", tc.Node, err)
		}
		return
	}

	want, err := readGoldenTree(tc.GoldenNode)
	if err != nil {
		t.Fatalf("%s: read golden tree: %v", tc.Node, err)
	}
	for _, msg := range compareGoldenTrees(tc.GoldenNode, want, actual) {
		t.Error(msg)
	}
}

// filterPreStartOutput drops files that carry the same bytes as the preseeded
// baseline. Those files are fixture input the configurator only read, not
// PreStart output, so they must not appear in the golden tree.
func filterPreStartOutput(baseline, actual map[string][]byte) map[string][]byte {
	out := make(map[string][]byte, len(actual))
	for rel, raw := range actual {
		if before, ok := baseline[rel]; ok && bytes.Equal(before, raw) {
			continue
		}
		out[rel] = raw
	}
	return out
}

func collectGoldenFiles(dataDir, bloudDataDir string) (map[string][]byte, error) {
	roots := []struct {
		path string
		name string
	}{
		{dataDir, "{{DATA_DIR}}"},
		{bloudDataDir, "{{BLOUD_DATA_DIR}}"},
	}
	files := map[string][]byte{}
	for _, root := range roots {
		err := filepath.Walk(root.path, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.IsDir() {
				return nil
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("non-regular file in %s: %s", root.name, path)
			}
			rel, err := filepath.Rel(root.path, path)
			if err != nil {
				return err
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if _, exists := files[rel]; exists {
				return fmt.Errorf("both data roots wrote %s", rel)
			}
			raw = bytes.ReplaceAll(raw, []byte(dataDir), []byte("{{DATA_DIR}}"))
			raw = bytes.ReplaceAll(raw, []byte(bloudDataDir), []byte("{{BLOUD_DATA_DIR}}"))
			files[rel] = raw
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return files, nil
}

func readGoldenTree(root string) (map[string][]byte, error) {
	info, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("golden directory %s: %w", root, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("golden path %s is not a directory", root)
	}
	files := map[string][]byte{}
	err = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files[rel] = raw
		return nil
	})
	if err != nil {
		return nil, err
	}
	return files, nil
}

func writeGoldenTree(root string, files map[string][]byte) error {
	if err := os.RemoveAll(root); err != nil {
		return err
	}
	if len(files) == 0 {
		target := filepath.Join(root, emptyGoldenMarker)
		_, err := managedfile.Write(target, []byte("no PreStart output\n"), managedfile.ModeSharedConfig)
		return err
	}
	for rel, content := range files {
		target := filepath.Join(root, filepath.FromSlash(rel))
		if _, err := managedfile.Write(target, content, managedfile.ModeSharedConfig); err != nil {
			return err
		}
	}
	return nil
}

func compareGoldenTrees(root string, want, actual map[string][]byte) []string {
	var issues []string
	wantMap := make(map[string][]byte, len(want))
	for rel, content := range want {
		wantMap[rel] = content
	}
	_, wantEmptyMarker := wantMap[emptyGoldenMarker]
	delete(wantMap, emptyGoldenMarker)
	markerPath := filepath.Join(root, emptyGoldenMarker)

	if wantEmptyMarker && len(actual) > 0 {
		issues = append(issues, fmt.Sprintf(
			"golden marker %s records an empty PreStart output, but PreStart now writes files; run\n"+
				"\tgo test . -run TestConformanceGolden -update\n"+
				"and review the diff", markerPath))
	}
	if len(actual) == 0 && !wantEmptyMarker {
		issues = append(issues, fmt.Sprintf(
			"golden directory %s has no %s marker for an empty PreStart output; run\n"+
				"\tgo test . -run TestConformanceGolden -update\n"+
				"and review the diff", root, emptyGoldenMarker))
	}

	for rel, got := range actual {
		goldenPath := filepath.Join(root, filepath.FromSlash(rel))
		expected, ok := wantMap[rel]
		if !ok {
			issues = append(issues, fmt.Sprintf(
				"%s is written by PreStart but has no golden file; run\n"+
					"\tgo test . -run TestConformanceGolden -update\n"+
					"and review the diff", goldenPath))
			continue
		}
		if bytes.Equal(expected, got) {
			continue
		}
		issues = append(issues, fmt.Sprintf(
			"%s differs from golden; run\n"+
				"\tgo test . -run TestConformanceGolden -update\n"+
				"and review the diff:\n%s", goldenPath, unifiedGoldenDiff(goldenPath, expected, got)))
	}
	for rel := range wantMap {
		if _, ok := actual[rel]; ok {
			continue
		}
		goldenPath := filepath.Join(root, filepath.FromSlash(rel))
		issues = append(issues, fmt.Sprintf(
			"golden file %s is no longer written by PreStart; run\n"+
				"\tgo test . -run TestConformanceGolden -update\n"+
				"and review the diff", goldenPath))
	}
	return issues
}

func unifiedGoldenDiff(goldenPath string, want, got []byte) string {
	if bytes.Contains(want, []byte{0}) || bytes.Contains(got, []byte{0}) {
		return fmt.Sprintf("--- %s\n+++ (actual, normalized)\nbinary files differ\n", goldenPath)
	}
	wantLines := goldenLines(want)
	gotLines := goldenLines(got)
	var b strings.Builder
	fmt.Fprintf(&b, "--- %s\n+++ (actual, normalized)\n", goldenPath)
	fmt.Fprintf(&b, "@@ -1,%d +1,%d @@\n", len(wantLines), len(gotLines))
	for _, line := range wantLines {
		b.WriteString("-" + line)
		if !strings.HasSuffix(line, "\n") {
			b.WriteString("\n")
		}
	}
	for _, line := range gotLines {
		b.WriteString("+" + line)
		if !strings.HasSuffix(line, "\n") {
			b.WriteString("\n")
		}
	}
	return b.String()
}

func goldenLines(content []byte) []string {
	if len(content) == 0 {
		return nil
	}
	lines := strings.SplitAfter(string(content), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}
