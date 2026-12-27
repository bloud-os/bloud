// SPDX-License-Identifier: AGPL-3.0-only

package configtest

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bloud-os/bloud/pkg/configurator"
)

func TestCollectGoldenFilesNormalizesOnlyTheTwoTempPaths(t *testing.T) {
	dataDir := t.TempDir()
	bloudDir := t.TempDir()
	content := "data=" + dataDir + "/config/app.conf\n" +
		"bloud=" + bloudDir + "/shared/item\n" +
		"other=/tmp/not-a-temp-root\n" +
		"timestamp=2026-12-26T00:00:00Z\n"
	if err := os.MkdirAll(filepath.Join(dataDir, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(bloudDir, "shared"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "config", "app.conf"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	files, err := collectGoldenFiles(dataDir, bloudDir)
	if err != nil {
		t.Fatalf("collectGoldenFiles: %v", err)
	}
	got := string(files["config/app.conf"])
	want := "data={{DATA_DIR}}/config/app.conf\n" +
		"bloud={{BLOUD_DATA_DIR}}/shared/item\n" +
		"other=/tmp/not-a-temp-root\n" +
		"timestamp=2026-12-26T00:00:00Z\n"
	if got != want {
		t.Fatalf("normalized content = %q, want %q", got, want)
	}
}

func TestCompareGoldenTreesReportsChangedByteWithDiff(t *testing.T) {
	root := filepath.Join(t.TempDir(), "golden", "apps-fixture")
	want := map[string][]byte{"config/app.conf": []byte("port=8080\n")}
	actual := map[string][]byte{"config/app.conf": []byte("port=8081\n")}

	issues := compareGoldenTrees(root, want, actual)
	if len(issues) != 1 {
		t.Fatalf("issues = %d, want 1: %v", len(issues), issues)
	}
	msg := issues[0]
	for _, wantPart := range []string{"config/app.conf", "differs from golden", "-port=8080", "+port=8081", "TestConformanceGolden -update"} {
		if !strings.Contains(msg, wantPart) {
			t.Errorf("issue %q does not contain %q", msg, wantPart)
		}
	}
}

func TestCompareGoldenTreesReportsMissingAndObsoleteFiles(t *testing.T) {
	root := filepath.Join(t.TempDir(), "golden", "apps-fixture")
	want := map[string][]byte{"config/obsolete.conf": []byte("old\n")}
	actual := map[string][]byte{"config/new.conf": []byte("new\n")}

	issues := compareGoldenTrees(root, want, actual)
	if len(issues) != 2 {
		t.Fatalf("issues = %d, want 2: %v", len(issues), issues)
	}
	joined := strings.Join(issues, "\n")
	if !strings.Contains(joined, "no golden file") || !strings.Contains(joined, "config/new.conf") {
		t.Errorf("missing golden issue not reported: %s", joined)
	}
	if !strings.Contains(joined, "no longer written") || !strings.Contains(joined, "config/obsolete.conf") {
		t.Errorf("obsolete golden issue not reported: %s", joined)
	}
}

func TestCompareGoldenTreesRejectsEmbeddedTimestamp(t *testing.T) {
	root := filepath.Join(t.TempDir(), "golden", "apps-fixture")
	want := map[string][]byte{"config/app.conf": []byte("generated=2026-12-26T00:00:00Z\n")}
	actual := map[string][]byte{"config/app.conf": []byte("generated=2026-12-26T00:00:01Z\n")}

	issues := compareGoldenTrees(root, want, actual)
	if len(issues) != 1 || !strings.Contains(issues[0], "differs from golden") {
		t.Fatalf("timestamp difference was not reported: %v", issues)
	}
}

func TestFilterPreStartOutputDropsUnchangedPreseededFiles(t *testing.T) {
	baseline := map[string][]byte{
		"config/input.json": []byte("seeded\n"),
		"config/merged.xml": []byte("seeded\n"),
	}
	actual := map[string][]byte{
		"config/input.json":  []byte("seeded\n"),
		"config/merged.xml":  []byte("rewritten\n"),
		"config/created.env": []byte("new\n"),
	}

	got := filterPreStartOutput(baseline, actual)
	if _, ok := got["config/input.json"]; ok {
		t.Error("unchanged preseeded file must not appear in golden output")
	}
	if string(got["config/merged.xml"]) != "rewritten\n" {
		t.Errorf("modified preseeded file = %q, want rewritten content", got["config/merged.xml"])
	}
	if string(got["config/created.env"]) != "new\n" {
		t.Errorf("created file = %q, want new content", got["config/created.env"])
	}
}

func TestWriteGoldenTreeRemovesStaleFiles(t *testing.T) {
	root := filepath.Join(t.TempDir(), "golden", "apps-fixture")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "stale.conf"), []byte("stale\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"config/app.conf": []byte("fresh\n")}
	if err := writeGoldenTree(root, files); err != nil {
		t.Fatalf("writeGoldenTree: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "stale.conf")); !os.IsNotExist(err) {
		t.Errorf("stale golden file survived update: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(root, "config", "app.conf"))
	if err != nil || string(got) != "fresh\n" {
		t.Fatalf("updated golden = %q, %v", got, err)
	}
}

type envEchoConfigurator struct{}

func (envEchoConfigurator) Name() string { return "test-env-echo" }

func (envEchoConfigurator) PreStart(_ context.Context, state *configurator.AppState) (configurator.PreStartResult, error) {
	path := filepath.Join(state.DataPath, "config", "env")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return configurator.NoRestart(), err
	}
	content := "allow_http=" + os.Getenv("BLOUD_DEV_VAULTWARDEN_ALLOW_HTTP") + "\n"
	return configurator.NoRestart(), os.WriteFile(path, []byte(content), 0o644)
}

func (envEchoConfigurator) PostStart(context.Context, *configurator.AppState) error {
	return nil
}

func TestAssertGoldenPinsVaultwardenDevSwitch(t *testing.T) {
	t.Setenv("BLOUD_DEV_VAULTWARDEN_ALLOW_HTTP", "1")
	golden := filepath.Join(t.TempDir(), "golden", "test-env-echo")
	if err := writeGoldenTree(golden, map[string][]byte{
		"config/env": []byte("allow_http=\n"),
	}); err != nil {
		t.Fatal(err)
	}

	AssertGolden(t, Case{
		Node:       "test-env-echo",
		Cfg:        envEchoConfigurator{},
		State:      testState,
		GoldenNode: golden,
	})
}

func TestGoldenSecretsAreDeterministic(t *testing.T) {
	var s configurator.AppSecretsProvider = goldenSecrets{}
	first, err := s.GenerateAppAdminPassword("any")
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.GenerateAppAdminPassword("any")
	if err != nil {
		t.Fatal(err)
	}
	if first != second || first == "" {
		t.Fatalf("GenerateAppAdminPassword = %q then %q", first, second)
	}
	if s.GetAppSecret("any", "key") != s.GetAppSecret("other", "key") {
		t.Fatal("GetAppSecret changed between calls")
	}
	if s.GetAppContractValue("any", "contract", "key") != s.GetAppContractValue("other", "contract", "key") {
		t.Fatal("GetAppContractValue changed between calls")
	}
}

func TestGoldenTreeRecordsAnEmptyVariant(t *testing.T) {
	root := filepath.Join(t.TempDir(), "golden", "apps-fixture", "without-provider")
	if err := writeGoldenTree(root, map[string][]byte{}); err != nil {
		t.Fatalf("writeGoldenTree: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, emptyGoldenMarker)); err != nil {
		t.Fatalf("empty golden tree has no marker: %v", err)
	}
	files, err := readGoldenTree(root)
	if err != nil {
		t.Fatalf("readGoldenTree: %v", err)
	}
	if _, ok := files[emptyGoldenMarker]; !ok || len(files) != 1 {
		t.Fatalf("empty golden tree read %v, want only %s", files, emptyGoldenMarker)
	}
}

func TestReadGoldenTreeRejectsMissingDirectory(t *testing.T) {
	if _, err := readGoldenTree(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("readGoldenTree accepted a missing golden directory")
	}
}

func TestCompareGoldenTreesRequiresEmptyMarkerForEmptyOutput(t *testing.T) {
	root := filepath.Join(t.TempDir(), "golden", "apps-fixture")
	issues := compareGoldenTrees(root, map[string][]byte{}, map[string][]byte{})
	if len(issues) != 1 || !strings.Contains(issues[0], emptyGoldenMarker) {
		t.Fatalf("missing empty marker issue = %v, want one naming %s", issues, emptyGoldenMarker)
	}
}
