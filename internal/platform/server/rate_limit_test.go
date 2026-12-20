package server

import (
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestLimiterAllowsBurstThenLimits(t *testing.T) {
	k := newKeyedLimiter(Limit{Requests: 3, Period: 3 * time.Second}) // ráfaga de 3, luego 1 por segundo
	start := time.Now()

	for i := range 3 {
		if _, ok := k.allow("ip", start); !ok {
			t.Fatalf("request %d of the burst must be allowed", i+1)
		}
	}
	wait, ok := k.allow("ip", start)
	if ok || wait <= 0 || wait > time.Second {
		t.Fatalf("the fourth must be rejected with a wait of up to 1s: ok=%v wait=%s", ok, wait)
	}
	if _, ok := k.allow("ip", start.Add(wait)); !ok {
		t.Error("after the indicated wait the request must be allowed")
	}
}

func TestLimiterSeparatesKeys(t *testing.T) {
	k := newKeyedLimiter(Limit{Requests: 1, Period: time.Minute})
	now := time.Now()
	k.allow("10.0.0.1", now)

	if _, ok := k.allow("10.0.0.2", now); !ok {
		t.Error("another IP has its own quota")
	}
	if _, ok := k.allow("10.0.0.1", now); ok {
		t.Error("the first IP already used up its quota")
	}
}

func TestLimiterPurgesIdleKeys(t *testing.T) {
	k := newKeyedLimiter(Limit{Requests: 5, Period: time.Minute})
	start := time.Now()
	k.allow("old", start)
	k.allow("recent", start.Add(9*time.Minute))

	k.allow("other", start.Add(11*time.Minute))
	if _, exists := k.entries["old"]; exists {
		t.Error("a key unused for more than 10 minutes must be deleted")
	}
	if _, exists := k.entries["recent"]; !exists {
		t.Error("a recently used key must be kept")
	}

	long := newKeyedLimiter(Limit{Requests: 5, Period: time.Hour})
	if long.idleTTL != time.Hour {
		t.Errorf("with long periods keys must not be deleted before the quota recovers: %s", long.idleTTL)
	}
}

func TestRateLimitOnRoute(t *testing.T) {
	s, _ := newTestServer(t, Config{})
	s.API().POST("/auth/login", RateLimit(2, time.Minute), func(c *gin.Context) { c.Status(http.StatusOK) })

	for i := range 2 {
		if resp := doRequest(s, http.MethodPost, "/api/v1/auth/login", nil, nil); resp.Code != http.StatusOK {
			t.Fatalf("request %d: %d", i+1, resp.Code)
		}
	}

	resp := doRequest(s, http.MethodPost, "/api/v1/auth/login", nil, nil)
	body := readError(t, resp)
	seconds, _ := strconv.Atoi(resp.Header().Get("Retry-After"))
	if resp.Code != http.StatusTooManyRequests || body.Code != "TOO_MANY_REQUESTS" || seconds < 1 || seconds > 30 {
		t.Errorf("status=%d body=%+v retry-after=%q", resp.Code, body, resp.Header().Get("Retry-After"))
	}
	if body.Message != "Demasiadas solicitudes, intente de nuevo en "+inSeconds(seconds) {
		t.Errorf("message = %q", body.Message)
	}
}

func TestGlobalAPIRateLimit(t *testing.T) {
	s, _ := newTestServer(t, Config{RateLimitPerIP: Limit{Requests: 2, Period: time.Minute}})
	s.API().GET("/trips", func(c *gin.Context) { c.Status(http.StatusOK) })

	statuses := make([]int, 3)
	for i := range statuses {
		statuses[i] = doRequest(s, http.MethodGet, "/api/v1/trips", nil, nil).Code
	}
	if statuses[0] != http.StatusOK || statuses[1] != http.StatusOK || statuses[2] != http.StatusTooManyRequests {
		t.Errorf("statuses = %v, want [200 200 429]", statuses)
	}

	for range 5 {
		if resp := doRequest(s, http.MethodGet, "/health/live", nil, nil); resp.Code != http.StatusOK {
			t.Fatalf("health must not be rate limited: %d", resp.Code)
		}
	}
}

func TestRateLimitDisabled(t *testing.T) {
	s, _ := newTestServer(t, Config{})
	s.API().GET("/trips", func(c *gin.Context) { c.Status(http.StatusOK) })
	for range 50 {
		if resp := doRequest(s, http.MethodGet, "/api/v1/trips", nil, nil); resp.Code != http.StatusOK {
			t.Fatalf("without a configured limit nothing must be rejected: %d", resp.Code)
		}
	}
}

func TestLimitString(t *testing.T) {
	cases := map[Limit]string{
		{Requests: 600, Period: time.Minute}:           "600/1m",
		{Requests: 10, Period: time.Second}:            "10/1s",
		{Requests: 5, Period: 2 * time.Hour}:           "5/2h",
		{Requests: 3, Period: 1500 * time.Millisecond}: "3/1.5s",
		{}: "0",
	}
	for limit, want := range cases {
		if got := limit.String(); got != want {
			t.Errorf("%+v.String() = %q, want %q", limit, got, want)
		}
	}
}
