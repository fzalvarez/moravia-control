package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"moravia-control/internal/platform/logging"
	"moravia-control/pkg/apperror"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

func newTestServer(t *testing.T, cfg Config) (*Server, *observer.ObservedLogs) {
	t.Helper()
	core, logs := observer.New(zapcore.DebugLevel)
	s, err := New(cfg, zap.New(core))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return s, logs
}

func doRequest(s *Server, method, path string, body io.Reader, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, body)
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp := httptest.NewRecorder()
	s.engine.ServeHTTP(resp, req)
	return resp
}

func readError(t *testing.T, resp *httptest.ResponseRecorder) errorBody {
	t.Helper()
	var body errorBody
	if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
		t.Fatalf("the response is not a JSON error: %v\n%s", err, resp.Body.String())
	}
	return body
}

func TestRequestID(t *testing.T) {
	s, logs := newTestServer(t, Config{})
	s.API().GET("/echo", func(c *gin.Context) {
		logging.From(c.Request.Context()).Info("inside handler")
		c.Status(http.StatusNoContent)
	})

	generated := doRequest(s, http.MethodGet, "/api/v1/echo", nil, nil).Header().Get(HeaderRequestID)
	if len(generated) != 36 {
		t.Errorf("without the header a UUID must be generated, got %q", generated)
	}

	valid := "abc-123.XYZ_9"
	if got := doRequest(s, http.MethodGet, "/api/v1/echo", nil, map[string]string{HeaderRequestID: valid}).Header().Get(HeaderRequestID); got != valid {
		t.Errorf("a valid id must be kept, got %q", got)
	}
	entries := logs.FilterMessage("inside handler").All()
	if len(entries) == 0 || entries[len(entries)-1].ContextMap()["request_id"] != valid {
		t.Errorf("the request logger must carry request_id: %+v", entries)
	}

	for _, invalid := range []string{strings.Repeat("a", 65), "abc 123", "a\nfake=1", "ñandú"} {
		if got := doRequest(s, http.MethodGet, "/api/v1/echo", nil, map[string]string{HeaderRequestID: invalid}).Header().Get(HeaderRequestID); got == invalid {
			t.Errorf("the id %q must be replaced", invalid)
		}
	}
}

func TestAppErrors(t *testing.T) {
	s, logs := newTestServer(t, Config{})
	var ret error
	s.API().GET("/error", func(c *gin.Context) { _ = c.Error(ret) })

	cases := []struct {
		err     error
		status  int
		message string
		level   zapcore.Level
	}{
		{apperror.Invalid("X", "invalid"), http.StatusBadRequest, "invalid", zapcore.InfoLevel},
		{apperror.Unauthenticated("X", "no token"), http.StatusUnauthorized, "no token", zapcore.InfoLevel},
		{apperror.Forbidden("X", "forbidden"), http.StatusForbidden, "forbidden", zapcore.InfoLevel},
		{apperror.NotFound("ROUTE_NOT_FOUND_X", "does not exist"), http.StatusNotFound, "does not exist", zapcore.InfoLevel},
		{apperror.Conflict("X", "duplicate"), http.StatusConflict, "duplicate", zapcore.InfoLevel},
		{apperror.TooLarge("X", "too large"), http.StatusRequestEntityTooLarge, "too large", zapcore.InfoLevel},
		{apperror.RateLimited("X", "wait"), http.StatusTooManyRequests, "wait", zapcore.InfoLevel},
		{fmt.Errorf("wrapped: %w", apperror.BusinessRule("X", "cash register closed")), http.StatusUnprocessableEntity, "cash register closed", zapcore.InfoLevel},
		{apperror.Unavailable("X", "gateway down"), http.StatusServiceUnavailable, internalErrorMessage, zapcore.ErrorLevel},
		{apperror.Internal("save sale", errors.New("database detail")), http.StatusInternalServerError, internalErrorMessage, zapcore.ErrorLevel},
		{errors.New("untyped error"), http.StatusInternalServerError, internalErrorMessage, zapcore.ErrorLevel},
	}
	for _, tc := range cases {
		ret = tc.err
		resp := doRequest(s, http.MethodGet, "/api/v1/error", nil, nil)
		body := readError(t, resp)
		if resp.Code != tc.status || body.Message != tc.message || body.RequestID == "" {
			t.Errorf("%v: status=%d body=%+v, want %d %q", tc.err, resp.Code, body, tc.status, tc.message)
		}
		if strings.Contains(resp.Body.String(), "database detail") {
			t.Errorf("the cause of an internal error must not reach the client: %s", resp.Body.String())
		}

		entries := logs.TakeAll()
		var errEntry *observer.LoggedEntry
		for i := range entries {
			if entries[i].Message == "request error" || entries[i].Message == "server error" {
				errEntry = &entries[i]
			}
		}
		if errEntry == nil || errEntry.Level != tc.level || errEntry.LoggerName != component {
			t.Errorf("%v: want a %s entry from the server, got %+v", tc.err, tc.level, errEntry)
		}
	}
}

func TestPanicBecomesInternalError(t *testing.T) {
	s, logs := newTestServer(t, Config{})
	s.API().GET("/panic", func(c *gin.Context) { panic("index out of range") })

	resp := doRequest(s, http.MethodGet, "/api/v1/panic", nil, nil)
	if body := readError(t, resp); resp.Code != http.StatusInternalServerError || body.Code != apperror.CodeInternal {
		t.Errorf("status=%d body=%+v", resp.Code, body)
	}

	entries := logs.FilterMessage("server error").All()
	if len(entries) != 1 {
		t.Fatalf("want one error entry, got %d", len(entries))
	}
	detail, _ := entries[0].ContextMap()["error"].(map[string]any)
	if stack, _ := detail["stack"].(string); !strings.Contains(stack, "TestPanicBecomesInternalError") ||
		detail["cause"] != "index out of range" {
		t.Errorf("the entry must carry the cause and the stack of the panic: %v", detail)
	}
}

func TestClientCancelIsNotLoggedAsError(t *testing.T) {
	s, logs := newTestServer(t, Config{})
	s.API().GET("/canceled", func(c *gin.Context) {
		_ = c.Error(apperror.Internal("find trips", fmt.Errorf("query: %w", context.Canceled)))
	})

	doRequest(s, http.MethodGet, "/api/v1/canceled", nil, nil)
	if n := logs.Filter(func(e observer.LoggedEntry) bool { return e.Level >= zapcore.WarnLevel }).Len(); n != 0 {
		t.Errorf("a request canceled by the client must not be logged as an error, got %d entries", n)
	}
}

func TestUnknownRouteAndMethodNotAllowed(t *testing.T) {
	s, _ := newTestServer(t, Config{})

	resp := doRequest(s, http.MethodGet, "/api/v1/does-not-exist", nil, nil)
	if body := readError(t, resp); resp.Code != http.StatusNotFound || body.Code != "ROUTE_NOT_FOUND" || body.RequestID == "" {
		t.Errorf("unknown route: status=%d body=%+v", resp.Code, body)
	}

	resp = doRequest(s, http.MethodPost, "/health/live", nil, nil)
	if body := readError(t, resp); resp.Code != http.StatusMethodNotAllowed || body.Code != "METHOD_NOT_ALLOWED" {
		t.Errorf("method not allowed: status=%d body=%+v", resp.Code, body)
	}
}

func TestRequestLogging(t *testing.T) {
	s, logs := newTestServer(t, Config{})
	s.API().GET("/trips/:id", func(c *gin.Context) { c.String(http.StatusOK, "pong") })

	doRequest(s, http.MethodGet, "/api/v1/trips/123", nil, nil)
	doRequest(s, http.MethodGet, "/health/live", nil, nil)

	entries := logs.FilterMessage("request").All()
	if len(entries) != 1 {
		t.Fatalf("want one entry (without the health one), got %d", len(entries))
	}
	fields := entries[0].ContextMap()
	want := map[string]any{"method": "GET", "route": "/api/v1/trips/:id", "status": int64(200), "bytes": int64(4)}
	for key, value := range want {
		if fields[key] != value {
			t.Errorf("%s = %v, want %v", key, fields[key], value)
		}
	}
	if fields["request_id"] == nil || entries[0].LoggerName != component {
		t.Errorf("the entry must carry request_id and the server component: %+v", entries[0])
	}
}

func TestHealth(t *testing.T) {
	s, _ := newTestServer(t, Config{})
	var failure error
	s.AddHealthCheck("database", func(context.Context) error { return failure })

	if resp := doRequest(s, http.MethodGet, "/health/live", nil, nil); resp.Code != http.StatusOK {
		t.Errorf("live: %d", resp.Code)
	}

	resp := doRequest(s, http.MethodGet, "/health/ready", nil, nil)
	if resp.Code != http.StatusOK || !strings.Contains(resp.Body.String(), `"database":"ok"`) {
		t.Errorf("ready with everything fine: %d %s", resp.Code, resp.Body.String())
	}

	failure = apperror.Unavailable("DATABASE_UNAVAILABLE", "Database is not responding")
	resp = doRequest(s, http.MethodGet, "/health/ready", nil, nil)
	if resp.Code != http.StatusServiceUnavailable || !strings.Contains(resp.Body.String(), "Database is not responding") {
		t.Errorf("ready with the database down: %d %s", resp.Code, resp.Body.String())
	}

	failure = nil
	s.shuttingDown.Store(true)
	resp = doRequest(s, http.MethodGet, "/health/ready", nil, nil)
	if resp.Code != http.StatusServiceUnavailable || !strings.Contains(resp.Body.String(), "shutting_down") {
		t.Errorf("ready while shutting down: %d %s", resp.Code, resp.Body.String())
	}
}

func TestCORS(t *testing.T) {
	origin := "https://app.example.com"
	s, _ := newTestServer(t, Config{CORSOrigins: []string{origin}})
	s.API().POST("/sales", func(c *gin.Context) { c.Status(http.StatusCreated) })

	preflight := doRequest(s, http.MethodOptions, "/api/v1/sales", nil, map[string]string{
		"Origin": origin, "Access-Control-Request-Method": http.MethodPost,
		"Access-Control-Request-Headers": "Content-Type, Idempotency-Key",
	})
	if preflight.Code != http.StatusNoContent || preflight.Header().Get("Access-Control-Allow-Origin") != origin ||
		!strings.Contains(strings.ToLower(preflight.Header().Get("Access-Control-Allow-Headers")), "idempotency-key") {
		t.Errorf("preflight: status=%d headers=%v", preflight.Code, preflight.Header())
	}

	resp := doRequest(s, http.MethodPost, "/api/v1/sales", nil, map[string]string{"Origin": origin})
	// Los nombres de encabezado no distinguen mayúsculas; cors los normaliza (X-Request-Id).
	if !strings.Contains(strings.ToLower(resp.Header().Get("Access-Control-Expose-Headers")), strings.ToLower(HeaderRequestID)) {
		t.Errorf("the frontend must be able to read %s: %v", HeaderRequestID, resp.Header())
	}
	// El front en otro origen envía la cookie del refresh token.
	if resp.Header().Get("Access-Control-Allow-Credentials") != "true" {
		t.Errorf("credentials must be allowed for the refresh cookie: %v", resp.Header())
	}

	if foreign := doRequest(s, http.MethodPost, "/api/v1/sales", nil, map[string]string{"Origin": "https://other.com"}); foreign.Code != http.StatusForbidden {
		t.Errorf("an origin that is not allowed must be rejected, got %d", foreign.Code)
	}

	noCORS, _ := newTestServer(t, Config{})
	noCORS.API().POST("/sales", func(c *gin.Context) { c.Status(http.StatusCreated) })
	if header := doRequest(noCORS, http.MethodPost, "/api/v1/sales", nil, map[string]string{"Origin": origin}).Header().Get("Access-Control-Allow-Origin"); header != "" {
		t.Errorf("without configured origins there must be no CORS, got %q", header)
	}
}

func TestTrustedProxies(t *testing.T) {
	clientIP := func(s *Server) string {
		s.API().GET("/ip", func(c *gin.Context) { c.String(http.StatusOK, c.ClientIP()) })
		req := httptest.NewRequest(http.MethodGet, "/api/v1/ip", nil)
		req.RemoteAddr = "10.1.2.3:5000"
		req.Header.Set("X-Forwarded-For", "203.0.113.9")
		resp := httptest.NewRecorder()
		s.engine.ServeHTTP(resp, req)
		return resp.Body.String()
	}

	noProxies, _ := newTestServer(t, Config{})
	if ip := clientIP(noProxies); ip != "10.1.2.3" {
		t.Errorf("without trusted proxies X-Forwarded-For must be ignored, got %s", ip)
	}
	withProxies, _ := newTestServer(t, Config{TrustedProxies: []string{"10.0.0.0/8"}})
	if ip := clientIP(withProxies); ip != "203.0.113.9" {
		t.Errorf("behind a trusted proxy X-Forwarded-For must be used, got %s", ip)
	}

	if _, err := New(Config{TrustedProxies: []string{"not-an-ip"}}, zap.NewNop()); !apperror.IsKind(err, apperror.KindInvalid) {
		t.Errorf("an invalid proxy must prevent creating the server, got %v", err)
	}
}

func TestRunAndShutdown(t *testing.T) {
	s, _ := newTestServer(t, Config{})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	ctx, shutdown := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() { result <- s.serve(ctx, listener) }()

	resp, err := http.Get("http://" + listener.Addr().String() + "/health/live")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("health: %d", resp.StatusCode)
	}

	shutdown()
	select {
	case err := <-result:
		if err != nil {
			t.Errorf("a graceful shutdown must not return an error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the server did not shut down")
	}
	if !s.shuttingDown.Load() {
		t.Error("during shutdown /health/ready must respond 503")
	}
}
