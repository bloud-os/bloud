// SPDX-License-Identifier: AGPL-3.0-only

package container

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"

	"github.com/bloud-os/bloud/services/host-agent/internal/podman"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakePodmanClient struct {
	current  *podman.ContainerDetails
	pulled   []string
	progress []podman.PullProgress
	created  []podman.ContainerConfig
	started  []string
	stopped  []string
	removed  []string
	// removeForce records the force flag of each remove, in order with removed.
	removeForce []bool
	// removeVolumes records the volumes flag of each remove, in order with removed.
	removeVolumes []bool
	networks      []string
	// networksRemoved records each RemoveNetwork call, in order, and
	// removeNetworkErr makes every network removal fail, so a test can pin
	// that the error reaches the caller unchanged.
	networksRemoved  []string
	removeNetworkErr error

	// stopErr, when set, makes every stop fail, so a test can pin that removal
	// still happens.
	stopErr error

	// pullErr, when set, makes every pull fail. Used to prove a failed pull
	// cannot cost the container that is already running.
	pullErr error
	// listed is the set of containers ListContainers returns.
	listed []podman.Container
	// images is the set of images ListImages returns, and removeImageErr
	// makes every image removal fail, so a test can pin that the error
	// reaches the caller unchanged.
	images         []podman.Image
	removedImages  []string
	removeImageErr error
	// events is the chronological log across all mutating calls, so a test
	// can pin ordering and not just the final set of calls.
	events []string
}

func (f *fakePodmanClient) record(event string) {
	f.events = append(f.events, event)
}

func (f *fakePodmanClient) PullImage(_ context.Context, image string) error {
	f.record("pull")
	if f.pullErr != nil {
		return f.pullErr
	}
	f.pulled = append(f.pulled, image)
	return nil
}

func (f *fakePodmanClient) PullImageWithProgress(_ context.Context, image string, onProgress func(podman.PullProgress)) error {
	f.record("pull")
	if f.pullErr != nil {
		return f.pullErr
	}
	f.pulled = append(f.pulled, image)
	onProgress(podman.PullProgress{Phase: "pulling", Percent: 50, Detail: "Copying blob"})
	onProgress(podman.PullProgress{Phase: "done"})
	f.progress = append(f.progress, podman.PullProgress{Phase: "done"})
	return nil
}

func (f *fakePodmanClient) CreateContainer(_ context.Context, config podman.ContainerConfig) (string, error) {
	f.record("create")
	f.created = append(f.created, config)
	f.current = &podman.ContainerDetails{
		ID: "created", Name: config.Name, State: "created", Labels: config.Labels,
	}
	return "created", nil
}

func (f *fakePodmanClient) StartContainer(_ context.Context, name string) error {
	f.record("start")
	f.started = append(f.started, name)
	f.current.State = "running"
	return nil
}

func (f *fakePodmanClient) StopContainer(_ context.Context, name string, timeout int) error {
	f.record(fmt.Sprintf("stop:%d", timeout))
	f.stopped = append(f.stopped, name)
	return f.stopErr
}

func (f *fakePodmanClient) RemoveContainer(_ context.Context, name string, force bool, volumes bool) error {
	f.record("remove")
	f.removed = append(f.removed, name)
	f.removeForce = append(f.removeForce, force)
	f.removeVolumes = append(f.removeVolumes, volumes)
	f.current = nil
	return nil
}

func (f *fakePodmanClient) InspectContainer(_ context.Context, _ string) (*podman.ContainerDetails, error) {
	return f.current, nil
}

func (f *fakePodmanClient) ListContainers(_ context.Context) ([]podman.Container, error) {
	return f.listed, nil
}

func (f *fakePodmanClient) EnsureNetwork(_ context.Context, name string) error {
	f.networks = append(f.networks, name)
	return nil
}

func (f *fakePodmanClient) RemoveNetwork(_ context.Context, name string) error {
	f.record("remove-network")
	f.networksRemoved = append(f.networksRemoved, name)
	return f.removeNetworkErr
}

func (f *fakePodmanClient) Exec(_ context.Context, _ string, _ []string) ([]byte, error) {
	return nil, nil
}

func (f *fakePodmanClient) RemoveHostPath(_ context.Context, path string) error {
	f.record("remove-host-path")
	f.removed = append(f.removed, path)
	return nil
}

func (f *fakePodmanClient) ListImages(_ context.Context) ([]podman.Image, error) {
	return f.images, nil
}

func (f *fakePodmanClient) RemoveImage(_ context.Context, reference string) error {
	f.record("remove-image")
	f.removedImages = append(f.removedImages, reference)
	return f.removeImageErr
}

func TestPodmanRuntimeRemoveHostPathDelegates(t *testing.T) {
	client := &fakePodmanClient{}
	runtime := newPodmanRuntime(client)

	require.NoError(t, runtime.RemoveHostPath(context.Background(), "/var/tmp/bloud/data/affine"))
	assert.Equal(t, []string{"remove-host-path"}, client.events)
	assert.Equal(t, []string{"/var/tmp/bloud/data/affine"}, client.removed)
}

// TestPodmanRuntimeRemoveNetworkDelegates pins the new Runtime capability
// uninstall uses to reclaim app networks: the call reaches the client, and a
// client failure reaches the caller unchanged instead of being swallowed.
func TestPodmanRuntimeRemoveNetworkDelegates(t *testing.T) {
	client := &fakePodmanClient{}
	runtime := newPodmanRuntime(client)

	require.NoError(t, runtime.RemoveNetwork(context.Background(), "affine-internal"))
	assert.Equal(t, []string{"remove-network"}, client.events)
	assert.Equal(t, []string{"affine-internal"}, client.networksRemoved)

	failure := errors.New("inspect failed")
	client.removeNetworkErr = failure
	assert.ErrorIs(t, runtime.RemoveNetwork(context.Background(), "affine-internal"), failure)
}

// TestPodmanRuntimeRemoveNetworkEmptyNameIsNoOp keeps an empty network name
// away from the client, the same guard EnsureNetwork carries.
func TestPodmanRuntimeRemoveNetworkEmptyNameIsNoOp(t *testing.T) {
	client := &fakePodmanClient{}
	runtime := newPodmanRuntime(client)

	require.NoError(t, runtime.RemoveNetwork(context.Background(), ""))
	assert.Empty(t, client.networksRemoved)
}

func TestPodmanRuntimeEnsureIsIdempotentAndRecreatesChangedSpec(t *testing.T) {
	client := &fakePodmanClient{}
	runtime := newPodmanRuntime(client)
	spec := Spec{Name: "apps-jellyfin", Image: "jellyfin:1", RestartPolicy: "always"}

	first, err := runtime.Ensure(context.Background(), spec)
	require.NoError(t, err)
	assert.True(t, first.Created)
	assert.True(t, first.Started)
	require.Len(t, client.created, 1)
	assert.Equal(t, "true", client.created[0].Labels[ManagedLabel])

	second, err := runtime.Ensure(context.Background(), spec)
	require.NoError(t, err)
	assert.Equal(t, EnsureResult{}, second)
	assert.Len(t, client.created, 1)

	spec.Image = "jellyfin:2"
	third, err := runtime.Ensure(context.Background(), spec)
	require.NoError(t, err)
	assert.True(t, third.Recreated)
	assert.Equal(t, []string{"apps-jellyfin"}, client.removed)
	assert.Len(t, client.created, 2)
}

func TestPodmanRuntimeRemoveRefusesUnmanagedContainer(t *testing.T) {
	client := &fakePodmanClient{
		current: &podman.ContainerDetails{Name: "external", State: "running"},
	}
	runtime := newPodmanRuntime(client)

	err := runtime.Remove(context.Background(), "external")
	require.ErrorContains(t, err, "unmanaged")
	assert.Empty(t, client.removed)
}

// The recreate path must honor the same ownership guard Remove does: calling the
// raw client directly would destroy any container that merely shares a name with
// a Bloud spec, unchecked.
func TestPodmanRuntimeEnsureRefusesUnmanagedContainer(t *testing.T) {
	client := &fakePodmanClient{
		current: &podman.ContainerDetails{Name: "apps-jellyfin", State: "running"},
	}
	runtime := newPodmanRuntime(client)

	_, err := runtime.Ensure(context.Background(), Spec{Name: "apps-jellyfin", Image: "jellyfin:2"})
	require.ErrorContains(t, err, "unmanaged")
	assert.Empty(t, client.removed, "an unmanaged container must never be removed")
	assert.Empty(t, client.created)
}

// Ensure must refuse any unmanaged container even when its labels happen to
// match the desired revision: the start fast path still mutates the container.
func TestPodmanRuntimeEnsureRefusesUnmanagedContainerWithMatchingRevision(t *testing.T) {
	spec := Spec{Name: "apps-jellyfin", Image: "jellyfin:1"}
	revision, err := spec.Revision()
	require.NoError(t, err)
	client := &fakePodmanClient{
		current: &podman.ContainerDetails{
			Name:   "apps-jellyfin",
			State:  "created",
			Labels: map[string]string{SpecRevisionLabel: revision},
		},
	}
	runtime := newPodmanRuntime(client)

	_, err = runtime.Ensure(context.Background(), spec)
	require.ErrorContains(t, err, "unmanaged")
	assert.Empty(t, client.started, "an unmanaged container must never be started")
}

// A registry outage during a spec change must leave the running container
// exactly where it was. The old order removed first and pulled second, so
// this was the scenario that took the app down with no rollback.
func TestPodmanRuntimePullFailureLeavesExistingContainerUntouched(t *testing.T) {
	client := &fakePodmanClient{
		current: &podman.ContainerDetails{
			ID:     "old",
			Name:   "apps-jellyfin",
			State:  "running",
			Labels: map[string]string{ManagedLabel: "true"},
		},
		pullErr: errors.New("registry unreachable"),
	}
	runtime := newPodmanRuntime(client)

	_, err := runtime.Ensure(context.Background(), Spec{Name: "apps-jellyfin", Image: "jellyfin:2"})
	require.Error(t, err, "the pull failure must surface")
	assert.Empty(t, client.removed, "a failed pull must not cost the running container")
	assert.Empty(t, client.created)
	require.NotNil(t, client.current, "the existing container must still be there")
	assert.Equal(t, "running", client.current.State)
}

// An env file that cannot be read is a config error, not a reason to destroy
// the container that is still serving. Config construction must run before the
// current container is removed.
func TestPodmanRuntimeEnvFileFailureOnRecreateLeavesExistingContainerUntouched(t *testing.T) {
	missing := t.TempDir() + "/absent-env"
	client := &fakePodmanClient{
		current: &podman.ContainerDetails{
			ID:     "old",
			Name:   "apps-dav-mcp",
			State:  "running",
			Labels: map[string]string{ManagedLabel: "true"},
		},
	}
	runtime := newPodmanRuntime(client)

	_, err := runtime.Ensure(context.Background(), Spec{
		Name:    "apps-dav-mcp",
		Image:   "img:2",
		EnvFile: missing,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "read env file")
	assert.Empty(t, client.stopped, "a bad env file must not stop the running container")
	assert.Empty(t, client.removed, "a bad env file must not remove the running container")
	assert.Empty(t, client.created)
	require.NotNil(t, client.current, "the existing container must still be there")
	assert.Equal(t, "running", client.current.State)
}

// The ordering itself is the contract, not just the absence of removal on
// failure: pull, then remove, then create, then start.
func TestPodmanRuntimeEnsurePullsBeforeRemoving(t *testing.T) {
	client := &fakePodmanClient{
		current: &podman.ContainerDetails{
			ID:     "old",
			Name:   "apps-jellyfin",
			State:  "running",
			Labels: map[string]string{ManagedLabel: "true"},
		},
	}
	runtime := newPodmanRuntime(client)

	result, err := runtime.Ensure(context.Background(), Spec{Name: "apps-jellyfin", Image: "jellyfin:2"})
	require.NoError(t, err)
	assert.True(t, result.Recreated)
	assert.Equal(t, []string{"pull", "stop:0", "remove", "create", "start"}, client.events)
}

func TestRuntimeRejectsUnsafeContainerName(t *testing.T) {
	runtime := newPodmanRuntime(&fakePodmanClient{})

	_, err := runtime.Ensure(context.Background(), Spec{Name: "../external", Image: "image"})
	require.ErrorContains(t, err, "invalid container name")
}

type pullUpdates struct {
	mu         sync.Mutex
	containers []string
	images     []string
	phases     []string
}

func (p *pullUpdates) record(container, image, phase string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.containers = append(p.containers, container)
	p.images = append(p.images, image)
	p.phases = append(p.phases, phase)
}

func TestPodmanRuntimeEnsureReportsPullProgress(t *testing.T) {
	client := &fakePodmanClient{}
	runtime := newPodmanRuntime(client)

	updates := &pullUpdates{}
	runtime.SetPullProgressReporter(func(containerName, image string, p PullProgress) {
		updates.record(containerName, image, p.Phase)
	})

	_, err := runtime.Ensure(context.Background(), Spec{Name: "apps-jellyfin", Image: "jellyfin:1"})
	require.NoError(t, err)

	updates.mu.Lock()
	defer updates.mu.Unlock()
	require.Equal(t, []string{"apps-jellyfin", "apps-jellyfin"}, updates.containers)
	require.Equal(t, []string{"jellyfin:1", "jellyfin:1"}, updates.images)
	assert.Equal(t, []string{"pulling", "done"}, updates.phases)
}

func TestPodmanRuntimeEnsureWithoutReporterUsesPlainPull(t *testing.T) {
	client := &fakePodmanClient{}
	runtime := newPodmanRuntime(client)

	_, err := runtime.Ensure(context.Background(), Spec{Name: "apps-jellyfin", Image: "jellyfin:1"})
	require.NoError(t, err)

	// No reporter registered: the plain pull path is used and no progress is
	// recorded.
	assert.Empty(t, client.progress)
}

func writeEnvFile(t *testing.T, content string) string {
	t.Helper()
	path := t.TempDir() + "/env"
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func TestPodmanRuntimeEnsureMergesEnvFileOverDeclaredEnvironment(t *testing.T) {
	envFile := writeEnvFile(t, "# generated\nCALDAV_PASSWORD='from-the-file'\nBEARER_TOKEN=bearer-from-file\n")
	client := &fakePodmanClient{}
	rt := newPodmanRuntime(client)

	_, err := rt.Ensure(context.Background(), Spec{
		Name:        "apps-dav-mcp",
		Image:       "ghcr.io/philflowio/dav-mcp:4.1.2",
		Environment: map[string]string{"PORT": "9333", "CALDAV_PASSWORD": "static-default"},
		EnvFile:     envFile,
	})
	require.NoError(t, err)
	require.Len(t, client.created, 1)

	env := client.created[0].Env
	// The file wins: it carries resolved truth and must not be shadowed by a
	// static default of the same name.
	assert.Equal(t, "from-the-file", env["CALDAV_PASSWORD"])
	assert.Equal(t, "bearer-from-file", env["BEARER_TOKEN"])
	// Declared environment survives the merge.
	assert.Equal(t, "9333", env["PORT"])
}

func TestPodmanRuntimeEnsureFailsOnMissingEnvFile(t *testing.T) {
	missing := t.TempDir() + "/absent-env"
	client := &fakePodmanClient{}
	rt := newPodmanRuntime(client)

	_, err := rt.Ensure(context.Background(), Spec{
		Name:    "apps-dav-mcp",
		Image:   "ghcr.io/philflowio/dav-mcp:4.1.2",
		EnvFile: missing,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "read env file")
	// A container created without the file it asked for would start
	// half-configured, so nothing may have been created at all.
	assert.Empty(t, client.created)
}

func TestPodmanRuntimeEnvFileContentsDoNotMoveTheSpecRevision(t *testing.T) {
	envFile := writeEnvFile(t, "CALDAV_PASSWORD=first\n")
	spec := Spec{Name: "apps-dav-mcp", Image: "img", EnvFile: envFile}

	before, err := spec.Revision()
	require.NoError(t, err)

	require.NoError(t, os.WriteFile(envFile, []byte("CALDAV_PASSWORD=rotated\n"), 0o600))
	after, err := spec.Revision()
	require.NoError(t, err)

	// Rotating a credential in the file is not catalog spec drift. The
	// configurator reports the recreate; the renderer must not invent one, or
	// the catalog-update diff would reset nodes on every rotation.
	assert.Equal(t, before, after)

	// The path itself is in the revision: pointing at a different file is a
	// real spec change.
	other := spec
	other.EnvFile = writeEnvFile(t, "CALDAV_PASSWORD=first\n")
	otherRev, err := other.Revision()
	require.NoError(t, err)
	assert.NotEqual(t, before, otherRev)
}

func TestParseEnvFile(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    map[string]string
		wantErr string
	}{
		{
			name:    "comments and blanks ignored",
			content: "# comment\n\nA=1\n  \nB=2\n",
			want:    map[string]string{"A": "1", "B": "2"},
		},
		{
			name:    "single and double quotes stripped",
			content: "A='quoted'\nB=\"double\"\n",
			want:    map[string]string{"A": "quoted", "B": "double"},
		},
		{
			name:    "value containing equals signs",
			content: "TOKEN=abc=def=ghi\n",
			want:    map[string]string{"TOKEN": "abc=def=ghi"},
		},
		{
			name:    "empty value is kept",
			content: "EMPTY=\n",
			want:    map[string]string{"EMPTY": ""},
		},
		{
			name:    "line with no equals is rejected",
			content: "A=1\nNOT_AN_ASSIGNMENT\n",
			wantErr: "line 2: expected KEY=value",
		},
		{
			name:    "empty key is rejected",
			content: "=orphan\n",
			wantErr: "line 1: empty key",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := writeEnvFile(t, tc.content)
			got, err := parseEnvFile(path)
			if tc.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestParseEnvFileMissingFile(t *testing.T) {
	_, err := parseEnvFile(t.TempDir() + "/nope")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "read env file")
}

// TestPodmanRuntimeEnsureCarriesShmSize proves the size survives the trip from
// the runtime-neutral Spec into the create call, which is the only place it can
// take effect.
func TestPodmanRuntimeEnsureCarriesShmSize(t *testing.T) {
	client := &fakePodmanClient{}
	runtime := newPodmanRuntime(client)

	_, err := runtime.Ensure(context.Background(), Spec{
		Name: "apps-authentik-server", Image: "img", ShmSize: 256 << 20,
	})
	require.NoError(t, err)
	require.Len(t, client.created, 1)
	assert.Equal(t, int64(256<<20), client.created[0].ShmSize)
}

// TestShmSizeMovesTheSpecRevision pins that a size change reaches an install
// that already has the container. Ensure recreates on a moved revision and does
// nothing when the revision matches, so a field left out of the hash would leave
// every existing container on the size it was first created with, no matter
// what the catalog later asked for.
func TestShmSizeMovesTheSpecRevision(t *testing.T) {
	base := Spec{Name: "apps-x", Image: "img"}
	before, err := base.Revision()
	require.NoError(t, err)

	raised := base
	raised.ShmSize = 256 << 20
	after, err := raised.Revision()
	require.NoError(t, err)

	assert.NotEqual(t, before, after, "shm size is part of desired state")
}

func TestRuntimeRejectsNegativeShmSize(t *testing.T) {
	client := &fakePodmanClient{}
	runtime := newPodmanRuntime(client)

	_, err := runtime.Ensure(context.Background(), Spec{
		Name: "apps-x", Image: "img", ShmSize: -1,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "shm size must not be negative")
	assert.Empty(t, client.created, "a rejected spec must not create anything")
}

func TestPodmanRuntimeEnsureCarriesStopTimeout(t *testing.T) {
	client := &fakePodmanClient{}
	runtime := newPodmanRuntime(client)

	_, err := runtime.Ensure(context.Background(), Spec{
		Name: "apps-tuwunel", Image: "img", StopTimeout: 120,
	})
	require.NoError(t, err)
	require.Len(t, client.created, 1)
	assert.Equal(t, 120, client.created[0].StopTimeout)
}

func TestPodmanRuntimeEnsureCarriesLogSize(t *testing.T) {
	client := &fakePodmanClient{}
	runtime := newPodmanRuntime(client)

	_, err := runtime.Ensure(context.Background(), Spec{
		Name: "apps-x", Image: "img", LogDriver: DefaultLogDriver, LogSize: 10 << 20,
	})
	require.NoError(t, err)
	require.Len(t, client.created, 1)
	assert.Equal(t, DefaultLogDriver, client.created[0].LogDriver)
	assert.Equal(t, int64(10<<20), client.created[0].LogSize)
}

// TestLogSizeMovesTheSpecRevision pins that the log cap is part of desired
// state. The cap is fixed when the container is created, so a field left out
// of the hash would keep every container created before the cap existed on
// the unbounded log it first got, however long the instance runs.
func TestLogSizeMovesTheSpecRevision(t *testing.T) {
	base := Spec{Name: "apps-x", Image: "img"}
	before, err := base.Revision()
	require.NoError(t, err)

	capped := base
	capped.LogSize = 10 << 20
	after, err := capped.Revision()
	require.NoError(t, err)

	assert.NotEqual(t, before, after, "the log cap is part of desired state")
}

// TestLogDriverMovesTheSpecRevision pins that pinning the driver rolls an
// existing container. The driver is fixed at create time, so a field left out
// of the hash would leave journald containers on the host default forever.
func TestLogDriverMovesTheSpecRevision(t *testing.T) {
	base := Spec{Name: "apps-x", Image: "img", LogSize: 10 << 20}
	before, err := base.Revision()
	require.NoError(t, err)

	pinned := base
	pinned.LogDriver = DefaultLogDriver
	after, err := pinned.Revision()
	require.NoError(t, err)

	assert.NotEqual(t, before, after, "the log driver is part of desired state")
}

// TestStopTimeoutMovesTheSpecRevision pins that a grace change reaches an install
// that already has the container. The grace is fixed when the container is created,
// so a field left out of the hash would leave every existing container on the grace
// it first got, no matter what the catalog later asked for.
func TestStopTimeoutMovesTheSpecRevision(t *testing.T) {
	base := Spec{Name: "apps-x", Image: "img"}
	before, err := base.Revision()
	require.NoError(t, err)

	raised := base
	raised.StopTimeout = 120
	after, err := raised.Revision()
	require.NoError(t, err)

	assert.NotEqual(t, before, after, "stop grace is part of desired state")
}

// TestPodmanRuntimeRemoveStopsBeforeRemoving pins the shutdown a stateful app needs.
// Remove with force=true sends SIGKILL with no grace, so a store flushed on shutdown
// is killed mid-write and comes back corrupt.
func TestPodmanRuntimeRemoveStopsBeforeRemoving(t *testing.T) {
	client := &fakePodmanClient{current: &podman.ContainerDetails{
		Name: "apps-tuwunel", State: "running", Labels: map[string]string{ManagedLabel: "true"},
	}}
	runtime := newPodmanRuntime(client)

	require.NoError(t, runtime.Remove(context.Background(), "apps-tuwunel"))

	// Timeout 0 asks podman for the grace the container was created with, which
	// is the only value that varies per app.
	assert.Equal(t, []string{"stop:0", "remove"}, client.events)
	require.Len(t, client.removeForce, 1)
	assert.False(t, client.removeForce[0], "a graceful stop earns a non-forced remove")
}

// TestPodmanRuntimeRemoveRemovesAnonymousVolumes pins the contract of Issue #132:
// a managed removal asks podman to take the container's anonymous volumes with
// it, on both the graceful and the forced path. Named volumes and bind mounts
// are outside the volumes flag, so declared app data is untouched.
func TestPodmanRuntimeRemoveRemovesAnonymousVolumes(t *testing.T) {
	client := &fakePodmanClient{current: &podman.ContainerDetails{
		Name: "apps-tuwunel", State: "running", Labels: map[string]string{ManagedLabel: "true"},
	}}
	runtime := newPodmanRuntime(client)

	require.NoError(t, runtime.Remove(context.Background(), "apps-tuwunel"))
	require.Len(t, client.removeVolumes, 1)
	assert.True(t, client.removeVolumes[0], "a managed removal must reclaim its anonymous volumes")
}

// TestPodmanRuntimeRemoveForcedAlsoRemovesAnonymousVolumes keeps the forced
// path honest: a container that will not stop is still a managed removal, so it
// still reclaims its anonymous volumes.
func TestPodmanRuntimeRemoveForcedAlsoRemovesAnonymousVolumes(t *testing.T) {
	client := &fakePodmanClient{
		current: &podman.ContainerDetails{
			Name: "apps-tuwunel", State: "running", Labels: map[string]string{ManagedLabel: "true"},
		},
		stopErr: errors.New("stop refused"),
	}
	runtime := newPodmanRuntime(client)

	require.NoError(t, runtime.Remove(context.Background(), "apps-tuwunel"))
	require.Len(t, client.removeVolumes, 1)
	assert.True(t, client.removeVolumes[0])
}

// TestPodmanRuntimeEnsureRemovesAnonymousVolumesOnRecreate pins the recreate
// path: a replaced container takes its anonymous volumes with it, so a spec
// change does not leave an orphan volume behind.
func TestPodmanRuntimeEnsureRemovesAnonymousVolumesOnRecreate(t *testing.T) {
	client := &fakePodmanClient{}
	runtime := newPodmanRuntime(client)
	spec := Spec{Name: "apps-tuwunel", Image: "img"}
	_, err := runtime.Ensure(context.Background(), spec)
	require.NoError(t, err)

	changed := spec
	changed.Image = "img:2"
	_, err = runtime.Ensure(context.Background(), changed)
	require.NoError(t, err)

	require.Len(t, client.removeVolumes, 1)
	assert.True(t, client.removeVolumes[0], "a recreated container must not orphan its anonymous volumes")
}

func TestPodmanRuntimeRemoveForcesWhenTheStopFails(t *testing.T) {
	client := &fakePodmanClient{
		current: &podman.ContainerDetails{
			Name: "apps-tuwunel", State: "running", Labels: map[string]string{ManagedLabel: "true"},
		},
		stopErr: errors.New("stop refused"),
	}
	runtime := newPodmanRuntime(client)

	require.NoError(t, runtime.Remove(context.Background(), "apps-tuwunel"))
	require.Len(t, client.removeForce, 1)
	assert.True(t, client.removeForce[0], "a container that will not stop has to be forced down")
}

func TestPodmanRuntimeEnsureStopsTheContainerItReplaces(t *testing.T) {
	client := &fakePodmanClient{current: &podman.ContainerDetails{
		Name: "apps-tuwunel", State: "running", Labels: map[string]string{ManagedLabel: "true"},
	}}
	runtime := newPodmanRuntime(client)
	spec := Spec{Name: "apps-tuwunel", Image: "img", StopTimeout: 120}
	_, err := runtime.Ensure(context.Background(), spec)
	require.NoError(t, err)

	changed := spec
	changed.Image = "img:2"
	_, err = runtime.Ensure(context.Background(), changed)
	require.NoError(t, err)

	var stopped bool
	for _, event := range client.events {
		if event == "stop:0" {
			stopped = true
			break
		}
	}
	assert.True(t, stopped, "a replaced container is asked to stop, not killed")
}

// TestPodmanRuntimeImageStoreDelegates pins the ImageStore capability the
// image collector runs on: listing reaches the client, a removal reaches the
// client, and a client failure reaches the caller unchanged instead of being
// swallowed.
func TestPodmanRuntimeImageStoreDelegates(t *testing.T) {
	client := &fakePodmanClient{
		images: []podman.Image{
			{ID: "aaa111", RepoTags: []string{"docker.io/library/postgres:18"}, Digest: "sha256:1111", Size: 482},
			{ID: "bbb222", RepoTags: []string{}, Digest: "sha256:2222", Size: 20},
		},
	}
	runtime := newPodmanRuntime(client)

	images, err := runtime.ListImages(context.Background())
	require.NoError(t, err)
	require.Len(t, images, 2)
	assert.Equal(t, "aaa111", images[0].ID)
	assert.Equal(t, []string{"docker.io/library/postgres:18"}, images[0].Tags)
	assert.Equal(t, int64(482), images[0].Size)

	require.NoError(t, runtime.RemoveImage(context.Background(), "docker.io/library/postgres:17"))
	assert.Equal(t, []string{"remove-image"}, client.events)
	assert.Equal(t, []string{"docker.io/library/postgres:17"}, client.removedImages)

	failure := errors.New("image is in use by a container")
	client.removeImageErr = failure
	assert.ErrorIs(t, runtime.RemoveImage(context.Background(), "docker.io/library/postgres:16"), failure)
}

// TestPodmanRuntimeListContainersCarriesTheImage pins the two image fields
// the collector checks before it considers an image for removal.
func TestPodmanRuntimeListContainersCarriesTheImage(t *testing.T) {
	client := &fakePodmanClient{
		listed: []podman.Container{
			{
				ID: "c1", Names: []string{"/apps-authentik-redis"},
				Image: "docker.io/redis:7-alpine", ImageID: "bbb222full",
				Labels: map[string]string{ManagedLabel: "true"},
			},
		},
	}
	runtime := newPodmanRuntime(client)

	infos, err := runtime.ListContainers(context.Background())
	require.NoError(t, err)
	require.Len(t, infos, 1)
	assert.Equal(t, "apps-authentik-redis", infos[0].Name)
	assert.Equal(t, "docker.io/redis:7-alpine", infos[0].Image)
	assert.Equal(t, "bbb222full", infos[0].ImageID)
}
