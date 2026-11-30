// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"strings"
	"testing"
)

// prManifest is the change-to-project map the gate selection is tested against:
// two app projects, plus the framework project.
func prManifest() *validationManifest {
	return &validationManifest{
		Apps: map[string]manifestApp{
			"jellyfin":  {Files: []string{"apps/jellyfin/**"}, E2EProject: "jellyfin"},
			"navidrome": {Files: []string{"apps/navidrome/**"}, E2EProject: "navidrome"},
		},
		E2E: manifestE2E{Framework: []string{"launcher.spec.ts"}},
	}
}

// The pr tier is the replacement for CI, so its gate list has to match what the
// workflows ran: the fast tier, the integration tier, one e2e leg per selected
// project, and the lifecycle journey when any leg runs.
func TestPRGatesCoverEveryCIJob(t *testing.T) {
	manifest := prManifest()
	all := []string{"fast", "integration", "e2e:framework", "e2e:jellyfin", "e2e:navidrome", "e2e:lifecycle"}

	cases := []struct {
		name    string
		changed []string
		want    []string
	}{
		{"one app", []string{"apps/jellyfin/configurator.go"}, []string{"fast", "integration", "e2e:jellyfin", "e2e:lifecycle"}},
		{"markdown only", []string{"README.md", "docs/specs/spec.md"}, []string{"fast", "integration"}},
		{"framework file", []string{"services/host-agent/internal/api/server.go"}, all},
		{"shared system app", []string{"apps/authentik/metadata.yaml"}, all},
		{"empty change set", nil, all},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			legs := affectedE2EProjects(tc.changed, manifest)
			gates := prGates(validateFlags{}, legs)
			got := make([]string, 0, len(gates))
			for _, g := range gates {
				got = append(got, g.id)
			}
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Fatalf("gates = %v, want %v", got, tc.want)
			}
		})
	}
}

// A gate is one line a person could type, so the tier composes the documented
// commands instead of a second copy of them. The e2e leg carries its project in
// the environment, because `e2e app` reads BLOUD_E2E_APP.
func TestPRGateCommandsAreRunnable(t *testing.T) {
	gates := prGates(validateFlags{testRun: "TestJellyfin", verbose: true}, []string{"jellyfin"})

	byID := map[string]prGate{}
	for _, g := range gates {
		byID[g.id] = g
	}

	if got := byID["integration"].command(); !strings.Contains(got, "--test-run TestJellyfin") || !strings.Contains(got, "--verbose") {
		t.Fatalf("integration gate = %q, want the test filter and verbose passed through", got)
	}
	if got := byID["fast"].command(); got != "./bloud validate --tier fast --verbose" {
		t.Fatalf("fast gate = %q", got)
	}
	if got := byID["e2e:jellyfin"].command(); got != "BLOUD_E2E_APP=jellyfin BLOUD_E2E_WIPE=1 ./bloud e2e app" {
		t.Fatalf("e2e gate = %q", got)
	}
	if got := byID["e2e:lifecycle"].command(); !strings.Contains(got, "./bloud e2e lifecycle") {
		t.Fatalf("lifecycle gate = %q", got)
	}
}

// A docs-only change selects no e2e project, so the lifecycle journey must not
// run either: it installs Jellyfin and restarts the runtime for nothing.
func TestPRGatesSkipLifecycleWithoutALeg(t *testing.T) {
	gates := prGates(validateFlags{}, nil)
	for _, g := range gates {
		if g.id == "e2e:lifecycle" {
			t.Fatal("the lifecycle gate must not run when no e2e project is selected")
		}
	}
}

// The change base is the merge point with the default branch, so the gate sees
// every commit on the branch. An explicit --since wins, and a checkout with no
// default branch falls back to HEAD rather than failing.
func TestPRChangeBase(t *testing.T) {
	if got := prChangeBase(t.TempDir(), "HEAD~3"); got != "HEAD~3" {
		t.Fatalf("explicit base = %q, want HEAD~3", got)
	}
	if got := prChangeBase(t.TempDir(), ""); got != "HEAD" {
		t.Fatalf("base without a repository = %q, want HEAD", got)
	}
}
