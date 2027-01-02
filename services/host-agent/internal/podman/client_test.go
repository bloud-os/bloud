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
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/containers/podman/v5/pkg/specgen"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	nettypes "go.podman.io/common/libnetwork/types"
)

// versionedPrefix matches the API version the bindings put in front of every
// path ("/v5.4.2").
var versionedPrefix = regexp.MustCompile(`^/v\d+\.\d+\.\d+`)

// setupMockPodman creates a Unix socket server that mocks Podman API responses.
// It answers the connection ping and strips the API version prefix, so handlers
// match the bare libpod paths.
func setupMockPodman(t *testing.T, handler http.Handler) (string, func()) {
	// Use /tmp for shorter socket path (macOS has 104 char limit)
	tmpDir, err := os.MkdirTemp("/tmp", "podman-test-")
	require.NoError(t, err)

	socketPath := filepath.Join(tmpDir, "p.sock")

	listener, err := net.Listen("unix", socketPath)
	require.NoError(t, err)

	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := versionedPrefix.ReplaceAllString(r.URL.Path, "")
		if path == "/libpod/_ping" {
			w.Header().Set("Libpod-API-Version", "5.4.2")
			_, _ = w.Write([]byte("OK"))
			return
		}
		cloned := r.Clone(r.Context())
		cloned.URL.Path = path
		cloned.URL.RawPath = ""
		handler.ServeHTTP(w, cloned)
	})}
	go func() { _ = server.Serve(listener) }()

	cleanup := func() {
		_ = server.Close()
		_ = listener.Close()
		_ = os.RemoveAll(tmpDir)
	}

	return socketPath, cleanup
}

// writePodmanError writes a libpod API error response body, which the bindings
// decode into an ErrorModel carrying the HTTP status code.
func writePodmanError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"cause":    message,
		"message":  message,
		"response": status,
	})
}

type fakeCommandRunner struct {
	commands [][]string
	// separated is the result RunSeparated reports. nil means "ran clean".
	separated ExecResult
	sepErr    error
}

func (f *fakeCommandRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	command := append([]string{name}, args...)
	f.commands = append(f.commands, command)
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
			containers := []map[string]any{
				{
					"Id":      "abc123",
					"Names":   []string{"radarr"},
					"Image":   "lscr.io/linuxserver/radarr:latest",
					"ImageID": "sha256:aaa",
					"State":   "running",
					"Status":  "Up 2 hours",
					"Created": "2026-01-02T03:04:05Z",
				},
				{
					"Id":      "def456",
					"Names":   []string{"sonarr"},
					"Image":   "lscr.io/linuxserver/sonarr:latest",
					"ImageID": "sha256:bbb",
					"State":   "exited",
					"Status":  "Exited (0) 1 hour ago",
					"Created": "2026-01-02T03:04:05Z",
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

func TestClient_CreateContainerRejectsInvalidPortMapping(t *testing.T) {
	client := &Client{}

	_, err := client.CreateContainer(context.Background(), ContainerConfig{
		Name:  "apps-x",
		Image: "img",
		Ports: []PortMapping{{ContainerPort: 70000, HostPort: 8080}},
	})
	require.ErrorContains(t, err, "invalid port mapping 70000:8080")
}

func TestClient_LogsCombinesFramesAndCapsAtLimit(t *testing.T) {
	var tail string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/libpod/containers/apps-x/logs" {
			http.NotFound(w, r)
			return
		}
		tail = r.URL.Query().Get("tail")
		assert.Equal(t, "true", r.URL.Query().Get("stdout"))
		assert.Equal(t, "true", r.URL.Query().Get("stderr"))
		w.Header().Set("Content-Type", "application/vnd.docker.raw-stream")
		writeFrame(w, 1, "hello\n")
		writeFrame(w, 2, "world\n")
		writeFrame(w, 1, strings.Repeat("x", logLimit))
	})
	socketPath, cleanup := setupMockPodman(t, handler)
	defer cleanup()
	client, err := NewClientWithSocket(socketPath)
	require.NoError(t, err)

	logs, err := client.Logs(context.Background(), "apps-x", 50)
	require.NoError(t, err)
	assert.Equal(t, "50", tail)
	assert.True(t, strings.HasPrefix(logs, "hello\nworld\n"))
	assert.Len(t, logs, logLimit, "the log text is capped at 1 MiB")
}

func TestClient_StartStopContainer(t *testing.T) {
	var stopTimeout string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/libpod/containers/mycontainer/start" && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/libpod/containers/mycontainer/stop" && r.Method == http.MethodPost:
			stopTimeout = r.URL.Query().Get("timeout")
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
	assert.Equal(t, "10", stopTimeout)
}

func TestClient_RemoveContainer(t *testing.T) {
	var forceParamReceived bool
	var volumesParamReceived string
	var ignoreParamReceived string

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/libpod/containers/mycontainer" && r.Method == http.MethodDelete {
			// Capture whether force=true was passed in query params
			forceParamReceived = r.URL.Query().Get("force") == "true"
			volumesParamReceived = r.URL.Query().Get("volumes")
			ignoreParamReceived = r.URL.Query().Get("ignore")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[]`))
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
	assert.Equal(t, "true", ignoreParamReceived, "a missing container is not an error")

	// volumes=false must not send the parameter at all: podman removes anonymous
	// volumes only when the flag is present.
	err = client.RemoveContainer(context.Background(), "mycontainer", false, false)
	require.NoError(t, err)
	assert.False(t, forceParamReceived, "force=false must not send force")
	assert.Empty(t, volumesParamReceived, "volumes=false must not send volumes")
}

func TestClient_EnsureNetworkCreatesMissingNetwork(t *testing.T) {
	var created map[string]any
	var calls []string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/libpod/networks/apps-net/json":
			writePodmanError(w, http.StatusNotFound, "no such network")
		case r.Method == http.MethodPost && r.URL.Path == "/libpod/networks/create":
			_ = json.NewDecoder(r.Body).Decode(&created)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"name":"apps-net"}`))
		default:
			http.NotFound(w, r)
		}
	})
	socketPath, cleanup := setupMockPodman(t, handler)
	defer cleanup()
	client, err := NewClientWithSocket(socketPath)
	require.NoError(t, err)

	require.NoError(t, client.EnsureNetwork(context.Background(), "apps-net"))
	assert.Equal(t, []string{
		"GET /libpod/networks/apps-net/json",
		"POST /libpod/networks/create",
	}, calls)
	assert.Equal(t, "apps-net", created["name"])
	assert.Equal(t, "bridge", created["driver"])
	assert.Equal(t, true, created["dns_enabled"], "matches podman network create's name resolution")
}

func TestClient_EnsureNetworkSkipsExistingNetwork(t *testing.T) {
	var calls []string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		if r.Method == http.MethodGet && r.URL.Path == "/libpod/networks/apps-net/json" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"name":"apps-net","containers":{}}`))
			return
		}
		http.NotFound(w, r)
	})
	socketPath, cleanup := setupMockPodman(t, handler)
	defer cleanup()
	client, err := NewClientWithSocket(socketPath)
	require.NoError(t, err)

	require.NoError(t, client.EnsureNetwork(context.Background(), "apps-net"))
	assert.Equal(t, []string{"GET /libpod/networks/apps-net/json"}, calls)
}

func TestClient_EnsureNetworkReportsCreateFailure(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/libpod/networks/apps-net/json":
			writePodmanError(w, http.StatusNotFound, "no such network")
		case r.Method == http.MethodPost && r.URL.Path == "/libpod/networks/create":
			writePodmanError(w, http.StatusInternalServerError, "create failed")
		default:
			http.NotFound(w, r)
		}
	})
	socketPath, cleanup := setupMockPodman(t, handler)
	defer cleanup()
	client, err := NewClientWithSocket(socketPath)
	require.NoError(t, err)

	require.ErrorContains(t, client.EnsureNetwork(context.Background(), "apps-net"), "podman network create apps-net failed")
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
			writePodmanError(w, http.StatusNotFound, "no such image")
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

	assert.Equal(t, "nginx:latest", spec.Image)
	assert.Equal(t, "test-app", spec.Name)
	assert.Equal(t, map[string]string{"KEY1": "value1", "KEY2": "value2"}, spec.Env)
	require.Len(t, spec.PortMappings, 2)
	assert.Equal(t, nettypes.PortMapping{ContainerPort: 80, HostPort: 8080, Protocol: "tcp"}, spec.PortMappings[0])
	assert.Equal(t, uint16(443), spec.PortMappings[1].ContainerPort)
	assert.Equal(t, uint16(8443), spec.PortMappings[1].HostPort)
	require.Len(t, spec.Mounts, 1)
	assert.Equal(t, "/host/path", spec.Mounts[0].Source)
	assert.Equal(t, "/container/path", spec.Mounts[0].Destination)
	assert.Equal(t, "bind", spec.Mounts[0].Type)
	assert.Equal(t, "test", spec.Labels["app"])
}

func TestBuildContainerSpec_MultipleNetworks(t *testing.T) {
	config := ContainerConfig{
		Name:     "test-app",
		Image:    "nginx:latest",
		Networks: []string{"authentik-internal", "apps-net"},
	}

	spec := buildContainerSpec(config)

	assert.Equal(t, specgen.Bridge, spec.NetNS.NSMode)
	assert.Contains(t, spec.Networks, "authentik-internal")
	assert.Contains(t, spec.Networks, "apps-net")
}

func TestBuildContainerSpec_HostNetwork(t *testing.T) {
	config := ContainerConfig{
		Name:     "test-app",
		Image:    "tailscale:latest",
		Networks: []string{"host"},
	}

	spec := buildContainerSpec(config)

	assert.Equal(t, specgen.Host, spec.NetNS.NSMode)
	assert.Empty(t, spec.Networks)
}

func TestBuildContainerSpec_DefaultNetwork(t *testing.T) {
	config := ContainerConfig{
		Name:  "test-app",
		Image: "nginx:latest",
	}

	spec := buildContainerSpec(config)

	assert.True(t, spec.NetNS.IsDefault(), "an empty network list leaves Podman's default")
	assert.Empty(t, spec.Networks)
}

// TestBuildContainerSpec_ShmSize pins the size and its unit: bytes, under
// Podman's own specgen field.
func TestBuildContainerSpec_ShmSize(t *testing.T) {
	spec := buildContainerSpec(ContainerConfig{
		Name:    "apps-authentik-server",
		Image:   "ghcr.io/goauthentik/server:2025.10.3",
		ShmSize: 256 << 20,
	})
	require.NotNil(t, spec.ShmSize)
	assert.Equal(t, int64(256<<20), *spec.ShmSize)
}

// TestBuildContainerSpec_OmitsUnsetShmSize keeps an undeclared size out of the
// body entirely. Zero is "leave the runtime default", and sending 0 would be a
// request for a zero-byte tmpfs rather than an absence of request.
func TestBuildContainerSpec_OmitsUnsetShmSize(t *testing.T) {
	spec := buildContainerSpec(ContainerConfig{Name: "apps-x", Image: "img"})
	assert.Nil(t, spec.ShmSize)
}

// TestBuildContainerSpec_StopTimeout pins the grace period in seconds.
func TestBuildContainerSpec_StopTimeout(t *testing.T) {
	spec := buildContainerSpec(ContainerConfig{Name: "apps-tuwunel", Image: "img", StopTimeout: 120})
	require.NotNil(t, spec.StopTimeout)
	assert.Equal(t, uint(120), *spec.StopTimeout)
}

// TestBuildContainerSpec_LogSize pins the log cap in bytes.
func TestBuildContainerSpec_LogSize(t *testing.T) {
	spec := buildContainerSpec(ContainerConfig{
		Name:    "apps-x",
		Image:   "img",
		LogSize: 10 << 20,
	})
	require.NotNil(t, spec.LogConfiguration)
	assert.Equal(t, int64(10<<20), spec.LogConfiguration.Size)
	assert.Equal(t, "k8s-file", spec.LogConfiguration.Driver)
}

// TestBuildContainerSpec_LogDriver pins an explicit driver from the config.
func TestBuildContainerSpec_LogDriver(t *testing.T) {
	spec := buildContainerSpec(ContainerConfig{
		Name:      "apps-x",
		Image:     "img",
		LogDriver: "json-file",
		LogSize:   10 << 20,
	})
	require.NotNil(t, spec.LogConfiguration)
	assert.Equal(t, "json-file", spec.LogConfiguration.Driver)
}

// TestBuildContainerSpec_OmitsUnsetLogSize keeps an undeclared cap out of the
// body. Zero is "leave the host default", and sending 0 would ask for no logs
// at all rather than an absence of request.
func TestBuildContainerSpec_OmitsUnsetLogSize(t *testing.T) {
	spec := buildContainerSpec(ContainerConfig{Name: "apps-x", Image: "img"})
	assert.Nil(t, spec.LogConfiguration)
}

// TestBuildContainerSpec_OmitsUnsetStopTimeout keeps an undeclared grace out of
// the body. Zero is "leave the default", and sending 0 would ask for no grace
// at all.
func TestBuildContainerSpec_OmitsUnsetStopTimeout(t *testing.T) {
	spec := buildContainerSpec(ContainerConfig{Name: "apps-x", Image: "img"})
	assert.Nil(t, spec.StopTimeout)
}

// removeNetworkMock builds a handler that answers the two libpod endpoints
// RemoveNetwork uses, and records which HTTP methods reached it.
func removeNetworkMock(t *testing.T, inspectStatus int, inspectBody string, deleteStatus int) (http.Handler, *[]string) {
	t.Helper()
	var calls []string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/libpod/networks/app-internal/json":
			if inspectStatus != http.StatusOK {
				writePodmanError(w, inspectStatus, inspectBody)
				return
			}
			w.WriteHeader(inspectStatus)
			_, _ = w.Write([]byte(inspectBody))
		case r.Method == http.MethodDelete && r.URL.Path == "/libpod/networks/app-internal":
			if deleteStatus >= 400 {
				writePodmanError(w, deleteStatus, "delete failed")
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(deleteStatus)
			_, _ = w.Write([]byte(`[]`))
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
		"GET /libpod/networks/app-internal/json",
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
	assert.Equal(t, []string{"GET /libpod/networks/app-internal/json"}, *calls,
		"delete must not run while a container is attached")
}

func TestClient_RemoveNetworkMissingNetworkIsSuccess(t *testing.T) {
	handler, calls := removeNetworkMock(t, http.StatusNotFound, "no such network", http.StatusOK)
	socketPath, cleanup := setupMockPodman(t, handler)
	defer cleanup()
	client, err := NewClientWithSocket(socketPath)
	require.NoError(t, err)

	require.NoError(t, client.RemoveNetwork(context.Background(), "app-internal"),
		"removing a network that is already gone is idempotent")
	assert.Equal(t, []string{"GET /libpod/networks/app-internal/json"}, *calls)
}

func TestClient_RemoveNetworkInspectFailureIsError(t *testing.T) {
	handler, calls := removeNetworkMock(t, http.StatusInternalServerError, "boom", http.StatusOK)
	socketPath, cleanup := setupMockPodman(t, handler)
	defer cleanup()
	client, err := NewClientWithSocket(socketPath)
	require.NoError(t, err)

	require.ErrorContains(t, client.RemoveNetwork(context.Background(), "app-internal"), "inspect network app-internal")
	assert.Equal(t, []string{"GET /libpod/networks/app-internal/json"}, *calls,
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
