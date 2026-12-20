package security

import (
	"time"

	"moravia-control/internal/platform/server"

	"go.uber.org/zap/zapcore"
)

// Config de la autenticación; la llena el paquete config. Los campos en cero
// toman los valores por defecto.
type Config struct {
	TokenSecret     string        // firma HS256 de los access tokens; al menos 32 caracteres
	AccessTokenTTL  time.Duration // 15m
	RefreshTokenTTL time.Duration // 168h: una sesión sin uso vence a los 7 días
	MaxFailedLogins int           // 5 intentos fallidos bloquean la cuenta
	LockoutDuration time.Duration // 15m de bloqueo
	// LoginRateLimit son los intentos de login por IP: 30/1m. Es más alto que
	// los intentos por cuenta porque los cajeros de una oficina comparten IP;
	// el bloqueo de cada cuenta lo da MaxFailedLogins.
	LoginRateLimit server.Limit
	// SecureCookies marca la cookie del refresh token como Secure: el navegador
	// solo la envía por HTTPS. Va en producción; en desarrollo queda apagado
	// para que funcione en http://localhost.
	SecureCookies bool
}

// DefaultLoginRateLimit es el límite de login por IP si no se configura otro.
var DefaultLoginRateLimit = server.Limit{Requests: 30, Period: time.Minute}

func (c Config) WithDefaults() Config {
	if c.AccessTokenTTL == 0 {
		c.AccessTokenTTL = 15 * time.Minute
	}
	if c.RefreshTokenTTL == 0 {
		c.RefreshTokenTTL = 7 * 24 * time.Hour
	}
	if c.MaxFailedLogins == 0 {
		c.MaxFailedLogins = 5
	}
	if c.LockoutDuration == 0 {
		c.LockoutDuration = 15 * time.Minute
	}
	return c
}

// MarshalLogObject permite registrar la configuración sin exponer el secreto.
func (c Config) MarshalLogObject(enc zapcore.ObjectEncoder) error {
	if c.TokenSecret != "" {
		enc.AddString("token_signing_key", "***")
	}
	enc.AddDuration("access_token_ttl", c.AccessTokenTTL)
	enc.AddDuration("refresh_token_ttl", c.RefreshTokenTTL)
	enc.AddInt("max_failed_logins", c.MaxFailedLogins)
	enc.AddDuration("lockout_duration", c.LockoutDuration)
	enc.AddString("login_rate_limit", c.LoginRateLimit.String())
	enc.AddBool("secure_cookies", c.SecureCookies)
	return nil
}
