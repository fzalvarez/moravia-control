package apperror

import (
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

var errRouteNotFound = NotFound("ROUTE_NOT_FOUND", "La ruta no existe")

// currentLine devuelve la línea de quien la llama.
func currentLine() int {
	_, _, line, _ := runtime.Caller(1)
	return line
}

func TestConstructorsSetKindAndCode(t *testing.T) {
	cases := []struct {
		err  *Error
		kind Kind
	}{
		{Invalid("X", "x"), KindInvalid},
		{Unauthenticated("X", "x"), KindUnauthenticated},
		{Forbidden("X", "x"), KindForbidden},
		{NotFound("X", "x"), KindNotFound},
		{Conflict("X", "x"), KindConflict},
		{BusinessRule("X", "x"), KindBusinessRule},
		{Unavailable("X", "x"), KindUnavailable},
		{TooLarge("X", "x"), KindTooLarge},
		{RateLimited("X", "x"), KindRateLimited},
		{New(KindConflict, "X", "x"), KindConflict},
	}
	for _, tc := range cases {
		if tc.err.Kind() != tc.kind || tc.err.Code() != "X" || tc.err.Message() != "x" {
			t.Errorf("kind %s: got %s %q %q", tc.kind, tc.err.Kind(), tc.err.Code(), tc.err.Message())
		}
	}

	internal := Internal("save route", errors.New("connection closed"))
	if internal.Kind() != KindInternal || internal.Code() != CodeInternal {
		t.Errorf("Internal: got %s %q", internal.Kind(), internal.Code())
	}
}

func TestCopyKeepsSentinelAndUpdatesLocation(t *testing.T) {
	clone, line := errRouteNotFound.WithData("route_id", 42), currentLine()

	if !strings.HasSuffix(clone.Location(), "apperror_test.go:"+strconv.Itoa(line)) {
		t.Errorf("location = %s, want line %d", clone.Location(), line)
	}
	if len(errRouteNotFound.data) != 0 {
		t.Error("WithData modified the sentinel")
	}
	if wrapped := errRouteNotFound.Wrap(errors.New("cause")); errRouteNotFound.Unwrap() != nil || wrapped.Unwrap() == nil {
		t.Error("Wrap must return a copy with the cause and leave the sentinel untouched")
	}
}

func TestIsComparesByCode(t *testing.T) {
	clone := errRouteNotFound.WithDetails([]string{"a"})
	if !errors.Is(fmt.Errorf("upper layer: %w", clone), errRouteNotFound) {
		t.Error("a copy wrapped with %w must equal its sentinel")
	}
	if errors.Is(clone, NotFound("OTHER_CODE", "x")) {
		t.Error("errors with different codes must not be equal")
	}
}

func TestOnlyServerFaultsKeepStack(t *testing.T) {
	if errRouteNotFound.WithData("k", "v").Stack() != "" {
		t.Error("a 404 must not keep a stack")
	}
	internal := Internal("save route", errors.New("connection closed"))
	if !strings.Contains(internal.Stack(), "TestOnlyServerFaultsKeepStack") {
		t.Errorf("the stack does not include the test:\n%s", internal.Stack())
	}
	if Unavailable("GATEWAY_UNAVAILABLE", "x").Stack() == "" {
		t.Error("Unavailable must keep a stack")
	}
}

func TestFromHidesCause(t *testing.T) {
	e := From(errors.New("internal database detail"))
	if e.Kind() != KindInternal || strings.Contains(e.Message(), "database") {
		t.Errorf("From must create a generic internal error, got %s %q", e.Kind(), e.Message())
	}
	if From(errRouteNotFound) != errRouteNotFound {
		t.Error("From must return the same *Error if it already is one")
	}
	if !IsKind(fmt.Errorf("x: %w", errRouteNotFound), KindNotFound) {
		t.Error("IsKind must walk the error chain")
	}
}

func TestValidationIncludesFields(t *testing.T) {
	e := Validation(InvalidField{Field: "name", Rule: "required"})
	fields, ok := e.Details().([]InvalidField)
	if !ok || len(fields) != 1 || e.Code() != CodeInvalidData || e.Kind() != KindInvalid {
		t.Errorf("Validation: got %s %q %#v", e.Kind(), e.Code(), e.Details())
	}
}

func TestLogsWithZap(t *testing.T) {
	core, logs := observer.New(zapcore.DebugLevel)
	logger := zap.New(core)

	logger.Error("failure", LogField(Internal("save route", errors.New("connection closed")).WithData("route_id", 42)))
	logger.Error("failure", LogField(errors.New("plain error")))

	entries := logs.All()
	obj, ok := entries[0].ContextMap()["error"].(map[string]any)
	if !ok {
		t.Fatalf("the error was not logged as an object: %#v", entries[0].ContextMap())
	}
	for _, key := range []string{"code", "kind", "message", "location", "cause", "route_id", "stack"} {
		if _, exists := obj[key]; !exists {
			t.Errorf("key %q missing from the log: %#v", key, obj)
		}
	}
	if text := entries[1].ContextMap()["error"]; text != "plain error" {
		t.Errorf("a plain error must be logged as text, got %#v", text)
	}
}

var sink any

func BenchmarkErrors(b *testing.B) {
	b.Run("constructor", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			sink = NotFound("ROUTE_NOT_FOUND", "La ruta no existe")
		}
	})
	b.Run("sentinel", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			sink = errRouteNotFound
		}
	})
	b.Run("sentinel_with_data", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			sink = errRouteNotFound.WithData("route_id", 42)
		}
	})
	b.Run("internal", func(b *testing.B) {
		b.ReportAllocs()
		cause := errors.New("connection closed")
		for b.Loop() {
			sink = Internal("save route", cause)
		}
	})
}
