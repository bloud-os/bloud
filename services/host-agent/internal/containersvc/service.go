// SPDX-License-Identifier: AGPL-3.0-only

// Package containersvc is the internal service for container logs and
// one-shot exec. The chat log tool and the orchestrator container health check
// use it today; the MCP log and exec tools and the dashboard terminal will use
// it when they land. No log or exec caller holds a raw podman client.
package containersvc

import (
	"context"
	"strings"

	"github.com/bloud-os/bloud/services/host-agent/internal/container"
	"github.com/bloud-os/bloud/services/host-agent/internal/podman"
)

// ExecResult is the outcome of one command that ran: its captured stdout and
// stderr, and the exit code it ended with.
type ExecResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// Service reads container state, logs, and one-shot command output.
type Service interface {
	// ListContainers returns every container with its name and labels.
	ListContainers(ctx context.Context) ([]container.ContainerInfo, error)
	// Inspect reports whether the named container exists and is running.
	Inspect(ctx context.Context, name string) (container.State, error)
	// Logs returns the last tail lines of a container's log.
	Logs(ctx context.Context, name string, tail int) (string, error)
	// Exec runs one command inside a container. A command that ran and exited
	// non-zero returns a nil error: the exit code carries the result. An error
	// is returned only when the command could not start or the runtime call
	// failed.
	Exec(ctx context.Context, name string, cmd []string) (ExecResult, error)
}

// podmanClient is the narrow slice of podman.Client the service needs. Tests
// substitute a fake through newPodman.
type podmanClient interface {
	ListContainers(ctx context.Context) ([]podman.Container, error)
	InspectContainer(ctx context.Context, nameOrID string) (*podman.ContainerDetails, error)
	Logs(ctx context.Context, nameOrID string, tail int) (string, error)
	ExecCapture(ctx context.Context, containerName string, cmd []string) (podman.ExecResult, error)
}

// Podman is the Service backed by the podman API.
type Podman struct {
	client podmanClient
}

// NewPodman builds the podman-backed service.
func NewPodman(client *podman.Client) *Podman {
	return &Podman{client: client}
}

func newPodman(client podmanClient) *Podman {
	return &Podman{client: client}
}

// ListContainers returns every container, stripping the leading slash podman
// puts on names so the result matches PodmanRuntime.ListContainers.
func (s *Podman) ListContainers(ctx context.Context) ([]container.ContainerInfo, error) {
	containers, err := s.client.ListContainers(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]container.ContainerInfo, 0, len(containers))
	for _, c := range containers {
		name := ""
		if len(c.Names) > 0 {
			name = strings.TrimPrefix(c.Names[0], "/")
		}
		out = append(out, container.ContainerInfo{Name: name, Labels: c.Labels})
	}
	return out, nil
}

// Inspect reports whether the named container exists and is running.
func (s *Podman) Inspect(ctx context.Context, name string) (container.State, error) {
	details, err := s.client.InspectContainer(ctx, name)
	if err != nil || details == nil {
		return container.State{}, err
	}
	return container.State{Exists: true, Running: details.State == "running"}, nil
}

// Logs returns the last tail lines of the named container's log.
func (s *Podman) Logs(ctx context.Context, name string, tail int) (string, error) {
	return s.client.Logs(ctx, name, tail)
}

// Exec runs one command inside the named container.
func (s *Podman) Exec(ctx context.Context, name string, cmd []string) (ExecResult, error) {
	res, err := s.client.ExecCapture(ctx, name, cmd)
	if err != nil {
		return ExecResult{}, err
	}
	return ExecResult{Stdout: res.Stdout, Stderr: res.Stderr, ExitCode: res.ExitCode}, nil
}
