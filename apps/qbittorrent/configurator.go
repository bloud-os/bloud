// SPDX-License-Identifier: AGPL-3.0-only

package qbittorrent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/bloud-os/bloud/pkg/appclient"
	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/pkg/managedfile"
)

const appName = "qbittorrent"

// webUIPort is the port the WebUI listens on inside the container, published
// 1:1 on the host. It appears in three places that must agree:
//
//   - metadata.yaml's WEBUI_PORT env: LSIO's init runs
//     `qbittorrent-nox --webui-port=${WEBUI_PORT}`, and --webui-port overwrites
//     WebUI\Port in the conf file;
//   - the conf key WebUI\Port below, which is what the app itself persists;
//   - metadata.yaml's published host port, which Traefik routes to.
const webUIPort = 8081

// confRelPath is qBittorrent's conf file relative to the app's data directory
// (mounted at /config).
var confRelPath = filepath.Join("config", "qBittorrent", "qBittorrent.conf")

// The conf file's INI sections.
const (
	legalNoticeSection = "LegalNotice"
	preferencesSection = "Preferences"
)

// queueingConfigKey is the per-app config key the operator sets: Bloud's
// first reference app config declaration (metadata.yaml `config:`). The
// effective value lands in the conf key below.
const queueingConfigKey = "queueing_enabled"

// queueingConfKey is the [Preferences] key that carries queueing_enabled.
// Bloud is its only writer: the key is never a static entry of
// managedPreferences, because its value depends on the operator's config.
const queueingConfKey = `Queueing\QueueingEnabled`

// queueingEnabled reports the desired queueing_enabled value: the config
// value when the operator set it to a bool, the schema default (true)
// otherwise.
func queueingEnabled(state *configurator.AppState) bool {
	if v, ok := state.Config[queueingConfigKey].(bool); ok {
		return v
	}
	return true
}

// legalNoticeKeys accepts qBittorrent's first-run notice so no interactive
// prompt can stall a container the operator cannot attach to.
var legalNoticeKeys = map[string]string{
	"Accepted": "true",
}

// managedPreferences are the [Preferences] keys Bloud owns. qBittorrent owns
// this file (it rewrites it on a dirty timer and preserves the keys it does not
// know), so only these keys are ever merged in; every other key the user or
// the app wrote keeps its value.
//
// These particular keys are what make the WebUI usable behind forward-auth:
// qBittorrent has no external/header auth mode, so its own login is disabled
// for the proxy subnet and Traefik's forward-auth becomes the only gate.
var managedPreferences = map[string]string{
	// Bloud's downloads layout (mounted at /downloads).
	"Downloads\\SavePath": "/downloads/",
	"Downloads\\TempPath": "/downloads/incomplete/",
	// UPnP would punch its own port mappings through the VM's NAT; the peer
	// port is published explicitly instead.
	"Connection\\UPnP": "false",
	// Listen on every interface inside the container; the host port is what
	// decides reachability.
	"WebUI\\Address": "*",
	"WebUI\\Port":    fmt.Sprintf("%d", webUIPort),
	// Accept any Host header: Traefik preserves the browser's
	// `Host: qbittorrent.localhost:8080`, which is never the container's own
	// listen port, and HostHeaderValidation would 401 every such request.
	// Bloud routes by host in Traefik anyway.
	"WebUI\\ServerDomains":        "*",
	"WebUI\\HostHeaderValidation": "false",
	// Auth bypass for the proxy: the subnet whitelist is evaluated against the
	// connecting address, and every request arrives from the docker network /
	// host gateway. A single CIDR keeps the serialised value stable, so an
	// exact string comparison never flaps (which would recreate the container
	// every reconciliation).
	"WebUI\\AuthSubnetWhitelistEnabled": "true",
	"WebUI\\AuthSubnetWhitelist":        "0.0.0.0/0",
	// Loopback is inside the same trust boundary as the proxy subnet: nothing
	// but Bloud's own routing can reach this WebUI, so localhost stays
	// authentication-free too rather than leaving a second gate that behaves
	// differently from the one the proxy sees.
	"WebUI\\LocalHostAuth": "false",
}

type Configurator struct {
	configurator.Base
	api *appclient.Client

	logger *slog.Logger

	// pollInterval is the cadence of PostStart's verification wait: 2s in
	// production, a few milliseconds in tests.
	pollInterval time.Duration
}

// nodeName is this app's graph node and container name; see NodeLifecycle.Name.
const nodeName = "apps-qbittorrent"

// NewConfigurator creates a new qBittorrent configurator from the host Deps.
func NewConfigurator(port int, deps configurator.Deps) *Configurator {
	c := &Configurator{
		Base:         configurator.NewBase(port, webUIPort, nodeName),
		logger:       configurator.AppLogger(deps.Logger, appName),
		pollInterval: 2 * time.Second,
	}
	if deps.HTTP != nil {
		c.api = deps.HTTP.New(appclient.Spec{
			Name:      appName,
			BaseURLFn: c.BaseURLFn(),
		})
	}
	return c
}

// PreStart creates the directories the container mounts and merges Bloud's keys
// into qBittorrent's conf file before the container reads it at boot.
//
// It reports changed=true only when the conf file's content actually changed:
// qBittorrent rewrites the file itself, so a merge that adds nothing must not
// bounce the container. Directory creation never counts as a change.
func (c *Configurator) PreStart(_ context.Context, state *configurator.AppState) (configurator.PreStartResult, error) {
	dirs := []string{
		filepath.Join(state.DataPath, "config", "qBittorrent"),
		filepath.Join(state.BloudDataPath, "downloads"),
		filepath.Join(state.BloudDataPath, "downloads", "incomplete"),
	}
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return configurator.NoRestart(), fmt.Errorf("qbittorrent: create directory %s: %w", dir, err)
		}
	}
	confPath := filepath.Join(state.DataPath, confRelPath)
	if err := ensureContainerWritable(state, confPath); err != nil {
		return configurator.NoRestart(), err
	}

	conf, err := configurator.LoadINI(confPath)
	if err != nil {
		return configurator.NoRestart(), fmt.Errorf("qbittorrent: load %s: %w", confPath, err)
	}

	noticesChanged := conf.EnsureKeys(legalNoticeSection, legalNoticeKeys)
	prefs := maps.Clone(managedPreferences)
	prefs[queueingConfKey] = strconv.FormatBool(queueingEnabled(state))
	prefsChanged := conf.EnsureKeys(preferencesSection, prefs)
	if !noticesChanged && !prefsChanged {
		return configurator.NoRestart(), nil
	}

	// The container may have taken the conf file over: rootless podman maps
	// the container's `abc` user to a host subuid the agent is neither owner
	// nor group member of, and qBittorrent rewrites the file on its own dirty
	// timer. A file the agent does not own cannot be truncated in place, but
	// the directory is world-writable, so unlinking is allowed: remove the
	// stale file and let Save create a fresh one the agent owns. The running
	// process keeps its open file descriptor, and the RestartNeeded this pass
	// reports recreates the container on the new file.
	if _, err := os.Stat(confPath); err == nil && !hostWritable(confPath) {
		if err := os.Remove(confPath); err != nil {
			return configurator.NoRestart(), fmt.Errorf("qbittorrent: replace %s: %w", confPath, err)
		}
	}

	if err := conf.Save(confPath); err != nil {
		return configurator.NoRestart(), fmt.Errorf("qbittorrent: save %s: %w", confPath, err)
	}
	// Save creates with the process umask; open the file to the container's
	// uid so qBittorrent can rewrite it on its own timer again.
	if err := managedfile.EnsureWritable(confPath, 0o666); err != nil {
		return configurator.NoRestart(), fmt.Errorf("qbittorrent: make %s writable: %w", confPath, err)
	}
	return configurator.MustRestart("qBittorrent managed INI keys rewritten"), nil
}

// ensureContainerWritable opens the paths the container mounts up for the
// container's uid. The container runs as LSIO's `abc` (PUID=1000), a host
// subuid under rootless podman that the host agent is neither owner nor group
// member of, and its init chowns what it mounts. Two places have to be
// opened up. Neither matters on the first install:
//
//   - The conf file. /config is chowned to abc at every start, so after the
//     first boot the merge below (pkg/configurator.INIFile.Save rewrites the
//     file in place via os.Create) fails with EACCES the moment a managed
//     key drifts, and a PreStart failure is terminal for the node, which
//     would leave the WebUI auth bypass un-repairable by Bloud. The
//     directory needs write too, for a conf file that does not exist yet.
//   - The downloads tree. This container's init chowns /downloads
//     non-recursively and only when it is a mount point, so the
//     subdirectory Bloud pre-creates for Downloads\TempPath
//     (/downloads/incomplete) stays owned by the host agent at 0755 and
//     qBittorrent cannot write it.
//
// 0777, not the sticky 1777: abc has to be able to replace and unlink files
// Bloud or the operator owns. A path a container has already taken over
// cannot be chmodded from the host at all (EPERM against a subordinate
// uid), so the mode is applied only where it is still missing: see
// pkg/managedfile.EnsureWritable.
func ensureContainerWritable(state *configurator.AppState, confPath string) error {
	configDir := filepath.Join(state.DataPath, "config")
	if err := managedfile.EnsureWritable(configDir, 0o777); err != nil {
		return fmt.Errorf("qbittorrent: make %s writable: %w", configDir, err)
	}
	confDir := filepath.Dir(confPath)
	if err := managedfile.EnsureWritable(confDir, 0o777); err != nil {
		return fmt.Errorf("qbittorrent: make %s writable: %w", confDir, err)
	}
	if _, err := os.Stat(confPath); err == nil {
		if err := managedfile.EnsureWritable(confPath, 0o666); err != nil {
			return fmt.Errorf("qbittorrent: make %s writable: %w", confPath, err)
		}
	}
	for _, dir := range []string{
		filepath.Join(state.BloudDataPath, "downloads"),
		filepath.Join(state.BloudDataPath, "downloads", "incomplete"),
	} {
		if err := managedfile.EnsureWritable(dir, 0o777); err != nil {
			return fmt.Errorf("qbittorrent: make %s writable: %w", dir, err)
		}
	}
	return nil
}

// hostWritable reports whether the host agent can truncate path for writing:
// a file it owns and can still write, and nothing else. The case that
// matters is a container-owned file: rootless podman maps the container's uid
// to a host subuid the agent is not owner or group member of, and the app's
// own umask leaves no write bit for anyone else.
func hostWritable(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Uid == uint32(os.Getuid()) && info.Mode().Perm()&0o200 != 0
}

// PostStart verifies through qBittorrent's own API that the WebUI accepts
// unauthenticated requests from the proxy, and that the app's effective
// queueing_enabled matches the configured value. Called on every
// reconciliation, so it converges rather than acting once.
func (c *Configurator) PostStart(ctx context.Context, state *configurator.AppState) error {
	if err := c.waitWebUIReachable(ctx); err != nil {
		return fmt.Errorf("qbittorrent: WebUI auth bypass is not in effect: %w", err)
	}
	if err := c.verifyQueueingEnabled(ctx, state); err != nil {
		return err
	}
	return nil
}

// verifyQueueingEnabled converges the app's effective queueing_enabled with
// the configured value, through the app's own API. The app's own report is
// the only honest answer: the conf file can be rewritten by the app itself
// between two Bloud passes.
//
// A mismatch is applied through POST /api/v2/app/preferences before it is
// reported: qBittorrent owns the conf file (it rewrites it on a dirty timer
// and on shutdown, and the recreate a changed conf asks for lets the dying
// process overwrite the merge before the new container reads it), so the
// conf merge alone cannot move a running app. The preferences API is the
// channel the app itself persists through. Only a mismatch that survives the
// application is an error.
func (c *Configurator) verifyQueueingEnabled(ctx context.Context, state *configurator.AppState) error {
	want := queueingEnabled(state)
	got, err := c.readQueueingEnabled(ctx)
	if err != nil {
		return err
	}
	if got == nil || *got != want {
		if err := c.applyQueueingEnabled(ctx, want); err != nil {
			return err
		}
		got, err = c.readQueueingEnabled(ctx)
		if err != nil {
			return err
		}
	}
	if got == nil {
		return errors.New("qbittorrent: /api/v2/app/preferences has no queueing_enabled field")
	}
	if *got != want {
		return fmt.Errorf("qbittorrent: queueing_enabled mismatch: expected %v, app reports %v",
			want, *got)
	}
	return nil
}

// readQueueingEnabled reports the app's effective queueing_enabled, or nil
// when the preferences response carries no such field.
func (c *Configurator) readQueueingEnabled(ctx context.Context) (*bool, error) {
	body, err := c.api.GET("/api/v2/app/preferences").
		Anonymous().
		OK(http.StatusOK).
		WithRetry(versionWaitPolicy(c.pollInterval)).
		Do(ctx)
	if err != nil {
		return nil, fmt.Errorf("qbittorrent: read /api/v2/app/preferences: %w", err)
	}
	var prefs struct {
		QueueingEnabled *bool `json:"queueing_enabled"`
	}
	if err := json.Unmarshal(body, &prefs); err != nil {
		return nil, fmt.Errorf("qbittorrent: decode /api/v2/app/preferences: %w", err)
	}
	return prefs.QueueingEnabled, nil
}

// applyQueueingEnabled writes the value through the app's own preferences
// API. The body is the form field `json` the API expects, as qBittorrent's
// own WebUI sends it.
func (c *Configurator) applyQueueingEnabled(ctx context.Context, want bool) error {
	form := url.Values{"json": {fmt.Sprintf(`{"queueing_enabled":%s}`, strconv.FormatBool(want))}}
	if err := c.api.POST("/api/v2/app/setPreferences").
		Anonymous().
		Form(form).
		OK(http.StatusOK).
		Exec(ctx); err != nil {
		return fmt.Errorf("qbittorrent: apply queueing_enabled=%v: %w", want, err)
	}
	return nil
}

// waitWebUIReachable polls GET /api/v2/app/version until it answers 200.
//
// That endpoint is the honest test of the auth bypass: it returns 403 while the
// requesting address is not whitelisted, and 200 only once PreStart's whitelist
// (and its LocalHostAuth counterpart) is what the running process actually
// loaded. Without it the node could go healthy while every proxied request is
// rejected with 403.
func (c *Configurator) waitWebUIReachable(ctx context.Context) error {
	return c.api.GET("/api/v2/app/version").
		Anonymous().
		Wait(appclient.StatusIs(http.StatusOK)).
		WithRetry(versionWaitPolicy(c.pollInterval)).
		Do(ctx)
}

// versionWaitPolicy bounds the WebUI verification poll. The cadence is constant
// (MaxInterval pins the factor-clamped backoff) and the attempt cap keeps the
// wait inside the orchestrator's 150s PostStart budget: ~60s at the 2s
// production interval.
func versionWaitPolicy(iv time.Duration) appclient.RetryPolicy {
	if iv <= 0 {
		iv = 2 * time.Second
	}
	return appclient.RetryPolicy{MaxAttempts: 30, Initial: iv, MaxInterval: iv}
}
