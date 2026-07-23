package dsc

import (
	"bytes"
	"strings"
	"testing"
)

func newTestLogger(level TraceLevel) (*TraceLogger, *bytes.Buffer) {
	var buf bytes.Buffer
	l := &TraceLogger{level: level, out: &buf}
	return l, &buf
}

func TestLoggerShapes(t *testing.T) {
	l, buf := newTestLogger(TraceTrace)
	l.Error("e")
	l.Warn("w")
	l.Info("i")
	l.Debug("d")
	l.Trace("t")

	want := []string{`{"error":"e"}`, `{"warn":"w"}`, `{"info":"i"}`, `{"debug":"d"}`, `{"trace":"t"}`}
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != len(want) {
		t.Fatalf("got %d lines: %q", len(lines), lines)
	}
	for i, line := range lines {
		if line != want[i] {
			t.Errorf("line %d = %q, want %q", i, line, want[i])
		}
	}
}

func TestLoggerLevelGating(t *testing.T) {
	l, buf := newTestLogger(TraceWarn)
	l.Info("hidden")
	l.Debug("hidden")
	l.Warn("shown")
	if got := strings.TrimSpace(buf.String()); got != `{"warn":"shown"}` {
		t.Errorf("output = %q", got)
	}

	l.SetLevel(TraceOff)
	buf.Reset()
	l.Error("hidden")
	if buf.Len() != 0 {
		t.Errorf("TraceOff still logged: %q", buf.String())
	}
}

func TestParseTraceLevel(t *testing.T) {
	cases := map[string]TraceLevel{
		"":        TraceWarn,
		"bogus":   TraceWarn,
		"OFF":     TraceOff,
		"error":   TraceError,
		"Warning": TraceWarn,
		"INFO":    TraceInfo,
		"debug":   TraceDebug,
		" trace ": TraceTrace, //nolint:gocritic // deliberately exercises whitespace trimming
	}
	for in, want := range cases {
		if got := ParseTraceLevel(in); got != want {
			t.Errorf("ParseTraceLevel(%q) = %d, want %d", in, got, want)
		}
	}
}
