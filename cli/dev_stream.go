// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"bytes"
	"io"
	"strings"
	"sync"
)

// Stream returns a writer for one subprocess. Everything written to it is
// mirrored to the dev log; surface decides what the quiet console shows, and
// a verbose console shows the raw bytes instead.
func (c *devConsole) Stream(surface surfaceFunc) *streamTee {
	return &streamTee{console: c, surface: surface}
}

// HostAgentStream carries the host-agent's structured log: only WARN and above
// reach a quiet console.
//
// The mute check lives here rather than inside surfaceHostAgentLog so that
// filter stays a pure function of one line, and "we caused this shutdown" stays
// a property of the console rather than of the log record.
func (c *devConsole) HostAgentStream() *streamTee {
	return c.Stream(func(line string) (string, string, bool) {
		if c.agentLogMuted() {
			return "", "", false
		}
		return surfaceHostAgentLog(line)
	})
}

// SuppressAgentLog mutes the host-agent stream on the console while the CLI is
// deliberately stopping the host-agent.
//
// Tearing the process down out from under its own orchestrator produces a
// burst of warnings on every single reload, because the recorder is still
// writing when the database closes. Those warnings are real, and they are in
// the log; showing them once per reload is how a console teaches you to stop
// reading it. Warnings from a host-agent that is actually running, including
// one that fails to come back up, are untouched.
func (c *devConsole) SuppressAgentLog(on bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.agentMuted = on
}

func (c *devConsole) agentLogMuted() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.agentMuted
}

// DashboardStream carries vite. Its banner and HMR chatter are noise; a Svelte
// compile error is not.
func (c *devConsole) DashboardStream() *streamTee {
	return c.Stream(surfaceDashboardLog)
}

// QuietStream keeps a stream off a quiet console entirely. Build output is
// useless until it fails, and a failing caller prints the tail instead.
func (c *devConsole) QuietStream() *streamTee {
	return c.Stream(noSurface)
}

// streamTee mirrors raw subprocess output to the dev log and decides what the
// console sees. It also remembers the tail of the stream so a failed step can
// print the lines that explain the failure.
type streamTee struct {
	mu      sync.Mutex
	console *devConsole
	surface surfaceFunc
	tail    []string
	buf     []byte
}

// Write mirrors p to the log always. A verbose console gets the same bytes; a
// quiet one gets only the lines its surface function picks, so line
// boundaries have to be tracked here rather than trusted from the producer.
func (t *streamTee) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	_, _ = t.console.log.Write(p)

	if t.console.verbose {
		_, _ = t.console.out.Write(p)
		return len(p), nil
	}

	t.buf = append(t.buf, p...)
	for {
		idx := bytes.IndexByte(t.buf, '\n')
		if idx < 0 {
			if len(t.buf) > devLineBufferLimit {
				t.consider(string(t.buf))
				t.buf = t.buf[:0]
			}
			return len(p), nil
		}
		line := string(t.buf[:idx])
		t.buf = append(t.buf[:0], t.buf[idx+1:]...)
		t.consider(line)
	}
}

// consider records a completed line in the tail and surfaces it if the
// stream's filter says it belongs on the console.
func (t *streamTee) consider(line string) {
	t.remember(line)
	if t.surface == nil {
		return
	}
	if level, msg, ok := t.surface(line); ok {
		t.console.Emit(level, msg)
	}
}

// remember keeps a bounded tail of raw lines.
func (t *streamTee) remember(line string) {
	if strings.TrimSpace(line) == "" {
		return
	}
	t.tail = append(t.tail, clip(line, devTailLineChar))
	if len(t.tail) > devTailLines {
		t.tail = append(t.tail[:0], t.tail[len(t.tail)-devTailLines:]...)
	}
}

// Tail returns the last few raw lines, oldest first. This is what turns "build
// failed" into something actionable without opening the log file.
func (t *streamTee) Tail(n int) []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if n <= 0 || len(t.tail) == 0 {
		return nil
	}
	if n > len(t.tail) {
		n = len(t.tail)
	}
	out := make([]string, n)
	copy(out, t.tail[len(t.tail)-n:])
	return out
}

// Close closes the dev log, if this console opened one.
func (c *devConsole) Close() error {
	if c.logFile != nil {
		err := c.logFile.Close()
		c.logFile = nil
		c.log = io.Discard
		return err
	}
	return nil
}
