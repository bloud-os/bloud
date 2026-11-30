// SPDX-License-Identifier: AGPL-3.0-only

// Package cinny configures Cinny, a Matrix web client, as a Bloud app.
//
// The container is a static nginx bundle, and the configurator runs in host-agent,
// not inside it. What it produces is the one file the bundle reads at boot:
// `config.json`, mounted read-only over the copy baked into the image. That file is
// why this app has a configurator at all. The image ships a list of public
// homeservers and opens on one of them, and the server a person signs into here is
// this instance's. Asking them to type an address that Bloud already knows is the
// thing this app exists to avoid.
package cinny

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"path/filepath"

	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/pkg/managedfile"
)

const (
	appName  = "cinny"
	nodeName = "apps-cinny"

	// configFileName is the file the bundle fetches from its own origin at boot.
	// metadata.yaml mounts it at the same name inside the served tree.
	configFileName = "config.json"

	// defaultPort is the app's port, the number Traefik dials and metadata.yaml
	// publishes. The two must stay the same value, and the conformance harness
	// checks it.
	defaultPort = 8282
)

// Configurator writes the client configuration the container serves.
type Configurator struct {
	logger *slog.Logger
}

// NewConfigurator builds the node's configurator.
func NewConfigurator(_ int, deps configurator.Deps) *Configurator {
	return &Configurator{logger: configurator.AppLogger(deps.Logger, appName)}
}

// Name returns the graph node this configurator owns.
func (c *Configurator) Name() string { return nodeName }

// Port reports the app's port, which this node publishes.
func (c *Configurator) Port() int { return defaultPort }

// PreStart writes config.json.
//
// No restart follows a change. nginx serves this file as a static asset, so the
// browser picks up new bytes on its next load, and recreating the container to
// notice that would drop every open session for nothing.
func (c *Configurator) PreStart(_ context.Context, state *configurator.AppState) (configurator.PreStartResult, error) {
	server, ok := homeserverName(state)
	if !ok {
		// The contract is required, so an install reaches here only when the
		// homeserver was removed after Cinny went in. The client still loads and
		// says it has no server; that is a truer page than pointing it at a
		// public server nobody chose.
		c.logger.Warn("no Matrix homeserver is installed; Cinny has no server to point at")
	}

	body, err := renderConfig(server, ok)
	if err != nil {
		return configurator.NoRestart(), err
	}
	path := filepath.Join(state.DataPath, configFileName)
	changed, err := managedfile.Write(path, body, managedfile.ModeSharedConfig)
	if err != nil {
		return configurator.NoRestart(), fmt.Errorf("writing the %s configuration: %w", appName, err)
	}
	if changed {
		c.logger.Info("wrote the Cinny configuration", "homeserver", server, "configured", ok)
	}
	return configurator.NoRestart(), nil
}

// PostStart does nothing. The container serves static files, so there is no API
// to prove and no account to mint.
func (c *Configurator) PostStart(_ context.Context, _ *configurator.AppState) error { return nil }

// homeserverName returns the Matrix server name Cinny should open on, from the
// first installed `matrixHomeserver` provider.
//
// The address is the provider's public URL and not the binding's container
// address, because the browser dials it. `BaseURL` on the binding answers how a
// container reaches the provider, and a person's browser is not one.
func homeserverName(state *configurator.AppState) (string, bool) {
	if state == nil {
		return "", false
	}
	for _, b := range state.Integrations.MatrixHomeservers {
		if !b.Installed {
			continue
		}
		if name := serverNameOf(state.AppExternalURL(b.App)); name != "" {
			return name, true
		}
	}
	return "", false
}

// serverNameOf turns a homeserver address into the server name a Matrix client
// types. That is the host, and the port only when the address carries one: a
// server name is a DNS identity plus an optional port, not a URL, and the client
// does its own discovery from it.
func serverNameOf(baseURL string) string {
	u, err := url.Parse(baseURL)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	return u.Host
}

// clientConfig is Cinny's config.json. Every key upstream documents is carried,
// because the client reads the file whole and a missing key is a missing feature
// rather than a default.
type clientConfig struct {
	// DefaultHomeserver indexes HomeserverList, and Cinny opens on it.
	DefaultHomeserver int `json:"defaultHomeserver"`
	// HomeserverList is what the sign-in screen offers. One entry is a client
	// with no choice to make, which is the point.
	HomeserverList []string `json:"homeserverList"`
	// AllowCustomHomeservers is off: the address is Bloud's to know.
	AllowCustomHomeservers bool `json:"allowCustomHomeservers"`
	// FeaturedCommunities is the public explore panel. It lists other people's
	// servers, and an instance whose client advertises them invites a person to
	// post where nobody can read them.
	FeaturedCommunities featuredCommunities `json:"featuredCommunities"`
	// HashRouter stays as upstream ships it: Bloud routes the whole origin.
	HashRouter hashRouter `json:"hashRouter"`
}

type featuredCommunities struct {
	OpenAsDefault bool     `json:"openAsDefault"`
	Spaces        []string `json:"spaces"`
	Rooms         []string `json:"rooms"`
	Servers       []string `json:"servers"`
}

type hashRouter struct {
	Enabled  bool   `json:"enabled"`
	Basename string `json:"basename"`
}

// renderConfig builds the file body. With no server to name the list is empty
// rather than defaulted, so the client shows its own "no server" state instead of
// offering a public homeserver nobody chose.
func renderConfig(server string, ok bool) ([]byte, error) {
	cfg := clientConfig{
		DefaultHomeserver:      0,
		HomeserverList:         []string{},
		AllowCustomHomeservers: false,
		FeaturedCommunities:    featuredCommunities{OpenAsDefault: false, Spaces: []string{}, Rooms: []string{}, Servers: []string{}},
		HashRouter:             hashRouter{Enabled: false, Basename: "/"},
	}
	if ok {
		cfg.HomeserverList = []string{server}
	}
	body, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("rendering the %s configuration: %w", appName, err)
	}
	return append(body, '\n'), nil
}
