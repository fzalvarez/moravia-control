package config

import (
	"errors"
	"io/fs"
	"os"
	"time"

	"moravia-control/internal/platform/database"
	"moravia-control/internal/platform/logging"
	"moravia-control/internal/platform/security"
	"moravia-control/internal/platform/server"
	"moravia-control/pkg/apperror"

	"github.com/joho/godotenv"
	"go.uber.org/zap/zapcore"
)

type Environment string

const (
	EnvDevelopment Environment = "development"
	EnvProduction  Environment = "production"
)

const serviceName = "moravia-control"

// version se inyecta al compilar:
//
//	go build -ldflags "-X moravia-control/internal/platform/config.version=1.4.0" ./cmd/api
var version = "dev"

var sslModes = []string{"disable", "allow", "prefer", "require", "verify-ca", "verify-full"}

// minSecretLength evita claves y secretos que se puedan adivinar.
const minSecretLength = 32

// Config reúne la configuración de toda la plataforma.
type Config struct {
	Environment    Environment
	Version        string
	Logging        logging.Config
	Database       database.Config
	MigrateOnStart bool // aplica las migraciones pendientes al iniciar la aplicación
	Server         server.Config
	Auth           security.Config
	// Admin es el administrador que se crea al arrancar si no hay usuarios.
	Admin InitialAdministrator
	// Moravia es la conexión con moravia-backend (spec 019).
	Moravia MoraviaConfig
}

// Load lee las variables de entorno y, si existe, el archivo .env del
// directorio actual, sin pisar variables ya definidas. Si hay problemas, los
// devuelve todos juntos en un solo error.
func Load() (Config, error) {
	if err := godotenv.Load(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Config{}, apperror.Invalid(codeInvalidConfig, "could not read .env file").Wrap(err)
	}
	return load(os.LookupEnv)
}

func load(lookup func(string) (string, bool)) (Config, error) {
	r := &envReader{lookup: lookup}

	env := Environment(r.requiredOption("APP_ENV", string(EnvDevelopment), string(EnvProduction)))
	isDev := env == EnvDevelopment

	cfg := Config{
		Environment: env,
		Version:     version,
		Logging: logging.Config{
			Level:       r.option("LOG_LEVEL", choose(isDev, "debug", "info"), "debug", "info", "warn", "error"),
			Format:      r.option("LOG_FORMAT", choose(isDev, logging.FormatConsole, logging.FormatJSON), logging.FormatJSON, logging.FormatConsole),
			Service:     serviceName,
			Version:     version,
			Environment: string(env),
		},
		Database: database.Config{
			Host:               r.required("DB_HOST"),
			Port:               r.int("DB_PORT", 5432, 1, 65535),
			User:               r.required("DB_USER"),
			Password:           r.required("DB_PASSWORD"),
			Name:               r.required("DB_NAME"),
			SSLMode:            r.option("DB_SSL_MODE", choose(isDev, "disable", ""), sslModes...),
			MaxOpenConns:       r.int("DB_MAX_OPEN_CONNS", 25, 1, 1000),
			MaxIdleConns:       r.int("DB_MAX_IDLE_CONNS", 0, 0, 1000),
			ConnMaxLifetime:    r.duration("DB_CONN_MAX_LIFETIME", 30*time.Minute),
			ConnMaxIdleTime:    r.duration("DB_CONN_MAX_IDLE_TIME", 5*time.Minute),
			SlowQueryThreshold: r.duration("DB_SLOW_QUERY_THRESHOLD", 200*time.Millisecond),
			LogAllQueries:      r.bool("DB_LOG_ALL_QUERIES", false),
		},
		MigrateOnStart: r.bool("DB_MIGRATE_ON_START", isDev),
		Server: server.Config{
			// 8081 por defecto: en local corre junto a moravia-backend (8000).
			Port:           r.int("SERVER_PORT", 8081, 1, 65535),
			CORSOrigins:    r.origins("SERVER_CORS_ORIGINS", choose(isDev, []string{"http://localhost:5174"}, nil)),
			TrustedProxies: r.networks("SERVER_TRUSTED_PROXIES"),
			MaxBodySize:    r.size("SERVER_MAX_BODY_SIZE", 1<<20, 1<<10, 1<<30),
			RateLimitPerIP: r.rateLimit("SERVER_RATE_LIMIT_PER_IP", server.Limit{Requests: 600, Period: time.Minute}),
		},
		Auth: security.Config{
			TokenSecret:     r.requiredSecret("AUTH_TOKEN_SECRET", minSecretLength),
			AccessTokenTTL:  r.duration("AUTH_ACCESS_TOKEN_TTL", 15*time.Minute),
			RefreshTokenTTL: r.duration("AUTH_REFRESH_TOKEN_TTL", 7*24*time.Hour),
			MaxFailedLogins: r.int("AUTH_MAX_FAILED_LOGINS", 5, 1, 100),
			LockoutDuration: r.duration("AUTH_LOCKOUT_DURATION", 15*time.Minute),
			LoginRateLimit:  r.rateLimit("AUTH_LOGIN_RATE_LIMIT", security.DefaultLoginRateLimit),
			// En producción el front se sirve por HTTPS: la cookie del refresh
			// token no debe viajar sin cifrar.
			SecureCookies: !isDev,
		},
		Admin:   r.initialAdministrator(),
		Moravia: r.moravia(),
	}

	dbCfg := &cfg.Database
	switch {
	case dbCfg.MaxIdleConns == 0:
		dbCfg.MaxIdleConns = dbCfg.MaxOpenConns
	case dbCfg.MaxIdleConns > dbCfg.MaxOpenConns:
		r.invalid("DB_MAX_IDLE_CONNS", "range", "", "cannot exceed DB_MAX_OPEN_CONNS")
	}
	if env == EnvProduction && dbCfg.LogAllQueries {
		r.invalid("DB_LOG_ALL_QUERIES", "environment", "", "not allowed in production: it would log personal data")
	}

	if err := r.err(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// MarshalLogObject permite registrar la configuración cargada con
// zap.Object("config", cfg). Cada sección oculta sus secretos.
func (c Config) MarshalLogObject(enc zapcore.ObjectEncoder) error {
	enc.AddString("environment", string(c.Environment))
	enc.AddString("version", c.Version)
	enc.AddBool("migrate_on_start", c.MigrateOnStart)
	if err := enc.AddObject("logging", c.Logging); err != nil {
		return err
	}
	if err := enc.AddObject("database", c.Database); err != nil {
		return err
	}
	if err := enc.AddObject("server", c.Server); err != nil {
		return err
	}
	if err := enc.AddObject("auth", c.Auth); err != nil {
		return err
	}
	if err := enc.AddObject("initial_admin", c.Admin); err != nil {
		return err
	}
	return enc.AddObject("moravia", c.Moravia)
}

func choose[T any](cond bool, ifTrue, ifFalse T) T {
	if cond {
		return ifTrue
	}
	return ifFalse
}
