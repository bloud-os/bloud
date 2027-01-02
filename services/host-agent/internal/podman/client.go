// SPDX-License-Identifier: AGPL-3.0-only

package podman

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/containers/podman/v5/libpod/define"
	"github.com/containers/podman/v5/pkg/bindings"
	"github.com/containers/podman/v5/pkg/bindings/containers"
	"github.com/containers/podman/v5/pkg/bindings/images"
	"github.com/containers/podman/v5/pkg/domain/entities/types"
	"github.com/containers/podman/v5/pkg/specgen"
	runtimeSpec "github.com/opencontainers/runtime-spec/specs-go"
	nettypes "go.podman.io/common/libnetwork/types"
)

// Client communicates with the Podman API via Unix socket
type Client struct {
	socketPath string
	runner     commandRunner

	mu   sync.Mutex
	conn context.Context // bindings connection, nil until the first API call
}

// DefaultLogDriver is the log driver Bloud pins on managed containers. The
// logs endpoint reads file-backed logs, and the size cap truncates them only
// on a file-backed driver.
const DefaultLogDriver = "k8s-file"

// ContainerConfig specifies how to create a container
type ContainerConfig struct {
	Name          string
	Image         string
	Env           map[string]string
	ExtraHosts    []string
	Ports         []PortMapping
	Volumes       []VolumeMount
	Labels        map[string]string
	Networks      []string
	Entrypoint    []string
	Command       []string
	RestartPolicy string
	// StopTimeout is the seconds podman waits after SIGTERM before it sends
	// SIGKILL. Zero leaves podman's 10 second default.
	StopTimeout int
	// ShmSize is the size in bytes of the container's /dev/shm tmpfs. Zero
	// leaves podman's 64MB default.
	ShmSize int64
	// LogDriver is the container's log driver. Empty uses k8s-file when
	// LogSize is set, so the logs endpoint always has a file to read.
	LogDriver string
	// LogSize is the maximum size in bytes of the container's log. Zero leaves
	// the host default, which carries no cap of its own.
	LogSize int64
}

// PortMapping maps container port to host
type PortMapping struct {
	ContainerPort int
	HostPort      int
	Protocol      string // tcp or udp
}

// VolumeMount mounts a host path into the container
type VolumeMount struct {
	Source      string
	Destination string
	Type        string // bind, volume, tmpfs
	Options     []string
}

// Container represents a running or stopped container
type Container struct {
	ID      string
	Names   []string
	Image   string
	ImageID string
	State   string
	Status  string
	Created string
	Labels  map[string]string
}

// ContainerDetails contains the inspect fields needed by runtime reconciliation.
type ContainerDetails struct {
	ID     string
	Name   string
	State  string
	Labels map[string]string
}

// NewClient creates a Podman client connected to the default socket
func NewClient() (*Client, error) {
	socketPath := defaultSocketPath()

	// Check if socket exists
	if _, err := os.Stat(socketPath); os.IsNotExist(err) {
		return nil, fmt.Errorf("podman socket not found at %s", socketPath)
	}

	return NewClientWithSocket(socketPath)
}

// NewClientWithSocket creates a client connected to a specific socket path
func NewClientWithSocket(socketPath string) (*Client, error) {
	return &Client{socketPath: socketPath, runner: execRunner{}}, nil
}

// defaultSocketPath returns the default Podman socket location
func defaultSocketPath() string {
	if socketPath := os.Getenv("BLOUD_PODMAN_SOCKET"); socketPath != "" {
		return socketPath
	}

	// For rootless podman, the socket is in the user's runtime directory
	if xdgRuntime := os.Getenv("XDG_RUNTIME_DIR"); xdgRuntime != "" {
		return filepath.Join(xdgRuntime, "podman", "podman.sock")
	}

	if os.Getuid() == 0 {
		return "/run/podman/podman.sock"
	}

	// Fallback to standard Linux location
	uid := os.Getuid()
	return fmt.Sprintf("/run/user/%d/podman/podman.sock", uid)
}

// RemoveHostPath deletes a host path from inside the user namespace with
// `podman unshare rm -rf`. A container that runs as a non-root user writes its
// files as a mapped uid the host-agent user cannot delete (a "permission
// denied" from os.RemoveAll), while the namespace root can. Used to release an
// app's data directory after its containers are gone.
func (c *Client) RemoveHostPath(ctx context.Context, path string) error {
	if path == "" || path == "/" {
		return fmt.Errorf("refusing to remove unsafe path %q", path)
	}
	if c.runner == nil {
		c.runner = execRunner{}
	}
	out, err := c.runner.Run(ctx, "podman", "unshare", "rm", "-rf", "--", path)
	if err != nil {
		return fmt.Errorf("podman unshare rm -rf %s: %w: %s", path, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func validPodmanName(name string) bool {
	if name == "" {
		return false
	}
	for _, char := range name {
		switch {
		case char >= 'a' && char <= 'z':
		case char >= 'A' && char <= 'Z':
		case char >= '0' && char <= '9':
		case char == '-', char == '_', char == '.':
		default:
			return false
		}
	}
	return true
}

// Ping checks if Podman is running and accessible.
func (c *Client) Ping(ctx context.Context) error {
	connCtx, err := c.connect(ctx)
	if err != nil {
		return fmt.Errorf("failed to ping podman: %w", err)
	}
	conn, err := bindings.GetClient(connCtx)
	if err != nil {
		return fmt.Errorf("failed to ping podman: %w", err)
	}
	resp, err := conn.DoRequest(connCtx, nil, http.MethodGet, "/_ping", nil, nil)
	if err != nil {
		return fmt.Errorf("failed to ping podman: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if !resp.IsSuccess() {
		return fmt.Errorf("failed to ping podman: %w", resp.Process(nil))
	}
	return nil
}

// ImageSize returns the on-disk size (bytes) of a local image and whether
// the image exists locally. It is used for catalog size fallbacks when the
// metadata does not declare an estimate.
func (c *Client) ImageSize(ctx context.Context, reference string) (int64, bool, error) {
	connCtx, err := c.connect(ctx)
	if err != nil {
		return 0, false, fmt.Errorf("inspect image %s: %w", reference, err)
	}
	report, err := images.GetImage(connCtx, reference, nil)
	if err != nil {
		if isNotFound(err) {
			return 0, false, nil
		}
		return 0, false, fmt.Errorf("inspect image %s: %w", reference, err)
	}
	if report.ImageData == nil {
		return 0, false, fmt.Errorf("inspect image %s: empty image report", reference)
	}
	return report.Size, true, nil
}

// PullImage pulls an image from a registry (no progress reporting; see
// PullImageWithProgress).
func (c *Client) PullImage(ctx context.Context, image string) error {
	if image == "" || strings.ContainsAny(image, "\r\n") {
		return fmt.Errorf("invalid image reference %q", image)
	}
	if output, err := c.runExecPull(ctx, image); err != nil {
		return fmt.Errorf("podman pull %s failed: %w: %s", image, err, strings.TrimSpace(string(output)))
	}
	return nil
}

func (c *Client) CreateContainer(ctx context.Context, config ContainerConfig) (string, error) {
	if err := validatePortMappings(config.Ports); err != nil {
		return "", err
	}
	connCtx, err := c.connect(ctx)
	if err != nil {
		return "", fmt.Errorf("failed to create container: %w", err)
	}
	createConfig := buildContainerSpec(config)
	created, err := containers.CreateWithSpec(connCtx, createConfig, nil)
	if err != nil {
		return "", fmt.Errorf("failed to create container: %w", err)
	}
	return created.ID, nil
}

func (c *Client) StartContainer(ctx context.Context, nameOrID string) error {
	connCtx, err := c.connect(ctx)
	if err != nil {
		return fmt.Errorf("failed to start container: %w", err)
	}
	if err := containers.Start(connCtx, nameOrID, nil); err != nil {
		return fmt.Errorf("failed to start container: %w", err)
	}
	return nil
}

func (c *Client) StopContainer(ctx context.Context, nameOrID string, timeout int) error {
	connCtx, err := c.connect(ctx)
	if err != nil {
		return fmt.Errorf("failed to stop container: %w", err)
	}
	var options *containers.StopOptions
	if timeout > 0 {
		options = new(containers.StopOptions).WithTimeout(uint(timeout))
	}
	if err := containers.Stop(connCtx, nameOrID, options); err != nil {
		return fmt.Errorf("failed to stop container: %w", err)
	}
	return nil
}

// RemoveContainer removes a container. force sends SIGKILL with no grace.
// volumes asks podman to remove the container's anonymous volumes with it
// (podman-rm(1) -v). The flag touches anonymous volumes only: named volumes
// and bind mounts are never removed by it, so app data on them survives, and
// a volume a running container uses is never touched.
func (c *Client) RemoveContainer(ctx context.Context, nameOrID string, force bool, volumes bool) error {
	connCtx, err := c.connect(ctx)
	if err != nil {
		return fmt.Errorf("failed to remove container: %w", err)
	}
	options := new(containers.RemoveOptions).WithIgnore(true)
	if force {
		options.WithForce(true)
	}
	if volumes {
		options.WithVolumes(true)
	}
	if _, err := containers.Remove(connCtx, nameOrID, options); err != nil {
		return fmt.Errorf("failed to remove container: %w", err)
	}
	return nil
}

// ListContainers returns all containers (running and stopped)
func (c *Client) ListContainers(ctx context.Context) ([]Container, error) {
	connCtx, err := c.connect(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list containers: %w", err)
	}
	listed, err := containers.List(connCtx, new(containers.ListOptions).WithAll(true))
	if err != nil {
		return nil, fmt.Errorf("failed to list containers: %w", err)
	}
	result := make([]Container, 0, len(listed))
	for _, item := range listed {
		result = append(result, toContainer(item))
	}
	return result, nil
}

func toContainer(item types.ListContainer) Container {
	created := ""
	if !item.Created.IsZero() {
		created = item.Created.Format(time.RFC3339)
	}
	return Container{
		ID:      item.ID,
		Names:   item.Names,
		Image:   item.Image,
		ImageID: item.ImageID,
		State:   item.State,
		Status:  item.Status,
		Created: created,
		Labels:  item.Labels,
	}
}

// InspectContainer returns the desired-state fields exposed by Podman inspect.
func (c *Client) InspectContainer(ctx context.Context, nameOrID string) (*ContainerDetails, error) {
	data, err := c.inspect(ctx, nameOrID)
	if err != nil {
		return nil, fmt.Errorf("failed to inspect container: %w", err)
	}
	if data == nil {
		return nil, nil
	}
	details := &ContainerDetails{ID: data.ID, Name: data.Name, Labels: containerLabels(data)}
	if data.State != nil {
		details.State = data.State.Status
	}
	return details, nil
}

// inspect returns the container inspect data, or nil when the container does
// not exist.
func (c *Client) inspect(ctx context.Context, nameOrID string) (*define.InspectContainerData, error) {
	connCtx, err := c.connect(ctx)
	if err != nil {
		return nil, err
	}
	data, err := containers.Inspect(connCtx, nameOrID, nil)
	if err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return data, nil
}

func containerLabels(data *define.InspectContainerData) map[string]string {
	if data.Config == nil {
		return nil
	}
	return data.Config.Labels
}

// Logs returns the last tail lines of a container's combined stdout/stderr.
// tail<=0 asks for the whole log, which callers should avoid on large
// containers.
func (c *Client) Logs(ctx context.Context, nameOrID string, tail int) (string, error) {
	connCtx, err := c.connect(ctx)
	if err != nil {
		return "", fmt.Errorf("failed to read logs: %w", err)
	}
	options := new(containers.LogOptions).WithStdout(true).WithStderr(true)
	if tail > 0 {
		options.WithTail(fmt.Sprintf("%d", tail))
	}
	// One channel for both streams keeps the frames in arrival order.
	frames := make(chan string)
	var collected limitedBuffer
	done := make(chan struct{})
	go func() {
		defer close(done)
		for frame := range frames {
			collected.WriteString(frame)
		}
	}()
	err = containers.Logs(connCtx, nameOrID, options, frames, frames)
	close(frames)
	<-done
	if err != nil {
		return "", fmt.Errorf("failed to read logs: %w", err)
	}
	return collected.String(), nil
}

// logLimit is the most log text Logs returns; the rest of the stream is
// drained and dropped.
const logLimit = 1 << 20

// limitedBuffer keeps at most logLimit bytes of log text.
type limitedBuffer struct {
	builder strings.Builder
}

func (b *limitedBuffer) WriteString(text string) {
	remaining := logLimit - b.builder.Len()
	if remaining <= 0 {
		return
	}
	if len(text) > remaining {
		text = text[:remaining]
	}
	b.builder.WriteString(text)
}

func (b *limitedBuffer) String() string { return b.builder.String() }

// buildContainerSpec converts our simple config to Podman's specgen.
// NewSpecGenerator is not optional: a zero SpecGenerator leaves the healthcheck
// log destination empty and Podman rejects the create request.
func buildContainerSpec(config ContainerConfig) *specgen.SpecGenerator {
	s := specgen.NewSpecGenerator(config.Image, false)
	s.Name = config.Name
	if len(config.Env) > 0 {
		s.Env = config.Env
	}
	// Extra hosts (e.g. "sso.localhost:host-gateway").
	s.HostAdd = config.ExtraHosts
	if len(config.Labels) > 0 {
		s.Labels = config.Labels
	}
	s.Entrypoint = config.Entrypoint
	s.Command = config.Command
	s.RestartPolicy = config.RestartPolicy
	// Zero means "leave the default", so it stays nil rather than 0, which
	// podman reads as "kill immediately".
	if config.StopTimeout > 0 {
		timeout := uint(config.StopTimeout)
		s.StopTimeout = &timeout
	}
	// Shared-memory size. A process that mmaps /dev/shm and finds the tmpfs
	// full is sent SIGBUS on the next write, which kills its worker without
	// the container exiting, so nothing downstream (the restart policy
	// included) ever notices. See catalog.ContainerDef.ShmSize.
	if config.ShmSize > 0 {
		size := config.ShmSize
		s.ShmSize = &size
	}
	// Log driver and size cap. Without the cap a chatty app fills the disk it
	// writes to, and the symptom is a container that cannot write, far from
	// any cause. The cap only applies to a file-backed driver, and the logs
	// endpoint only reads file-backed logs, so pin k8s-file instead of
	// inheriting a host default that may be journald. See
	// container.DefaultLogDriver and container.DefaultLogSize.
	if config.LogSize > 0 {
		driver := config.LogDriver
		if driver == "" {
			driver = DefaultLogDriver
		}
		s.LogConfiguration = &specgen.LogConfig{Driver: driver, Size: config.LogSize}
	}
	addPortMappings(s, config)
	addVolumeMounts(s, config)
	addNetworkNamespace(s, config)
	return s
}

// validatePortMappings rejects a port mapping Podman cannot represent. The
// generated type uses uint16, so an out-of-range port would silently wrap.
func validatePortMappings(ports []PortMapping) error {
	for _, p := range ports {
		if p.ContainerPort < 1 || p.ContainerPort > 65535 || p.HostPort < 0 || p.HostPort > 65535 {
			return fmt.Errorf("invalid port mapping %d:%d", p.ContainerPort, p.HostPort)
		}
	}
	return nil
}

// addPortMappings writes the port map, leaving the host port and protocol off
// when the caller left them unset so Podman chooses them.
func addPortMappings(s *specgen.SpecGenerator, config ContainerConfig) {
	for _, p := range config.Ports {
		s.PortMappings = append(s.PortMappings, nettypes.PortMapping{
			ContainerPort: uint16(p.ContainerPort),
			HostPort:      uint16(p.HostPort),
			Protocol:      p.Protocol,
		})
	}
}

// addVolumeMounts writes the bind and volume mounts.
func addVolumeMounts(s *specgen.SpecGenerator, config ContainerConfig) {
	for _, v := range config.Volumes {
		s.Mounts = append(s.Mounts, runtimeSpec.Mount{
			Type:        v.Type,
			Source:      v.Source,
			Destination: v.Destination,
			Options:     v.Options,
		})
	}
}

// addNetworkNamespace resolves the network namespace mode: host for a lone
// "host" network, an explicit bridge plus the named networks otherwise, and
// nothing at all for an empty list, which leaves Podman's own default.
func addNetworkNamespace(s *specgen.SpecGenerator, config ContainerConfig) {
	switch {
	case len(config.Networks) == 0:
		// default networking
	case len(config.Networks) == 1 && config.Networks[0] == "host":
		s.NetNS = specgen.Namespace{NSMode: specgen.Host}
	default:
		s.NetNS = specgen.Namespace{NSMode: specgen.Bridge}
		s.Networks = make(map[string]nettypes.PerNetworkOptions, len(config.Networks))
		for _, network := range config.Networks {
			s.Networks[network] = nettypes.PerNetworkOptions{}
		}
	}
}
