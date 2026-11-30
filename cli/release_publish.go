// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// publish runs the whole release: build, artifacts, tag, upload. It is the work
// the forge runner used to do, and every step is a call the operator can make by
// hand from the printed plan.
//
// The source is public, so the tag lives beside it: the run pushes the tag it
// just cut, then uploads the built files to the release on that tag. The tag is
// pushed first, because a release that names a tag nobody can fetch is a broken
// link, and an upload that fails leaves a tag the operator can retry against.
func (env releaseEnv) publish(r releaseRun) error {
	if err := env.build(r); err != nil {
		return err
	}
	built := releaseBuiltArtifacts(r)
	for _, f := range built {
		if _, err := os.Stat(f); err != nil {
			return fmt.Errorf("expected artifact %s is missing: %w", f, err)
		}
	}
	sums, err := writeReleaseSums(r.outDir, []string{releaseDeb(r)})
	if err != nil {
		return err
	}
	notes, err := env.writeNotes(r)
	if err != nil {
		return err
	}
	if err := env.pushTag(r); err != nil {
		return err
	}
	return env.upload(r, append(built, sums), notes)
}

// build produces the .deb at the release version, then writes the installer from
// the tag so the release carries the exact script that knows how to install it.
func (env releaseEnv) build(r releaseRun) error {
	if env.buildFn != nil {
		return env.buildFn(r)
	}
	version := strings.TrimPrefix(r.version, "v")
	log(fmt.Sprintf("Building %s for linux/%s", r.version, r.arch))
	cfg := packageConfig{root: env.root, arch: r.arch, version: version, outDir: r.outDir}
	if err := runPackage(cfg); err != nil {
		return fmt.Errorf("package: %w", err)
	}
	return env.installer(r)
}

// installer copies install.sh out of the tag into the artifact dir. Reading it
// from the tag rather than the working tree is what makes the published script
// and the published package come from one commit.
//
// It reads through runBytes, not run: runTool trims trailing whitespace, which
// cost this file its last newline the first time the release was built.
func (env releaseEnv) installer(r releaseRun) error {
	body, err := env.runBytes("git", "-C", env.root, "show", r.version+":"+installerFile)
	if err != nil {
		return fmt.Errorf("read %s from %s: %w", installerFile, r.version, err)
	}
	path := filepath.Join(r.outDir, installerFile)
	if err := os.MkdirAll(r.outDir, 0755); err != nil {
		return fmt.Errorf("create artifact dir: %w", err)
	}
	if err := os.WriteFile(path, body, 0755); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	log(fmt.Sprintf("Wrote %s from %s (%d bytes)", path, r.version, len(body)))
	return nil
}

// writeReleaseSums writes SHA256SUMS over the artifacts. install.sh reads this
// file with awk and no JSON parser, so the format is coreutils' own: the digest,
// two spaces, then the bare file name.
func writeReleaseSums(outDir string, files []string) (string, error) {
	var b strings.Builder
	for _, f := range files {
		sum, err := fileSHA256(f)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "%s  %s\n", sum, filepath.Base(f))
	}
	path := filepath.Join(outDir, "SHA256SUMS")
	if err := os.WriteFile(path, []byte(b.String()), 0644); err != nil {
		return "", fmt.Errorf("write %s: %w", path, err)
	}
	log(fmt.Sprintf("Wrote %s (%d entries)", path, len(files)))
	return path, nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("hash %s: %w", path, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// writeNotes renders the release notes: the changelog section, then the install
// block. The section is the whole note, which is what retired the placeholder
// line the old workflow wrote for every release.
func (env releaseEnv) writeNotes(r releaseRun) (string, error) {
	doc, err := readChangelog(env.root)
	if err != nil {
		return "", err
	}
	rel, ok := doc.find(r.version)
	if !ok {
		return "", fmt.Errorf("%s has no section for %s", changelogFile, r.version)
	}
	body := strings.TrimRight(renderReleaseNotes(rel), "\n") + "\n" + installBlock(r.slug)
	path := filepath.Join(r.outDir, "NOTES.md")
	if err := os.WriteFile(path, []byte(body), 0644); err != nil {
		return "", fmt.Errorf("write %s: %w", path, err)
	}
	log(fmt.Sprintf("Wrote %s for %s (%d bytes)", path, r.version, len(body)))
	return path, nil
}

// installBlock is the install instruction appended to every release's notes. The
// script is an asset of the release, so this URL follows the newest published
// release with no branch involved and no second copy of the file to keep in step.
func installBlock(slug string) string {
	return "\n---\n\nInstall:\n\n```bash\n" +
		"curl -fsSL https://github.com/" + slug + "/releases/latest/download/" + installerFile + " | sudo sh\n" +
		"```\n\nThe release carries `SHA256SUMS`, and `" + installerFile + "` checks the .deb against it.\n"
}

// pushTag pushes the release tag to the remote the artifacts are published on.
// The tag already exists locally: the gate refuses a run without it, and the
// changelog section is committed before the tag is cut.
func (env releaseEnv) pushTag(r releaseRun) error {
	log("Pushing " + r.version + " to " + r.remote)
	if _, err := env.run("git", "-C", env.root, "push", r.remote, r.version); err != nil {
		return fmt.Errorf("push %s: %w", r.version, err)
	}
	return nil
}

// upload creates the release on the tag that was just pushed. The notes file is
// passed with --notes-file and not uploaded as an asset, so a release carries the
// package, the installer, and the checksum file.
func (env releaseEnv) upload(r releaseRun, files []string, notes string) error {
	for _, f := range files {
		if isArtifactAsset(f) {
			continue
		}
		return fmt.Errorf("refusing to upload %s: a release carries the .deb, %s, and SHA256SUMS only",
			filepath.Base(f), installerFile)
	}
	args := append([]string{"release", "create", r.version}, files...)
	args = append(args, "--repo", r.slug, "--title", r.version, "--notes-file", notes)
	log("Publishing " + r.version + " on " + r.slug)
	out, err := env.run("gh", args...)
	if err != nil {
		return fmt.Errorf("gh release create: %w%s", err, uploadHint(err.Error(), r.slug))
	}
	if url := strings.TrimSpace(out); url != "" {
		log("Published " + url)
	}
	return nil
}

// uploadHint explains the one refusal that reads as a bug in this tool. A
// fine-grained token is scoped to named repositories, so renaming or recreating
// the artifact repository leaves the token able to read it and unable to write,
// and GitHub answers a bare 403 that names neither the permission nor the fix.
func uploadHint(msg, slug string) string {
	if !strings.Contains(msg, "403") && !strings.Contains(msg, "Resource not accessible") {
		return ""
	}
	return "\n  The token cannot write to " + slug + ". A fine-grained token needs Contents: Read and write" +
		" on that repository, and a classic token needs the `repo` scope."
}

// runToolBytes is runTool without the trailing-whitespace trim, for a command
// whose output is the file rather than a value to read.
func runToolBytes(name string, args ...string) ([]byte, error) {
	cmd := exec.Command(name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("%s %s: %s", name, strings.Join(args, " "), msg)
	}
	return stdout.Bytes(), nil
}
