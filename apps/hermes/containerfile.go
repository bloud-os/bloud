// SPDX-License-Identifier: AGPL-3.0-only

package hermes

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/bloud-os/bloud/pkg/managedfile"
)

// readFileThroughContainer reads hostPath, falling back to base64 through the
// running container when the host is refused. containerPath is the same file
// as the container sees it; name is what the error messages call it.
func (c *Configurator) readFileThroughContainer(ctx context.Context, hostPath, containerPath, name string) ([]byte, error) {
	raw, err := os.ReadFile(hostPath)
	if err == nil {
		return raw, nil
	}
	if !errors.Is(err, fs.ErrPermission) {
		return nil, err
	}
	if c.exec == nil {
		return nil, fmt.Errorf("%w%s", err, containerReadUnavailable)
	}

	out, execErr := c.exec(ctx, nodeName, nil, []string{"base64", containerPath})
	if execErr != nil {
		// The container read is only possible while the container is running.
		// A stopped container is the cold-start state after a reboot, not a
		// permissions fault, so report it as a skippable condition: the file
		// keeps the config it already had and PreStart does not fail the node.
		if c.containerNotRunning(ctx) {
			return nil, fmt.Errorf("%w: %s%s", errContainerNotRunning, name, containerReadUnavailable)
		}
		return nil, fmt.Errorf("%w%s (reading it inside %s failed too: %v)",
			err, containerReadUnavailable, nodeName, execErr)
	}
	decoded, decErr := base64.StdEncoding.DecodeString(strings.TrimSpace(string(out)))
	if decErr != nil {
		return nil, fmt.Errorf("decoding %s read from %s: %w", name, nodeName, decErr)
	}
	c.logger.Info("read Hermes file through the container: the host agent cannot read a file the container owns",
		"path", hostPath)
	return decoded, nil
}

// writeFile atomically replaces hostPath with content, falling back to a write
// through the running container when the host is refused.
//
// The container owns the data directory, and Hermes re-tightens it to 0700 on
// every boot: a host-side temp-file-plus-rename into it fails with EACCES even
// with HERMES_HOME_MODE=0777, because Hermes' credential writes call
// secure_parent_dir, which ignores the mode hatch (see INTEGRATION.md). The
// owner of the directory is the one process that can always write it, so the
// fallback runs the same atomic write inside the container as its hermes user.
// The host path is tried first: on first install the directory is host-owned,
// before the container has ever run.
func (c *Configurator) writeFile(ctx context.Context, hostPath, containerPath string, content []byte) (bool, error) {
	changed, err := managedfile.Write(hostPath, content, managedfile.ModeSharedConfig)
	if err == nil {
		return changed, nil
	}
	if !errors.Is(err, fs.ErrPermission) {
		return false, err
	}
	if c.exec == nil {
		return false, fmt.Errorf("%w%s", err, containerWriteUnavailable)
	}

	args := []string{"sh", "-c", containerWriteScript, "sh", containerPath, fmt.Sprintf("%04o", managedfile.ModeSharedConfig.Perm())}
	args = append(args, base64Chunks(content)...)
	if _, execErr := c.exec(ctx, nodeName, nil, args); execErr != nil {
		if c.containerNotRunning(ctx) {
			return false, fmt.Errorf("%w: %s", errContainerNotRunning, filepath.Base(hostPath))
		}
		return false, fmt.Errorf("%w%s (writing it inside %s failed too: %v)",
			err, containerWriteUnavailable, nodeName, execErr)
	}
	c.logger.Info("wrote Hermes file through the container: the host agent cannot write a directory the container owns",
		"path", hostPath)
	return true, nil
}

// containerWriteChunkSize bounds one base64 argv entry in the container write
// command. Linux caps a single argv string at 128 KiB, so a larger payload is
// split into chunks the shell concatenates before decoding.
const containerWriteChunkSize = 32 * 1024

// containerWriteScript writes the base64 payload arriving on argv into an
// atomic replacement of $1 with mode $2. It runs inside the container, where
// the directory belongs to the app's user; chown is best-effort because the
// image's own boot hook sets config.yaml's owner anyway.
const containerWriteScript = `set -eu
f=$1; m=$2; shift 2
d=$(dirname "$f")
t=
cleanup() { if [ -n "$t" ]; then rm -f "$t"; fi; }
trap cleanup EXIT
mkdir -p "$d"
t=$(mktemp "$d/.$(basename "$f").XXXXXX")
for chunk in "$@"; do printf '%s' "$chunk"; done | base64 -d > "$t"
chmod "$m" "$t"
chown hermes:hermes "$t" 2>/dev/null || true
mv -f "$t" "$f"
t=
`

// base64Chunks splits content's base64 encoding into argv-sized pieces.
func base64Chunks(content []byte) []string {
	encoded := base64.StdEncoding.EncodeToString(content)
	chunks := make([]string, 0, (len(encoded)+containerWriteChunkSize-1)/containerWriteChunkSize)
	for len(encoded) > 0 {
		n := containerWriteChunkSize
		if len(encoded) < n {
			n = len(encoded)
		}
		chunks = append(chunks, encoded[:n])
		encoded = encoded[n:]
	}
	return chunks
}

// readOptionalFile is readFileThroughContainer for a file whose absence is a
// normal state, such as the memory provider's config or a plugin's record. It
// returns nil with no error when the container reports the file is absent.
func (c *Configurator) readOptionalFile(ctx context.Context, hostPath, containerPath string, name string) ([]byte, error) {
	raw, err := os.ReadFile(hostPath)
	if err == nil {
		return raw, nil
	}
	if os.IsNotExist(err) {
		return nil, nil
	}
	if !errors.Is(err, fs.ErrPermission) {
		return nil, err
	}
	if c.exec == nil {
		return nil, fmt.Errorf("%w%s", err, containerReadUnavailable)
	}
	out, execErr := c.exec(ctx, nodeName, nil, []string{"sh", "-c", containerReadOptionalScript, "sh", containerPath})
	if execErr != nil {
		if c.containerNotRunning(ctx) {
			return nil, fmt.Errorf("%w: %s%s", errContainerNotRunning, name, containerReadUnavailable)
		}
		return nil, fmt.Errorf("%w%s (reading it inside %s failed too: %v)",
			err, containerReadUnavailable, nodeName, execErr)
	}
	s := strings.TrimSpace(string(out))
	switch {
	case s == "ABSENT":
		return nil, nil
	case strings.HasPrefix(s, "PRESENT\n"):
		decoded, decErr := base64.StdEncoding.DecodeString(strings.TrimSpace(strings.TrimPrefix(s, "PRESENT\n")))
		if decErr != nil {
			return nil, fmt.Errorf("decoding %s read from %s: %w", name, nodeName, decErr)
		}
		c.logger.Info("read Hermes file through the container: the host agent cannot read a file the container owns",
			"path", hostPath)
		return decoded, nil
	default:
		return nil, fmt.Errorf("unexpected answer reading %s through %s: %q", name, nodeName, s)
	}
}

// containerReadOptionalScript prints PRESENT and the file's base64 when the
// file exists, and ABSENT otherwise, so a caller that cannot stat the
// directory can still tell a missing optional file from a real fault.
const containerReadOptionalScript = `if [ -f "$1" ]; then printf 'PRESENT\n'; base64 "$1"; else printf 'ABSENT'; fi`

// containerReadUnavailable is appended when a host read is refused and there
// is no container to read through. It names the mechanism, because "permission
// denied" on a file the agent itself wrote reads like a Bloud bug rather than
// the consequence of the app reclaiming its config file at boot.
const containerReadUnavailable = " (Hermes owns its data directory and its init chowns config.yaml to its own runtime user at 0640 on " +
	"every start, which under rootless podman is a host uid in the subuid range the agent is not; the file can only " +
	"be read through the running container - see apps/hermes/INTEGRATION.md)"

// containerWriteUnavailable is the write-side counterpart: Hermes re-tightens
// the directory to 0700 on every boot, so a host-side temp file cannot be
// created in it, and the write has to run inside the container.
const containerWriteUnavailable = " (Hermes owns its data directory and re-tightens it to 0700 on every boot, " +
	"which under rootless podman is a host uid in the subuid range the agent is not; the file can only " +
	"be written through the running container - see apps/hermes/INTEGRATION.md)"
