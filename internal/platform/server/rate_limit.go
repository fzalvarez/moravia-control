package server

import (
	"fmt"
	"math"
	"strconv"
	"sync"
	"time"

	"moravia-control/pkg/apperror"

	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"
)

// Limit es una cantidad de peticiones por período: {600, time.Minute} permite
// ráfagas de hasta 600 y después las libera de a poco (una cada 100 ms).
// El valor cero desactiva el límite.
type Limit struct {
	Requests int
	Period   time.Duration
}

// Enabled indica si el límite restringe algo.
func (l Limit) Enabled() bool {
	return l.Requests > 0 && l.Period > 0
}

// String muestra el límite como en la configuración: "600/1m", o "0" si está desactivado.
func (l Limit) String() string {
	if !l.Enabled() {
		return "0"
	}
	period := l.Period.String()
	for _, unit := range []struct {
		suffix   string
		duration time.Duration
	}{{"h", time.Hour}, {"m", time.Minute}, {"s", time.Second}} {
		if l.Period%unit.duration == 0 {
			period = strconv.FormatInt(int64(l.Period/unit.duration), 10) + unit.suffix
			break
		}
	}
	return fmt.Sprintf("%d/%s", l.Requests, period)
}

// KeyFunc decide a quién se le cuenta cada petición.
type KeyFunc func(*gin.Context) string

// ByIP cuenta por la IP del cliente, que respeta TrustedProxies.
func ByIP(c *gin.Context) string {
	return c.ClientIP()
}

// RateLimit limita una ruta a peticiones por período, contadas por IP:
//
//	r.POST("/reports", server.RateLimit(10, time.Minute), h.Report)
func RateLimit(requests int, period time.Duration) gin.HandlerFunc {
	return RateLimitBy(Limit{Requests: requests, Period: period}, ByIP)
}

// RateLimitBy permite elegir la clave (ByIP u otra) y recibir el límite de la
// configuración, como el del login (AUTH_LOGIN_RATE_LIMIT).
func RateLimitBy(limit Limit, key KeyFunc) gin.HandlerFunc {
	if !limit.Enabled() {
		return func(c *gin.Context) { c.Next() }
	}
	limiter := newKeyedLimiter(limit)
	return func(c *gin.Context) {
		wait, allowed := limiter.allow(key(c), time.Now())
		if !allowed {
			seconds := max(int(math.Ceil(wait.Seconds())), 1)
			c.Header("Retry-After", strconv.Itoa(seconds))
			_ = c.Error(apperror.RateLimited("TOO_MANY_REQUESTS",
				fmt.Sprintf("Demasiadas solicitudes, intente de nuevo en %s", inSeconds(seconds))))
			c.Abort()
			return
		}
		c.Next()
	}
}

func inSeconds(seconds int) string {
	if seconds == 1 {
		return "1 segundo"
	}
	return strconv.Itoa(seconds) + " segundos"
}

const purgeInterval = time.Minute

// keyedLimiter lleva un token bucket por clave. Las claves sin uso se borran
// mientras se atienden las peticiones, sin una goroutine aparte.
type keyedLimiter struct {
	mu        sync.Mutex
	limit     Limit
	every     rate.Limit
	idleTTL   time.Duration // tras este tiempo sin uso el bucket ya está lleno: se puede borrar
	entries   map[string]*limiterEntry
	lastPurge time.Time
}

type limiterEntry struct {
	limiter  *rate.Limiter
	lastUsed time.Time
}

func newKeyedLimiter(limit Limit) *keyedLimiter {
	return &keyedLimiter{
		limit:   limit,
		every:   rate.Every(limit.Period / time.Duration(limit.Requests)),
		idleTTL: max(10*time.Minute, limit.Period),
		entries: make(map[string]*limiterEntry),
	}
}

// allow descuenta una petición de la clave. Si no hay cupo devuelve cuánto
// falta para el próximo.
func (k *keyedLimiter) allow(key string, now time.Time) (time.Duration, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()

	if now.Sub(k.lastPurge) >= purgeInterval {
		k.purge(now)
	}
	e := k.entries[key]
	if e == nil {
		e = &limiterEntry{limiter: rate.NewLimiter(k.every, k.limit.Requests)}
		k.entries[key] = e
	}
	e.lastUsed = now

	reservation := e.limiter.ReserveN(now, 1)
	wait := reservation.DelayFrom(now)
	if wait == 0 {
		return 0, true
	}
	reservation.CancelAt(now) // no se atiende: devuelve el cupo reservado
	return wait, false
}

func (k *keyedLimiter) purge(now time.Time) {
	for key, e := range k.entries {
		if now.Sub(e.lastUsed) > k.idleTTL {
			delete(k.entries, key)
		}
	}
	k.lastPurge = now
}
