// SPDX-License-Identifier: AGPL-3.0-only

package podman

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// setupMockPodman creates a Unix socket server that mocks Podman API responses
func setupMockPodman(t *testing.T, handler http.Handler) (string, func()) {
	// Use /tmp for shorter socket path (macOS has 104 char limit)
	tmpDir, err := os.MkdirTemp("/tmp", "podman-test-")
	require.NoError(t, err)

	socketPath := filepath.Join(tmpDir, "p.sock")

	listener, err := net.Listen("unix", socketPath)
	require.NoError(t, err)

	server := &http.Server{Handler: http.StripPrefix("/v5.0.0", handler)}
	go func() { _ = server.Serve(listener) }()

	cleanup := func() {
		_ = server.Close()
		_ = listener.Close()
		_ = os.RemoveAll(tmpDir)
	}

	return socketPath, cleanup
}

type fakeCommandRunner struct {
	commands   [][]string
	failExists bool
	failCreate bool
	// separated is the result RunSeparated reports. nil means "ran clean".
	separated ExecResult
	sepErr    error
}

func (f *fakeCommandRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	command := append([]string{name}, args...)
	f.commands = append(f.commands, command)
	if len(args) >= 2 && args[0] == "network" && args[1] == "exists" && f.failExists {
		return nil, errors.New("network missing")
	}
	if len(args) >= 2 && args[0] == "network" && args[1] == "create" && f.failCreate {
		return []byte("create failed"), errors.New("create failed")
	}
	return nil, nil
}

func (f *fakeCommandRunner) RunSeparated(_ context.Context, name string, args ...string) (ExecResult, error) {
	command := append([]string{name}, args...)
	f.commands = append(f.commands, command)
	if f.sepErr != nil {
		return ExecResult{}, f.sepErr
	}
	return f.separated, nil
}

func TestClient_Ping(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/libpod/_ping" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("OK"))
			return
		}
		http.NotFound(w, r)
	})

	socketPath, cleanup := setupMockPodman(t, handler)
	defer cleanup()

	client, err := NewClientWithSocket(socketPath)
	require.NoError(t, err)

	err = client.Ping(context.Background())
	assert.NoError(t, err)
}

func TestClient_ListContainers(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/libpod/containers/json" {
			containers := []Container{
				{
					ID:     "abc123",
					Names:  []string{"radarr"},
					Image:  "lscr.io/linuxserver/radarr:latest",
					State:  "running",
					Status: "Up 2 hours",
				},
				{
					ID:     "def456",
					Names:  []string{"sonarr"},
					Image:  "lscr.io/linuxserver/sonarr:latest",
					State:  "exited",
					Status: "Exited (0) 1 hour ago",
				},
			}
			_ = json.NewEncoder(w).Encode(containers)
			return
		}
		http.NotFound(w, r)
	})

	socketPath, cleanup := setupMockPodman(t, handler)
	defer cleanup()

	client, err := NewClientWithSocket(socketPath)
	require.NoError(t, err)

	containers, err := client.ListContainers(context.Background())
	require.NoError(t, err)

	assert.Len(t, containers, 2)
	assert.Equal(t, "radarr", containers[0].Names[0])
	assert.Equal(t, "running", containers[0].State)
	assert.Equal(t, "sonarr", containers[1].Names[0])
	assert.Equal(t, "exited", containers[1].State)
}

func TestClient_CreateContainer(t *testing.T) {
	var receivedSpec map[string]any

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/libpod/containers/create" && r.Method == http.MethodPost {
			_ = json.NewDecoder(r.Body).Decode(&receivedSpec)

			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"Id": "newcontainer123",
			})
			return
		}
		http.NotFound(w, r)
	})

	socketPath, cleanup := setupMockPodman(t, handler)
	defer cleanup()

	client, err := NewClientWithSocket(socketPath)
	require.NoError(t, err)

	config := ContainerConfig{
		Name:  "test-app",
		Image: "nginx:latest",
		Env: map[string]string{
			"PUID": "1000",
			"PGID": "1000",
		},
		Ports: []PortMapping{
			{ContainerPort: 80, HostPort: 8080},
		},
	}

	containerID, err := client.CreateContainer(context.Background(), config)
	require.NoError(t, err)

	assert.Equal(t, "newcontainer123", containerID)
	assert.Equal(t, "nginx:latest", receivedSpec["image"])
}

func TestClient_StartStopContainer(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/libpod/containers/mycontainer/start" && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/libpod/containers/mycontainer/stop" && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	})

	socketPath, cleanup := setupMockPodman(t, handler)
	defer cleanup()

	client, err := NewClientWithSocket(socketPath)
	require.NoError(t, err)

	ctx := context.Background()

	// Test that StartContainer succeeds when server returns 204
	err = client.StartContainer(ctx, "mycontainer")
	require.NoError(t, err)

	// Test that StopContainer succeeds when server returns 204
	err = client.StopContainer(ctx, "mycontainer", 10)
	require.NoError(t, err)
}

func TestClient_RemoveContainer(t *testing.T) {
	var forceParamReceived bool
	var volumesParamReceived string

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/libpod/containers/mycontainer" && r.Method == http.MethodDelete {
			// Capture whether force=true was passed in query params
			forceParamReceived = r.URL.Query().Get("force") == "true"
			volumesParamReceived = r.URL.Query().Get("volumes")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		http.NotFound(w, r)
	})

	socketPath, cleanup := setupMockPodman(t, handler)
	defer cleanup()

	client, err := NewClientWithSocket(socketPath)
	require.NoError(t, err)

	// When calling RemoveContainer with force=true, the API should receive force=true
	err = client.RemoveContainer(context.Background(), "mycontainer", true, true)
	require.NoError(t, err)
	assert.True(t, forceParamReceived, "force=true should be passed to API when requested")
	assert.Equal(t, "true", volumesParamReceived, "volumes=true should be passed to API when requested")

	// volumes=false must not send the parameter at all: podman removes anonymous
	// volumes only when the flag is present.
	err = client.RemoveContainer(context.Background(), "mycontainer", false, false)
	require.NoError(t, err)
	assert.False(t, forceParamReceived, "force=false must not send force")
	assert.Empty(t, volumesParamReceived, "volumes=false must not send volumes")
}

func TestClient_GetContainer(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/libpod/containers/existing/json":
			_ = json.NewEncoder(w).Encode(Container{
				ID:    "abc123",
				Names: []string{"existing"},
				State: "running",
			})
		case "/libpod/containers/missing/json":
			w.WriteHeader(http.StatusNotFound)
		default:
			http.NotFound(w, r)
		}
	})

	socketPath, cleanup := setupMockPodman(t, handler)
	defer cleanup()

	client, err := NewClientWithSocket(socketPath)
	require.NoError(t, err)

	ctx := context.Background()

	// Test existing container
	container, err := client.GetContainer(ctx, "existing")
	require.NoError(t, err)
	require.NotNil(t, container)
	assert.Equal(t, "running", container.State)

	// Test missing container
	container, err = client.GetContainer(ctx, "missing")
	require.NoError(t, err)
	assert.Nil(t, container)
}

func TestClient_EnsureNetworkCreatesMissingNetwork(t *testing.T) {
	runner := &fakeCommandRunner{failExists: true}
	client := &Client{runner: runner}

	require.NoError(t, client.EnsureNetwork(context.Background(), "apps-net"))
	assert.Equal(t, [][]string{
		{"podman", "network", "exists", "apps-net"},
		{"podman", "network", "create", "apps-net"},
	}, runner.commands)
}

func TestClient_EnsureNetworkSkipsExistingNetwork(t *testing.T) {
	runner := &fakeCommandRunner{}
	client := &Client{runner: runner}

	require.NoError(t, client.EnsureNetwork(context.Background(), "apps-net"))
	assert.Equal(t, [][]string{{"podman", "network", "exists", "apps-net"}}, runner.commands)
}

func TestClient_EnsureNetworkRejectsUnsafeNetworkName(t *testing.T) {
	client := &Client{runner: &fakeCommandRunner{}}

	require.ErrorContains(t, client.EnsureNetwork(context.Background(), "../apps-net"), "invalid network name")
}

func TestClient_PullImageUsesPodmanCLI(t *testing.T) {
	runner := &fakeCommandRunner{}
	client := &Client{runner: runner}

	require.NoError(t, client.PullImage(context.Background(), "docker.io/jellyfin/jellyfin:10.11.11"))
	assert.Equal(t, [][]string{{"podman", "pull", "docker.io/jellyfin/jellyfin:10.11.11"}}, runner.commands)
}

func TestClient_PullImageRejectsUnsafeImageReference(t *testing.T) {
	client := &Client{runner: &fakeCommandRunner{}}

	require.ErrorContains(t, client.PullImage(context.Background(), "image\n--flag"), "invalid image reference")
}

func TestClient_RemoveHostPathUsesUnshare(t *testing.T) {
	runner := &fakeCommandRunner{}
	client := &Client{runner: runner}

	require.NoError(t, client.RemoveHostPath(context.Background(), "/var/tmp/bloud/data/affine"))
	assert.Equal(t, [][]string{
		{"podman", "unshare", "rm", "-rf", "--", "/var/tmp/bloud/data/affine"},
	}, runner.commands)
}

func TestClient_RemoveHostPathRejectsUnsafePath(t *testing.T) {
	client := &Client{runner: &fakeCommandRunner{}}

	require.ErrorContains(t, client.RemoveHostPath(context.Background(), "/"), "refusing to remove unsafe path")
	require.ErrorContains(t, client.RemoveHostPath(context.Background(), ""), "refusing to remove unsafe path")
}

func TestClient_ImageSize(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// r.URL.Path is percent-decoded by net/http.
		switch r.URL.Path {
		case "/libpod/images/docker.io/jellyfin/jellyfin:10.11.11/json":
			_ = json.NewEncoder(w).Encode(map[string]any{"Id": "sha256:abc", "Size": 1174405120})
		case "/libpod/images/docker.io/missing/image:1/json":
			w.WriteHeader(http.StatusNotFound)
		default:
			http.NotFound(w, r)
		}
	})

	socketPath, cleanup := setupMockPodman(t, handler)
	defer cleanup()

	client, err := NewClientWithSocket(socketPath)
	require.NoError(t, err)

	size, found, err := client.ImageSize(context.Background(), "docker.io/jellyfin/jellyfin:10.11.11")
	require.NoError(t, err)
	assert.True(t, found)
	assert.Equal(t, int64(1174405120), size)

	_, found, err = client.ImageSize(context.Background(), "docker.io/missing/image:1")
	require.NoError(t, err)
	assert.False(t, found)
}

func TestClient_DefaultSocketPath(t *testing.T) {
	// Test with XDG_RUNTIME_DIR set
	originalXDG := os.Getenv("XDG_RUNTIME_DIR")
	defer func() { _ = os.Setenv("XDG_RUNTIME_DIR", originalXDG) }()

	_ = os.Setenv("XDG_RUNTIME_DIR", "/run/user/1000")
	path := defaultSocketPath()
	assert.Equal(t, "/run/user/1000/podman/podman.sock", path)
}

func TestBuildContainerSpec(t *testing.T) {
	config := ContainerConfig{
		Name:  "test-app",
		Image: "nginx:latest",
		Env: map[string]string{
			"KEY1": "value1",
			"KEY2": "value2",
		},
		Ports: []PortMapping{
			{ContainerPort: 80, HostPort: 8080, Protocol: "tcp"},
			{ContainerPort: 443, HostPort: 8443},
		},
		Volumes: []VolumeMount{
			{Source: "/host/path", Destination: "/container/path", Type: "bind"},
		},
		Labels: map[string]string{
			"app": "test",
		},
	}

	spec := buildContainerSpec(config)

	assert.Equal(t, "nginx:latest", spec["image"])
	assert.NotNil(t, spec["env"])
	assert.NotNil(t, spec["portmappings"])
	assert.NotNil(t, spec["mounts"])
	assert.NotNil(t, spec["labels"])

	labels := spec["labels"].(map[string]string)
	assert.Equal(t, "test", labels["app"])
}

func TestBuildContainerSpec_MultipleNetworks(t *testing.T) {
	config := ContainerConfig{
		Name:     "test-app",
		Image:    "nginx:latest",
		Networks: []string{"authentik-internal", "apps-net"},
	}

	spec := buildContainerSpec(config)

	netns, ok := spec["netns"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "bridge", netns["nsmode"])
	networks, ok := spec["networks"].(map[string]map[string]any)
	require.True(t, ok)
	assert.Contains(t, networks, "authentik-internal")
	assert.Contains(t, networks, "apps-net")
}

func TestBuildContainerSpec_HostNetwork(t *testing.T) {
	config := ContainerConfig{
		Name:     "test-app",
		Image:    "tailscale:latest",
		Networks: []string{"host"},
	}

	spec := buildContainerSpec(config)

	netns, ok := spec["netns"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "host", netns["nsmode"])
	assert.NotContains(t, spec, "networks")
}

func TestBuildContainerSpec_DefaultNetwork(t *testing.T) {
	config := ContainerConfig{
		Name:  "test-app",
		Image: "nginx:latest",
	}

	spec := buildContainerSpec(config)

	assert.NotContains(t, spec, "netns")
	assert.NotContains(t, spec, "networks")
}

// TestBuildContainerSpec_ShmSize pins the create-body key and its unit. Podman
// decodes this body with unknown fields allowed, so a wrong key is not an error:
// it is a container silently created at the 64MB default. Verified against
// podman 5.4, where `shm_size` lands in HostConfig.ShmSize and a made-up key
// leaves it at 65536000.
func TestBuildContainerSpec_ShmSize(t *testing.T) {
	spec := buildContainerSpec(ContainerConfig{
		Name:    "apps-authentik-server",
		Image:   "ghcr.io/goauthentik/server:2025.10.3",
		ShmSize: 256 << 20,
	})
	assert.Equal(t, int64(256<<20), spec["shm_size"], "bytes, under podman's own specgen key")
}

// TestBuildContainerSpec_OmitsUnsetShmSize keeps an undeclared size out of the
// body entirely. Zero is "leave the runtime default", and sending 0 would be a
// request for a zero-byte tmpfs rather than an absence of request.
func TestBuildContainerSpec_OmitsUnsetShmSize(t *testing.T) {
	spec := buildContainerSpec(ContainerConfig{Name: "apps-x", Image: "img"})
	assert.NotContains(t, spec, "shm_size")
}

// TestBuildContainerSpec_StopTimeout names the key podman reads. Checked against a
// live podman 5.4 API: `stop_timeout` at the top level of the create body lands in
// Config.StopTimeout, and a made-up key leaves it at the 10 second default with no
// error to show for it.
func TestBuildContainerSpec_StopTimeout(t *testing.T) {
	spec := buildContainerSpec(ContainerConfig{Name: "apps-tuwunel", Image: "img", StopTimeout: 120})
	assert.Equal(t, 120, spec["stop_timeout"])
}

// TestBuildContainerSpec_LogSize names the key podman reads for the log cap.
// Checked against a live podman 5.4.2 API: `log_configuration.size` in the
// create body, in bytes, lands in HostConfig.LogConfig.Size as reported by
// `podman inspect`, and a made-up key leaves the cap unset with no error to
// show for it, because podman decodes the body with unknown fields allowed.
func TestBuildContainerSpec_LogSize(t *testing.T) {
	spec := buildContainerSpec(ContainerConfig{
		Name:    "apps-x",
		Image:   "img",
		LogSize: 10 << 20,
	})
	logConfig, ok := spec["log_configuration"].(map[string]any)
	require.True(t, ok, "the create body carries a log_configuration object")
	assert.Equal(t, int64(10<<20), logConfig["size"], "bytes, under podman's own specgen key")
}

// TestBuildContainerSpec_OmitsUnsetLogSize keeps an undeclared cap out of the
// body. Zero is "leave the host default", and sending 0 would ask for no logs
// at all rather than an absence of request.
func TestBuildContainerSpec_OmitsUnsetLogSize(t *testing.T) {
	spec := buildContainerSpec(ContainerConfig{Name: "apps-x", Image: "img"})
	assert.NotContains(t, spec, "log_configuration")
}

// TestBuildContainerSpec_OmitsUnsetStopTimeout keeps an undeclared grace out of the
// body. Zero is "leave the default", and sending 0 would ask for no grace at all.
func TestBuildContainerSpec_OmitsUnsetStopTimeout(t *testing.T) {
	spec := buildContainerSpec(ContainerConfig{Name: "apps-x", Image: "img"})
	assert.NotContains(t, spec, "stop_timeout")
}

// removeNetworkMock builds a handler that answers the two libpod endpoints
// RemoveNetwork uses, and records which HTTP methods reached it. Verified
// against a live podman 5.x socket: inspect answers 200 with a `containers`
// map or 404, and delete answers 200, 404, or 500 while endpoints remain.
func removeNetworkMock(t *testing.T, inspectStatus int, inspectBody string, deleteStatus int) (http.Handler, *[]string) {
	t.Helper()
	var calls []string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/libpod/networks/app-internal":
			w.WriteHeader(inspectStatus)
			_, _ = w.Write([]byte(inspectBody))
		case r.Method == http.MethodDelete && r.URL.Path == "/libpod/networks/app-internal":
			w.WriteHeader(deleteStatus)
		default:
			http.NotFound(w, r)
		}
	})
	return handler, &calls
}

func TestClient_RemoveNetworkRemovesEmptyNetwork(t *testing.T) {
	handler, calls := removeNetworkMock(t, http.StatusOK, `{"name":"app-internal","containers":{}}`, http.StatusOK)
	socketPath, cleanup := setupMockPodman(t, handler)
	defer cleanup()
	client, err := NewClientWithSocket(socketPath)
	require.NoError(t, err)

	require.NoError(t, client.RemoveNetwork(context.Background(), "app-internal"))
	assert.Equal(t, []string{
		"GET /libpod/networks/app-internal",
		"DELETE /libpod/networks/app-internal",
	}, *calls)
}

func TestClient_RemoveNetworkKeepsNetworkWithContainers(t *testing.T) {
	inspect := `{"name":"app-internal","containers":{"abc123":{"name":"apps-other"}}}`
	handler, calls := removeNetworkMock(t, http.StatusOK, inspect, http.StatusOK)
	socketPath, cleanup := setupMockPodman(t, handler)
	defer cleanup()
	client, err := NewClientWithSocket(socketPath)
	require.NoError(t, err)

	require.NoError(t, client.RemoveNetwork(context.Background(), "app-internal"),
		"a network another container still uses is kept, and that is success")
	assert.Equal(t, []string{"GET /libpod/networks/app-internal"}, *calls,
		"delete must not run while a container is attached")
}

func TestClient_RemoveNetworkMissingNetworkIsSuccess(t *testing.T) {
	handler, calls := removeNetworkMock(t, http.StatusNotFound, "", http.StatusOK)
	socketPath, cleanup := setupMockPodman(t, handler)
	defer cleanup()
	client, err := NewClientWithSocket(socketPath)
	require.NoError(t, err)

	require.NoError(t, client.RemoveNetwork(context.Background(), "app-internal"),
		"removing a network that is already gone is idempotent")
	assert.Equal(t, []string{"GET /libpod/networks/app-internal"}, *calls)
}

func TestClient_RemoveNetworkInspectFailureIsError(t *testing.T) {
	handler, calls := removeNetworkMock(t, http.StatusInternalServerError, "boom", http.StatusOK)
	socketPath, cleanup := setupMockPodman(t, handler)
	defer cleanup()
	client, err := NewClientWithSocket(socketPath)
	require.NoError(t, err)

	require.ErrorContains(t, client.RemoveNetwork(context.Background(), "app-internal"), "inspect network app-internal")
	assert.Equal(t, []string{"GET /libpod/networks/app-internal"}, *calls,
		"an inspect failure keeps the network and never deletes")
}

func TestClient_RemoveNetworkDeleteFailureIsError(t *testing.T) {
	handler, _ := removeNetworkMock(t, http.StatusOK, `{"name":"app-internal","containers":{}}`, http.StatusInternalServerError)
	socketPath, cleanup := setupMockPodman(t, handler)
	defer cleanup()
	client, err := NewClientWithSocket(socketPath)
	require.NoError(t, err)

	require.ErrorContains(t, client.RemoveNetwork(context.Background(), "app-internal"), "remove network app-internal")
}

func TestClient_RemoveNetworkRejectsUnsafeName(t *testing.T) {
	client := &Client{}
	require.ErrorContains(t, client.RemoveNetwork(context.Background(), "../apps-net"), "invalid network name")
}

// TestClient_ExecCapture_SplitsOutputAndExitCode asserts the contract the
// container service builds on: stdout and stderr stay separate, and a command
// that ran and exited non-zero is a result with a nil error.
func TestClient_ExecCapture_SplitsOutputAndExitCode(t *testing.T) {
	runner := &fakeCommandRunner{
		separated: ExecResult{Stdout: "out", Stderr: "err", ExitCode: 3},
	}
	client := &Client{runner: runner}

	res, err := client.ExecCapture(context.Background(), "apps-x", []string{"sh", "-c", "exit 3"})

	require.NoError(t, err)
	assert.Equal(t, ExecResult{Stdout: "out", Stderr: "err", ExitCode: 3}, res)
	assert.Equal(t, [][]string{{"podman", "exec", "apps-x", "sh", "-c", "exit 3"}}, runner.commands)
}

// TestClient_ExecCapture_StartFailureIsAnError: a command that could not start
// (socket gone, binary missing) is an error, not a result.
func TestClient_ExecCapture_StartFailureIsAnError(t *testing.T) {
	client := &Client{runner: &fakeCommandRunner{sepErr: errors.New("no such file")}}

	_, err := client.ExecCapture(context.Background(), "apps-x", []string{"true"})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "podman exec apps-x")
}

// TestExecRunnerRunSeparatedCancellationIsAnError: a command killed by context
// cancellation is an error, not a result with exit code -1.
func TestExecRunnerRunSeparatedCancellationIsAnError(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	_, err := execRunner{}.RunSeparated(ctx, "sh", "-c", "sleep 5")

	require.ErrorIs(t, err, context.DeadlineExceeded)
}
