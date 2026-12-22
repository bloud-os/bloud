// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The installer tests run install.sh against a fixture release served by stub
// commands on a private PATH. Every stub records its invocation to a log file,
// so a test can assert the order of the checksum check, the attestation
// check, and the privileged apt-get call, and can prove that apt-get never ran
// when verification failed.

const installerScript = "../install.sh"

const installerAsset = "bloud_1.2.3_amd64.deb"
const installerVersion = "1.2.3"

var installerDebURL = "https://github.com/bloud-os/bloud/releases/download/v" +
	installerVersion + "/" + installerAsset

// installerOpts shapes the fixture releases and the stub behavior of the run.
type installerOpts struct {
	// sums is the content of the SHA256SUMS asset. Empty means the release
	// carries no checksum file at all.
	sums string
	// ghExit is the exit code the gh stub answers with. 0 means the
	// attestation verified.
	ghExit int
	// ghMsg is what the gh stub prints when it fails.
	ghMsg string
	// noGh removes the gh stub from PATH entirely.
	noGh bool
	// noDpkg removes the dpkg stub from PATH, so the installer falls back
	// to mapping uname -m.
	noDpkg bool
	// dpkgArch is the architecture the dpkg stub prints. Empty means amd64.
	dpkgArch string
	// unameM is the machine name the uname stub prints. Empty means x86_64.
	unameM string
	// urlOnly sets BLOUD_INSTALL_URL_ONLY=1 for the run.
	urlOnly bool
}

// installerReleaseFixture is one release in a fixture: its tag, in the v form,
// and the .deb asset file names it carries.
type installerReleaseFixture struct {
	tag    string
	assets []string
}

// installerFixtureRelease is the JSON shape of one fixture release. The struct
// keeps tag_name ahead of assets, the order the GitHub API uses, because the
// installer pairs each asset with the tag it walks under.
type installerFixtureRelease struct {
	Tag    string                  `json:"tag_name"`
	Assets []installerFixtureAsset `json:"assets"`
}

type installerFixtureAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

// installerEnv is one prepared installer run: a fixture release, a stub PATH,
// and the log file every stub writes to.
type installerEnv struct {
	dir     string
	fixture string
	logPath string
	ghEnv   []string
}

// installerRealTools are the commands install.sh and its stubs need from the
// real system, symlinked into the stub bin dir so the run PATH holds nothing
// else.
var installerRealTools = []string{"sed", "awk", "head", "tr", "cat", "mkdir", "cut", "rm"}

func newInstallerEnv(t *testing.T, opts installerOpts) *installerEnv {
	t.Helper()
	return newInstallerEnvWithReleases(t, []installerReleaseFixture{
		{tag: "v" + installerVersion, assets: []string{installerAsset}},
	}, opts)
}

// newInstallerEnvWithReleases prepares a fixture with any number of
// published releases, newest first, and writes one file per tag endpoint the
// way the releases API answers a pinned lookup.
func newInstallerEnvWithReleases(t *testing.T, releases []installerReleaseFixture, opts installerOpts) *installerEnv {
	t.Helper()

	dir := t.TempDir()
	fixture := filepath.Join(dir, "fixture")
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(fixture, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}

	writeFixtureReleases(t, fixture, releases)
	if opts.sums != "" {
		if err := os.WriteFile(filepath.Join(fixture, "SHA256SUMS"), []byte(opts.sums), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	realSha := linkInstallerTools(t, bin)
	writeInstallerStubs(t, bin, opts, realSha)

	return &installerEnv{
		dir:     dir,
		fixture: fixture,
		logPath: filepath.Join(dir, "stubs.log"),
		ghEnv: []string{
			fmt.Sprintf("STUB_GH_EXIT=%d", opts.ghExit),
			"STUB_GH_MSG=" + opts.ghMsg,
			"STUB_DPKG_ARCH=" + opts.dpkgArch,
			"STUB_UNAME_M=" + opts.unameM,
		},
	}
}

// writeFixtureReleases writes the fixture release files: one file per .deb
// asset, the release list (releases.json), and one file per tag endpoint
// (releases-<tag>.json), newest first.
func writeFixtureReleases(t *testing.T, fixture string, releases []installerReleaseFixture) {
	t.Helper()

	// The fake .deb: any bytes at all. Every fixture asset shares one
	// payload, because the tests only ever compare digests.
	deb := installerDebBytes()
	list := make([]installerFixtureRelease, 0, len(releases))
	for _, rel := range releases {
		assets := make([]installerFixtureAsset, 0, len(rel.assets))
		for _, asset := range rel.assets {
			if err := os.WriteFile(filepath.Join(fixture, asset), deb, 0o644); err != nil {
				t.Fatal(err)
			}
			assets = append(assets, installerFixtureAsset{
				Name:               asset,
				BrowserDownloadURL: "https://github.com/bloud-os/bloud/releases/download/" + rel.tag + "/" + asset,
			})
		}
		entry := installerFixtureRelease{Tag: rel.tag, Assets: assets}
		list = append(list, entry)
		body, err := json.Marshal(entry)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(fixture, "releases-"+rel.tag+".json"), body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	body, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fixture, "releases.json"), body, 0o644); err != nil {
		t.Fatal(err)
	}
}

// linkInstallerTools symlinks the real commands install.sh needs into the stub
// bin dir, so the run PATH holds nothing else, and returns the absolute path
// of the real sha256sum.
func linkInstallerTools(t *testing.T, bin string) string {
	t.Helper()
	realSha, err := exec.LookPath("sha256sum")
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range installerRealTools {
		path, err := exec.LookPath(tool)
		if err != nil {
			t.Fatalf("the test host needs %s on its PATH: %v", tool, err)
		}
		if err := os.Symlink(path, filepath.Join(bin, tool)); err != nil {
			t.Fatal(err)
		}
	}
	return realSha
}

// writeInstallerStubs writes the stub commands the run PATH is built from.
func writeInstallerStubs(t *testing.T, bin string, opts installerOpts, realSha string) {
	t.Helper()

	writeStub(t, bin, "curl", `#!/bin/sh
printf 'curl %s
' "$*" >> "$STUB_LOG"
url=""
out=""
prev=""
for a in "$@"; do
	if [ "$prev" = "-o" ]; then out="$a"; fi
	case "$a" in
	http*) url="$a" ;;
	esac
	prev="$a"
done
case "$url" in
*api.github.com*/releases/tags/*) src="$FIXTURE_DIR/releases-${url##*/releases/tags/}.json" ;;
*api.github.com*) src="$FIXTURE_DIR/releases.json" ;;
*) src="$FIXTURE_DIR/${url##*/}" ;;
esac
if [ ! -f "$src" ]; then
	printf 'curl: (22) The requested URL returned error: 404
' >&2
	exit 22
fi
if [ -n "$out" ]; then
	cat "$src" > "$out"
else
	cat "$src"
fi
`)

	if !opts.noGh {
		writeStub(t, bin, "gh", `#!/bin/sh
printf 'gh %s
' "$*" >> "$STUB_LOG"
if [ "${STUB_GH_EXIT:-0}" != "0" ]; then
	printf '%s
' "${STUB_GH_MSG:-gh: attestation verification failed}" >&2
	exit "$STUB_GH_EXIT"
fi
exit 0
`)
	}

	writeStub(t, bin, "apt-get", `#!/bin/sh
printf 'apt-get %s
' "$*" >> "$STUB_LOG"
exit 0
`)

	writeStub(t, bin, "id", `#!/bin/sh
printf '0
'
`)

	// The sha256sum stub delegates to the real binary by absolute path, so
	// the checksum comparison is the real contract, not a guess.
	writeStub(t, bin, "sha256sum", fmt.Sprintf(`#!/bin/sh
printf 'sha256sum %%s
' "$*" >> "$STUB_LOG"
exec %s "$@"
`, realSha))

	writeStub(t, bin, "mktemp", `#!/bin/sh
printf 'mktemp %s
' "$*" >> "$STUB_LOG"
d="$STUB_WORK/tmp-$$"
mkdir -p "$d"
printf '%s
' "$d"
`)

	if !opts.noDpkg {
		writeStub(t, bin, "dpkg", `#!/bin/sh
printf 'dpkg %s
' "$*" >> "$STUB_LOG"
printf '%s
' "${STUB_DPKG_ARCH:-amd64}"
`)
	}
	writeStub(t, bin, "uname", `#!/bin/sh
printf 'uname %s
' "$*" >> "$STUB_LOG"
printf '%s
' "${STUB_UNAME_M:-x86_64}"
`)
}

// installerSums builds SHA256SUMS content for the named assets. Every fixture
// asset shares one payload, so one digest covers all of them.
func installerSums(assets ...string) string {
	sum := sha256.Sum256(installerDebBytes())
	var b strings.Builder
	for _, asset := range assets {
		fmt.Fprintf(&b, "%s  %s\n", hex.EncodeToString(sum[:]), asset)
	}
	return b.String()
}

func writeStub(t *testing.T, bin, name, body string) {
	t.Helper()
	path := filepath.Join(bin, name)
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

// run executes install.sh with the stub PATH, the given script arguments, and
// the extra environment, and returns its output and exit error.
func (e *installerEnv) run(t *testing.T, args []string, extraEnv ...string) (string, string, error) {
	t.Helper()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(sh, append([]string{installerScript}, args...)...)
	cmd.Env = append(append([]string{
		"PATH=" + filepath.Join(e.dir, "bin"),
		"STUB_LOG=" + e.logPath,
		"FIXTURE_DIR=" + e.fixture,
		"STUB_WORK=" + e.dir,
		"HOME=" + e.dir,
	}, e.ghEnv...), extraEnv...)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	return stdout.String(), stderr.String(), err
}

// logLines returns the stub invocation log, one entry per call.
func (e *installerEnv) logLines(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(e.logPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) == 1 && lines[0] == "" {
		return nil
	}
	return lines
}

// indexOf returns the first line that starts with prefix, or -1.
func indexOf(lines []string, prefix string) int {
	for i, line := range lines {
		if strings.HasPrefix(line, prefix) {
			return i
		}
	}
	return -1
}

// exitCode returns the process exit code of err, which must be an exit error.
func exitCode(t *testing.T, err error) int {
	t.Helper()
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		t.Fatalf("expected an exit error, got %v", err)
	}
	return ee.ExitCode()
}

// installerDebBytes is the fake .deb payload: any bytes at all. The tests
// only ever compare digests.
func installerDebBytes() []byte {
	return []byte("fake deb payload for the installer test\n")
}

func TestInstallerVerifiesBeforeApt(t *testing.T) {
	deb := installerDebBytes()
	sum := sha256.Sum256(deb)
	env := newInstallerEnv(t, installerOpts{
		sums: hex.EncodeToString(sum[:]) + "  " + installerAsset + "\n",
	})

	stdout, _, err := env.run(t, nil)
	if err != nil {
		t.Fatalf("installer failed: %v\nstdout: %s", err, stdout)
	}

	lines := env.logLines(t)
	checksum := indexOf(lines, "sha256sum -c")
	attest := indexOf(lines, "gh attestation verify")
	install := indexOf(lines, "apt-get install")
	if checksum < 0 {
		t.Fatalf("no checksum check in the stub log: %v", lines)
	}
	if attest < 0 {
		t.Fatalf("no attestation check in the stub log: %v", lines)
	}
	if install < 0 {
		t.Fatalf("no apt-get call in the stub log: %v", lines)
	}
	if checksum >= attest || attest >= install {
		t.Fatalf("verification must run before apt-get; log order: %v", lines)
	}

	// The attestation call verifies the downloaded file, with the pinned
	// trust anchor.
	ghLine := lines[attest]
	for _, want := range []string{
		"bloud.deb",
		"--repo bloud-os/bloud",
		"--signer-workflow bloud-os/bloud/.github/workflows/release-publish.yml",
	} {
		if !strings.Contains(ghLine, want) {
			t.Errorf("gh invocation %q does not carry %q", ghLine, want)
		}
	}

	// The success line names the asset, the version, the repository, and
	// the signer workflow.
	for _, want := range []string{installerAsset, installerVersion, "bloud-os/bloud", "release-publish.yml"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output does not name %q; got: %s", want, stdout)
		}
	}
}

func TestInstallerRejectsBadSignature(t *testing.T) {
	deb := installerDebBytes()
	sum := sha256.Sum256(deb)
	env := newInstallerEnv(t, installerOpts{
		sums:   hex.EncodeToString(sum[:]) + "  " + installerAsset + "\n",
		ghExit: 1,
		ghMsg:  "gh: the signature of bloud_1.2.3_amd64.deb is not valid",
	})

	stdout, stderr, err := env.run(t, nil)
	if err == nil {
		t.Fatalf("installer must fail on a bad attestation; stdout: %s", stdout)
	}
	if indexOf(env.logLines(t), "apt-get install") >= 0 {
		t.Errorf("apt-get must not run when the attestation fails; log: %v", env.logLines(t))
	}
	if !strings.Contains(stderr, "attestation") {
		t.Errorf("the failure message must name the attestation; got: %s", stderr)
	}
}

func TestInstallerRejectsMissingAttestation(t *testing.T) {
	deb := installerDebBytes()
	sum := sha256.Sum256(deb)
	env := newInstallerEnv(t, installerOpts{
		sums:   hex.EncodeToString(sum[:]) + "  " + installerAsset + "\n",
		ghExit: 1,
		ghMsg:  "gh: no matching attestation found for bloud_1.2.3_amd64.deb",
	})

	stdout, stderr, err := env.run(t, nil)
	if err == nil {
		t.Fatalf("installer must fail on a missing attestation; stdout: %s", stdout)
	}
	if indexOf(env.logLines(t), "apt-get install") >= 0 {
		t.Errorf("apt-get must not run when the attestation is missing; log: %v", env.logLines(t))
	}
	if !strings.Contains(stderr, "attestation") {
		t.Errorf("the failure message must name the attestation; got: %s", stderr)
	}
}

func TestInstallerRejectsChecksumMismatch(t *testing.T) {
	other := sha256.Sum256([]byte("different bytes\n"))
	env := newInstallerEnv(t, installerOpts{
		sums: hex.EncodeToString(other[:]) + "  " + installerAsset + "\n",
	})

	stdout, stderr, err := env.run(t, nil)
	if err == nil {
		t.Fatalf("installer must fail on a checksum mismatch; stdout: %s", stdout)
	}
	if indexOf(env.logLines(t), "apt-get install") >= 0 {
		t.Errorf("apt-get must not run when the checksum mismatches; log: %v", env.logLines(t))
	}
	if !strings.Contains(stderr, "checksum") {
		t.Errorf("the failure message must name the checksum; got: %s", stderr)
	}
}

func TestInstallerRejectsMissingChecksum(t *testing.T) {
	env := newInstallerEnv(t, installerOpts{sums: ""})

	stdout, stderr, err := env.run(t, nil)
	if err == nil {
		t.Fatalf("installer must fail when the release has no SHA256SUMS; stdout: %s", stdout)
	}
	if indexOf(env.logLines(t), "apt-get install") >= 0 {
		t.Errorf("apt-get must not run when the checksum file is missing; log: %v", env.logLines(t))
	}
	if !strings.Contains(stderr, "SHA256SUMS") {
		t.Errorf("the failure message must name the missing file; got: %s", stderr)
	}
}

func TestInstallerRejectsMissingGh(t *testing.T) {
	deb := installerDebBytes()
	sum := sha256.Sum256(deb)
	env := newInstallerEnv(t, installerOpts{
		sums: hex.EncodeToString(sum[:]) + "  " + installerAsset + "\n",
		noGh: true,
	})

	stdout, stderr, err := env.run(t, nil)
	if err == nil {
		t.Fatalf("installer must fail when gh is missing; stdout: %s", stdout)
	}
	if indexOf(env.logLines(t), "apt-get install") >= 0 {
		t.Errorf("apt-get must not run when gh is missing; log: %v", env.logLines(t))
	}
	if !strings.Contains(stderr, "gh") {
		t.Errorf("the failure message must name gh; got: %s", stderr)
	}
}

// TestInstallerURLOnly guards the unprivileged resolver hook: it prints the
// resolved URL and exits before any download and any verification.
func TestInstallerURLOnly(t *testing.T) {
	env := newInstallerEnv(t, installerOpts{noGh: true, urlOnly: true})

	stdout, stderr, err := env.run(t, nil, "BLOUD_INSTALL_URL_ONLY=1")
	if err != nil {
		t.Fatalf("url-only mode must exit 0 unprivileged: %v\nstderr: %s", err, stderr)
	}
	if got := strings.TrimSpace(stdout); got != installerDebURL {
		t.Errorf("url-only output = %q, want %q", got, installerDebURL)
	}
	// Exactly one network call, the release list. The dpkg and uname stubs
	// answer locally and are not network calls.
	calls := 0
	for _, line := range env.logLines(t) {
		if strings.HasPrefix(line, "curl ") {
			calls++
		}
	}
	if calls != 1 {
		t.Errorf("url-only mode must make exactly one curl call, the release list; log: %v", env.logLines(t))
	}
}

// TestInstallerPinnedVersionSelectsExactRelease pins the rollback path: the
// fixture publishes v0.6.0 and v0.5.0, and --version v0.5.0 must download and
// verify the v0.5.0 asset and print that version.
func TestInstallerPinnedVersionSelectsExactRelease(t *testing.T) {
	assets06 := []string{"bloud_0.6.0_amd64.deb", "bloud_0.6.0_arm64.deb"}
	assets05 := []string{"bloud_0.5.0_amd64.deb", "bloud_0.5.0_arm64.deb"}
	env := newInstallerEnvWithReleases(t, []installerReleaseFixture{
		{tag: "v0.6.0", assets: assets06},
		{tag: "v0.5.0", assets: assets05},
	}, installerOpts{sums: installerSums(append(assets06, assets05...)...)})

	stdout, _, err := env.run(t, []string{"--version", "v0.5.0"})
	if err != nil {
		t.Fatalf("installer failed: %v\nstdout: %s", err, stdout)
	}
	for _, want := range []string{"bloud_0.5.0_amd64.deb", "version 0.5.0"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output does not name %q; got: %s", want, stdout)
		}
	}
	// The pinned run must not touch the newer release at all.
	for _, line := range env.logLines(t) {
		if strings.Contains(line, "bloud_0.6.0") {
			t.Errorf("the pinned run must not touch the newer release; log line: %s", line)
		}
	}
}

// TestInstallerPinnedVersionSkipsNewest proves the pinned path never queries
// the newest release list: it fetches the release by tag only.
func TestInstallerPinnedVersionSkipsNewest(t *testing.T) {
	env := newInstallerEnvWithReleases(t, []installerReleaseFixture{
		{tag: "v0.7.0", assets: []string{"bloud_0.7.0_amd64.deb"}},
		{tag: "v0.6.0", assets: []string{"bloud_0.6.0_amd64.deb"}},
		{tag: "v0.5.0", assets: []string{"bloud_0.5.0_amd64.deb"}},
	}, installerOpts{sums: installerSums(
		"bloud_0.7.0_amd64.deb", "bloud_0.6.0_amd64.deb", "bloud_0.5.0_amd64.deb")})

	stdout, _, err := env.run(t, []string{"--version", "v0.5.0"})
	if err != nil {
		t.Fatalf("installer failed: %v\nstdout: %s", err, stdout)
	}
	tagCall, listCall := -1, -1
	for i, line := range env.logLines(t) {
		switch {
		case strings.Contains(line, "releases/tags/v0.5.0"):
			tagCall = i
		case strings.Contains(line, "releases?per_page"):
			listCall = i
		}
	}
	if tagCall < 0 {
		t.Errorf("the pinned run must fetch the release by tag; log: %v", env.logLines(t))
	}
	if listCall >= 0 {
		t.Errorf("the pinned run must not query the newest release list; log line: %s", env.logLines(t)[listCall])
	}
}

// TestInstallerRejectsUnknownVersion: a tag the releases API does not publish
// fails with a clear error before any download and before apt-get.
func TestInstallerRejectsUnknownVersion(t *testing.T) {
	env := newInstallerEnvWithReleases(t, []installerReleaseFixture{
		{tag: "v0.6.0", assets: []string{"bloud_0.6.0_amd64.deb"}},
		{tag: "v0.5.0", assets: []string{"bloud_0.5.0_amd64.deb"}},
	}, installerOpts{sums: installerSums("bloud_0.6.0_amd64.deb", "bloud_0.5.0_amd64.deb")})

	stdout, stderr, err := env.run(t, []string{"--version", "v9.9.9"})
	if err == nil {
		t.Fatalf("installer must fail on an unknown version; stdout: %s", stdout)
	}
	if code := exitCode(t, err); code != 1 {
		t.Errorf("an unknown version must exit 1; got %d", code)
	}
	if !strings.Contains(stderr, "v9.9.9") {
		t.Errorf("the error must name the version; got: %s", stderr)
	}
	for _, line := range env.logLines(t) {
		if strings.Contains(line, " -o ") || strings.HasPrefix(line, "apt-get ") {
			t.Errorf("nothing may download or install before the version resolves; log line: %s", line)
		}
	}
}

// TestInstallerRejectsBadVersionShape: only vMAJOR.MINOR.PATCH and
// MAJOR.MINOR.PATCH are versions. Every other shape is a usage error.
func TestInstallerRejectsBadVersionShape(t *testing.T) {
	env := newInstallerEnv(t, installerOpts{noGh: true})

	cases := []struct {
		name string
		args []string
		want string
	}{
		{"two parts", []string{"--version", "1.2"}, "vMAJOR.MINOR.PATCH"},
		{"v prefix on two parts", []string{"--version", "v1.2"}, "vMAJOR.MINOR.PATCH"},
		{"four parts", []string{"--version", "1.2.3.4"}, "vMAJOR.MINOR.PATCH"},
		{"letters", []string{"--version", "abc"}, "vMAJOR.MINOR.PATCH"},
		{"empty", []string{"--version", ""}, "vMAJOR.MINOR.PATCH"},
		{"missing value", []string{"--version"}, "needs a version"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stdout, stderr, err := env.run(t, tc.args)
			if err == nil {
				t.Fatalf("installer must fail on %q; stdout: %s", tc.args, stdout)
			}
			if code := exitCode(t, err); code != 1 {
				t.Errorf("a usage error must exit 1; got %d; stderr: %s", code, stderr)
			}
			if !strings.Contains(stderr, tc.want) {
				t.Errorf("error for %q does not carry %q; got: %s", tc.args, tc.want, stderr)
			}
			if strings.Contains(stderr, "Illegal option") {
				t.Errorf("the usage text must not break printf; got: %s", stderr)
			}
			if lines := env.logLines(t); len(lines) != 0 {
				t.Errorf("a usage error must not reach the network; log: %v", lines)
			}
		})
	}
}

// TestInstallerRejectsUnknownOption: an unknown option or an extra argument
// prints the usage and exits 1.
func TestInstallerRejectsUnknownOption(t *testing.T) {
	env := newInstallerEnv(t, installerOpts{noGh: true})

	cases := [][]string{
		{"--bogus"},
		{"extra"},
		{"--version", "v1.2.3", "extra"},
	}
	for _, args := range cases {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			stdout, stderr, err := env.run(t, args)
			if err == nil {
				t.Fatalf("installer must fail on %q; stdout: %s", args, stdout)
			}
			if code := exitCode(t, err); code != 1 {
				t.Errorf("a usage error must exit 1; got %d; stderr: %s", code, stderr)
			}
			if !strings.Contains(stderr, "Usage") {
				t.Errorf("the error must print the usage; got: %s", stderr)
			}
			if strings.Contains(stderr, "Illegal option") {
				t.Errorf("the usage text must not break printf; got: %s", stderr)
			}
			if lines := env.logLines(t); len(lines) != 0 {
				t.Errorf("a usage error must not reach the network; log: %v", lines)
			}
		})
	}
}

// TestInstallerSelectsMatchingArchitecture: the release carries amd64 and
// arm64 assets, and with the host reporting arm64 the installer selects and
// verifies the arm64 asset.
func TestInstallerSelectsMatchingArchitecture(t *testing.T) {
	env := newInstallerEnvWithReleases(t, []installerReleaseFixture{
		{tag: "v0.6.0", assets: []string{"bloud_0.6.0_amd64.deb", "bloud_0.6.0_arm64.deb"}},
	}, installerOpts{
		dpkgArch: "arm64",
		sums:     installerSums("bloud_0.6.0_amd64.deb", "bloud_0.6.0_arm64.deb"),
	})

	stdout, _, err := env.run(t, nil)
	if err != nil {
		t.Fatalf("installer failed: %v\nstdout: %s", err, stdout)
	}
	if !strings.Contains(stdout, "bloud_0.6.0_arm64.deb") {
		t.Errorf("output must name the arm64 asset; got: %s", stdout)
	}
	if strings.Contains(stdout, "amd64") {
		t.Errorf("output must not name the amd64 asset; got: %s", stdout)
	}
	downloaded := false
	for _, line := range env.logLines(t) {
		if strings.Contains(line, "bloud_0.6.0_arm64.deb") && strings.Contains(line, " -o ") {
			downloaded = true
		}
		if strings.Contains(line, "bloud_0.6.0_amd64.deb") {
			t.Errorf("the amd64 asset must not be fetched on an arm64 host; log line: %s", line)
		}
	}
	if !downloaded {
		t.Errorf("the arm64 asset must be downloaded; log: %v", env.logLines(t))
	}
	// The arm64 asset is the one that gets verified and installed.
	lines := env.logLines(t)
	checksum := indexOf(lines, "sha256sum -c")
	attest := indexOf(lines, "gh attestation verify")
	install := indexOf(lines, "apt-get install")
	if checksum < 0 || attest < 0 || install < 0 {
		t.Fatalf("the arm64 asset must be verified and installed; log: %v", lines)
	}
}

// TestInstallerRejectsUnsupportedArchitecture: the release has only amd64 and
// the host reports arm64. The installer fails before download and before
// apt-get, and the error names the architecture, the version, and the
// available .deb names.
func TestInstallerRejectsUnsupportedArchitecture(t *testing.T) {
	env := newInstallerEnvWithReleases(t, []installerReleaseFixture{
		{tag: "v0.6.0", assets: []string{"bloud_0.6.0_amd64.deb"}},
	}, installerOpts{
		dpkgArch: "arm64",
		sums:     installerSums("bloud_0.6.0_amd64.deb"),
	})

	stdout, stderr, err := env.run(t, nil)
	if err == nil {
		t.Fatalf("installer must fail on a missing architecture asset; stdout: %s", stdout)
	}
	if code := exitCode(t, err); code != 1 {
		t.Errorf("a missing architecture asset must exit 1; got %d", code)
	}
	for _, want := range []string{"arm64", "0.6.0", "bloud_0.6.0_amd64.deb"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("the error must name %q; got: %s", want, stderr)
		}
	}
	for _, line := range env.logLines(t) {
		if strings.Contains(line, " -o ") || strings.HasPrefix(line, "apt-get ") {
			t.Errorf("nothing may download or install before the architecture resolves; log line: %s", line)
		}
	}
}

// TestInstallerUnmappedArchitecture: without dpkg, a uname -m value outside
// the map is an error before download and before apt-get.
func TestInstallerUnmappedArchitecture(t *testing.T) {
	env := newInstallerEnv(t, installerOpts{noDpkg: true, unameM: "riscv64"})

	stdout, stderr, err := env.run(t, nil)
	if err == nil {
		t.Fatalf("installer must fail on an unmapped architecture; stdout: %s", stdout)
	}
	if code := exitCode(t, err); code != 1 {
		t.Errorf("an unmapped architecture must exit 1; got %d", code)
	}
	if !strings.Contains(stderr, "riscv64") {
		t.Errorf("the error must name the machine; got: %s", stderr)
	}
	for _, line := range env.logLines(t) {
		if strings.Contains(line, " -o ") || strings.HasPrefix(line, "apt-get ") {
			t.Errorf("nothing may download or install on an unmapped architecture; log line: %s", line)
		}
	}
}

// TestInstallerURLOnlyPinned: the url-only hook works for a pinned version
// and prints the selected asset URL of that release, and nothing else.
func TestInstallerURLOnlyPinned(t *testing.T) {
	env := newInstallerEnvWithReleases(t, []installerReleaseFixture{
		{tag: "v0.6.0", assets: []string{"bloud_0.6.0_amd64.deb", "bloud_0.6.0_arm64.deb"}},
		{tag: "v0.5.0", assets: []string{"bloud_0.5.0_amd64.deb", "bloud_0.5.0_arm64.deb"}},
	}, installerOpts{noGh: true})

	stdout, stderr, err := env.run(t, []string{"--version", "v0.5.0"}, "BLOUD_INSTALL_URL_ONLY=1")
	if err != nil {
		t.Fatalf("url-only mode must exit 0 unprivileged: %v\nstderr: %s", err, stderr)
	}
	want := "https://github.com/bloud-os/bloud/releases/download/v0.5.0/bloud_0.5.0_amd64.deb"
	if got := strings.TrimSpace(stdout); got != want {
		t.Errorf("url-only output = %q, want %q", got, want)
	}
	calls := 0
	for _, line := range env.logLines(t) {
		if strings.HasPrefix(line, "curl ") {
			calls++
		}
	}
	if calls != 1 {
		t.Errorf("url-only mode must make exactly one curl call, the tag endpoint; log: %v", env.logLines(t))
	}
}

// TestInstallerURLOnlyUnsupportedArch: the architecture error applies in
// url-only mode too, and nothing is downloaded.
func TestInstallerURLOnlyUnsupportedArch(t *testing.T) {
	env := newInstallerEnvWithReleases(t, []installerReleaseFixture{
		{tag: "v0.6.0", assets: []string{"bloud_0.6.0_amd64.deb"}},
	}, installerOpts{noGh: true, dpkgArch: "arm64"})

	stdout, stderr, err := env.run(t, nil, "BLOUD_INSTALL_URL_ONLY=1")
	if err == nil {
		t.Fatalf("installer must fail on a missing architecture asset; stdout: %s", stdout)
	}
	if code := exitCode(t, err); code != 1 {
		t.Errorf("a missing architecture asset must exit 1; got %d", code)
	}
	if !strings.Contains(stderr, "arm64") {
		t.Errorf("the error must name the architecture; got: %s", stderr)
	}
	for _, line := range env.logLines(t) {
		if strings.Contains(line, " -o ") {
			t.Errorf("nothing may download in url-only mode; log line: %s", line)
		}
	}
}
