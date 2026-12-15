// SPDX-License-Identifier: AGPL-3.0-only

package netutil

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// stubSeams replaces the filesystem and PATH seams with a map-backed
// pair, so the check runs against a described host instead of the real
// one. The originals are restored when the test ends.
func stubSeams(t *testing.T, files map[string]string, onPath map[string]bool) {
	t.Helper()
	oldRead, oldLook := readFile, lookPath
	readFile = func(path string) ([]byte, error) {
		if data, ok := files[path]; ok {
			return []byte(data), nil
		}
		return nil, os.ErrNotExist
	}
	lookPath = func(name string) (string, error) {
		if onPath[name] {
			return "/usr/bin/" + name, nil
		}
		return "", exec.ErrNotFound
	}
	t.Cleanup(func() { readFile, lookPath = oldRead, oldLook })
}

// stubVersionCompare is the dpkg comparison for the test versions, which
// all share the 0.0~git prefix and sort the same as their date digits.
func stubVersionCompare(installed, minimum string) bool {
	return strings.Compare(installed, minimum) >= 0
}

func TestNetworkBackendFromConf(t *testing.T) {
	cases := []struct {
		name string
		conf string
		want string
	}{
		{
			name: "quoted value in network section",
			conf: "[network]\nnetwork_backend = \"slirp4netns\"\n",
			want: "slirp4netns",
		},
		{
			name: "unquoted value",
			conf: "[network]\nnetwork_backend = pasta\n",
			want: "pasta",
		},
		{
			name: "comment lines are skipped",
			conf: "[network]\n# network_backend = pasta\nnetwork_backend = slirp4netns\n",
			want: "slirp4netns",
		},
		{
			name: "key outside network section is ignored",
			conf: "[engine]\nnetwork_backend = pasta\n",
			want: "",
		},
		{
			name: "last match in the file wins",
			conf: "[network]\nnetwork_backend = pasta\nnetwork_backend = slirp4netns\n",
			want: "slirp4netns",
		},
		{
			name: "file without the key sets nothing",
			conf: "[network]\nquiet = true\n",
			want: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := networkBackendFromConf(tc.conf); got != tc.want {
				t.Errorf("networkBackendFromConf() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestVersionFromOutput(t *testing.T) {
	cases := []struct {
		out  string
		want string
	}{
		{"pasta 0.0~git20261204.a39d958-1\nCopyright Red Hat\n", "0.0~git20261204.a39d958-1"},
		{"0.0~git20261204.a39d958-1\n", "0.0~git20261204.a39d958-1"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := versionFromOutput(tc.out); got != tc.want {
			t.Errorf("versionFromOutput(%q) = %q, want %q", tc.out, got, tc.want)
		}
	}
}

// The buggy trixie build prints nothing for --version; an empty version
// must never read as healthy.
func TestEmptyVersionIsNotHealthy(t *testing.T) {
	h := decideHealth("pasta", false, true, true, "", "", stubVersionCompare)
	if !h.warn {
		t.Error("empty distro version did not warn; an unreadable version must not read as healthy")
	}
}

// decideHealth is the whole state table of the check. Each case is one
// of the states the spec names: below, at, and above the minimum; the
// slirp4netns skip; and the bundled-binary path.
func TestDecideHealthStates(t *testing.T) {
	const buggy = "0.0~git20250503.587980c-2+deb13u1"
	const minimum = PastaMinimumVersion
	const newer = "0.0~git20270101.aaaaaaa-1"

	cases := []struct {
		name        string
		backend     string
		diverted    bool
		bundledRead bool
		distroRead  bool
		bundledVer  string
		distroVer   string
		wantWarn    bool
	}{
		{"slirp4netns backend skips even with buggy pasta", "slirp4netns", false, false, true, "", buggy, false},
		{"a non-pasta backend skips", "bridge", false, false, true, "", buggy, false},
		{"no backend installed is the runtime's problem", "", false, false, true, "", buggy, false},
		{"distro pasta below minimum warns", "pasta", false, false, true, "", buggy, true},
		{"distro pasta at minimum is healthy", "pasta", false, false, true, "", minimum, false},
		{"distro pasta above minimum is healthy", "pasta", false, false, true, "", newer, false},
		{"uninstallable distro pasta warns", "pasta", false, false, false, "", "", true},
		{"bundled binary at minimum is healthy", "pasta", true, true, true, minimum, buggy, false},
		{"bundled binary below minimum warns", "pasta", true, true, true, buggy, minimum, true},
		{"unreadable bundled binary warns", "pasta", true, false, true, "", minimum, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := decideHealth(tc.backend, tc.diverted, tc.bundledRead, tc.distroRead, tc.bundledVer, tc.distroVer, stubVersionCompare)
			if h.warn != tc.wantWarn {
				t.Errorf("warn = %v, want %v (message %q)", h.warn, tc.wantWarn, h.message)
			}
		})
	}
}

// The warning is the whole point of the check: it must name the bug, the
// minimum version, the symptom, and the remediation, or it is a mystery
// timeout with extra steps.
func TestWarningNamesBugSymptomAndRemediation(t *testing.T) {
	h := decideHealth("pasta", false, false, true, "", "0.0~git20250503.587980c-2+deb13u1", stubVersionCompare)
	if !h.warn {
		t.Fatal("buggy distro pasta did not warn")
	}
	facts := map[string]string{}
	for i := 0; i+1 < len(h.facts); i += 2 {
		facts[h.facts[i].(string)] = h.facts[i+1].(string)
	}
	for key, want := range map[string]string{
		"bug":         "bugs.passt.top#226",
		"minimum":     PastaMinimumVersion,
		"installed":   "0.0~git20250503.587980c-2+deb13u1",
		"remediation": "upgrade bloud",
	} {
		if !strings.Contains(facts[key], want) {
			t.Errorf("fact %q = %q, want it to contain %q", key, facts[key], want)
		}
	}
	if !strings.Contains(facts["symptom"], "CLOSE-WAIT") {
		t.Errorf("symptom %q must name the CLOSE-WAIT signature", facts["symptom"])
	}
}

func TestEffectiveNetworkBackend(t *testing.T) {
	const userConf = "/home/bloud/.config/containers/containers.conf"
	const sysConf = "/etc/containers/containers.conf"

	cases := []struct {
		name   string
		files  map[string]string
		onPath map[string]bool
		want   string
	}{
		{
			name:  "system file sets the backend",
			files: map[string]string{sysConf: "[network]\nnetwork_backend = \"slirp4netns\"\n"},
			want:  "slirp4netns",
		},
		{
			name: "user file wins over the system file",
			files: map[string]string{
				sysConf:  "[network]\nnetwork_backend = \"pasta\"\n",
				userConf: "[network]\nnetwork_backend = \"slirp4netns\"\n",
			},
			want: "slirp4netns",
		},
		{
			name:   "unset falls back to pasta on PATH",
			onPath: map[string]bool{"pasta": true, "slirp4netns": true},
			want:   "pasta",
		},
		{
			name:   "without pasta on PATH, slirp4netns is the fallback",
			onPath: map[string]bool{"slirp4netns": true},
			want:   "slirp4netns",
		},
		{
			name: "no backend at all",
			want: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", "/home/bloud")
			stubSeams(t, tc.files, tc.onPath)
			if got := effectiveNetworkBackend(); got != tc.want {
				t.Errorf("effectiveNetworkBackend() = %q, want %q", got, tc.want)
			}
		})
	}
}

// inspectBackend wires the seams to the state table: the divert state
// file selects the bundled-binary path, and the distro path reads the
// package database.
func TestInspectBackendSelectsPath(t *testing.T) {
	const sysConf = "/etc/containers/containers.conf"
	oldBinary, oldDistro, oldCompare := binaryVersion, distroPassVersion, versionAtLeast
	t.Cleanup(func() { binaryVersion, distroPassVersion, versionAtLeast = oldBinary, oldDistro, oldCompare })
	binaryVersion = func(string) (string, error) { return PastaMinimumVersion, nil }
	distroPassVersion = func() (string, error) { return "0.0~git20250503.587980c-2+deb13u1", nil }
	versionAtLeast = stubVersionCompare

	t.Run("divert state present reads the bundled binary", func(t *testing.T) {
		stubSeams(t, map[string]string{
			sysConf:         "[network]\nnetwork_backend = \"pasta\"\n",
			DivertStatePath: "distro 0.0~git20250503.587980c-2+deb13u1 replaced\n",
		}, map[string]bool{})
		if h := inspectBackend(); h.warn {
			t.Errorf("bundled binary at the minimum warned: %q", h.message)
		}
	})

	t.Run("no divert state reads the distro version", func(t *testing.T) {
		stubSeams(t, map[string]string{
			sysConf: "[network]\nnetwork_backend = \"pasta\"\n",
		}, map[string]bool{})
		h := inspectBackend()
		if !h.warn {
			t.Fatal("buggy distro pasta with no divert did not warn")
		}
		found := false
		for i := 0; i+1 < len(h.facts); i += 2 {
			if h.facts[i] == "installed" && h.facts[i+1] == "0.0~git20250503.587980c-2+deb13u1" {
				found = true
			}
		}
		if !found {
			t.Errorf("warning does not name the installed distro version: %v", h.facts)
		}
	})
}
