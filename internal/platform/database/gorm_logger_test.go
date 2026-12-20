package database

import (
	"context"
	"errors"
	"testing"
	"time"

	"moravia-control/internal/platform/logging"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func TestGormLogger(t *testing.T) {
	ctx := context.Background()
	query := func() (string, int64) { return "SELECT 1", 1 }
	fast, slow := time.Now(), time.Now().Add(-time.Second)

	cases := []struct {
		name   string
		logAll bool
		start  time.Time
		err    error
		level  zapcore.Level
		msg    string // vacío: no debe registrar nada
	}{
		{"normal query", false, fast, nil, 0, ""},
		{"slow query", false, slow, nil, zapcore.WarnLevel, "slow query"},
		{"not found", false, fast, gorm.ErrRecordNotFound, 0, ""},
		{"SQL error", false, fast, errors.New("syntax error"), zapcore.WarnLevel, "query failed"},
		{"log all", true, fast, nil, zapcore.DebugLevel, "query"},
	}
	for _, tc := range cases {
		core, logs := observer.New(zapcore.DebugLevel)
		gl := newGormLogger(zap.New(core), Config{
			SlowQueryThreshold: 100 * time.Millisecond,
			LogAllQueries:      tc.logAll,
		})
		gl.Trace(ctx, tc.start, query, tc.err)

		entries := logs.All()
		if tc.msg == "" {
			if len(entries) != 0 {
				t.Errorf("%s: must not log anything, logged %q", tc.name, entries[0].Message)
			}
			continue
		}
		if len(entries) != 1 || entries[0].Message != tc.msg || entries[0].Level != tc.level {
			t.Errorf("%s: want %s %q, got %+v", tc.name, tc.level, tc.msg, entries)
			continue
		}
		if entries[0].ContextMap()["sql"] != "SELECT 1" {
			t.Errorf("%s: the query is missing from the log", tc.name)
		}
	}
}

func TestGormLoggerUsesRequestLogger(t *testing.T) {
	root, rootLogs := observer.New(zapcore.DebugLevel)
	req, reqLogs := observer.New(zapcore.DebugLevel)
	gl := newGormLogger(zap.New(root), Config{SlowQueryThreshold: time.Millisecond})

	ctx := logging.ToContext(context.Background(), zap.New(req).With(zap.String("request_id", "abc-123")))
	gl.Trace(ctx, time.Now().Add(-time.Second), func() (string, int64) { return "SELECT 1", 1 }, nil)

	entries := reqLogs.All()
	if rootLogs.Len() != 0 || len(entries) != 1 {
		t.Fatalf("must log only to the request logger: root=%d request=%d", rootLogs.Len(), len(entries))
	}
	if entries[0].LoggerName != "database" || entries[0].ContextMap()["request_id"] != "abc-123" {
		t.Errorf("component=%q fields=%v", entries[0].LoggerName, entries[0].ContextMap())
	}
}

func TestGormLoggerSilent(t *testing.T) {
	core, logs := observer.New(zapcore.DebugLevel)
	gl := newGormLogger(zap.New(core), Config{SlowQueryThreshold: time.Millisecond}).
		LogMode(gormlogger.Silent)
	gl.Trace(context.Background(), time.Now().Add(-time.Second), func() (string, int64) { return "SELECT 1", 1 }, errors.New("x"))
	if logs.Len() != 0 {
		t.Errorf("silent mode must not log, logged %d entries", logs.Len())
	}
}

func TestParamsFilterHidesValuesByDefault(t *testing.T) {
	ctx := context.Background()

	_, values := newGormLogger(zap.NewNop(), Config{}).ParamsFilter(ctx, "SELECT $1", "personal data")
	if values != nil {
		t.Errorf("without LogAllQueries values must not be logged, got %v", values)
	}

	_, values = newGormLogger(zap.NewNop(), Config{LogAllQueries: true}).ParamsFilter(ctx, "SELECT $1", "data")
	if len(values) != 1 {
		t.Errorf("with LogAllQueries values must be logged, got %v", values)
	}
}
