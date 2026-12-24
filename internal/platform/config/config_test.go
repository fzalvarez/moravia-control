package config

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"moravia-control/internal/platform/database"
	"moravia-control/internal/platform/logging"
	"moravia-control/internal/platform/security"
	"moravia-control/internal/platform/server"
	"moravia-control/pkg/apperror"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

// envFrom arma una fuente de variables a partir de un mapa.
func envFrom(vars map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		value, ok := vars[name]
		return value, ok
	}
}

// testTokenSecret no contiene la palabra "secret", para que la prueba de logs
// detecte si se filtra.
const testTokenSecret = "0123456789abcdef0123456789abcdef"

func minimalEnv(appEnv string) map[string]string {
	return map[string]string{
		"APP_ENV":           appEnv,
		"DB_HOST":           "localhost",
		"DB_USER":           "postgres",
		"DB_PASSWORD":       "secret",
		"DB_NAME":           "moravia_control",
		"AUTH_TOKEN_SECRET": testTokenSecret,
	}
}

func TestDevelopmentDefaults(t *testing.T) {
	cfg, err := load(envFrom(minimalEnv("development")))
	if err != nil {
		t.Fatal(err)
	}

	want := Config{
		Environment: EnvDevelopment,
		Version:     "dev",
		Logging: logging.Config{
			Level: "debug", Format: "console", Service: "moravia-control", Version: "dev", Environment: "development",
		},
		Database: database.Config{
			Host: "localhost", Port: 5432, User: "postgres", Password: "secret", Name: "moravia_control",
			SSLMode:            "disable",
			MaxOpenConns:       25,
			MaxIdleConns:       25,
			ConnMaxLifetime:    30 * time.Minute,
			ConnMaxIdleTime:    5 * time.Minute,
			SlowQueryThreshold: 200 * time.Millisecond,
		},
		MigrateOnStart: true,
		Server: server.Config{
			Port:           8081,
			CORSOrigins:    []string{"http://localhost:5174"},
			MaxBodySize:    1 << 20,
			RateLimitPerIP: server.Limit{Requests: 600, Period: time.Minute},
		},
		Auth: security.Config{
			TokenSecret:     testTokenSecret,
			AccessTokenTTL:  15 * time.Minute,
			RefreshTokenTTL: 7 * 24 * time.Hour,
			MaxFailedLogins: 5,
			LockoutDuration: 15 * time.Minute,
			LoginRateLimit:  server.Limit{Requests: 30, Period: time.Minute},
		},
		Admin:   InitialAdministrator{Username: "admin", FirstName: "Administrador", LastName: "General"},
		Moravia: defaultMoravia,
	}
	if !reflect.DeepEqual(cfg, want) {
		t.Errorf("config =\n%+v\nwant\n%+v", cfg, want)
	}
}

func TestProductionDefaults(t *testing.T) {
	cfg, err := load(envFrom(minimalEnv("production")))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Logging.Level != "info" || cfg.Logging.Format != "json" || cfg.Database.SSLMode != "" ||
		cfg.Server.CORSOrigins != nil || cfg.MigrateOnStart || !cfg.Auth.SecureCookies {
		t.Errorf("production values: logging=%+v ssl_mode=%q cors=%v migrate=%v secure_cookies=%v",
			cfg.Logging, cfg.Database.SSLMode, cfg.Server.CORSOrigins, cfg.MigrateOnStart, cfg.Auth.SecureCookies)
	}
}

func TestServerSection(t *testing.T) {
	vars := minimalEnv("production")
	vars["SERVER_PORT"] = "9000"
	vars["SERVER_CORS_ORIGINS"] = "https://app.example.com, http://localhost:5173,"
	vars["SERVER_TRUSTED_PROXIES"] = "10.0.0.0/8,192.168.1.10"
	vars["SERVER_MAX_BODY_SIZE"] = "2 mb"
	vars["SERVER_RATE_LIMIT_PER_IP"] = "120/30s"

	cfg, err := load(envFrom(vars))
	if err != nil {
		t.Fatal(err)
	}
	want := server.Config{
		Port:           9000,
		CORSOrigins:    []string{"https://app.example.com", "http://localhost:5173"},
		TrustedProxies: []string{"10.0.0.0/8", "192.168.1.10"},
		MaxBodySize:    2 << 20,
		RateLimitPerIP: server.Limit{Requests: 120, Period: 30 * time.Second},
	}
	if !reflect.DeepEqual(cfg.Server, want) {
		t.Errorf("server = %+v, want %+v", cfg.Server, want)
	}

	vars["SERVER_RATE_LIMIT_PER_IP"] = "0"
	if cfg, err := load(envFrom(vars)); err != nil || cfg.Server.RateLimitPerIP.Enabled() {
		t.Errorf("\"0\" must disable the limit: %+v %v", cfg.Server.RateLimitPerIP, err)
	}
}

func TestLoginRateLimit(t *testing.T) {
	vars := minimalEnv("production")
	vars["AUTH_LOGIN_RATE_LIMIT"] = "60/2m"
	cfg, err := load(envFrom(vars))
	if err != nil || cfg.Auth.LoginRateLimit != (server.Limit{Requests: 60, Period: 2 * time.Minute}) {
		t.Errorf("login limit = %+v, err = %v", cfg.Auth.LoginRateLimit, err)
	}
}

func TestParseSize(t *testing.T) {
	cases := map[string]int64{"1048576": 1 << 20, "512KB": 512 << 10, "1MB": 1 << 20, "10 mb": 10 << 20, "2GB": 2 << 30, "300B": 300}
	for raw, want := range cases {
		if bytes, ok := parseSize(raw); !ok || bytes != want {
			t.Errorf("parseSize(%q) = %d %v, want %d", raw, bytes, ok, want)
		}
	}
	for _, raw := range []string{"10 megs", "-1MB", "MB", "1.5MB"} {
		if _, ok := parseSize(raw); ok {
			t.Errorf("parseSize(%q) must fail", raw)
		}
	}
}

func TestExplicitValues(t *testing.T) {
	vars := minimalEnv("Development") // las opciones no distinguen mayúsculas
	for name, value := range map[string]string{
		"LOG_LEVEL":               "WARN",
		"LOG_FORMAT":              "json",
		"DB_PORT":                 " 5440 ",
		"DB_SSL_MODE":             "require",
		"DB_MAX_OPEN_CONNS":       "40",
		"DB_MAX_IDLE_CONNS":       "10",
		"DB_CONN_MAX_LIFETIME":    "1h",
		"DB_CONN_MAX_IDLE_TIME":   "90s",
		"DB_SLOW_QUERY_THRESHOLD": "50ms",
		"DB_LOG_ALL_QUERIES":      "TRUE",
	} {
		vars[name] = value
	}

	cfg, err := load(envFrom(vars))
	if err != nil {
		t.Fatal(err)
	}
	db := cfg.Database
	if cfg.Environment != EnvDevelopment || cfg.Logging.Level != "warn" || cfg.Logging.Format != "json" ||
		db.Port != 5440 || db.SSLMode != "require" || db.MaxOpenConns != 40 || db.MaxIdleConns != 10 ||
		db.ConnMaxLifetime != time.Hour || db.ConnMaxIdleTime != 90*time.Second ||
		db.SlowQueryThreshold != 50*time.Millisecond || !db.LogAllQueries {
		t.Errorf("config = %+v", cfg)
	}
}

func TestReportsAllProblemsAtOnce(t *testing.T) {
	_, err := load(envFrom(map[string]string{
		"LOG_FORMAT":              "xml",
		"DB_HOST":                 "localhost",
		"DB_PORT":                 "54a0",
		"DB_USER":                 "postgres",
		"DB_NAME":                 "moravia_control",
		"DB_SLOW_QUERY_THRESHOLD": "2 seconds",
		"DB_LOG_ALL_QUERIES":      "yes",
	}))

	e, ok := apperror.As(err)
	if !ok || e.Code() != codeInvalidConfig || e.Kind() != apperror.KindInvalid {
		t.Fatalf("want INVALID_CONFIG, got %v", err)
	}

	want := []string{"APP_ENV", "LOG_FORMAT", "DB_PORT", "DB_PASSWORD", "DB_SLOW_QUERY_THRESHOLD", "DB_LOG_ALL_QUERIES", "AUTH_TOKEN_SECRET"}
	fields, _ := e.Details().([]apperror.InvalidField)
	if len(fields) != len(want) {
		t.Fatalf("want %d problems, got %d: %s", len(want), len(fields), e.Message())
	}
	for i, name := range want {
		if fields[i].Field != name || !strings.Contains(e.Message(), name+":") {
			t.Errorf("problem %d: %+v; message: %s", i, fields[i], e.Message())
		}
	}
}

func TestRanges(t *testing.T) {
	cases := map[string]map[string]string{
		"port out of range":        {"DB_PORT": "70000"},
		"no connections":           {"DB_MAX_OPEN_CONNS": "0"},
		"more idle than open":      {"DB_MAX_OPEN_CONNS": "5", "DB_MAX_IDLE_CONNS": "10"},
		"negative duration":        {"DB_CONN_MAX_IDLE_TIME": "-5m"},
		"unknown SSL mode":         {"DB_SSL_MODE": "yes"},
		"origin with trailing /":   {"SERVER_CORS_ORIGINS": "https://app.example.com/"},
		"origin without scheme":    {"SERVER_CORS_ORIGINS": "app.example.com"},
		"invalid proxy":            {"SERVER_TRUSTED_PROXIES": "10.0.0.0/33"},
		"meaningless size":         {"SERVER_MAX_BODY_SIZE": "10 megs"},
		"size too small":           {"SERVER_MAX_BODY_SIZE": "100B"},
		"limit without period":     {"SERVER_RATE_LIMIT_PER_IP": "600"},
		"limit with text":          {"SERVER_RATE_LIMIT_PER_IP": "many/1m"},
		"negative limit":           {"SERVER_RATE_LIMIT_PER_IP": "-5/1m"},
		"limit with a zero period": {"SERVER_RATE_LIMIT_PER_IP": "10/0s"},
		"short token secret":       {"AUTH_TOKEN_SECRET": "123"},
		"no failed logins":         {"AUTH_MAX_FAILED_LOGINS": "0"},
		"login limit with text":    {"AUTH_LOGIN_RATE_LIMIT": "thirty/1m"},
	}
	for name, extra := range cases {
		vars := minimalEnv("development")
		for key, value := range extra {
			vars[key] = value
		}
		if _, err := load(envFrom(vars)); !apperror.IsKind(err, apperror.KindInvalid) {
			t.Errorf("%s: want a configuration error, got %v", name, err)
		}
	}
}

func TestLogAllQueriesForbiddenInProduction(t *testing.T) {
	vars := minimalEnv("production")
	vars["DB_LOG_ALL_QUERIES"] = "true"
	_, err := load(envFrom(vars))
	if e, ok := apperror.As(err); !ok || !strings.Contains(e.Message(), "DB_LOG_ALL_QUERIES") {
		t.Errorf("want an error for DB_LOG_ALL_QUERIES in production, got %v", err)
	}
}

func TestEmptyVarCountsAsUnset(t *testing.T) {
	vars := minimalEnv("development")
	vars["DB_SSL_MODE"] = ""
	vars["DB_PORT"] = "   "
	cfg, err := load(envFrom(vars))
	if err != nil || cfg.Database.SSLMode != "disable" || cfg.Database.Port != 5432 {
		t.Errorf("err=%v ssl_mode=%q port=%d", err, cfg.Database.SSLMode, cfg.Database.Port)
	}

	vars["DB_HOST"] = "  "
	if _, err := load(envFrom(vars)); !apperror.IsKind(err, apperror.KindInvalid) {
		t.Errorf("a blank DB_HOST must count as missing, got %v", err)
	}
}

func TestInitialAdministrator(t *testing.T) {
	vars := minimalEnv("development")
	vars["ADMIN_USERNAME"] = " Jefe.Sistemas "
	vars["ADMIN_PASSWORD"] = "Temporal2026x"
	vars["ADMIN_FIRST_NAME"] = "Rosa"
	vars["ADMIN_LAST_NAME"] = "Huamán"
	vars["ADMIN_EMAIL"] = "rosa@empresa.com"
	cfg, err := load(envFrom(vars))
	want := InitialAdministrator{Username: "Jefe.Sistemas", Password: "Temporal2026x", FirstName: "Rosa", LastName: "Huamán", Email: "rosa@empresa.com"}
	if err != nil || cfg.Admin != want {
		t.Errorf("admin = %+v, err = %v", cfg.Admin, err)
	}

	for _, invalid := range []string{"rosa", "Rosa <rosa@empresa.com>", "rosa@"} {
		vars["ADMIN_EMAIL"] = invalid
		_, err := load(envFrom(vars))
		if e, ok := apperror.As(err); !ok || !strings.Contains(e.Message(), "ADMIN_EMAIL") {
			t.Errorf("%q must be rejected, got %v", invalid, err)
		}
	}
}

func TestShortTokenSecret(t *testing.T) {
	vars := minimalEnv("development")
	vars["AUTH_TOKEN_SECRET"] = "  short-secret-value  "
	_, err := load(envFrom(vars))
	if e, ok := apperror.As(err); !ok || strings.Contains(e.Message(), "short-secret-value") {
		t.Errorf("a short secret must be rejected without showing it: %v", err)
	}
}

func TestLoggedConfigHidesPassword(t *testing.T) {
	vars := minimalEnv("production")
	vars["ADMIN_PASSWORD"] = "Temporal2026x"
	cfg, err := load(envFrom(vars))
	if err != nil {
		t.Fatal(err)
	}

	core, logs := observer.New(zapcore.DebugLevel)
	zap.New(core).Info("config loaded", zap.Object("config", cfg))

	logged := fmt.Sprint(logs.All()[0].ContextMap())
	if strings.Contains(logged, "secret") || strings.Contains(logged, "Temporal2026x") || !strings.Contains(logged, "***") ||
		!strings.Contains(logged, "database") || !strings.Contains(logged, "logging") ||
		!strings.Contains(logged, "server") || !strings.Contains(logged, "initial_admin") {
		t.Errorf("unexpected log entry: %s", logged)
	}
}

// envFileVars son las que se definen en el .env de las pruebas de Load.
var envFileVars = []string{"APP_ENV", "DB_HOST", "DB_USER", "DB_PASSWORD", "DB_NAME", "AUTH_TOKEN_SECRET"}

// unsetEnv quita las variables del proceso durante la prueba y las
// restaura al terminar, porque godotenv las escribe en el entorno del proceso.
func unsetEnv(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		if prev, existed := os.LookupEnv(name); existed {
			t.Cleanup(func() { os.Setenv(name, prev) })
		} else {
			t.Cleanup(func() { os.Unsetenv(name) })
		}
		os.Unsetenv(name)
	}
}

func writeEnvFile(t *testing.T, content string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
}

func TestLoadReadsEnvFileWithoutOverriding(t *testing.T) {
	unsetEnv(t, envFileVars...)
	writeEnvFile(t, "APP_ENV=development\nDB_HOST=from-file\nDB_USER=postgres\nDB_PASSWORD=secret\nDB_NAME=moravia_control\nAUTH_TOKEN_SECRET="+testTokenSecret+"\n")
	t.Setenv("DB_HOST", "from-env")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Database.Host != "from-env" || cfg.Database.User != "postgres" {
		t.Errorf("host=%q user=%q: the file must not override variables already set", cfg.Database.Host, cfg.Database.User)
	}
}

func TestLoadWithoutEnvFile(t *testing.T) {
	unsetEnv(t, envFileVars...)
	t.Chdir(t.TempDir())
	if _, err := Load(); !apperror.IsKind(err, apperror.KindInvalid) || strings.Contains(err.Error(), ".env") {
		t.Errorf("without .env or variables it must report the missing ones, got %v", err)
	}
}

func TestLoadWithMalformedEnvFile(t *testing.T) {
	unsetEnv(t, envFileVars...)
	writeEnvFile(t, "THIS IS NOT A VARIABLE\n")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), ".env") {
		t.Errorf("a malformed .env must be reported, got %v", err)
	}
}

var defaultMoravia = MoraviaConfig{
	BackendHost: "control-api.odyssoft.com", DomainBase: "odyssoft.com", VercelCNAME: "cname.vercel-dns.com",
	AdminProject: "moravia-frontend", PortalProject: "moravia-portal",
}

func TestMoravia(t *testing.T) {
	env := minimalEnv("production")
	env["MORAVIA_BACKEND_URL"] = "http://moravia-backend:8000"
	if _, err := load(envFrom(env)); err == nil || !strings.Contains(err.Error(), "MORAVIA_CONTROL_TOKEN") {
		t.Fatalf("without token: err = %v, want MORAVIA_CONTROL_TOKEN required", err)
	}
	env["MORAVIA_CONTROL_TOKEN"] = "corto"
	if _, err := load(envFrom(env)); err == nil || !strings.Contains(err.Error(), "MORAVIA_CONTROL_TOKEN") {
		t.Fatalf("short token: err = %v, want MORAVIA_CONTROL_TOKEN min", err)
	}
	env["MORAVIA_CONTROL_TOKEN"] = strings.Repeat("t", 40)
	env["MORAVIA_DOMAIN_BASE"] = "example.com"
	env["MORAVIA_SERVER_IP"] = "34.26.214.120"
	cfg, err := load(envFrom(env))
	if err != nil {
		t.Fatal(err)
	}
	want := MoraviaConfig{
		BackendURL: "http://moravia-backend:8000", BackendHost: "control-api.example.com", Token: strings.Repeat("t", 40),
		DomainBase: "example.com", ServerIP: "34.26.214.120", VercelCNAME: "cname.vercel-dns.com",
		AdminProject: "moravia-frontend", PortalProject: "moravia-portal",
	}
	if cfg.Moravia != want {
		t.Errorf("moravia = %+v, want %+v", cfg.Moravia, want)
	}
}
