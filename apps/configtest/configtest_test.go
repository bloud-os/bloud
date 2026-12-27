// SPDX-License-Identifier: AGPL-3.0-only

package configtest

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/pkg/managedfile"
)

// rewriteConfigurator writes its config file on every pass, including a pass
// whose content did not change.
type rewriteConfigurator struct{}

func (rewriteConfigurator) Name() string { return "test-rewrite" }

func (rewriteConfigurator) PreStart(_ context.Context, state *configurator.AppState) (configurator.PreStartResult, error) {
	path := filepath.Join(state.DataPath, "config", "app.conf")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return configurator.NoRestart(), err
	}
	return configurator.NoRestart(), os.WriteFile(path, []byte("same\n"), 0o644)
}

func (rewriteConfigurator) PostStart(context.Context, *configurator.AppState) error {
	return nil
}

// readFirstConfigurator writes its config through managedfile.Write, which
// reads the existing bytes and skips the write when they match.
type readFirstConfigurator struct{}

func (readFirstConfigurator) Name() string { return "test-read-first" }

func (readFirstConfigurator) PreStart(_ context.Context, state *configurator.AppState) (configurator.PreStartResult, error) {
	path := filepath.Join(state.DataPath, "config", "app.conf")
	changed, err := managedfile.Write(path, []byte("same\n"), 0o644)
	return configurator.RestartIf(changed, "config changed"), err
}

func (readFirstConfigurator) PostStart(context.Context, *configurator.AppState) error {
	return nil
}

func testState(dataDir, bloudDataDir string) *configurator.AppState {
	return &configurator.AppState{DataPath: dataDir, BloudDataPath: bloudDataDir}
}

func TestAssertPreStartLeavesTreeUnchangedRejectsRewrittenFile(t *testing.T) {
	tc := Case{
		Node:  "test-rewrite",
		Cfg:   rewriteConfigurator{},
		State: testState,
	}
	if err := preStartLeavesTreeUnchanged(t, tc); err == nil {
		t.Fatal("AssertPreStartLeavesTreeUnchanged accepted a configurator that rewrites an unchanged file on the second pass")
	}
}

func TestAssertPreStartLeavesTreeUnchangedAcceptsReadFirstConfigurator(t *testing.T) {
	tc := Case{
		Node:  "test-read-first",
		Cfg:   readFirstConfigurator{},
		State: testState,
	}
	if err := preStartLeavesTreeUnchanged(t, tc); err != nil {
		t.Fatalf("AssertPreStartLeavesTreeUnchanged rejected a read-first configurator: %v", err)
	}
}
