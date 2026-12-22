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

// StreamCall is one recorded Stream call.
type StreamCall struct {
	Container string
	Cmd       []string
	Options   StreamOptions
}

// Fake is a programmable Service for tests. It records every call and answers
// with the preconfigured value or error.
type Fake struct {
	Containers []container.ContainerInfo
	State      container.State
	LogText    string
	Result     ExecResult
	// Session is the stream the Stream method answers with. nil answers
	// with a nil stream, which callers must not use.
	Session Stream

	ListErr    error
	InspectErr error
	LogsErr    error
	ExecErr    error
	StreamErr  error

	ListCalls    int
	LogsCalls    []LogsCall
	ExecCalls    []ExecCall
	StreamCalls  []StreamCall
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

func (f *Fake) Stream(_ context.Context, container string, cmd []string, opts StreamOptions) (Stream, error) {
	f.StreamCalls = append(f.StreamCalls, StreamCall{Container: container, Cmd: cmd, Options: opts})
	if f.StreamErr != nil {
		return nil, f.StreamErr
	}
	return f.Session, nil
}
