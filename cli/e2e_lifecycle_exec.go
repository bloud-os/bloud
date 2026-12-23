// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/bloud-os/bloud/cli/backend"
)

// checkPrerequisites verifies the remote host (HOME, preflight script),
// prepares a QEMU target if one is configured, and provisions the native
// runtime when running without a VM.
func (r *lifecycle) checkPrerequisites() error {
	r.step("Checking host prerequisites")
	home, err := r.remoteOutput("printf %s \"$HOME\"")
	if err != nil {
		return err
	}
	r.cfg.remoteHome = strings.TrimSpace(home)
	if r.cfg.remoteHome == "" {
		return fmt.Errorf("remote HOME is empty")
	}
	if err := r.prepareHost(); err != nil {
		return err
	}
	if err := r.prepareQEMUTarget(); err != nil {
		return err
	}
	if r.cfg.native {
		r.step("Provisioning native runtime")
		bk := backend.NewNativeBackend(r.cfg.root)
		if err := bk.Create(context.Background()); err != nil {
			return fmt.Errorf("native runtime provisioning failed: %w", err)
		}
	}
	return nil
}

// ensureE2EUser creates or updates the browser test user in the running
// host-agent, with the credentials the Playwright run also uses.
func (r *lifecycle) ensureE2EUser() error {
	r.step("Ensuring the E2E user exists")
	payload, err := json.Marshal(map[string]string{"username": r.cfg.username, "password": r.cfg.password})
	if err != nil {
		return err
	}
	return r.remoteRun(remoteEnsureUserScript, string(payload))
}

func renderLifecycleHostAgentUnit(cfg lifecycleConfig) string {
	var extraEnv strings.Builder
	if cfg.qemu != "" {
		fmt.Fprintf(&extraEnv, "Environment=BLOUD_TRUSTED_LOCAL_NETS=10.0.2.0/24\n")
	}
	if cfg.native {
		// The native backend runs unprivileged: keep Traefik on the compat port.
		fmt.Fprintf(&extraEnv, "Environment=BLOUD_TRAEFIK_PORT=%s\n", traefikPortEnv("native"))
	}
	// Opt-in development switches (see devPassthroughEnv), in a stable order.
	for _, key := range passthroughEnvKeys() {
		if v, ok := cfg.devEnv[key]; ok {
			fmt.Fprintf(&extraEnv, "Environment=%s=%s\n", key, v)
		}
	}
	return fmt.Sprintf(`[Unit]
Description=Bloud E2E host agent
After=network-online.target podman.socket
Wants=network-online.target podman.socket

[Service]
Type=simple
WorkingDirectory=%s/host-agent
Environment=BLOUD_DATA_DIR=%s/data
Environment=BLOUD_APPS_DIR=%s/apps
Environment=BLOUD_TRAEFIK_DYNAMIC_DIR=%s
Environment=BLOUD_SSO_ISSUER_URL=%s
%s
ExecStart=%s/host-agent/host-agent
Restart=on-failure
RestartSec=2

[Install]
WantedBy=default.target
`, cfg.remoteDir, cfg.remoteDir, cfg.remoteDir, cfg.traefikDir, ssoIssuerURL(), extraEnv.String(), cfg.remoteDir)
}

func (r *lifecycle) step(message string) {
	fmt.Printf("\n%s==>%s %s\n", colorGreen, colorReset, message)
}

func (r *lifecycle) localRun(dir string, env []string, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s failed: %w", name, err)
	}
	return nil
}

// localRunQuiet runs a local command with its output captured. On success it
// prints one result line; on failure it returns the captured output so the
// caller reports it once. A build tool is loud by design (the frontend build
// lists every emitted chunk, about 120 lines) and an app matrix runs it once
// per leg, so streaming it buries the test result that the job exists to
// produce. The quiet console keeps the verdict; --verbose is not needed here
// because a failure always carries its own output.
func (r *lifecycle) localRunQuiet(label, dir string, env []string, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = env
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out

	start := time.Now()
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s failed: %w\n%s", label, err, strings.TrimSpace(out.String()))
	}
	fmt.Printf("  %s✓%s %s (%.1fs)\n", colorGreen, colorReset, label, time.Since(start).Seconds())
	return nil
}

func (r *lifecycle) remoteRun(script string, args ...string) error {
	cmd := r.remoteCommand(script, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = strings.NewReader("set -euo pipefail\n" + script)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("remote command failed: %w", err)
	}
	return nil
}

func (r *lifecycle) remoteOutput(script string, args ...string) (string, error) {
	cmd := r.remoteCommand(script, args...)
	cmd.Stdin = strings.NewReader("set -euo pipefail\n" + script)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("remote command failed: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return string(output), nil
}

func (r *lifecycle) remoteCommand(_ string, args ...string) *exec.Cmd {
	commandArgs := []string{}
	if r.cfg.native {
		name := "bash"
		commandArgs = append(commandArgs, "-se", "--")
		commandArgs = append(commandArgs, args...)
		return exec.Command(name, commandArgs...)
	}
	if r.cfg.lima != "" {
		name := "limactl"
		commandArgs = append(commandArgs, "shell", "--start", r.cfg.lima, "bash", "-se", "--")
		commandArgs = append(commandArgs, args...)
		return exec.Command(name, commandArgs...)
	}
	if r.cfg.qemu != "" {
		name := "ssh"
		commandArgs = append(commandArgs,
			"-i", r.cfg.sshKeyFile,
			"-p", "2222",
			"-o", "StrictHostKeyChecking=accept-new",
			"-o", "ConnectTimeout=5",
			r.cfg.sshTarget, "bash", "-se", "--")
		for _, arg := range args {
			commandArgs = append(commandArgs, shellQuote(arg))
		}
		return exec.Command(name, commandArgs...)
	}
	name := "ssh"
	commandArgs = append(commandArgs, r.cfg.sshTarget, "bash", "-se", "--")
	for _, arg := range args {
		commandArgs = append(commandArgs, shellQuote(arg))
	}
	return exec.Command(name, commandArgs...)
}

func (r *lifecycle) remotePath(relative string) string {
	return filepath.Join(r.cfg.remoteDir, relative)
}

func (r *lifecycle) artifactDir() string {
	return filepath.Join(r.cfg.root, "e2e", "test-results", "runtime-lifecycle")
}

// remoteWipeScript removes the runtime a previous run left behind: the data
// directory and every container Bloud manages on this runtime. CI got both from
// a fresh runner; a local gate runs the legs back to back on one host, where the
// previous leg's containers keep holding ports and memory.
//
// The data tree needs `podman unshare`: part of it belongs to a rootless
// container's mapped user, so the plain user cannot delete every file and a
// bare `rm -rf` stops halfway. The container names are fixed (`apps-<name>`),
// so the runtime's own containers cannot be told apart from a leftover one by
// name, and the managed label is the set the runtime owns.
var remoteWipeScript = `podman ps -a --filter label=io.bloud.managed=true --format '{{.Names}}' | xargs -r podman rm -f >/dev/null 2>&1 || true
test ! -e "$1" || podman unshare rm -rf "$1"`

// remotePreflightScript also takes port 3000 away from whatever holds it. A
// dev loop runs its host-agent in the foreground and a previous validation run
// can leave its unit enabled, and either one answers /api/health while the
// deployed e2e agent never binds. The run then reports the ingress as down,
// which names neither the port nor the process. This is the same takeover the
// integration tier does, and it runs before the unit is installed.
var remotePreflightScript = `command -v systemctl >/dev/null
command -v podman >/dev/null
command -v curl >/dev/null
test "$(uname -s)" = Linux
systemctl --user show-environment >/dev/null
for unit in bloud-host-agent.service bloud-validate-host-agent.service; do
  systemctl --user disable --now "$unit" >/dev/null 2>&1 || true
done
fuser -k 3000/tcp 2>/dev/null || true
if test -e "$1" && test ! -f "$1/.bloud-e2e-runtime"; then
  echo "refusing to use unowned runtime directory: $1" >&2
  exit 1
fi
mkdir -p "$1"
touch "$1/.bloud-e2e-runtime"
systemctl --user enable --now podman.socket
podman info >/dev/null`

// prepareHost checks the remote host, and starts from an empty runtime when
// BLOUD_E2E_WIPE=1 asked for one. One call so both runners share the order:
// the wipe has to run first because the preflight refuses a directory it cannot
// prove it owns.
func (r *lifecycle) prepareHost() error {
	if err := r.wipeRuntimeIfAsked(); err != nil {
		return err
	}
	if err := r.remoteRun(remotePreflightScript, r.cfg.remoteDir); err != nil {
		return fmt.Errorf("host preflight: %w", err)
	}
	return nil
}

// wipeRuntimeIfAsked starts a run from an empty runtime when BLOUD_E2E_WIPE=1.
// CI wiped the runtime before every leg, because the previous leg's app data
// made the next "fresh install" exercise the post-init path instead. A local
// gate runs the legs back to back in one shell, so it asks for the same thing
// here rather than in a workflow step.
func (r *lifecycle) wipeRuntimeIfAsked() error {
	if os.Getenv("BLOUD_E2E_WIPE") != "1" {
		return nil
	}
	r.step("Wiping the previous runtime")
	if err := r.remoteRun(remoteWipeScript, r.cfg.remoteDir); err != nil {
		return fmt.Errorf("wiping %s: %w", r.cfg.remoteDir, err)
	}
	return nil
}
