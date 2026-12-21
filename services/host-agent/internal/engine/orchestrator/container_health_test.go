// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/containersvc"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/graph"
)

// newHealthTestOrchestrator builds an orchestrator whose container service is
// the given fake, so the health check runs against a programmable result.
func newHealthTestOrchestrator(svc containersvc.Service) *Orchestrator {
	return NewOrchestrator(
		graph.New(graph.NewMapRepository()),
		nil,
		nil,
		"/tmp/bloud-test",
		newTestLogger(),
		OrchestratorConfig{Runtime: RuntimeConfig{ContainerService: svc}},
	)
}

func healthCheckTest() *catalog.ContainerHealthCheck {
	return &catalog.ContainerHealthCheck{
		Test:     []string{"CMD-SHELL", "pg_isready"},
		Interval: 1,
		Retries:  2,
	}
}

// TestRunContainerHealthCheckSuccess: exit code 0 passes on the first attempt.
func TestRunContainerHealthCheckSuccess(t *testing.T) {
	fake := &containersvc.Fake{Result: containersvc.ExecResult{ExitCode: 0}}
	orch := newHealthTestOrchestrator(fake)

	err := orch.runContainerHealthCheck(context.Background(), "apps-jellyfin", healthCheckTest())

	if err != nil {
		t.Fatalf("expected success, got %v", err)
	}
	if len(fake.ExecCalls) != 1 {
		t.Fatalf("expected 1 exec call, got %d", len(fake.ExecCalls))
	}
	call := fake.ExecCalls[0]
	if call.Name != "apps-jellyfin" {
		t.Errorf("container: got %q", call.Name)
	}
	if got, want := strings.Join(call.Cmd, " "), "/bin/sh -c pg_isready"; got != want {
		t.Errorf("converted command: got %q, want %q", got, want)
	}
}

// TestRunContainerHealthCheckNonZeroExit: a command that ran and exited
// non-zero fails the attempt; the retries are consumed and the check fails.
func TestRunContainerHealthCheckNonZeroExit(t *testing.T) {
	fake := &containersvc.Fake{Result: containersvc.ExecResult{ExitCode: 1, Stderr: "not ready"}}
	orch := newHealthTestOrchestrator(fake)

	err := orch.runContainerHealthCheck(context.Background(), "apps-jellyfin", healthCheckTest())

	if err == nil {
		t.Fatal("expected a failed health check, got nil")
	}
	if len(fake.ExecCalls) != 2 {
		t.Fatalf("expected 2 attempts, got %d", len(fake.ExecCalls))
	}
	if msg := healthCheckAttemptError(nil, containersvc.ExecResult{ExitCode: 1, Stderr: "not ready"}); !strings.Contains(msg, "not ready") {
		t.Errorf("attempt error should include stderr, got %q", msg)
	}
}

// TestRunContainerHealthCheckServiceError: a runtime failure fails the check.
func TestRunContainerHealthCheckServiceError(t *testing.T) {
	fake := &containersvc.Fake{ExecErr: errors.New("cannot start")}
	orch := newHealthTestOrchestrator(fake)

	err := orch.runContainerHealthCheck(context.Background(), "apps-jellyfin", healthCheckTest())

	if err == nil {
		t.Fatal("expected a failed health check, got nil")
	}
}

// TestRunContainerHealthCheckWithoutService: no service means the check is
// disabled and passes without calling anything.
func TestRunContainerHealthCheckWithoutService(t *testing.T) {
	orch := newHealthTestOrchestrator(nil)

	err := orch.runContainerHealthCheck(context.Background(), "apps-jellyfin", healthCheckTest())

	if err != nil {
		t.Fatalf("expected the check to be disabled, got %v", err)
	}
}
