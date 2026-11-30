// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// prE2EDiskFloorGB is the free space below which the tier prunes unused images
// before the next e2e leg. A full run pulls an image set per leg, so a host with
// a small disk runs out mid-run and the failure names the registry, not the disk.
const prE2EDiskFloorGB = 6

// The pr tier is the whole gate in one command: every job the CI workflows ran
// before the repository needed a paid plan for them.
//
//	fast          the whole-tree checks, unit tests, and lint passes
//	integration   the app install and reconcile journeys through the real API
//	e2e:<project> one self-contained runtime and Playwright run per project the
//	              change selects, plus the Jellyfin lifecycle journey
//
// Each gate is its own process: the same binary, invoked with the arguments a
// person would type. The tier composes gates that are already documented and
// tested, and reports one verdict for the set. A gate's output streams live,
// and each gate also writes its own log under .bloud/logs.
type prGate struct {
	id   string
	args []string
	env  []string
}

// command is the line a reader would type to run this gate alone.
func (g prGate) command() string {
	line := "./bloud " + strings.Join(g.args, " ")
	if len(g.env) > 0 {
		line = strings.Join(g.env, " ") + " " + line
	}
	return line
}

// prGates is the gate list for a change set. The e2e legs come from the same
// selection CI used (affectedE2EProjects), and the lifecycle journey runs once
// whenever anything in the change set selects an e2e leg. BLOUD_E2E_WIPE gives
// every leg the empty runtime a CI job had: a leftover app data directory makes
// the next "fresh install" exercise the post-init path instead.
func prGates(flags validateFlags, legs []string) []prGate {
	var verbose []string
	if flags.verbose {
		verbose = []string{"--verbose"}
	}

	integration := []string{"validate", "--tier", "integration"}
	if flags.testRun != "" {
		integration = append(integration, "--test-run", flags.testRun)
	}
	integration = append(integration, verbose...)

	gates := []prGate{
		{id: "fast", args: append([]string{"validate", "--tier", "fast"}, verbose...)},
		{id: "integration", args: integration},
	}
	for _, leg := range legs {
		gates = append(gates, prGate{
			id:   "e2e:" + leg,
			args: []string{"e2e", "app"},
			env:  []string{"BLOUD_E2E_APP=" + leg, "BLOUD_E2E_WIPE=1"},
		})
	}
	if len(legs) > 0 {
		gates = append(gates, prGate{
			id:   "e2e:lifecycle",
			args: []string{"e2e", "lifecycle"},
			env:  []string{"BLOUD_E2E_PLAYWRIGHT_FILTER=jellyfin", "BLOUD_E2E_WIPE=1"},
		})
	}
	return gates
}

// prChangeBase is the ref the pr tier diffs from. A pull request's change set
// is every commit since its branch diverged, not the latest push, so the merge
// base with the default branch wins over HEAD.
func prChangeBase(root, since string) string {
	if since != "" {
		return since
	}
	for _, ref := range []string{"origin/main", "main"} {
		if base, err := mergeBaseWith(root, ref); err == nil && base != "" {
			return base
		}
	}
	return "HEAD"
}

func runPRTier(root string, manifest *validationManifest, flags validateFlags) int {
	result := &ValidateResult{
		StartedAt:        time.Now().UTC().Format(time.RFC3339),
		Tier:             "pr",
		Confidence:       "high",
		ConfidenceReason: "every gate CI ran: fast, integration, and the e2e legs this change selects",
	}

	base := prChangeBase(root, flags.since)
	changedFiles, err := getChangedFiles(root, base)
	if err != nil {
		errorf("cannot determine changed files: %v", err)
		return 1
	}
	result.ChangedFiles = changedFiles
	result.Apps = detectAffectedApps(changedFiles, manifest)
	legs := affectedE2EProjects(changedFiles, manifest)
	gates := prGates(flags, legs)

	if flags.dryRun {
		printPRPlan(base, legs, gates)
		return 0
	}

	exe, err := os.Executable()
	if err != nil {
		errorf("cannot resolve the bloud binary: %v", err)
		return 1
	}

	fmt.Printf("\n%s==>%s pr tier: %d gate(s), change base %s\n", colorCyan, colorReset, len(gates), base)
	start := time.Now()
	failed := runPRGates(exe, root, gates, result)

	exitCode := 0
	if len(failed) > 0 {
		exitCode = 1
	}
	printPRSummary(failed, len(gates), time.Since(start))
	return finishResult(root, result, flags, exitCode)
}

// runPRGates runs the gates in order and records each verdict in the ledger. It
// returns the ids that failed, so the caller prints one summary for the set.
func runPRGates(exe, root string, gates []prGate, result *ValidateResult) []string {
	var failed []string
	for _, gate := range gates {
		// The e2e legs are what fill the disk, so the check runs before them.
		if strings.HasPrefix(gate.id, "e2e:") {
			pruneImagesIfTight()
		}
		gateStart := time.Now()
		code := runGate(exe, root, gate)
		took := time.Since(gateStart)

		status := "passed"
		if code != 0 {
			status = "failed"
			failed = append(failed, gate.id)
		}
		result.Commands = append(result.Commands, CommandResult{
			ID:         gate.id,
			Cwd:        ".",
			Command:    gate.command(),
			Status:     status,
			DurationMs: took.Milliseconds(),
			ExitCode:   code,
		})
		fmt.Printf("  %s %-18s %-6s %s\n", gateMark(code), gate.id, status, took.Round(time.Second))
	}
	return failed
}

// runGate runs one gate in its own process so the tier composes the documented
// commands instead of a second copy of their logic.
func runGate(exe, root string, gate prGate) int {
	cmd := exec.Command(exe, gate.args...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), gate.env...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin

	err := cmd.Run()
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	errorf("cannot run %s: %v", gate.command(), err)
	return 1
}

func printPRPlan(base string, legs []string, gates []prGate) {
	fmt.Printf("pr tier plan (change base %s)\n", base)
	if len(legs) == 0 {
		fmt.Println("  no code change selects an e2e leg")
	} else {
		fmt.Printf("  e2e projects: %s\n", strings.Join(legs, ", "))
	}
	for _, gate := range gates {
		fmt.Printf("  → %s\n", gate.command())
	}
}

// printPRSummary is the one verdict the reader came for. A failing gate is
// named with the command that reproduces it alone, and its own log is where the
// detail lives.
func printPRSummary(failed []string, total int, wallClock time.Duration) {
	fmt.Printf("  %s\n", strings.Repeat("-", 60))
	if len(failed) == 0 {
		fmt.Printf("validate: pr tier passed, %d/%d gates in %s\n", total, total, wallClock.Round(time.Second))
		return
	}
	fmt.Printf("validate: pr tier failed, %d/%d gates in %s; failed: %s\n",
		total-len(failed), total, wallClock.Round(time.Second), strings.Join(failed, ", "))
	fmt.Printf("gate logs: %s, and %s\n", ".bloud/logs/validate-fast.log",
		".bloud/logs/validate-integration.log")
}

// gateMark is the console mark for a gate verdict.
func gateMark(code int) string {
	if code == 0 {
		return "✓"
	}
	return "✗"
}

// pruneImagesIfTight frees the disk a full run needs. It acts only on the
// native backend: a VM owns its own disk, and the host's free space says nothing
// about the space the guest has. Unused images are the part that accumulates,
// one app image set per leg, and every one of them can be pulled again.
func pruneImagesIfTight() {
	name, err := backendName()
	if err != nil || name != "native" {
		return
	}
	free, err := containerStoreFreeGB()
	if err != nil || free >= prE2EDiskFloorGB {
		return
	}
	if out, err := exec.Command("podman", "image", "prune", "-a", "-f").CombinedOutput(); err != nil {
		fmt.Printf("  could not prune unused images: %v (%s)\n", err, strings.TrimSpace(string(out)))
		return
	}
	if after, err := containerStoreFreeGB(); err == nil {
		fmt.Printf("  pruned unused images: %dG free, was %dG\n", int(after), int(free))
	}
}

// containerStoreFreeGB is the free space on the filesystem that holds podman's
// image store, which is where a full run spends its disk.
func containerStoreFreeGB() (float64, error) {
	out, err := exec.Command("podman", "info", "--format", "{{.Store.GraphRoot}}").Output()
	if err != nil {
		return 0, err
	}
	var stat syscall.Statfs_t
	if err := syscall.Statfs(strings.TrimSpace(string(out)), &stat); err != nil {
		return 0, err
	}
	return float64(stat.Bavail) * float64(stat.Bsize) / (1 << 30), nil
}
