// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A publish with no version cuts the next patch release, so the release
// command needs no argument.
func TestPublishResolvesNextPatch(t *testing.T) {
	f := newReleaseTool(t.TempDir())
	writeTestChangelog(t, f.root, "v0.5.0")
	f.out["git -C @ROOT remote get-url origin"] = "https://github.com/bloud-os/bloud.git"

	r := releaseRun{sub: releasePublish, arch: releaseArch, bump: "patch"}
	if err := releaseTestEnv(t, f).resolve(&r); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if r.version != "v0.5.1" {
		t.Errorf("version = %q, want v0.5.1", r.version)
	}
}

// A check with no version still reads the newest tag: it reviews a release
// that already exists rather than cutting one.
func TestCheckStillResolvesNewestTag(t *testing.T) {
	f := newReleaseTool(t.TempDir())
	writeTestChangelog(t, f.root, "v0.5.0")
	f.out["git -C @ROOT tag --list --merged HEAD"] = "v0.5.0"
	f.out["git -C @ROOT remote get-url origin"] = "https://github.com/bloud-os/bloud.git"

	r := releaseRun{sub: releaseCheck, arch: releaseArch, bump: "patch"}
	if err := releaseTestEnv(t, f).resolve(&r); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if r.version != "v0.5.0" {
		t.Errorf("version = %q, want v0.5.0", r.version)
	}
}

// prepare writes the section, commits it, and tags it, so one publish run owns
// the whole release.
func TestReleasePrepareCutsCommitsAndTags(t *testing.T) {
	f := newReleaseTool(t.TempDir())
	writeTestChangelog(t, f.root, "v0.5.0")
	f.out["git -C @ROOT tag --list --merged HEAD"] = "v0.5.0\n"
	f.out["git -C @ROOT status --porcelain"] = ""
	f.out["git -C @ROOT log --format=%s v0.5.0..HEAD"] = "feat: a thing (#31)\n"

	env := releaseTestEnv(t, f)
	env.readPR = func(int) (string, error) {
		return "## Changelog\n\n- Added: A thing users can now do.\n", nil
	}
	r := releaseRun{version: "v0.5.1", arch: releaseArch}
	if err := env.prepare(&r); err != nil {
		t.Fatalf("prepare: %v", err)
	}

	body, err := os.ReadFile(filepath.Join(f.root, changelogFile))
	if err != nil {
		t.Fatalf("read the changelog: %v", err)
	}
	if !strings.Contains(string(body), "## [v0.5.1]") {
		t.Errorf("no v0.5.1 section was written:\n%s", body)
	}
	if !strings.Contains(string(body), "A thing users can now do.") {
		t.Errorf("the entry from the pull request is missing:\n%s", body)
	}
	for _, want := range []string{
		"git -C @ROOT add CHANGELOG.md",
		"git -C @ROOT commit -m release: v0.5.1",
		"git -C @ROOT tag v0.5.1",
	} {
		if !containsString(f.calls, want) {
			t.Errorf("prepare did not run %q; calls: %v", want, f.calls)
		}
	}
}

// A section that already exists is not cut twice, and nothing is committed.
func TestReleasePrepareLeavesAnExistingSectionAlone(t *testing.T) {
	f := newReleaseTool(t.TempDir())
	writeTestChangelog(t, f.root, "v0.5.0")
	f.out["git -C @ROOT status --porcelain"] = ""

	env := releaseTestEnv(t, f)
	r := releaseRun{version: "v0.5.0", arch: releaseArch}
	if err := env.prepare(&r); err != nil {
		t.Fatalf("prepare: %v", err)
	}
	for _, call := range f.calls {
		if strings.Contains(call, "git -C @ROOT commit") {
			t.Errorf("prepare committed a release that already had a section: %v", f.calls)
		}
	}
}

// The commit prepare makes must carry the changelog and nothing else, so a
// dirty tree stops the run before it writes.
func TestReleasePrepareRefusesADirtyTree(t *testing.T) {
	f := newReleaseTool(t.TempDir())
	writeTestChangelog(t, f.root, "v0.5.0")
	f.out["git -C @ROOT status --porcelain"] = " M cli/release.go"

	env := releaseTestEnv(t, f)
	err := env.prepare(&releaseRun{version: "v0.5.1", arch: releaseArch})
	if err == nil || !strings.Contains(err.Error(), "dirty") {
		t.Fatalf("a dirty tree must stop prepare, got: %v", err)
	}
}

// collect reads the pull requests from the forge the origin remote names. The
// pull requests are on Forgejo, and `gh` cannot read them.
func TestForgejoPRBodyReadsTheBody(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		gotAuth = req.Header.Get("Authorization")
		if req.URL.Path != "/api/v1/repos/daniel/bloud/pulls/31" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"body": "## Changelog\n\n- Fixed: A thing.\n"})
	}))
	defer srv.Close()

	read := forgejoPRBody(srv.URL, "daniel/bloud", func(string) (string, string, error) {
		return "user", "secret", nil
	}, "forgejo.example.com")
	body, err := read(31)
	if err != nil {
		t.Fatalf("read the body: %v", err)
	}
	if !strings.Contains(body, "- Fixed: A thing.") {
		t.Errorf("body = %q", body)
	}
	if !strings.Contains(gotAuth, "Basic") {
		t.Errorf("the request carried no basic auth: %q", gotAuth)
	}
}

// A non-200 answer is an error, not an empty body: an empty body would read as
// a pull request with no Changelog section.
func TestForgejoPRBodyFailsOnAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()

	read := forgejoPRBody(srv.URL, "daniel/bloud", func(string) (string, string, error) {
		return "user", "secret", nil
	}, "forgejo.example.com")
	if _, err := read(31); err == nil {
		t.Fatal("a 403 must be an error")
	}
}

// The remote host decides the reader: github.com goes through gh, anything
// else through the Forgejo API.
func TestDefaultPRBodyPicksTheForgeByRemote(t *testing.T) {
	f := newReleaseTool(t.TempDir())
	f.out["git -C @ROOT remote get-url origin"] = "https://github.com/bloud-os/bloud.git"
	f.out["git -C @ROOT remote get-url origin"] = "https://github.com/bloud-os/bloud.git"

	read, err := defaultPRBody(f.run, f.root)
	if err != nil {
		t.Fatalf("defaultPRBody: %v", err)
	}
	if read == nil {
		t.Fatal("no reader was chosen")
	}
}

func containsString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}
