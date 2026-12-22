// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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

// installerOpts shapes one fixture release and the stub behavior of the run.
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
	// urlOnly sets BLOUD_INSTALL_URL_ONLY=1 for the run.
	urlOnly bool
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

	dir := t.TempDir()
	fixture := filepath.Join(dir, "fixture")
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(fixture, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}

	// The fake .deb: any bytes at all. The tests only ever compare digests.
	deb := installerDebBytes()
	if err := os.WriteFile(filepath.Join(fixture, installerAsset), deb, 0o644); err != nil {
		t.Fatal(err)
	}

	// The release list the API stub answers with: one .deb asset, the way
	// GitHub pretty-prints it.
	releases := map[string]any{
		"assets": []any{
			map[string]any{
				"name":                 installerAsset,
				"browser_download_url": installerDebURL,
			},
		},
	}
	body, err := json.Marshal(releases)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fixture, "releases.json"), body, 0o644); err != nil {
		t.Fatal(err)
	}

	if opts.sums != "" {
		if err := os.WriteFile(filepath.Join(fixture, "SHA256SUMS"), []byte(opts.sums), 0o644); err != nil {
			t.Fatal(err)
		}
	}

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

	writeStub(t, bin, "curl", `#!/bin/sh
printf 'curl %s\n' "$*" >> "$STUB_LOG"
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
*api.github.com*) src="$FIXTURE_DIR/releases.json" ;;
*) src="$FIXTURE_DIR/${url##*/}" ;;
esac
if [ ! -f "$src" ]; then
	printf 'curl: (22) The requested URL returned error: 404\n' >&2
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
printf 'gh %s\n' "$*" >> "$STUB_LOG"
if [ "${STUB_GH_EXIT:-0}" != "0" ]; then
	printf '%s\n' "${STUB_GH_MSG:-gh: attestation verification failed}" >&2
	exit "$STUB_GH_EXIT"
fi
exit 0
`)
	}

	writeStub(t, bin, "apt-get", `#!/bin/sh
printf 'apt-get %s\n' "$*" >> "$STUB_LOG"
exit 0
`)

	writeStub(t, bin, "id", `#!/bin/sh
printf '0\n'
`)

	// The sha256sum stub delegates to the real binary by absolute path, so
	// the checksum comparison is the real contract, not a guess.
	writeStub(t, bin, "sha256sum", fmt.Sprintf(`#!/bin/sh
printf 'sha256sum %%s\n' "$*" >> "$STUB_LOG"
exec %s "$@"
`, realSha))

	writeStub(t, bin, "mktemp", `#!/bin/sh
printf 'mktemp %s\n' "$*" >> "$STUB_LOG"
d="$STUB_WORK/tmp-$$"
mkdir -p "$d"
printf '%s\n' "$d"
`)

	return &installerEnv{
		dir:     dir,
		fixture: fixture,
		logPath: filepath.Join(dir, "stubs.log"),
		ghEnv: []string{
			fmt.Sprintf("STUB_GH_EXIT=%d", opts.ghExit),
			"STUB_GH_MSG=" + opts.ghMsg,
		},
	}
}

func writeStub(t *testing.T, bin, name, body string) {
	t.Helper()
	path := filepath.Join(bin, name)
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

// run executes install.sh with the stub PATH and returns its output and exit
// error.
func (e *installerEnv) run(t *testing.T, extraEnv ...string) (string, string, error) {
	t.Helper()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(sh, installerScript)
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

	stdout, _, err := env.run(t)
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

	stdout, stderr, err := env.run(t)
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

	stdout, stderr, err := env.run(t)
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

	stdout, stderr, err := env.run(t)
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

	stdout, stderr, err := env.run(t)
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

	stdout, stderr, err := env.run(t)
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

	stdout, stderr, err := env.run(t, "BLOUD_INSTALL_URL_ONLY=1")
	if err != nil {
		t.Fatalf("url-only mode must exit 0 unprivileged: %v\nstderr: %s", err, stderr)
	}
	if got := strings.TrimSpace(stdout); got != installerDebURL {
		t.Errorf("url-only output = %q, want %q", got, installerDebURL)
	}
	lines := env.logLines(t)
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "curl ") {
		t.Errorf("url-only mode must make exactly one call, the release list; log: %v", lines)
	}
}
