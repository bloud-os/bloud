// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// releaseTool records every command a release run asks for, and answers from a
// table keyed by the command line. The project root is replaced with a marker so
// a test does not bake its own temp directory into every key.
type releaseTool struct {
	root  string
	out   map[string]string
	fail  map[string]bool
	calls []string
}

func newReleaseTool(root string) *releaseTool {
	return &releaseTool{root: root, out: map[string]string{}, fail: map[string]bool{}}
}

func (f *releaseTool) runBytes(name string, args ...string) ([]byte, error) {
	out, err := f.run(name, args...)
	return []byte(out), err
}

func (f *releaseTool) run(name string, args ...string) (string, error) {
	key := strings.Join(append([]string{name}, args...), " ")
	key = strings.ReplaceAll(key, f.root, "@ROOT")
	f.calls = append(f.calls, key)
	if f.fail[key] {
		return "", fmt.Errorf("%s exited nonzero", key)
	}
	return f.out[key], nil
}

// releaseTestEnv is a run that resolves a version and a remote from the table.
func releaseTestEnv(t *testing.T, f *releaseTool) releaseEnv {
	t.Helper()
	return releaseEnv{root: f.root, run: f.run, runBytes: f.runBytes, env: func(string) string { return "" }}
}

func writeTestChangelog(t *testing.T, root, version string) {
	t.Helper()
	body := "# Changelog\n\n## [" + version + "] - 2026-10-20\n\n### Added\n\n- A release command.\n"
	if err := os.WriteFile(filepath.Join(root, changelogFile), []byte(body), 0644); err != nil {
		t.Fatalf("write the changelog: %v", err)
	}
}

// A run with no version takes the newest release tag, and ignores the tag
// families that are not versions.
func TestReleaseResolvesNewestTag(t *testing.T) {
	f := newReleaseTool(t.TempDir())
	f.out["git -C @ROOT tag --list"] = "iso-20260402\nlatest\nv0.4.0\nv0.5.0\n"
	f.out["git -C @ROOT remote get-url origin"] = "https://github.com/bloud-os/bloud.git"

	r := releaseRun{arch: "amd64"}
	if err := releaseTestEnv(t, f).resolve(&r); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if r.version != "v0.5.0" {
		t.Errorf("version = %q, want v0.5.0", r.version)
	}
	if r.slug != "bloud-os/bloud" {
		t.Errorf("slug = %q, want bloud-os/bloud", r.slug)
	}
	if r.remote != "origin" {
		t.Errorf("remote = %q, want origin", r.remote)
	}
}

// The publish remote decides where a tag lands, so the flag wins, then the
// environment, then origin, and a run with none of the three falls back to the
// default slug.
func TestReleaseRemotePrecedence(t *testing.T) {
	f := newReleaseTool(t.TempDir())
	f.out["git -C @ROOT remote get-url origin"] = "https://github.com/bloud-os/bloud.git"
	f.out["git -C @ROOT remote get-url mirror"] = "ssh://git@example.test/acme/bloud.git"

	env := releaseEnv{root: f.root, run: f.run, env: func(k string) string {
		if k == "BLOUD_RELEASE_REMOTE" {
			return "mirror"
		}
		return ""
	}}

	r := releaseRun{version: "v0.6.0", remote: "origin"}
	if err := env.resolve(&r); err != nil {
		t.Fatalf("resolve with a flag: %v", err)
	}
	if r.slug != "bloud-os/bloud" {
		t.Errorf("flag lost: slug = %q", r.slug)
	}

	r = releaseRun{version: "v0.6.0"}
	if err := env.resolve(&r); err != nil {
		t.Fatalf("resolve from the environment: %v", err)
	}
	if r.remote != "mirror" || r.slug != "acme/bloud" {
		t.Errorf("environment lost: remote = %q, slug = %q", r.remote, r.slug)
	}

	none := newReleaseTool(t.TempDir())
	none.fail["git -C @ROOT remote get-url origin"] = true
	noneEnv := releaseEnv{root: none.root, run: none.run, env: func(string) string { return "" }}
	r = releaseRun{version: "v0.6.0"}
	if err := noneEnv.resolve(&r); err != nil {
		t.Fatalf("a clone with no artifact remote must still resolve: %v", err)
	}
	if r.slug != defaultArtifactSlug {
		t.Errorf("no remote fell back to %q, want %q", r.slug, defaultArtifactSlug)
	}
}

// A version that is not a release tag is refused before any work starts.
func TestReleaseRejectsANonVersion(t *testing.T) {
	f := newReleaseTool(t.TempDir())
	r := releaseRun{version: "latest"}
	if err := releaseTestEnv(t, f).resolve(&r); err == nil {
		t.Fatal("resolve accepted `latest` as a release version")
	}
}

// The gate lists every problem at once: a release is cut by hand, and one pass
// through the list beats one pass per mistake.
func TestReleaseGateCollectsEveryProblem(t *testing.T) {
	root := t.TempDir()
	writeTestChangelog(t, root, "v0.5.0")
	f := newReleaseTool(root)
	f.out["git -C @ROOT tag --list v0.6.0"] = "v0.6.0"
	f.out["git -C @ROOT status --porcelain"] = " M cli/release.go\n?? dist/\n"
	f.fail["gh --version"] = true
	f.fail["gh release view v0.6.0 --repo bloud-os/bloud"] = true

	env := releaseTestEnv(t, f)
	r := releaseRun{version: "v0.6.0", slug: "bloud-os/bloud", arch: releaseArch}
	problems := env.gate(r)

	joined := strings.Join(problems, "\n")
	for _, want := range []string{"no section for v0.6.0", "working tree is dirty", "gh is not installed"} {
		if !strings.Contains(joined, want) {
			t.Errorf("the gate did not report %q:\n%s", want, joined)
		}
	}
	if len(problems) != 3 {
		t.Errorf("got %d problems, want 3:\n%s", len(problems), joined)
	}
}

// A release built for anything but amd64 is refused. install.sh serves one .deb
// to every machine, so the host arch of the release machine is not a free
// choice, and a published artifact cannot be taken back.
func TestReleaseGateRefusesTheWrongArchitecture(t *testing.T) {
	root := t.TempDir()
	writeTestChangelog(t, root, "v0.6.0")
	f := newReleaseTool(root)
	f.out["git -C @ROOT tag --list v0.6.0"] = "v0.6.0"
	f.fail["gh release view v0.6.0 --repo bloud-os/bloud"] = true

	env := releaseTestEnv(t, f)
	problems := env.gate(releaseRun{version: "v0.6.0", slug: "bloud-os/bloud", arch: "arm64"})
	if len(problems) != 1 || !strings.Contains(problems[0], "linux/arm64 cannot be published") {
		t.Fatalf("an arm64 release must fail the gate, got: %v", problems)
	}
}

// A ready run reports nothing, and a release that already exists is a problem:
// GitHub immutability means the second upload cannot be taken back.
func TestReleaseGatePassesAndCatchesARepeat(t *testing.T) {
	root := t.TempDir()
	writeTestChangelog(t, root, "v0.6.0")
	f := newReleaseTool(root)
	f.out["git -C @ROOT tag --list v0.6.0"] = "v0.6.0"
	f.fail["gh release view v0.6.0 --repo bloud-os/bloud"] = true

	env := releaseTestEnv(t, f)
	r := releaseRun{version: "v0.6.0", slug: "bloud-os/bloud", arch: releaseArch}
	if problems := env.gate(r); len(problems) != 0 {
		t.Fatalf("a ready run reported problems: %v", problems)
	}

	delete(f.fail, "gh release view v0.6.0 --repo bloud-os/bloud")
	f.out["gh release view v0.6.0 --repo bloud-os/bloud"] = "title: v0.6.0"
	problems := env.gate(r)
	if len(problems) != 1 || !strings.Contains(problems[0], "already exists") {
		t.Fatalf("an existing release was not refused: %v", problems)
	}
}

// --allow-dirty is an escape hatch, not a different gate: it removes the dirty
// tree problem and nothing else.
func TestReleaseAllowDirtyOnlyRemovesTheTreeProblem(t *testing.T) {
	root := t.TempDir()
	f := newReleaseTool(root)
	f.out["git -C @ROOT tag --list v0.6.0"] = ""
	f.out["git -C @ROOT status --porcelain"] = " M cli/release.go"
	f.fail["gh --version"] = true
	f.fail["gh release view v0.6.0 --repo bloud-os/bloud"] = true

	env := releaseTestEnv(t, f)
	r := releaseRun{version: "v0.6.0", slug: "bloud-os/bloud", arch: releaseArch, allowDirty: true}
	joined := strings.Join(env.gate(r), "\n")
	if strings.Contains(joined, "dirty") {
		t.Errorf("--allow-dirty did not clear the tree problem:\n%s", joined)
	}
	if !strings.Contains(joined, "no tag v0.6.0") || !strings.Contains(joined, "gh is not installed") {
		t.Errorf("--allow-dirty cleared more than the tree:\n%s", joined)
	}
}

func TestReleaseArtifactsList(t *testing.T) {
	r := releaseRun{version: "v0.6.0", arch: "amd64", outDir: "dist"}
	got := strings.Join(releaseArtifacts(r), " ")
	for _, want := range []string{"dist/bloud_0.6.0_amd64.deb", "dist/SHA256SUMS", "dist/install.sh"} {
		if !strings.Contains(got, want) {
			t.Errorf("the artifact list is missing %s: %s", want, got)
		}
	}
	if strings.Contains(got, "src.tar.gz") {
		t.Errorf("the artifact list carries source: %s", got)
	}
}

// The checksum file is written over the built artifacts, so the build step must
// not be checked for it. It covers the package alone: the installer reads the
// file and cannot checksum itself.
func TestReleaseBuiltArtifactsExcludeTheChecksum(t *testing.T) {
	r := releaseRun{version: "v0.6.0", arch: "amd64", outDir: "dist"}
	if strings.Contains(strings.Join(releaseBuiltArtifacts(r), " "), "SHA256SUMS") {
		t.Error("the build step is asked to produce the checksum file it writes later")
	}
	if !strings.Contains(strings.Join(releaseArtifacts(r), " "), "SHA256SUMS") {
		t.Error("the release does not carry the checksum file")
	}
	if got := releaseDeb(r); got != "dist/bloud_0.6.0_amd64.deb" {
		t.Errorf("releaseDeb = %q, want the package", got)
	}
}

// install.sh reads SHA256SUMS with awk and no JSON parser, so the file has to be
// coreutils' own format: the digest, two spaces, then the bare name.
func TestWriteReleaseSumsMatchesCoreutilsFormat(t *testing.T) {
	dir := t.TempDir()
	files := []string{"bloud_0.6.0_amd64.deb"}
	paths := make([]string, 0, len(files))
	wants := make([]string, 0, len(files))
	for i, name := range files {
		path := filepath.Join(dir, name)
		content := fmt.Sprintf("payload %d", i)
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		paths = append(paths, path)
		sum := sha256.Sum256([]byte(content))
		wants = append(wants, hex.EncodeToString(sum[:]))
	}

	path, err := writeReleaseSums(dir, paths)
	if err != nil {
		t.Fatalf("writeReleaseSums: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	if len(lines) != len(files) {
		t.Fatalf("got %d lines, want %d: %q", len(lines), len(files), raw)
	}
	for i, line := range lines {
		want := wants[i] + "  " + files[i]
		if line != want {
			t.Errorf("line %d = %q, want %q", i+1, line, want)
		}
	}
}

func TestInstallBlockNamesTheReleaseAsset(t *testing.T) {
	block := installBlock("bloud-os/bloud")
	want := "https://github.com/bloud-os/bloud/releases/latest/download/install.sh"
	if !strings.Contains(block, want) {
		t.Errorf("the install block does not name %s:\n%s", want, block)
	}
	if strings.Contains(block, "raw.githubusercontent.com") {
		t.Errorf("the install block still points at a branch that carries no source:\n%s", block)
	}
	if !strings.Contains(block, "SHA256SUMS") {
		t.Errorf("the install block does not mention the checksum:\n%s", block)
	}
}

// The tag is pushed to the remote the release publishes on, and a failed push
// stops the run before anything is uploaded.
func TestPublishPushesTheTagItCut(t *testing.T) {
	f := newReleaseTool(t.TempDir())
	env := releaseTestEnv(t, f)
	r := releaseRun{version: "v0.6.0", slug: "bloud-os/bloud", remote: "origin", outDir: "dist"}
	f.out["git -C @ROOT push origin v0.6.0"] = ""

	if err := env.pushTag(r); err != nil {
		t.Fatalf("pushTag: %v", err)
	}
	if len(f.calls) != 1 || !strings.Contains(f.calls[0], "push origin v0.6.0") {
		t.Errorf("pushTag did not push the version tag: %v", f.calls)
	}

	bad := newReleaseTool(t.TempDir())
	bad.fail["git -C @ROOT push origin v0.6.0"] = true
	if err := releaseTestEnv(t, bad).pushTag(r); err == nil {
		t.Error("a refused push was reported as success")
	}
}

// The upload call is the one that cannot be undone, so its shape is pinned: it
// attaches the assets to the tag the run already pushed, and names no target.
func TestUploadBuildsTheWholeGhCall(t *testing.T) {
	f := newReleaseTool(t.TempDir())
	env := releaseTestEnv(t, f)
	r := releaseRun{version: "v0.6.0", slug: "bloud-os/bloud", outDir: "dist"}
	files := []string{"dist/bloud_0.6.0_amd64.deb", "dist/install.sh", "dist/SHA256SUMS"}

	if err := env.upload(r, files, "dist/NOTES.md"); err != nil {
		t.Fatalf("upload: %v", err)
	}
	if len(f.calls) != 1 {
		t.Fatalf("got %d calls, want 1: %v", len(f.calls), f.calls)
	}
	call := f.calls[0]
	for _, want := range []string{"gh release create v0.6.0", "dist/bloud_0.6.0_amd64.deb", "dist/install.sh",
		"dist/SHA256SUMS", "--repo bloud-os/bloud", "--title v0.6.0", "--notes-file dist/NOTES.md"} {
		if !strings.Contains(call, want) {
			t.Errorf("the gh call is missing %q: %s", want, call)
		}
	}
	assets := strings.TrimSuffix(call, " --notes-file dist/NOTES.md")
	if strings.Contains(assets, "NOTES.md") {
		t.Errorf("the notes file is uploaded as an asset, not passed as --notes-file: %s", call)
	}
}

// The dry run is the operator's last look before an irreversible upload, so its
// lines are pinned: what it names, it must then do.
func TestPrintReleasePlanNamesEveryStep(t *testing.T) {
	r := releaseRun{version: "v0.6.0", arch: "amd64", outDir: "dist", remote: "github", slug: "bloud-os/bloud"}

	old := os.Stdout
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("open the pipe: %v", err)
	}
	os.Stdout = writer
	printReleasePlan(r)
	_ = writer.Close()
	os.Stdout = old
	raw, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("read the plan: %v", err)
	}

	plan := string(raw)
	for _, want := range []string{"v0.6.0", "bloud-os/bloud", "bloud_0.6.0_amd64.deb", "install.sh", "SHA256SUMS",
		"gh release create v0.6.0", "git push github v0.6.0", "--yes"} {
		if !strings.Contains(plan, want) {
			t.Errorf("the plan does not name %s:\n%s", want, plan)
		}
	}
	if strings.Contains(plan, "src.tar.gz") {
		t.Errorf("the plan promises to package the tree:\n%s", plan)
	}
}

func TestParseReleaseFlags(t *testing.T) {
	r, err := parseReleaseFlags([]string{"v0.6.0", "--yes", "--arch", "arm64"})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if r.version != "v0.6.0" || !r.yes || r.arch != "arm64" {
		t.Errorf("flags parsed wrong: %+v", r)
	}
	if _, err := parseReleaseFlags([]string{"--nope"}); err == nil {
		t.Error("an unknown flag was accepted")
	}
	if _, err := parseReleaseFlags([]string{"--no-source"}); err == nil {
		t.Error("--no-source was accepted: the source is never published, so the flag has no meaning")
	}
}

// A 403 from GitHub says nothing about which permission is missing, so the one
// refusal that reads as a bug in this tool carries its own explanation.
func TestUploadHintExplainsATokenRefusal(t *testing.T) {
	hint := uploadHint("HTTP 403: Resource not accessible by personal access token", "bloud-os/bloud")
	for _, want := range []string{"Contents: Read and write", "bloud-os/bloud", "`repo` scope"} {
		if !strings.Contains(hint, want) {
			t.Errorf("the hint does not name %q: %s", want, hint)
		}
	}
	if got := uploadHint("HTTP 422: Validation Failed", "bloud-os/bloud"); got != "" {
		t.Errorf("an unrelated failure gained a token hint: %s", got)
	}
}

// The installer is shipped byte-for-byte as the tag holds it, so the copy must
// not lose the file's last newline the way a trimmed read does.
func TestInstallerCopiesTheTagBytesVerbatim(t *testing.T) {
	f := newReleaseTool(t.TempDir())
	env := releaseTestEnv(t, f)
	body := "#!/bin/sh\necho install\n"
	f.out["git -C @ROOT show v0.6.0:install.sh"] = body

	r := releaseRun{version: "v0.6.0", outDir: filepath.Join(f.root, "dist")}
	if err := env.installer(r); err != nil {
		t.Fatalf("installer: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(r.outDir, "install.sh"))
	if err != nil {
		t.Fatalf("read the copy: %v", err)
	}
	if string(got) != body {
		t.Errorf("the copy differs from the tag: %q", got)
	}
}

// The upload list is the last thing between a mistake and a public release, so an
// asset that is not the package, the installer, or the checksum file stops the run
// before gh is called at all.
func TestUploadRefusesAnAssetOutsideTheAllowlist(t *testing.T) {
	f := newReleaseTool(t.TempDir())
	env := releaseTestEnv(t, f)
	r := releaseRun{version: "v0.6.0", slug: "bloud-os/bloud", outDir: "dist"}
	files := []string{"dist/bloud_0.6.0_amd64.deb", "dist/bloud_0.6.0.src.tar.gz"}

	err := env.upload(r, files, "dist/NOTES.md")
	if err == nil {
		t.Fatal("a source archive was accepted for upload")
	}
	if !strings.Contains(err.Error(), "src.tar.gz") {
		t.Errorf("the failure does not name the file: %v", err)
	}
	if len(f.calls) != 0 {
		t.Errorf("gh was called anyway: %v", f.calls)
	}
}

// The whole publish path, driven end to end against a fake command runner: the
// tag goes out, and the release carries the built files and nothing else.
func TestPublishPushesTheTagAndUploadsOnlyBuiltFiles(t *testing.T) {
	root := t.TempDir()
	writeTestChangelog(t, root, "v0.6.0")
	f := newReleaseTool(root)
	env := releaseTestEnv(t, f)
	r := releaseRun{version: "v0.6.0", arch: "amd64", outDir: filepath.Join(root, "dist"),
		slug: "bloud-os/bloud", remote: "origin"}

	env.buildFn = func(run releaseRun) error {
		if err := os.MkdirAll(run.outDir, 0755); err != nil {
			return err
		}
		for _, path := range releaseBuiltArtifacts(run) {
			if err := os.WriteFile(path, []byte("payload"), 0755); err != nil {
				return err
			}
		}
		return nil
	}
	f.out["git -C @ROOT push origin v0.6.0"] = ""
	if err := env.publish(r); err != nil {
		t.Fatalf("publish: %v", err)
	}

	var create string
	pushed := false
	for _, c := range f.calls {
		if strings.Contains(c, "archive") {
			t.Errorf("the publish path packaged the tree: %s", c)
		}
		if strings.Contains(c, "push origin v0.6.0") {
			pushed = true
		}
		if strings.HasPrefix(c, "gh release create") {
			create = c
		}
	}
	if !pushed {
		t.Errorf("the publish path never pushed its tag: %v", f.calls)
	}
	if create == "" {
		t.Fatalf("no release was created: %v", f.calls)
	}
	if strings.Contains(create, "src.tar.gz") {
		t.Errorf("the release carries a source archive: %s", create)
	}
	for _, want := range []string{"bloud_0.6.0_amd64.deb", "install.sh", "SHA256SUMS", "--repo bloud-os/bloud"} {
		if !strings.Contains(create, want) {
			t.Errorf("the release is missing %s: %s", want, create)
		}
	}
}

// The publish workflow attests its artifacts through GitHub's Attestations
// API: the job needs the id-token and attestations permissions, and one step
// attests both the built .deb and the checksum file. The trust root is
// GitHub's OIDC identity for this workflow, so there is no signing key to
// store or rotate.
func TestReleaseWorkflowAttestsArtifacts(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", ".github", "workflows", "release-publish.yml"))
	if err != nil {
		t.Fatalf("read the publish workflow: %v", err)
	}
	type step struct {
		Name string            `yaml:"name"`
		Uses string            `yaml:"uses"`
		If   string            `yaml:"if"`
		With map[string]string `yaml:"with"`
	}
	var wf struct {
		Jobs map[string]struct {
			Permissions map[string]string `yaml:"permissions"`
			Steps       []step            `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &wf); err != nil {
		t.Fatalf("parse the publish workflow: %v", err)
	}
	job, ok := wf.Jobs["publish"]
	if !ok {
		t.Fatal("the workflow has no publish job")
	}
	for _, want := range []string{"contents", "id-token", "attestations"} {
		if got := job.Permissions[want]; got != "write" {
			t.Errorf("the publish job does not grant %s: write (has %q)", want, got)
		}
	}

	var attest *step
	for i := range job.Steps {
		if strings.HasPrefix(job.Steps[i].Uses, "actions/attest-build-provenance@") {
			attest = &job.Steps[i]
			break
		}
	}
	if attest == nil {
		t.Fatal("the publish job has no actions/attest-build-provenance step")
	}
	if !strings.Contains(attest.If, "steps.version.outputs.version") {
		t.Errorf("the attest step does not skip a run with no version: %q", attest.If)
	}
	subjects := attest.With["subject-path"]
	for _, want := range []string{"dist/bloud_*.deb", "dist/SHA256SUMS"} {
		if !strings.Contains(subjects, want) {
			t.Errorf("the attest step does not cover %s. subject-path:\n%s", want, subjects)
		}
	}
}
