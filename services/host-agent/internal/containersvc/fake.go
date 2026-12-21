// SPDX-License-Identifier: AGPL-3.0-only

package containersvc

import (
	"context"

	"github.com/bloud-os/bloud/services/host-agent/internal/container"
)

// LogsCall is one recorded Logs call.
type LogsCall struct {
	Name string
	Tail int
}

// ExecCall is one recorded Exec call.
type ExecCall struct {
	Name string
	Cmd  []string
}

// Fake is a programmable Service for tests. It records every call and answers
// with the preconfigured value or error.
type Fake struct {
	Containers []container.ContainerInfo
	State      container.State
	LogText    string
	Result     ExecResult

	ListErr    error
	InspectErr error
	LogsErr    error
	ExecErr    error

	ListCalls    int
	LogsCalls    []LogsCall
	ExecCalls    []ExecCall
	InspectCalls []string
}

var _ Service = (*Fake)(nil)

func (f *Fake) ListContainers(_ context.Context) ([]container.ContainerInfo, error) {
	f.ListCalls++
	if f.ListErr != nil {
		return nil, f.ListErr
	}
	return f.Containers, nil
}

func (f *Fake) Inspect(_ context.Context, name string) (container.State, error) {
	f.InspectCalls = append(f.InspectCalls, name)
	if f.InspectErr != nil {
		return container.State{}, f.InspectErr
	}
	return f.State, nil
}

func (f *Fake) Logs(_ context.Context, name string, tail int) (string, error) {
	f.LogsCalls = append(f.LogsCalls, LogsCall{Name: name, Tail: tail})
	if f.LogsErr != nil {
		return "", f.LogsErr
	}
	return f.LogText, nil
}

func (f *Fake) Exec(_ context.Context, name string, cmd []string) (ExecResult, error) {
	f.ExecCalls = append(f.ExecCalls, ExecCall{Name: name, Cmd: cmd})
	if f.ExecErr != nil {
		return ExecResult{}, f.ExecErr
	}
	return f.Result, nil
}
