// SPDX-License-Identifier: AGPL-3.0-only

// Package mcpwrapper owns the shared half of a single-container MCP wrapper:
// mint the bearer, render and write the generated config file, and prove the
// server is serving. The app supplies the app-specific half in a Config: where
// the file lives, how its bytes are rendered, and how readiness is probed.
//
// A wrapper is not a browser and cannot join the identity provider, so it
// consumes another app's contract for its target credential, and publishes its
// own bearer under the `mcp` contract in return. The bearer is the one piece of
// shared state this package owns: it mints one on the first pass, stores it,
// and reuses it afterwards, so a restart does not invalidate the namespace a
// harness registered.
package mcpwrapper

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/bloud-os/bloud/pkg/appclient"
	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/pkg/managedfile"
)

// Config declares the app-specific half of one MCP wrapper.
type Config struct {
	App         string
	Node        string
	DefaultPort int

	// TokenKey is the secret name the `mcp` contract publishes: the bearer a
	// harness presents.
	TokenKey string

	// Mode is the file mode the generated config is written with.
	Mode os.FileMode

	// Path returns the config file path for a state.
	Path func(state *configurator.AppState) string

	// Prepare runs before the write, for directories the image must own. It
	// may be nil when the write needs no directory work.
	Prepare func(state *configurator.AppState) error

	// Render builds the file bytes from the state and the minted bearer. The
	// app resolves its own bindings inside this function.
	Render func(state *configurator.AppState, bearer string) (string, error)

	// Probe verifies the server is serving. It receives the app client and the
	// current bearer. Use mcp.Probe for the streamable-HTTP handshake; a
	// wrapper whose readiness is a plain liveness route supplies its own.
	Probe func(ctx context.Context, cl *appclient.Client, bearer string) error
}

// appProbe is the shared probe client of a wrapper and a gate: the app client
// that dials the published port and the bearer lookup from the secret store.
type appProbe struct {
	app     string
	port    int
	secrets configurator.AppSecretsProvider
	api     *appclient.Client
	baseURL string // test seam
}

func newAppProbe(app string, port int, deps configurator.Deps) *appProbe {
	p := &appProbe{app: app, port: port, secrets: deps.Secrets}
	if deps.HTTP != nil {
		p.api = deps.HTTP.New(appclient.Spec{Name: app, BaseURLFn: func() string {
			if p.baseURL != "" {
				return p.baseURL
			}
			return fmt.Sprintf("http://localhost:%d", p.port)
		}})
	}
	return p
}

func (p *appProbe) bearer(tokenKey string) string {
	if p.secrets == nil {
		return ""
	}
	return p.secrets.GetAppSecret(p.app, tokenKey)
}

// postStartMarker records that the probe passed for the current generated
// config. A later pass with the same config skips the probe; PreStart clears it
// whenever it rewrites the config, so the recreated container is probed again.
const postStartMarker = ".poststart-converged"

func postStartMarkerPath(state *configurator.AppState) string {
	if state == nil || state.DataPath == "" {
		return ""
	}
	return filepath.Join(state.DataPath, "config", postStartMarker)
}

func postStartConverged(path string) bool {
	if path == "" {
		return false
	}
	_, err := os.Stat(path)
	return err == nil
}

func markPostStartConverged(path string) error {
	if path == "" {
		return nil
	}
	_, err := managedfile.Write(path, []byte("converged\n"), managedfile.ModeHostOnly)
	return err
}

func clearPostStartConverged(path string) {
	if path == "" {
		return
	}
	_ = os.Remove(path)
}

// Wrapper implements configurator.NodeLifecycle and configurator.PortReporter
// for a single-container MCP wrapper.
type Wrapper struct {
	cfg  Config
	port int
	*appProbe
	logger *slog.Logger
}

// New builds the wrapper from host Deps and the app's Config.
func New(port int, deps configurator.Deps, cfg Config) *Wrapper {
	if port == 0 {
		port = cfg.DefaultPort
	}
	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Wrapper{
		cfg:      cfg,
		port:     port,
		appProbe: newAppProbe(cfg.App, port, deps),
		logger:   logger.With("app", cfg.App),
	}
}

// SetBaseURL points the API client at a fixed address (test seam).
func (w *Wrapper) SetBaseURL(u string) { w.baseURL = u }

// Name returns the graph node this wrapper owns.
func (w *Wrapper) Name() string { return w.cfg.Node }

// Port returns the app port this wrapper was constructed with.
func (w *Wrapper) Port() int { return w.port }

// PreStart mints the bearer, renders the config, and writes it. It reports a
// recreate only when the bytes changed, so a steady-state pass is a read-only
// diff that disturbs nothing.
func (w *Wrapper) PreStart(_ context.Context, state *configurator.AppState) (configurator.PreStartResult, error) {
	bearer, minted, err := configurator.EnsureSecret(w.secrets, w.cfg.App, w.cfg.TokenKey, 32, "MCP bearer")
	if err != nil {
		return configurator.NoRestart(), err
	}
	if minted {
		w.logger.Info("generated the " + w.cfg.App + " MCP bearer")
	}

	content, err := w.cfg.Render(state, bearer)
	if err != nil {
		return configurator.NoRestart(), err
	}

	if w.cfg.Prepare != nil {
		if err := w.cfg.Prepare(state); err != nil {
			return configurator.NoRestart(), err
		}
	}

	path := w.cfg.Path(state)
	changed, err := managedfile.Write(path, []byte(content), w.cfg.Mode)
	if err != nil {
		return configurator.NoRestart(), fmt.Errorf("writing %s config: %w", w.cfg.App, err)
	}
	if !changed {
		return configurator.NoRestart(), nil
	}
	clearPostStartConverged(postStartMarkerPath(state))
	w.logger.Info("wrote "+w.cfg.App+" config", "path", path, "bearer", bearer != "")
	return configurator.MustRestart(w.cfg.App + " config rewritten"), nil
}

// PostStart proves the server is serving through the app's declared probe. A
// probe that already passed for the current generated config is not repeated on
// later reconciliation passes; PreStart clears the record when the config changes.
func (w *Wrapper) PostStart(ctx context.Context, state *configurator.AppState) error {
	if w.api == nil {
		return nil
	}
	marker := postStartMarkerPath(state)
	if postStartConverged(marker) {
		return nil
	}
	if err := w.cfg.Probe(ctx, w.api, w.bearer(w.cfg.TokenKey)); err != nil {
		return fmt.Errorf("waiting for the %s server: %w", w.cfg.App, err)
	}
	if err := markPostStartConverged(marker); err != nil {
		return fmt.Errorf("recording %s PostStart convergence: %w", w.cfg.App, err)
	}
	w.logger.Info(w.cfg.App + " is serving MCP")
	return nil
}
