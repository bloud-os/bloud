// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"strings"
	"testing"
)

func TestLogsSourceNativeReadsDevLog(t *testing.T) {
	message, command := logsSource("native", "/home/dev/bloud")
	if !strings.Contains(message, "/home/dev/bloud/.bloud/logs/dev.log") {
		t.Errorf("message = %q, want the dev log path", message)
	}
	want := "tail -n 200 -F '/home/dev/bloud/.bloud/logs/dev.log'"
	if command != want {
		t.Errorf("command = %q, want %q", command, want)
	}
}

func TestLogsSourceVMStreamsHostAgentUnit(t *testing.T) {
	for _, name := range []string{"lima", "qemu"} {
		message, command := logsSource(name, "/home/dev/bloud")
		if !strings.Contains(message, "host-agent logs") {
			t.Errorf("%s message = %q, want host-agent logs", name, message)
		}
		if !strings.Contains(command, "journalctl --user -u host-agent -f") {
			t.Errorf("%s command = %q, want the host-agent unit", name, command)
		}
	}
}
