package logging

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"moravia-control/pkg/apperror"

	"go.uber.org/zap"
	"go.uber.org/zap/zaptest"
)

func newTestLogger(t *testing.T, cfg Config) (*zap.Logger, *zaptest.Buffer) {
	t.Helper()
	out := &zaptest.Buffer{}
	logger, err := newLogger(cfg, out)
	if err != nil {
		t.Fatalf("newLogger: %v", err)
	}
	return logger, out
}

func TestJSON(t *testing.T) {
	logger, out := newTestLogger(t, Config{Service: "moravia-control", Version: "1.0.0", Environment: "production"})
	logger.Named("database").Warn("slow query", zap.Duration("duration", 1500*time.Microsecond))

	var line map[string]any
	if err := json.Unmarshal([]byte(out.Stripped()), &line); err != nil {
		t.Fatalf("the output is not JSON: %v\n%s", err, out.String())
	}

	want := map[string]any{
		"level":       "warn",
		"logger":      "database",
		"msg":         "slow query",
		"service":     "moravia-control",
		"version":     "1.0.0",
		"environment": "production",
		"duration":    1.5, // milisegundos
	}
	for key, value := range want {
		if line[key] != value {
			t.Errorf("%s = %v, want %v", key, line[key], value)
		}
	}
	if caller, _ := line["caller"].(string); !strings.HasPrefix(caller, "logging/logging_test.go:") {
		t.Errorf("caller = %v", line["caller"])
	}

	ts, _ := line["ts"].(string)
	if _, err := time.Parse(time.RFC3339, ts); err != nil || !strings.HasSuffix(ts, "Z") {
		t.Errorf("ts = %q, want RFC3339 in UTC", ts)
	}
}

func TestLevel(t *testing.T) {
	logger, out := newTestLogger(t, Config{Level: "warn"})
	logger.Info("must not appear")
	logger.Warn("must appear")

	if lines := out.Lines(); len(lines) != 1 || !strings.Contains(lines[0], "must appear") {
		t.Errorf("with level warn, want one line, got %q", lines)
	}
}

func TestDefaultIsInfoInJSON(t *testing.T) {
	logger, out := newTestLogger(t, Config{})
	logger.Debug("must not appear")
	logger.Info("must appear")

	lines := out.Lines()
	if len(lines) != 1 || !json.Valid([]byte(lines[0])) {
		t.Errorf("want one info-level JSON line, got %q", lines)
	}
}

func TestConsole(t *testing.T) {
	logger, out := newTestLogger(t, Config{Format: FormatConsole, Level: "debug", Service: "moravia-control"})
	logger.Debug("starting", zap.Int("port", 8080))

	line := out.Stripped()
	if json.Valid([]byte(line)) || !strings.Contains(line, "starting") || !strings.Contains(line, `"port": 8080`) {
		t.Errorf("unexpected console output: %q", line)
	}
	if strings.Contains(line, "service") {
		t.Error("the console format must not add the service fields")
	}
}

func TestSampling(t *testing.T) {
	logger, out := newTestLogger(t, Config{})
	for range 150 {
		logger.Error("repeated failure")
	}
	if n := len(out.Lines()); n < samplingFirst || n >= 150 {
		t.Errorf("logged %d of 150 identical messages; want between %d and 149", n, samplingFirst)
	}
}

func TestInvalidConfig(t *testing.T) {
	for _, cfg := range []Config{{Level: "verbose"}, {Format: "xml"}} {
		if _, err := newLogger(cfg, &zaptest.Buffer{}); !apperror.IsKind(err, apperror.KindInvalid) {
			t.Errorf("%+v: want a configuration error, got %v", cfg, err)
		}
	}
}

func TestContext(t *testing.T) {
	if From(context.Background()) != zap.L() {
		t.Error("without a logger in the context it must return the global one")
	}
	if _, ok := Lookup(context.Background()); ok {
		t.Error("Lookup must not find a logger that was never stored")
	}

	logger := zap.NewNop()
	ctx := ToContext(context.Background(), logger)
	if From(ctx) != logger {
		t.Error("From must return the logger stored in the context")
	}
}

func TestNewAndCloseOnStdout(t *testing.T) {
	logger, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := Close(logger); err != nil {
		t.Errorf("Close on stdout must not fail: %v", err)
	}
}
