// SPDX-License-Identifier: AGPL-3.0-only

package pluginboundary

import (
	"io"
	"log"
	"log/slog"

	"github.com/hashicorp/go-hclog"
)

// slogHCLog forwards go-plugin's own records, and the plugin process's
// standard error, into the host's structured log.
//
// go-plugin writes the handshake and every stderr line the child produces
// through an hclog.Logger. Without this adapter those lines land on the host's
// terminal instead of in the log file an operator reads, which is the opposite
// of what the dev console promises.
type slogHCLog struct {
	logger *slog.Logger
	name   string
	level  hclog.Level
}

func newPluginLogger(logger *slog.Logger) hclog.Logger {
	return &slogHCLog{logger: logger, name: "plugin", level: hclog.Info}
}

func (l *slogHCLog) Log(level hclog.Level, msg string, args ...any) {
	switch level {
	case hclog.Trace, hclog.Debug:
		l.logger.Debug(l.name+": "+msg, args...)
	case hclog.Info:
		l.logger.Info(l.name+": "+msg, args...)
	case hclog.Warn:
		l.logger.Warn(l.name+": "+msg, args...)
	case hclog.Error:
		l.logger.Error(l.name+": "+msg, args...)
	}
}

func (l *slogHCLog) Trace(msg string, args ...any) { l.Log(hclog.Trace, msg, args...) }
func (l *slogHCLog) Debug(msg string, args ...any) { l.Log(hclog.Debug, msg, args...) }
func (l *slogHCLog) Info(msg string, args ...any)  { l.Log(hclog.Info, msg, args...) }
func (l *slogHCLog) Warn(msg string, args ...any)  { l.Log(hclog.Warn, msg, args...) }
func (l *slogHCLog) Error(msg string, args ...any) { l.Log(hclog.Error, msg, args...) }

// The level predicates report true so go-plugin does not skip building a
// record we would have logged. The real filter is slog's own handler.
func (l *slogHCLog) IsTrace() bool { return l.level <= hclog.Trace }
func (l *slogHCLog) IsDebug() bool { return l.level <= hclog.Debug }
func (l *slogHCLog) IsInfo() bool  { return l.level <= hclog.Info }
func (l *slogHCLog) IsWarn() bool  { return l.level <= hclog.Warn }
func (l *slogHCLog) IsError() bool { return l.level <= hclog.Error }

func (l *slogHCLog) ImpliedArgs() []any { return nil }
func (l *slogHCLog) Name() string       { return l.name }

func (l *slogHCLog) With(_ ...any) hclog.Logger { return l }

func (l *slogHCLog) Named(name string) hclog.Logger {
	return &slogHCLog{logger: l.logger, name: l.name + "." + name, level: l.level}
}

func (l *slogHCLog) ResetNamed(name string) hclog.Logger {
	return &slogHCLog{logger: l.logger, name: name, level: l.level}
}

func (l *slogHCLog) SetLevel(level hclog.Level) { l.level = level }
func (l *slogHCLog) GetLevel() hclog.Level      { return l.level }

func (l *slogHCLog) StandardLogger(*hclog.StandardLoggerOptions) *log.Logger {
	return log.New(l.StandardWriter(nil), "", 0)
}

func (l *slogHCLog) StandardWriter(*hclog.StandardLoggerOptions) io.Writer {
	return &slogWriter{logger: l.logger, name: l.name}
}

// slogWriter turns a line-oriented writer, which is how go-plugin forwards the
// child's stderr, into one log record per line.
type slogWriter struct {
	logger *slog.Logger
	name   string
}

func (w *slogWriter) Write(p []byte) (int, error) {
	w.logger.Info(w.name+": "+string(p), "stream", "plugin-stderr")
	return len(p), nil
}
