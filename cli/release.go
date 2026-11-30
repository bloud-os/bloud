// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// releaseSub is what a `bloud release` run does with a resolved version.
type releaseSub int

const (
	releaseCheck releaseSub = iota
	releasePublish
	releaseHelp
)

// installerFile is the install script, shipped as an asset of every release so
// the published script and the published package come from one commit.
const installerFile = "install.sh"

// releaseRun is one resolved run: what to publish, where it goes, and how much
// of it to do. A zero releaseRun publishes nothing.
type releaseRun struct {
	sub        releaseSub
	version    string // the tag to publish, for example v0.6.0
	arch       string
	outDir     string
	remote     string // the git remote the tag is pushed to, for example origin
	slug       string // owner/repo read from that remote
	yes        bool
	allowDirty bool
	bump       string // the version step when the operator named none
	cutSection bool   // true when the run still has to cut its own changelog section
}

// releaseEnv is the outside world a release run touches, held as fields so a
// test can drive the whole gate without a git history, a gh login, or a build.
type releaseEnv struct {
	root     string
	run      changelogCmd
	runBytes func(string, ...string) ([]byte, error)
	buildFn  func(releaseRun) error
	env      func(string) string
	// readPR supplies pull-request bodies for prepare. A nil value reads them
	// through `gh`, because the source lives on GitHub.
	readPR prBodyReader
}

// cmdRelease checks and publishes a release. The pipeline that used to do this
// ran on a forge runner; the validation gate now runs locally, so the release
// build runs locally too. See docs/operations/releases.md.
func cmdRelease(args []string) int {
	sub, rest, err := parseReleaseSub(args)
	if err != nil {
		errorf("%v", err)
		return 1
	}
	if sub == releaseHelp {
		printReleaseUsage()
		return 0
	}
	r, err := parseReleaseFlags(rest)
	if err != nil {
		errorf("%v", err)
		return 1
	}
	r.sub = sub
	root, err := getProjectRoot()
	if err != nil {
		errorf("could not find project root: %v", err)
		return 1
	}
	env := releaseEnv{root: root, run: runTool, runBytes: runToolBytes, env: os.Getenv}
	if err := env.resolve(&r); err != nil {
		errorf("%v", err)
		return 1
	}
	r.cutSection = r.sub == releasePublish && env.needsPrepare(r)
	// A confirmed publish cuts its own release first: the section, the commit,
	// and the tag. The gate then reads what this run just made.
	if r.sub == releasePublish && r.yes {
		if err := env.prepare(&r); err != nil {
			errorf("%v", err)
			return 1
		}
	}
	if err := env.checkGate(r); err != nil {
		errorf("%v", err)
		return 1
	}
	if r.sub == releaseCheck {
		log(fmt.Sprintf("%s is ready to publish to %s", r.version, r.slug))
		return 0
	}
	if !r.yes {
		printReleasePlan(r)
		return 0
	}
	if err := env.publish(r); err != nil {
		errorf("publish failed: %v", err)
		return 1
	}
	return 0
}

// parseReleaseSub reads the leading subcommand. A bare `bloud release` prints
// the usage rather than guessing, because guessing here means publishing.
func parseReleaseSub(args []string) (releaseSub, []string, error) {
	if len(args) == 0 {
		return releaseHelp, nil, nil
	}
	switch args[0] {
	case "check":
		return releaseCheck, args[1:], nil
	case "publish":
		return releasePublish, args[1:], nil
	case "help", "--help", "-h":
		return releaseHelp, nil, nil
	default:
		return releaseHelp, nil, fmt.Errorf("unknown release command %q (use check or publish)", args[0])
	}
}

// releaseArch is the architecture a published .deb must carry. It is not the
// release machine's own arch: install.sh takes the first .deb asset of the
// newest release and never matches an arch, so the one asset it finds is what
// every home server installs, and a home server is x86_64. Building on an
// arm64 laptop and publishing the host arch ships a package apt refuses.
const releaseArch = "amd64"

// defaultArtifactSlug is the artifact host used when the clone names no
// artifact remote. install.sh names the same repository.
const defaultArtifactSlug = "bloud-os/bloud"

// parseReleaseFlags reads the flags shared by both subcommands.
func parseReleaseFlags(args []string) (releaseRun, error) {
	r := releaseRun{arch: releaseArch, bump: "patch"}
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--yes", "-y":
			r.yes = true
		case "--allow-dirty":
			r.allowDirty = true
		case "--arch":
			r.arch = nextValue(args, &i)
		case "--bump":
			r.bump = nextValue(args, &i)
		case "--out":
			r.outDir = nextValue(args, &i)
		case "--remote":
			r.remote = nextValue(args, &i)
		default:
			if strings.HasPrefix(args[i], "-") {
				return r, fmt.Errorf("unknown flag %q (run `./bloud release --help`)", args[i])
			}
			r.version = args[i]
		}
	}
	return r, nil
}

// resolve fills in what the caller left out, and refuses a run that cannot name
// its own version or its own artifact repository.
func (env releaseEnv) resolve(r *releaseRun) error {
	if r.outDir == "" {
		r.outDir = filepath.Join(env.root, "dist")
	}
	if r.version == "" {
		v, err := env.defaultVersion(*r)
		if err != nil {
			return err
		}
		r.version = v
	}
	if !semverTagRe.MatchString(r.version) {
		return fmt.Errorf("%q is not a release version (use the form v1.2.3)", r.version)
	}
	remote := env.resolveRemote(r.remote)
	if remote == "" {
		// A fresh clone carries no artifact remote. The host is fixed, so a
		// release stays one command instead of a remote to add by hand.
		r.remote = "default"
		r.slug = defaultArtifactSlug
		return nil
	}
	r.remote = remote
	url, err := env.run("git", "-C", env.root, "remote", "get-url", remote)
	if err != nil {
		return fmt.Errorf("the artifact remote %q is not configured: %w", remote, err)
	}
	slug, err := parseRepoSlug(url)
	if err != nil {
		return err
	}
	r.slug = slug
	return nil
}

// defaultVersion picks the version a run publishes when the operator named
// none. A publish cuts the next step of the bump, so the release command needs
// no version argument. A check reads the newest tag instead, because a check is
// about a release that already exists.
func (env releaseEnv) defaultVersion(r releaseRun) (string, error) {
	if r.sub == releasePublish {
		if doc, err := readChangelog(env.root); err == nil {
			if _, ok := doc.newest(); ok {
				return nextVersion(doc, r.bump)
			}
		}
	}
	tag, err := newestVersionTag(env.run, env.root)
	if err != nil {
		return "", fmt.Errorf("could not read the version tags: %w", err)
	}
	if tag == "" {
		return "", fmt.Errorf("no v* tag exists, so there is nothing to publish; pass a version, as in `./bloud release publish v0.6.0`")
	}
	return tag, nil
}

// resolveRemote picks the remote the release is published on: the flag, then the
// environment, then origin. An empty name is not a failure: resolve falls back to
// defaultArtifactSlug.
//
// Origin comes first because the source and its releases are one repository. A
// separate artifact remote is the exception now, not the rule.
func (env releaseEnv) resolveRemote(flag string) string {
	if flag != "" {
		return flag
	}
	if fromEnv := env.env("BLOUD_RELEASE_REMOTE"); fromEnv != "" {
		return fromEnv
	}
	if _, err := env.run("git", "-C", env.root, "remote", "get-url", "origin"); err == nil {
		return "origin"
	}
	return ""
}

// checkGate runs the gate and reports what it found: the reasons print as a
// list, and the returned error is the one line that names the version. It
// returns nil when the run may publish.
func (env releaseEnv) checkGate(r releaseRun) error {
	problems := env.gate(r)
	if len(problems) == 0 {
		return nil
	}
	for _, p := range problems {
		fmt.Fprintf(os.Stderr, "  - %s\n", p)
	}
	return fmt.Errorf("%s is not ready to publish (%d problem(s))", r.version, len(problems))
}

// gate returns every reason this run must not publish. It collects rather than
// stops at the first problem, because a release is cut by hand and one trip
// through the list beats one trip per mistake.
func (env releaseEnv) gate(r releaseRun) []string {
	var problems []string
	// A publish that still has to cut its own section is not missing that
	// section, and it is not missing the tag: prepare writes both. The rest of
	// the gate still applies to it.
	if !r.cutSection {
		problems = append(problems, env.tagProblem(r.version)...)
		problems = append(problems, notesProblem(env.root, r.version)...)
	}
	problems = append(problems, env.treeProblem(r.allowDirty)...)
	problems = append(problems, env.toolProblems(r)...)
	problems = append(problems, archProblem(r.arch)...)
	return problems
}

// archProblem refuses a release that is not amd64. install.sh takes the first
// .deb of the newest release and matches no architecture, so one build serves
// every machine, and a home server is x86_64. An arm64 release is only safe
// once the installer picks the asset by machine, so until then the gate is the
// guard: a failed command beats a published artifact no one can take back.
func archProblem(arch string) []string {
	if arch == releaseArch {
		return nil
	}
	return []string{fmt.Sprintf("architecture linux/%s cannot be published: install.sh hands one .deb to every machine, and every machine is linux/%s. Drop --arch, or teach install.sh to choose first.", arch, releaseArch)}
}

// tagProblem fails a version with no tag, and names the tag a release must
// point at: the tag and its notes are one change, so a tag that does not exist
// has no notes either.
func (env releaseEnv) tagProblem(version string) []string {
	out, err := env.run("git", "-C", env.root, "tag", "--list", version)
	if err != nil {
		return []string{fmt.Sprintf("could not read the tags: %v", err)}
	}
	if strings.TrimSpace(out) == "" {
		return []string{fmt.Sprintf("no tag %s exists. Commit the %s section of %s and tag it locally; the publish reads the tag, it does not need a push.", version, version, changelogFile)}
	}
	return nil
}

// notesProblem fails a version the changelog cannot render notes for. This is
// the gate that retired the placeholder note the old workflow published.
func notesProblem(root, version string) []string {
	doc, err := readChangelog(root)
	if err != nil {
		return []string{err.Error()}
	}
	rel, ok := doc.find(version)
	if !ok {
		return []string{fmt.Sprintf("%s has no section for %s. Cut it with `./bloud changelog collect` before the tag.", changelogFile, version)}
	}
	if strings.TrimSpace(renderReleaseNotes(rel)) == "" {
		return []string{fmt.Sprintf("the %s section of %s renders no notes", version, changelogFile)}
	}
	return nil
}

// treeProblem fails a dirty tree: the bytes of a release must be rebuildable
// from the tag, and a dirty tree is the one case where they are not.
func (env releaseEnv) treeProblem(allowDirty bool) []string {
	if allowDirty {
		return nil
	}
	out, err := env.run("git", "-C", env.root, "status", "--porcelain")
	if err != nil {
		return []string{fmt.Sprintf("could not read the working tree: %v", err)}
	}
	lines := strings.FieldsFunc(out, func(c rune) bool { return c == '\n' })
	if len(lines) == 0 {
		return nil
	}
	shown := lines
	if len(shown) > 5 {
		shown = shown[:5]
	}
	return []string{fmt.Sprintf("the working tree is dirty (%d file(s), for example %s). Commit or stash it, or pass --allow-dirty.",
		len(lines), strings.Join(shown, ", "))}
}

// toolProblems fails a run whose upload path cannot work, before the build that
// takes a minute and ends at the upload anyway.
func (env releaseEnv) toolProblems(r releaseRun) []string {
	var problems []string
	if _, err := env.run("gh", "--version"); err != nil {
		problems = append(problems, "gh is not installed. The upload runs through it; see https://cli.github.com.")
	} else if _, err := env.run("gh", "auth", "status"); err != nil {
		problems = append(problems, "gh is not authenticated. Run `gh auth login`.")
	}
	if _, err := env.run("gh", "release", "view", r.version, "--repo", r.slug); err == nil {
		problems = append(problems, fmt.Sprintf(
			"a release for %s already exists at %s. GitHub release immutability means its assets cannot be replaced, so publish the next version instead.",
			r.version, r.slug))
	}
	return problems
}

// printReleasePlan prints what a --yes run would do, and nothing else.
func printReleasePlan(r releaseRun) {
	log(fmt.Sprintf("Release plan for %s", r.version))
	fmt.Printf("  publish to     %s (remote %s)\n", r.slug, r.remote)
	fmt.Printf("  architecture   linux/%s\n", r.arch)
	fmt.Printf("  artifacts      %s\n", strings.Join(releaseArtifacts(r), ", "))
	fmt.Printf("  notes          %s, from the %s section of %s\n", filepath.Join(r.outDir, "NOTES.md"), r.version, changelogFile)
	fmt.Printf("  tag            git push %s %s\n", r.remote, r.version)
	if r.cutSection {
		fmt.Printf("  changelog      cut [%s] from the pull requests merged since the last tag, then commit and tag it\n", r.version)
	}
	fmt.Printf("  then           gh release create %s --repo %s\n", r.version, r.slug)
	log("Dry run: nothing was built and nothing was uploaded. Re-run with --yes.")
}

// releaseDeb is the package itself, and the only file SHA256SUMS covers: the
// installer cannot checksum itself, so it is not in the list.
func releaseDeb(r releaseRun) string {
	version := strings.TrimPrefix(r.version, "v")
	return filepath.Join(r.outDir, fmt.Sprintf("bloud_%s_%s.deb", version, r.arch))
}

// releaseBuiltArtifacts names what the build step must leave in the artifact
// dir. SHA256SUMS is not one of them: it is written over the built files, so a
// run that checks for it before the build is a run that can never pass.
func releaseBuiltArtifacts(r releaseRun) []string {
	return []string{releaseDeb(r), filepath.Join(r.outDir, installerFile)}
}

// isArtifactAsset is the whole list of files the artifact repository may receive.
// The release code builds that list, and this re-checks it: a release that grew a
// source archive is the one mistake this project cannot take back, because the
// repository is public.
func isArtifactAsset(path string) bool {
	base := filepath.Base(path)
	return base == installerFile || base == "SHA256SUMS" || strings.HasSuffix(base, ".deb")
}

// releaseArtifacts is what a release carries: the built payload plus the
// checksum file written over it. The plan prints this list and the publish
// uploads it, so the two cannot disagree about what a release holds.
func releaseArtifacts(r releaseRun) []string {
	return append(releaseBuiltArtifacts(r), filepath.Join(r.outDir, "SHA256SUMS"))
}

func printReleaseUsage() {
	for _, line := range []string{
		"./bloud release check [vX.Y.Z] [flags]",
		"./bloud release publish [vX.Y.Z] [flags]",
		"",
		"  check              Report every reason a publish would fail, and change nothing",
		"  publish            Build, checksum, and upload the release",
		"    --yes | -y       Do it; without this flag publish prints the plan and stops",
		"    --bump <step>    Version step when no version is named: major, minor, patch (default: patch)",
		"    --arch <a>       Package architecture (default: " + releaseArch + "; install.sh serves one .deb to every machine)",
		"    --out <dir>      Artifact directory (default: dist)",
		"    --remote <name>  Remote to publish on (default: BLOUD_RELEASE_REMOTE, else origin)",
		"    --allow-dirty    Publish a dirty tree (a release nobody can rebuild)",
		"",
		"With no version, publish cuts the next patch release: it gathers the",
		"changelog entries of the merged pull requests, commits, tags, builds,",
		"and uploads, in one step. A release carries the .deb, " + installerFile + ",",
		"SHA256SUMS, and the notes. The tag is pushed to the remote it publishes on,",
		"so the release and its source share one commit.",
	} {
		fmt.Println(line)
	}
}
