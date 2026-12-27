// SPDX-License-Identifier: AGPL-3.0-only

package configtest

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/bloud-os/bloud/pkg/appclient"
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

// postStartNoopConfigurator changes nothing on either PostStart pass.
type postStartNoopConfigurator struct{}

func (postStartNoopConfigurator) Name() string { return "test-poststart-noop" }

func (postStartNoopConfigurator) PreStart(context.Context, *configurator.AppState) (configurator.PreStartResult, error) {
	return configurator.NoRestart(), nil
}

func (postStartNoopConfigurator) PostStart(context.Context, *configurator.AppState) error {
	return nil
}

// postStartRewriteConfigurator writes its state file on every PostStart pass,
// including a pass whose bytes did not change.
type postStartRewriteConfigurator struct{}

func (postStartRewriteConfigurator) Name() string { return "test-poststart-rewrite" }

func (postStartRewriteConfigurator) PreStart(context.Context, *configurator.AppState) (configurator.PreStartResult, error) {
	return configurator.NoRestart(), nil
}

func (postStartRewriteConfigurator) PostStart(_ context.Context, state *configurator.AppState) error {
	path := filepath.Join(state.DataPath, "config", "state.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte("same\n"), 0o644)
}

func TestAssertPostStartIdempotentRejectsRewrittenFile(t *testing.T) {
	tc := Case{
		Node:  "test-poststart-rewrite",
		Cfg:   postStartRewriteConfigurator{},
		State: testState,
	}
	if err := postStartIdempotent(t, tc); err == nil {
		t.Fatal("AssertPostStartIdempotent accepted a configurator that rewrites an unchanged file on the second pass")
	}
}

func TestAssertPostStartIdempotentAcceptsConvergedConfigurator(t *testing.T) {
	tc := Case{
		Node:  "test-poststart-noop",
		Cfg:   postStartNoopConfigurator{},
		State: testState,
	}
	if err := postStartIdempotent(t, tc); err != nil {
		t.Fatalf("AssertPostStartIdempotent rejected a convergent configurator: %v", err)
	}
}

// postStartCallingConfigurator calls the app's HTTP API on every PostStart
// pass, which is the non-idempotent network behaviour the assertion rejects.
type postStartCallingConfigurator struct {
	cl *appclient.Client
}

func (c postStartCallingConfigurator) Name() string { return "test-poststart-calling" }

func (c postStartCallingConfigurator) PreStart(context.Context, *configurator.AppState) (configurator.PreStartResult, error) {
	return configurator.NoRestart(), nil
}

func (c postStartCallingConfigurator) PostStart(ctx context.Context, _ *configurator.AppState) error {
	_, err := c.cl.GET("/state").Do(ctx)
	return err
}

func TestAssertPostStartIdempotentRejectsSecondCall(t *testing.T) {
	configurator.MustRegisterFactory("test-poststart-calling", func(deps configurator.Deps) configurator.NodeLifecycle {
		return postStartCallingConfigurator{cl: deps.HTTP.New(appclient.Spec{Name: "test", BaseURL: "http://app.localhost:8080"})}
	})
	tc := Case{
		Node:  "test-poststart-calling",
		State: testState,
	}
	if err := postStartIdempotent(t, tc); err == nil {
		t.Fatal("AssertPostStartIdempotent accepted a configurator whose second PostStart called the app API")
	}
}

// postStartExecConfigurator invokes the container runtime on every PostStart
// pass, which is the non-idempotent runtime behaviour the assertion rejects.
type postStartExecConfigurator struct {
	exec configurator.ExecFunc
}

func (c postStartExecConfigurator) Name() string { return "test-poststart-exec" }

func (c postStartExecConfigurator) PreStart(context.Context, *configurator.AppState) (configurator.PreStartResult, error) {
	return configurator.NoRestart(), nil
}

func (c postStartExecConfigurator) PostStart(ctx context.Context, _ *configurator.AppState) error {
	_, err := c.exec(ctx, "apps-test", nil, []string{"true"})
	return err
}

func TestAssertPostStartIdempotentRejectsSecondExec(t *testing.T) {
	configurator.MustRegisterFactory("test-poststart-exec", func(deps configurator.Deps) configurator.NodeLifecycle {
		return postStartExecConfigurator{exec: deps.Runtime.Exec}
	})
	tc := Case{
		Node:  "test-poststart-exec",
		State: testState,
	}
	if err := postStartIdempotent(t, tc); err == nil {
		t.Fatal("AssertPostStartIdempotent accepted a configurator whose second PostStart executed a command")
	}
}

// postStartRestartConfigurator restarts its container on every PostStart pass,
// which is the non-idempotent runtime behaviour the assertion rejects.
type postStartRestartConfigurator struct {
	restart func(context.Context, string) error
}

func (c postStartRestartConfigurator) Name() string { return "test-poststart-restart" }

func (c postStartRestartConfigurator) PreStart(context.Context, *configurator.AppState) (configurator.PreStartResult, error) {
	return configurator.NoRestart(), nil
}

func (c postStartRestartConfigurator) PostStart(ctx context.Context, _ *configurator.AppState) error {
	return c.restart(ctx, "apps-test")
}

func TestAssertPostStartIdempotentRejectsSecondRestart(t *testing.T) {
	configurator.MustRegisterFactory("test-poststart-restart", func(deps configurator.Deps) configurator.NodeLifecycle {
		return postStartRestartConfigurator{restart: deps.Runtime.RestartContainer}
	})
	tc := Case{
		Node:  "test-poststart-restart",
		State: testState,
	}
	if err := postStartIdempotent(t, tc); err == nil {
		t.Fatal("AssertPostStartIdempotent accepted a configurator whose second PostStart restarted its container")
	}
}

// postStartFailingConfigurator returns an error from PostStart, as a
// configurator that never reached its write or probe would.
type postStartFailingConfigurator struct {
	failOn int
	calls  int
}

func (c *postStartFailingConfigurator) Name() string { return "test-poststart-failing" }

func (c *postStartFailingConfigurator) PreStart(context.Context, *configurator.AppState) (configurator.PreStartResult, error) {
	return configurator.NoRestart(), nil
}

func (c *postStartFailingConfigurator) PostStart(context.Context, *configurator.AppState) error {
	c.calls++
	if c.calls == c.failOn {
		return errors.New("PostStart failed before writing anything")
	}
	return nil
}

func TestAssertPostStartIdempotentFailsOnFirstPostStartError(t *testing.T) {
	c := &postStartFailingConfigurator{failOn: 1}
	tc := Case{
		Node:  "test-poststart-failing",
		Cfg:   c,
		State: testState,
	}
	if err := postStartIdempotent(t, tc); err == nil {
		t.Fatal("postStartIdempotent accepted a configurator whose first PostStart failed")
	}
}

func TestAssertPostStartIdempotentFailsOnSecondPostStartError(t *testing.T) {
	c := &postStartFailingConfigurator{failOn: 2}
	tc := Case{
		Node:  "test-poststart-failing",
		Cfg:   c,
		State: testState,
	}
	if err := postStartIdempotent(t, tc); err == nil {
		t.Fatal("postStartIdempotent accepted a configurator whose second PostStart failed")
	}
}
