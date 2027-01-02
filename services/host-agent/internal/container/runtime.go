// SPDX-License-Identifier: AGPL-3.0-only

package container

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/bloud-os/bloud/services/host-agent/internal/podman"
)

const (
	// AppLabel names the owning catalog app on every managed container
	// (invariant 12).
	AppLabel = "io.bloud.app"
	// ManagedLabel marks a container Bloud created and therefore may
	// remove or recreate.
	ManagedLabel = "io.bloud.managed"
	// SpecRevisionLabel carries the revision of the spec a container was
	// created from, so a caller can compare a desired spec against a
	// running container without recreating it.
	SpecRevisionLabel = "io.bloud.spec-revision"
)

// Spec is the runtime-neutral desired state for one container.
type Spec struct {
	Name        string
	Image       string
	Environment map[string]string
	// EnvFile is a host path holding additional KEY=value lines merged into
	// Environment at create time, the file winning on a name clash. It is how a
	// resolved contract binding reaches an image that reads nothing but its
	// process environment. The revision hashes this path, not the file's
	// contents, so rotating a credential there is not catalog spec drift; the
	// configurator owns the recreate signal. See catalog.ContainerDef.EnvFile.
	EnvFile       string
	ExtraHosts    []string
	Ports         []Port
	Mounts        []Mount
	Labels        map[string]string
	Networks      []string
	Entrypoint    []string
	Command       []string
	RestartPolicy string
	// StopTimeout is the seconds the runtime waits after SIGTERM before it
	// sends SIGKILL. Zero leaves the runtime default. It is fixed when the
	// container is created, so it belongs to the spec revision: a metadata
	// change has to recreate the container to take effect.
	StopTimeout int
	// ShmSize is the size in bytes of the container's /dev/shm tmpfs. Zero
	// leaves the runtime default, which is 64MB under podman. It is a byte
	// count rather than the metadata's size string for two reasons: that is
	// what the create API takes, and this struct is what the spec revision
	// hashes, so canonicalising here makes "256m" and "268435456" the same
	// desired state instead of a spurious recreate.
	ShmSize int64
	// LogDriver is the log driver the container is created with. It is fixed
	// when the container is created, so it belongs to the spec revision like
	// StopTimeout: a change has to recreate the container to take effect.
	// Every managed container carries DefaultLogDriver, set where the spec is
	// built.
	LogDriver string
	// LogSize is the maximum size in bytes of the container's log. Zero
	// leaves the host default. The cap is fixed when the container is
	// created, so it belongs to the spec revision like StopTimeout: a change
	// has to recreate the container to take effect. Every managed container
	// carries DefaultLogSize, set where the spec is built.
	LogSize int64
}

// DefaultLogDriver is the log driver every managed container uses. The logs
// page reads container logs through the Podman logs endpoint, which reads
// file-based logs. Pinning k8s-file keeps that path working on a host whose
// podman defaults to journald, and gives DefaultLogSize the truncation it
// configures.
const DefaultLogDriver = podman.DefaultLogDriver

// DefaultLogSize is the log cap every managed container carries. It is 10 MiB:
// small enough that a chatty app cannot fill a home server's disk, and large
// enough to hold a debuggable window of recent logs. Podman enforces the cap
// by truncating the log file when it is exceeded, on the pinned k8s-file
// driver.
const DefaultLogSize int64 = 10 << 20

type Port struct {
	Host      int
	Container int
	Protocol  string
}

type Mount struct {
	Source      string
	Destination string
	Options     []string
}

type State struct {
	Exists  bool
	Running bool
}

type EnsureResult struct {
	Created   bool
	Recreated bool
	Started   bool
}

// ContainerInfo is the runtime-neutral view of one container the orchestrator
// needs to diff against the catalog: its name, its labels, and the image it
// was created from. The labels carry the owner (AppLabel) and the spec
// revision (SpecRevisionLabel). The image fields are what an image garbage
// collector checks before it considers an image for removal.
type ContainerInfo struct {
	Name   string
	Labels map[string]string
	// Image is the image reference the container was created with.
	Image string
	// ImageID is the full ID of that image.
	ImageID string
}

// Runtime converges container desired state without exposing Podman-specific operations.
type Runtime interface {
	EnsureNetwork(ctx context.Context, name string) error
	Ensure(ctx context.Context, spec Spec) (EnsureResult, error)
	Remove(ctx context.Context, name string) error
	// RemoveNetwork removes a user-defined network. It is idempotent: a
	// network that does not exist is success, and a network that containers
	// are still attached to is kept and reported as success, because another
	// app may still need it. Only a genuine inspect or remove failure is an
	// error. Uninstall uses it to reclaim an app's internal networks once its
	// containers are gone; see podman.Client.RemoveNetwork for the contract.
	RemoveNetwork(ctx context.Context, name string) error
	Inspect(ctx context.Context, name string) (State, error)
	// ListContainers returns every container with its name and labels, so
	// the orchestrator can diff the running set against the catalog.
	ListContainers(ctx context.Context) ([]ContainerInfo, error)
	// Exec runs a command inside a running container. Returns an error if the
	// command exits with a non-zero status, the container is not running, or
	// the context is canceled.
	Exec(ctx context.Context, name string, cmd []string) error
}

// PathRemover is implemented by runtimes that can delete a host path whose
// contents a container wrote as a mapped non-root user. A rootless runtime
// maps those container IDs into its user namespace, so the host-agent user
// cannot delete them with os.RemoveAll even though the directory sits in the
// agent's own data tree; the runtime deletes the path as the namespace root.
// It is an optional capability, type-asserted by callers that need it, so
// plain Runtime implementations and test fakes need no changes.
type PathRemover interface {
	RemoveHostPath(ctx context.Context, path string) error
}

// PullProgress reports one image pull update while a container's image is
// being downloaded (see podman.PullProgress for the field semantics).
type PullProgress = podman.PullProgress

// PullProgressFunc reports pull progress for a container's image.
// containerName is the container the image is being pulled for, which lets
// callers attribute the pull to its owning app.
type PullProgressFunc func(containerName string, image string, progress PullProgress)

// PullProgressReporter is implemented by runtimes that can report image pull
// progress. It is an optional capability: the orchestrator type-asserts to it
// so plain Runtime implementations need no changes.
type PullProgressReporter interface {
	SetPullProgressReporter(fn PullProgressFunc)
}

// ImageInfo is the runtime-neutral view of one local image the orchestrator
// needs for the image garbage collector.
type ImageInfo struct {
	// ID is the full image ID.
	ID string
	// Tags are the repository tags the image carries. An image pinned to a
	// digest carries the full reference as its tag; an image with no tag at
	// all has an empty list.
	Tags []string
	// Digest is the image's own manifest digest, "sha256:...".
	Digest string
	// Size is the on-disk size in bytes.
	Size int64
}

// ImageStore is implemented by runtimes that can list and remove local
// images. It is an optional capability: the orchestrator type-asserts to it
// so plain Runtime implementations need no changes. Removal never forces;
// the runtime underneath refuses an image a container still uses, and that
// refusal is the error the caller sees.
type ImageStore interface {
	ListImages(ctx context.Context) ([]ImageInfo, error)
	RemoveImage(ctx context.Context, reference string) error
}

type podmanClient interface {
	PullImage(ctx context.Context, image string) error
	PullImageWithProgress(ctx context.Context, image string, onProgress func(podman.PullProgress)) error
	CreateContainer(ctx context.Context, config podman.ContainerConfig) (string, error)
	StartContainer(ctx context.Context, nameOrID string) error
	StopContainer(ctx context.Context, nameOrID string, timeout int) error
	RemoveContainer(ctx context.Context, nameOrID string, force bool, volumes bool) error
	InspectContainer(ctx context.Context, nameOrID string) (*podman.ContainerDetails, error)
	ListContainers(ctx context.Context) ([]podman.Container, error)
	EnsureNetwork(ctx context.Context, name string) error
	RemoveNetwork(ctx context.Context, name string) error
	Exec(ctx context.Context, containerName string, cmd []string) ([]byte, error)
	RemoveHostPath(ctx context.Context, path string) error
	ListImages(ctx context.Context) ([]podman.Image, error)
	RemoveImage(ctx context.Context, reference string) error
}

// PodmanRuntime implements Runtime using the Podman API.
type PodmanRuntime struct {
	client podmanClient

	mu           sync.Mutex
	pullReporter PullProgressFunc
}

func NewPodmanRuntime(client *podman.Client) *PodmanRuntime {
	return newPodmanRuntime(client)
}

func newPodmanRuntime(client podmanClient) *PodmanRuntime {
	return &PodmanRuntime{client: client}
}

// SetPullProgressReporter registers a callback that receives image pull
// progress while Ensure creates containers. Nil (or no reporter) keeps the
// plain no-progress pull path.
func (r *PodmanRuntime) SetPullProgressReporter(fn PullProgressFunc) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pullReporter = fn
}

// pullImage pulls spec's image, reporting progress to the registered
// reporter (when any) so the orchestrator can broadcast pull events.
func (r *PodmanRuntime) pullImage(ctx context.Context, containerName, image string) error {
	r.mu.Lock()
	reporter := r.pullReporter
	r.mu.Unlock()
	if reporter == nil {
		return r.client.PullImage(ctx, image)
	}
	return r.client.PullImageWithProgress(ctx, image, func(p podman.PullProgress) {
		reporter(containerName, image, p)
	})
}

func (r *PodmanRuntime) Ensure(ctx context.Context, spec Spec) (EnsureResult, error) {
	if err := validateSpec(spec); err != nil {
		return EnsureResult{}, err
	}

	revision, err := specRevision(spec)
	if err != nil {
		return EnsureResult{}, err
	}

	current, err := r.client.InspectContainer(ctx, spec.Name)
	if err != nil {
		return EnsureResult{}, err
	}

	// The ownership guard runs before every path, including the start-only
	// fast path, because no path may change a container Bloud did not create.
	if current != nil && !isManaged(current) {
		return EnsureResult{}, fmt.Errorf("refusing to recreate unmanaged container %q", spec.Name)
	}

	if current != nil && current.Labels[SpecRevisionLabel] == revision {
		if current.State == "running" {
			return EnsureResult{}, nil
		}
		if err := r.client.StartContainer(ctx, spec.Name); err != nil {
			return EnsureResult{}, err
		}
		return EnsureResult{Started: true}, nil
	}

	result := EnsureResult{Created: current == nil, Recreated: current != nil}
	if err := r.replaceContainer(ctx, spec, revision, current != nil); err != nil {
		return EnsureResult{}, err
	}
	result.Started = true
	return result, nil
}

// replaceContainer pulls the image and builds the new config, then replaces
// the current container if there is one, and starts the new container.
func (r *PodmanRuntime) replaceContainer(
	ctx context.Context, spec Spec, revision string, hadCurrent bool,
) error {
	// Pull and build config before anything is destroyed. A registry outage,
	// a rate limit, a digest mismatch, or a bad env file must leave the
	// running container in place.
	if err := r.pullImage(ctx, spec.Name, spec.Image); err != nil {
		return err
	}
	config, err := buildContainerConfig(spec, revision)
	if err != nil {
		return err
	}
	if hadCurrent {
		if err := r.stopThenRemove(ctx, spec.Name); err != nil {
			return err
		}
	}
	if _, err := r.client.CreateContainer(ctx, config); err != nil {
		return err
	}
	return r.client.StartContainer(ctx, spec.Name)
}

func (r *PodmanRuntime) EnsureNetwork(ctx context.Context, name string) error {
	if name == "" {
		return nil
	}
	return r.client.EnsureNetwork(ctx, name)
}

// RemoveNetwork delegates to the podman client, which keeps a network that
// containers still use and reports that as success. See
// podman.Client.RemoveNetwork for the full contract.
func (r *PodmanRuntime) RemoveNetwork(ctx context.Context, name string) error {
	if name == "" {
		return nil
	}
	return r.client.RemoveNetwork(ctx, name)
}

func (r *PodmanRuntime) Remove(ctx context.Context, name string) error {
	if !validContainerName(name) {
		return fmt.Errorf("invalid container name %q", name)
	}
	current, err := r.client.InspectContainer(ctx, name)
	if err != nil || current == nil {
		return err
	}
	if !isManaged(current) {
		return fmt.Errorf("refusing to remove unmanaged container %q", name)
	}
	return r.stopThenRemove(ctx, name)
}

// stopThenRemove asks the app to shut down before its container is destroyed.
//
// Remove with force=true sends SIGKILL with no grace at all, so an app that
// flushes a store on shutdown is killed mid-write and comes back corrupt. The
// stop carries the grace the container was created with, which is why the timeout
// here is 0 rather than a number: podman reads 0 as "use the container's own".
// A failed stop is not fatal: the container may already be stopped, and the
// remove reports anything genuinely wrong.
//
// Both removes pass volumes=true, so a managed removal or recreate never leaves
// an orphan anonymous volume. The flag covers anonymous volumes only; named
// volumes and bind mounts are app data and survive. The isManaged gate stays.
func (r *PodmanRuntime) stopThenRemove(ctx context.Context, name string) error {
	// A failed stop either did not take or the app ignored its signal. Force is
	// the only way forward, and a corrupt store beats a container that never
	// goes away.
	force := r.client.StopContainer(ctx, name, 0) != nil
	return r.client.RemoveContainer(ctx, name, force, true)
}

// isManaged reports whether an inspected container carries Bloud's
// ownership label. Every destructive path checks it, so a name collision
// with a container Bloud did not create can never destroy it.
func isManaged(details *podman.ContainerDetails) bool {
	return details != nil && details.Labels[ManagedLabel] == "true"
}

func validateSpec(spec Spec) error {
	if !validContainerName(spec.Name) {
		return fmt.Errorf("invalid container name %q", spec.Name)
	}
	if spec.Image == "" {
		return fmt.Errorf("container image is required")
	}
	if spec.ShmSize < 0 {
		return fmt.Errorf("container %q: shm size must not be negative", spec.Name)
	}
	return nil
}

func validContainerName(name string) bool {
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

func (r *PodmanRuntime) Exec(ctx context.Context, name string, cmd []string) error {
	_, err := r.client.Exec(ctx, name, cmd)
	return err
}

// RemoveHostPath deletes a host path through the runtime's user namespace,
// which is the only vantage point that can remove files a container wrote as a
// non-root user.
func (r *PodmanRuntime) RemoveHostPath(ctx context.Context, path string) error {
	return r.client.RemoveHostPath(ctx, path)
}

func (r *PodmanRuntime) Inspect(ctx context.Context, name string) (State, error) {
	current, err := r.client.InspectContainer(ctx, name)
	if err != nil || current == nil {
		return State{}, err
	}
	return State{Exists: true, Running: current.State == "running"}, nil
}

// ListContainers returns every container with its name and labels, translating
// podman's leading-slash names into the bare names the rest of the runtime
// addresses (spec.Name is written without the slash).
func (r *PodmanRuntime) ListContainers(ctx context.Context) ([]ContainerInfo, error) {
	containers, err := r.client.ListContainers(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ContainerInfo, 0, len(containers))
	for _, c := range containers {
		name := ""
		if len(c.Names) > 0 {
			name = strings.TrimPrefix(c.Names[0], "/")
		}
		out = append(out, ContainerInfo{Name: name, Labels: c.Labels, Image: c.Image, ImageID: c.ImageID})
	}
	return out, nil
}

// ListImages returns every image in the local store.
func (r *PodmanRuntime) ListImages(ctx context.Context) ([]ImageInfo, error) {
	images, err := r.client.ListImages(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ImageInfo, 0, len(images))
	for _, img := range images {
		out = append(out, ImageInfo{ID: img.ID, Tags: img.RepoTags, Digest: img.Digest, Size: img.Size})
	}
	return out, nil
}

// RemoveImage deletes one image from the local store. It never forces.
func (r *PodmanRuntime) RemoveImage(ctx context.Context, reference string) error {
	return r.client.RemoveImage(ctx, reference)
}

// Revision returns the deterministic revision stored as SpecRevisionLabel on a
// container created from this spec. Callers compare it against a running
// container's label to detect a change without recreating the container.
func (s Spec) Revision() (string, error) {
	return specRevision(s)
}

func specRevision(spec Spec) (string, error) {
	data, err := json.Marshal(spec)
	if err != nil {
		return "", fmt.Errorf("marshal container spec: %w", err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// buildContainerConfig renders the runtime-neutral spec into the create request
// and merges any declared env file, so callers get one complete config.
func buildContainerConfig(spec Spec, revision string) (podman.ContainerConfig, error) {
	config := toPodmanConfig(spec, revision)
	if err := applyEnvFile(&config, spec.EnvFile); err != nil {
		return podman.ContainerConfig{}, fmt.Errorf("container %q: %w", spec.Name, err)
	}
	return config, nil
}

func toPodmanConfig(spec Spec, revision string) podman.ContainerConfig {
	labels := make(map[string]string, len(spec.Labels)+2)
	for key, value := range spec.Labels {
		labels[key] = value
	}
	labels[ManagedLabel] = "true"
	labels[SpecRevisionLabel] = revision
	env := make(map[string]string, len(spec.Environment))
	for key, value := range spec.Environment {
		env[key] = value
	}
	config := podman.ContainerConfig{
		Name:          spec.Name,
		Image:         spec.Image,
		Env:           env,
		ExtraHosts:    spec.ExtraHosts,
		Labels:        labels,
		Networks:      spec.Networks,
		Entrypoint:    spec.Entrypoint,
		Command:       spec.Command,
		RestartPolicy: spec.RestartPolicy,
		StopTimeout:   spec.StopTimeout,
		ShmSize:       spec.ShmSize,
		LogDriver:     spec.LogDriver,
		LogSize:       spec.LogSize,
	}
	for _, port := range spec.Ports {
		config.Ports = append(config.Ports, podman.PortMapping{
			HostPort:      port.Host,
			ContainerPort: port.Container,
			Protocol:      port.Protocol,
		})
	}
	for _, mount := range spec.Mounts {
		config.Volumes = append(config.Volumes, podman.VolumeMount{
			Source:      mount.Source,
			Destination: mount.Destination,
			Type:        "bind",
			Options:     mount.Options,
		})
	}
	return config
}

// applyEnvFile merges the KEY=value lines in envFile into config.Env, the file
// taking precedence over entries the spec declared directly. An empty path is a
// no-op, since most containers declare no env file.
//
// A declared path that cannot be read is an error rather than a silent skip: a
// container created without the file it asked for starts half-configured and
// fails somewhere far from the cause.
func applyEnvFile(config *podman.ContainerConfig, envFile string) error {
	if envFile == "" {
		return nil
	}
	values, err := parseEnvFile(envFile)
	if err != nil {
		return err
	}
	if config.Env == nil {
		config.Env = map[string]string{}
	}
	for key, value := range values {
		config.Env[key] = value
	}
	return nil
}

// parseEnvFile reads a podman-style env file: one KEY=value per line, blank
// lines and `#` comments ignored, one layer of surrounding quotes stripped from
// the value. A line with no `=` is rejected rather than skipped, so a malformed
// generated file fails the create loudly instead of quietly dropping a variable
// the app then reads as unset.
func parseEnvFile(path string) (map[string]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read env file %s: %w", path, err)
	}
	out := make(map[string]string)
	for i, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("env file %s line %d: expected KEY=value, got %q", path, i+1, line)
		}
		key = strings.TrimSpace(key)
		if key == "" {
			return nil, fmt.Errorf("env file %s line %d: empty key", path, i+1)
		}
		out[key] = unquoteEnvValue(value)
	}
	return out, nil
}

// unquoteEnvValue strips one layer of matching single or double quotes and
// returns the remainder. An unquoted value comes back as it went in.
func unquoteEnvValue(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 2 {
		if (strings.HasPrefix(value, `"`) && strings.HasSuffix(value, `"`)) ||
			(strings.HasPrefix(value, "'") && strings.HasSuffix(value, "'")) {
			return value[1 : len(value)-1]
		}
	}
	return value
}
