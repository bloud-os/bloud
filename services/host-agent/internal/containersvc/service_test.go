// SPDX-License-Identifier: AGPL-3.0-only

package containersvc

import (
	"context"
	"errors"
	"testing"

	"github.com/bloud-os/bloud/services/host-agent/internal/container"
	"github.com/bloud-os/bloud/services/host-agent/internal/podman"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakePodmanClient is the narrow podman slice the Podman service wraps.
type fakePodmanClient struct {
	containers []podman.Container
	details    *podman.ContainerDetails
	logs       string
	execRes    podman.ExecResult
	stream     podman.Stream

	listErr    error
	inspectErr error
	logsErr    error
	execErr    error
	streamErr  error

	listCalls int
	logsCalls []LogsCall
}

func (f *fakePodmanClient) ListContainers(_ context.Context) ([]podman.Container, error) {
	f.listCalls++
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.containers, nil
}

func (f *fakePodmanClient) InspectContainer(_ context.Context, name string) (*podman.ContainerDetails, error) {
	if f.inspectErr != nil {
		return nil, f.inspectErr
	}
	return f.details, nil
}

func (f *fakePodmanClient) Logs(_ context.Context, name string, tail int) (string, error) {
	f.logsCalls = append(f.logsCalls, LogsCall{Name: name, Tail: tail})
	if f.logsErr != nil {
		return "", f.logsErr
	}
	return f.logs, nil
}

func (f *fakePodmanClient) ExecCapture(_ context.Context, name string, cmd []string) (podman.ExecResult, error) {
	if f.execErr != nil {
		return podman.ExecResult{}, f.execErr
	}
	return f.execRes, nil
}

func (f *fakePodmanClient) ExecStream(_ context.Context, _ string, _ []string, _ podman.StreamOptions) (podman.Stream, error) {
	if f.streamErr != nil {
		return nil, f.streamErr
	}
	return f.stream, nil
}

// TestListContainersStripsLeadingSlash: podman names carry a leading slash;
// the service returns the bare names, matching PodmanRuntime.ListContainers.
func TestListContainersStripsLeadingSlash(t *testing.T) {
	svc := newPodman(&fakePodmanClient{
		containers: []podman.Container{
			{Names: []string{"/apps-jellyfin"}, Labels: map[string]string{"io.bloud.app": "jellyfin"}},
			{Names: []string{"/apps-authentik-server"}, Labels: map[string]string{"io.bloud.app": "authentik"}},
		},
	})

	got, err := svc.ListContainers(context.Background())

	require.NoError(t, err)
	assert.Equal(t, []container.ContainerInfo{
		{Name: "apps-jellyfin", Labels: map[string]string{"io.bloud.app": "jellyfin"}},
		{Name: "apps-authentik-server", Labels: map[string]string{"io.bloud.app": "authentik"}},
	}, got)
}

// TestListContainersTransportError: a failed runtime call is an error.
func TestListContainersTransportError(t *testing.T) {
	svc := newPodman(&fakePodmanClient{listErr: errors.New("socket gone")})

	_, err := svc.ListContainers(context.Background())

	require.Error(t, err)
}

// TestLogsPassesTail: the service forwards the name and the tail verbatim.
func TestLogsPassesTail(t *testing.T) {
	client := &fakePodmanClient{logs: "line1\nline2\n"}
	svc := newPodman(client)

	got, err := svc.Logs(context.Background(), "apps-jellyfin", 50)

	require.NoError(t, err)
	assert.Equal(t, "line1\nline2\n", got)
	assert.Equal(t, []LogsCall{{Name: "apps-jellyfin", Tail: 50}}, client.logsCalls)
}

// TestInspectMapsState: a missing container is an empty state, not an error.
func TestInspectMapsState(t *testing.T) {
	svc := newPodman(&fakePodmanClient{
		details: &podman.ContainerDetails{Name: "apps-jellyfin", State: "running"},
	})

	got, err := svc.Inspect(context.Background(), "apps-jellyfin")

	require.NoError(t, err)
	assert.Equal(t, container.State{Exists: true, Running: true}, got)

	missing := newPodman(&fakePodmanClient{})
	got, err = missing.Inspect(context.Background(), "apps-nope")
	require.NoError(t, err)
	assert.Equal(t, container.State{}, got)
}

// TestExecSplitsStdoutStderrAndExitCode: a command that ran and exited non-zero
// is a result with a nil error; the exit code carries the outcome.
func TestExecSplitsStdoutStderrAndExitCode(t *testing.T) {
	svc := newPodman(&fakePodmanClient{
		execRes: podman.ExecResult{Stdout: "out", Stderr: "err", ExitCode: 3},
	})

	got, err := svc.Exec(context.Background(), "apps-jellyfin", []string{"sh", "-c", "exit 3"})

	require.NoError(t, err)
	assert.Equal(t, ExecResult{Stdout: "out", Stderr: "err", ExitCode: 3}, got)
}

// TestExecTransportErrorIsAnError: a command that could not start is an error.
func TestExecTransportErrorIsAnError(t *testing.T) {
	svc := newPodman(&fakePodmanClient{execErr: errors.New("cannot start")})

	_, err := svc.Exec(context.Background(), "apps-jellyfin", []string{"true"})

	require.Error(t, err)
}
