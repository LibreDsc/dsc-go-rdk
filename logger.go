package dsc

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
)

// TraceLevel controls which trace messages the [Logger] emits to stderr.
// Higher levels include all lower levels.
type TraceLevel int

const (
	// TraceOff disables all trace output.
	TraceOff TraceLevel = 0
	// TraceError emits error messages only.
	TraceError TraceLevel = 1
	// TraceWarn emits warnings and errors — the engine's default.
	TraceWarn TraceLevel = 2
	// TraceInfo additionally emits informational messages.
	TraceInfo TraceLevel = 3
	// TraceDebug additionally emits debug messages.
	TraceDebug TraceLevel = 4
	// TraceTrace emits everything.
	TraceTrace TraceLevel = 5
)

// Logger writes structured trace messages to stderr as single-line JSON
// objects in the form the DSC engine parses and re-emits as its own traces:
// {"error":"..."}, {"warn":"..."}, {"info":"..."}, {"debug":"..."},
// {"trace":"..."}. The initial level comes from the DSC_TRACE_LEVEL
// environment variable (OFF/ERROR/WARN/INFO/DEBUG/TRACE, default WARN,
// matching the engine's default).
var Logger = &TraceLogger{
	level: ParseTraceLevel(os.Getenv("DSC_TRACE_LEVEL")),
	out:   os.Stderr,
}

// ParseTraceLevel converts a DSC_TRACE_LEVEL string to a TraceLevel.
// Unrecognized or empty values yield TraceWarn, the DSC default. "OFF"
// disables tracing entirely.
func ParseTraceLevel(s string) TraceLevel {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "OFF":
		return TraceOff
	case "ERROR":
		return TraceError
	case "WARN", "WARNING":
		return TraceWarn
	case "INFO":
		return TraceInfo
	case "DEBUG":
		return TraceDebug
	case "TRACE":
		return TraceTrace
	default:
		return TraceWarn
	}
}

// TraceLogger is a leveled stderr JSON-line logger. Use the package-level
// [Logger] instance; construct additional instances only in tests.
type TraceLogger struct {
	mu    sync.Mutex
	level TraceLevel
	out   io.Writer
}

// SetLevel overrides the logger's level (normally taken from DSC_TRACE_LEVEL).
func (l *TraceLogger) SetLevel(level TraceLevel) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.level = level
}

// SetOutput redirects the logger's output, primarily for tests.
func (l *TraceLogger) SetOutput(w io.Writer) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.out = w
}

func (l *TraceLogger) write(level TraceLevel, key, msg string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.level < level {
		return
	}
	data, err := json.Marshal(map[string]string{key: msg})
	if err != nil {
		return
	}
	fmt.Fprintln(l.out, string(data))
}

// Error writes an error-level trace line.
func (l *TraceLogger) Error(msg string) { l.write(TraceError, "error", msg) }

// Errorf writes a formatted error-level trace line.
func (l *TraceLogger) Errorf(format string, args ...any) { l.Error(fmt.Sprintf(format, args...)) }

// Warn writes a warning-level trace line.
func (l *TraceLogger) Warn(msg string) { l.write(TraceWarn, "warn", msg) }

// Warnf writes a formatted warning-level trace line.
func (l *TraceLogger) Warnf(format string, args ...any) { l.Warn(fmt.Sprintf(format, args...)) }

// Info writes an info-level trace line.
func (l *TraceLogger) Info(msg string) { l.write(TraceInfo, "info", msg) }

// Infof writes a formatted info-level trace line.
func (l *TraceLogger) Infof(format string, args ...any) { l.Info(fmt.Sprintf(format, args...)) }

// Debug writes a debug-level trace line.
func (l *TraceLogger) Debug(msg string) { l.write(TraceDebug, "debug", msg) }

// Debugf writes a formatted debug-level trace line.
func (l *TraceLogger) Debugf(format string, args ...any) { l.Debug(fmt.Sprintf(format, args...)) }

// Trace writes a trace-level trace line.
func (l *TraceLogger) Trace(msg string) { l.write(TraceTrace, "trace", msg) }

// Tracef writes a formatted trace-level trace line.
func (l *TraceLogger) Tracef(format string, args ...any) { l.Trace(fmt.Sprintf(format, args...)) }
