// SPDX-License-Identifier: AGPL-3.0-only

package podman

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strings"
)

// This file holds the command-execution surface of the client: the runner
// abstraction, the exec methods, and the result type the container service
// builds on.

type commandRunner interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
	// RunSeparated runs a command with stdout and stderr captured in separate
	// buffers and reports the command's exit code. A command that ran and
	// exited non-zero is not an error: ExitCode carries the result.
	RunSeparated(ctx context.Context, name string, args ...string) (ExecResult, error)
}

type execRunner struct{}

func (execRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

func (execRunner) RunSeparated(ctx context.Context, name string, args ...string) (ExecResult, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		if ctx.Err() != nil {
			return ExecResult{}, ctx.Err()
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return ExecResult{Stdout: stdout.String(), Stderr: stderr.String(), ExitCode: exitErr.ExitCode()}, nil
		}
		return ExecResult{}, err
	}
	return ExecResult{Stdout: stdout.String(), ExitCode: 0}, nil
}

// ExecResult is the outcome of one command that ran to completion: its
// captured stdout and stderr, and the exit code it ended with. A command that
// ran and exited non-zero is a result, not an error.
type ExecResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// Exec runs a command inside a running container and returns the output.
func (c *Client) Exec(ctx context.Context, containerName string, cmd []string) ([]byte, error) {
	return c.ExecWithEnv(ctx, containerName, nil, cmd)
}

// ExecCapture runs one command inside a container with stdout and stderr
// captured separately and returns the exit code. A command that ran and
// exited non-zero returns a nil error: the exit code carries the result. An
// error is returned only when the command could not start or the runtime call
// failed.
func (c *Client) ExecCapture(ctx context.Context, containerName string, cmd []string) (ExecResult, error) {
	if c.runner == nil {
		c.runner = execRunner{}
	}
	args := append([]string{"exec"}, containerName)
	args = append(args, cmd...)
	res, err := c.runner.RunSeparated(ctx, "podman", args...)
	if err != nil {
		return ExecResult{}, fmt.Errorf("podman exec %s %v: %w", containerName, cmd, err)
	}
	return res, nil
}

// ExecWithEnv runs a command inside a running container with extra environment
// variables and returns the output. env entries are passed as `-e KEY=VALUE`,
// which keeps their values out of the command argv.
func (c *Client) ExecWithEnv(ctx context.Context, containerName string, env map[string]string, cmd []string) ([]byte, error) {
	if c.runner == nil {
		c.runner = execRunner{}
	}
	args := []string{"exec"}
	for _, key := range sortedKeys(env) {
		args = append(args, "-e", key+"="+env[key])
	}
	args = append(args, containerName)
	args = append(args, cmd...)
	out, err := c.runner.Run(ctx, "podman", args...)
	if err != nil {
		return nil, fmt.Errorf("podman exec %s %v: %w: %s", containerName, cmd, err, strings.TrimSpace(string(out)))
	}
	return out, nil
}

// sortedKeys returns a map's keys in sorted order, so command arguments built
// from a map are deterministic.
func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
