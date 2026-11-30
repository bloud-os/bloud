// SPDX-License-Identifier: AGPL-3.0-only

package cinny

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/bloud-os/bloud/pkg/bindings"
	"github.com/bloud-os/bloud/pkg/configurator"
)

// quietConfigurator builds the configurator with a logger that writes nowhere.
func quietConfigurator() *Configurator {
	return NewConfigurator(0, configurator.Deps{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
}

// stateWithHomeserver wires the binding the way the orchestrator does: the binding
// names the provider app, and the public address comes from the instance's own
// address, because that is what a browser can reach.
func stateWithHomeserver(t *testing.T, publicBase string) *configurator.AppState {
	t.Helper()
	return &configurator.AppState{
		DataPath:       t.TempDir(),
		PrimaryBaseURL: func() string { return publicBase },
		Integrations: bindings.Integrations{
			MatrixHomeservers: []bindings.MatrixHomeserverBinding{{
				ProviderRef: bindings.ProviderRef{
					Kind:      bindings.ProviderKindApp,
					App:       "tuwunel",
					Installed: true,
				},
			}},
		},
	}
}

func readWrittenConfig(t *testing.T, state *configurator.AppState) clientConfig {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(state.DataPath, configFileName))
	if err != nil {
		t.Fatalf("the configurator wrote no %s: %v", configFileName, err)
	}
	var cfg clientConfig
	if err := json.Unmarshal(body, &cfg); err != nil {
		t.Fatalf("the file written is not the JSON the client reads: %v", err)
	}
	return cfg
}

// TestPreStartNamesTheInstalledHomeserver is the whole reason this configurator
// exists: the person must not type an address Bloud already knows.
func TestPreStartNamesTheInstalledHomeserver(t *testing.T) {
	state := stateWithHomeserver(t, "https://bloud.example.com")

	if _, err := quietConfigurator().PreStart(context.Background(), state); err != nil {
		t.Fatalf("PreStart: %v", err)
	}
	cfg := readWrittenConfig(t, state)
	if len(cfg.HomeserverList) != 1 || cfg.HomeserverList[0] != "tuwunel.bloud.example.com" {
		t.Errorf("homeserverList = %v, want the one installed server named without a scheme", cfg.HomeserverList)
	}
	if cfg.DefaultHomeserver != 0 {
		t.Errorf("defaultHomeserver = %d, want 0: the client must open on the list, not on an index it does not have", cfg.DefaultHomeserver)
	}
	if cfg.AllowCustomHomeservers {
		t.Error("allowCustomHomeservers is on, so the client can be pointed at a server Bloud did not install")
	}
}

// TestPreStartKeepsAPortOnTheServerName covers a homeserver reached on a port of
// its own. A Matrix server name carries its port, and dropping it sends the client
// to a host that answers on 443 with something else.
func TestPreStartKeepsAPortOnTheServerName(t *testing.T) {
	state := stateWithHomeserver(t, "https://bloud.example.com:8443")

	if _, err := quietConfigurator().PreStart(context.Background(), state); err != nil {
		t.Fatalf("PreStart: %v", err)
	}
	if got := readWrittenConfig(t, state).HomeserverList; len(got) != 1 || got[0] != "tuwunel.bloud.example.com:8443" {
		t.Errorf("homeserverList = %v, want the host and its port", got)
	}
}

// TestPreStartWritesNoServerWithNoHomeserver keeps "nothing installed" visible as
// an empty list rather than as a public homeserver nobody chose.
func TestPreStartWritesNoServerWithNoHomeserver(t *testing.T) {
	state := &configurator.AppState{DataPath: t.TempDir()}

	if _, err := quietConfigurator().PreStart(context.Background(), state); err != nil {
		t.Fatalf("PreStart: %v", err)
	}
	if got := readWrittenConfig(t, state).HomeserverList; len(got) != 0 {
		t.Errorf("homeserverList = %v, want empty", got)
	}
}

// TestPreStartIsIdempotent is invariant 2: the resync runs this phase on every
// pass, so a steady state must rewrite nothing.
func TestPreStartIsIdempotent(t *testing.T) {
	state := stateWithHomeserver(t, "https://bloud.example.com")
	c := quietConfigurator()

	first, err := c.PreStart(context.Background(), state)
	if err != nil {
		t.Fatalf("first PreStart: %v", err)
	}
	second, err := c.PreStart(context.Background(), state)
	if err != nil {
		t.Fatalf("second PreStart: %v", err)
	}
	if first.RestartNeeded || second.RestartNeeded {
		t.Error("a static file the browser fetches cannot need a container restart")
	}
}
