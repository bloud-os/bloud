// SPDX-License-Identifier: AGPL-3.0-only

package netutil

import (
	"log/slog"
	"os"
	"os/exec"
	"strings"
)

// The rootless network backend decides whether container network calls are
// reliable. podman 5's default rootless backend is pasta, from the Debian
// `passt` package, and the build Debian 13 ships has a TCP bug: an
// out-of-order FIN in tcp_tap_handler leaks a CLOSE-WAIT socket per
// affected connection and can drop data (bugs.passt.top#226). The
// December 2026 production failure it caused: container-to-LAN-service
// calls timed out at random while the same calls from the host succeeded,
// and pasta held 1,727 CLOSE-WAIT sockets to one media machine. The fix
// reached upstream 2026-12-01; Debian unstable packaged it as
// 0.0~git20261204.a39d958-1, and the trixie point-release timing is
// unknown, so bloud ships its own fixed build and checks the host's
// backend at startup instead of waiting for the symptom.

// PastaMinimumVersion is the first pasta build that contains the
// bugs.passt.top#226 fix. Do not lower it: the October 2026 build
// (0.0~git20261002) does not contain the fix.
const PastaMinimumVersion = "0.0~git20261204.a39d958-1"

// BundledPastaPath is where bloud.deb ships the fixed pasta binary. The
// postinstall script puts it in podman's path only when the distro
// version is below PastaMinimumVersion.
const BundledPastaPath = "/usr/lib/bloud/pasta"

// DivertStatePath records that bloud's postinstall replaced the distro
// pasta. Its presence tells the agent that the bundled binary, not the
// distro package, serves the backend.
const DivertStatePath = "/var/lib/bloud/.pasta-divert"

// The system containers.conf podman merges with the user's.
var systemContainersConf = "/etc/containers/containers.conf"

// Seams: each wraps one external fact the check reads, so unit tests
// swap in a value without touching the host.
var (
	readFile = os.ReadFile
	lookPath = exec.LookPath

	// distroPassVersion is the installed passt package version. The
	// buggy trixie build prints nothing for --version, so the package
	// database is the only version source for a distro pasta.
	distroPassVersion = func() (string, error) {
		out, err := exec.Command("dpkg-query", "-W", "-f=${Version}", "passt").Output()
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(out)), nil
	}

	// versionAtLeast compares two Debian versions with dpkg's own
	// semantics; the comparison rules are not worth reimplementing.
	versionAtLeast = func(installed, minimum string) bool {
		return exec.Command("dpkg", "--compare-versions", installed, "ge", minimum).Run() == nil
	}

	// binaryVersion runs <path> --version and returns the version it
	// prints. The fixed build prints "pasta 0.0~git20261204.a39d958-1";
	// an empty result is a version the check cannot trust.
	binaryVersion = func(path string) (string, error) {
		out, err := exec.Command(path, "--version").CombinedOutput()
		if err != nil {
			return "", err
		}
		return versionFromOutput(string(out)), nil
	}
)

// versionFromOutput pulls the version out of a --version line. The fixed
// build prints the program name and the version; a bare version is kept
// as it is.
func versionFromOutput(out string) string {
	line, _, _ := strings.Cut(out, "\n")
	fields := strings.Fields(line)
	switch len(fields) {
	case 0:
		return ""
	case 1:
		return fields[0]
	default:
		return fields[1]
	}
}

// userContainersConf is the bloud user's containers.conf, the second file
// podman merges. host-agent runs as the bloud user, so this is that home.
func userContainersConf() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return home + "/.config/containers/containers.conf"
}

// effectiveNetworkBackend returns the rootless network backend podman
// uses for bloud's containers. The containers.conf files can set
// network_backend, and the user's file wins over the system file. When
// nothing sets it, podman 5 uses pasta when it is on PATH and falls back
// to slirp4netns when only that is installed. An empty result means no
// backend is installed; the runtime reports that loudly itself.
func effectiveNetworkBackend() string {
	backend := ""
	for _, path := range []string{systemContainersConf, userContainersConf()} {
		if path == "" {
			continue
		}
		data, err := readFile(path)
		if err != nil {
			continue
		}
		if v := networkBackendFromConf(string(data)); v != "" {
			backend = v
		}
	}
	if backend != "" {
		return backend
	}
	if _, err := lookPath("pasta"); err == nil {
		return "pasta"
	}
	if _, err := lookPath("slirp4netns"); err == nil {
		return "slirp4netns"
	}
	return ""
}

// networkBackendFromConf reads network_backend from the [network]
// section of a containers.conf file. The last match in a file wins; ""
// means the file sets no backend.
func networkBackendFromConf(conf string) string {
	section := ""
	backend := ""
	for _, line := range strings.Split(conf, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.TrimSpace(line[1 : len(line)-1])
			continue
		}
		if section != "network" {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !found || strings.TrimSpace(key) != "network_backend" {
			continue
		}
		value = strings.TrimSpace(value)
		backend = strings.Trim(value, `"'`)
	}
	return backend
}

// backendHealth is the check's answer: a warning to log once, or nothing.
type backendHealth struct {
	warn    bool
	message string
	facts   []any
}

// decideHealth is the state table, pure so the states are testable
// without a host:
//
//   - a backend that is not pasta does not carry the FIN bug: no warning
//   - pasta with bloud's divert in place: the bundled binary serves, so
//     warn only when its version is below the minimum or unreadable
//   - a distro pasta: warn when the version is below the minimum or the
//     version cannot be determined
func decideHealth(backend string, diverted, bundledRead, distroRead bool, bundledVersion, distroVersion string, atLeast func(string, string) bool) backendHealth {
	if backend != "pasta" {
		return backendHealth{}
	}
	if diverted {
		if bundledRead && atLeast(bundledVersion, PastaMinimumVersion) {
			return backendHealth{}
		}
		return backendHealth{
			warn:    true,
			message: "the bundled pasta backend is not at the fixed minimum",
			facts: []any{
				"backend", "pasta",
				"bundled", bundledVersion,
				"minimum", PastaMinimumVersion,
			},
		}
	}
	if distroRead && atLeast(distroVersion, PastaMinimumVersion) {
		return backendHealth{}
	}
	version := distroVersion
	if !distroRead {
		version = "unknown"
	}
	return backendHealth{
		warn:    true,
		message: "the rootless network backend pasta is below the fixed minimum; container network calls can time out at random",
		facts: []any{
			"backend", "pasta",
			"installed", version,
			"minimum", PastaMinimumVersion,
			"bug", "bugs.passt.top#226",
			"symptom", "calls from containers to network services time out at random while the same calls from the host succeed; closed connections accumulate in CLOSE-WAIT",
			"remediation", "upgrade bloud, or install passt " + PastaMinimumVersion + " or newer, then restart the stack",
		},
	}
}

// inspectBackend gathers the facts through the seams and decides. The
// warnings are warn-only: the check never changes behavior, it makes the
// condition visible at install time and at every agent start.
func inspectBackend() backendHealth {
	backend := effectiveNetworkBackend()
	diverted := false
	if _, err := readFile(DivertStatePath); err == nil {
		diverted = true
	}
	bundledVersion, bundledErr := binaryVersion(BundledPastaPath)
	distroVersion, distroErr := distroPassVersion()
	return decideHealth(
		backend,
		diverted,
		bundledErr == nil,
		distroErr == nil,
		bundledVersion,
		distroVersion,
		versionAtLeast,
	)
}

// CheckRootlessNetwork warns once at startup when the rootless network
// backend that serves bloud's containers has the pasta FIN bug. The bug
// surfaced months after install as mystery MCP timeouts, so the check
// says it at install time and at every agent start instead. See
// docs/operations/network-backend.md.
func CheckRootlessNetwork(logger *slog.Logger) {
	h := inspectBackend()
	if h.warn {
		logger.Warn(h.message, h.facts...)
	}
}
