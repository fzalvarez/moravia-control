package database

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"moravia-control/pkg/apperror"

	"github.com/jackc/pgx/v5/pgconn"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest"
	"go.uber.org/zap/zaptest/observer"
	"gorm.io/gorm"
)

func TestDSNEscapesCredentialsForPgx(t *testing.T) {
	cfg := Config{
		Host:     "localhost",
		Port:     5440,
		User:     "app user",
		Password: `p@ss:with/odd?&='"`,
		Name:     "moravia_control",
		SSLMode:  "disable",
	}

	pgx, err := pgconn.ParseConfig(cfg.dsn())
	if err != nil {
		t.Fatalf("pgx could not parse the DSN: %v", err)
	}
	if pgx.User != cfg.User || pgx.Password != cfg.Password || pgx.Database != cfg.Name {
		t.Errorf("credentials badly escaped: user=%q password=%q database=%q", pgx.User, pgx.Password, pgx.Database)
	}
	if pgx.Host != "localhost" || pgx.Port != 5440 || pgx.ConnectTimeout != 5*time.Second {
		t.Errorf("host=%q port=%d timeout=%s", pgx.Host, pgx.Port, pgx.ConnectTimeout)
	}
	if pgx.RuntimeParams["TimeZone"] != "UTC" || pgx.RuntimeParams["application_name"] != "moravia-control" {
		t.Errorf("session parameters = %v", pgx.RuntimeParams)
	}
	if pgx.TLSConfig != nil {
		t.Error("with sslmode=disable TLS must not be configured")
	}
}

func TestDSNWithoutSSLModeOmitsParam(t *testing.T) {
	u, err := url.Parse(Config{Host: "h", Name: "n"}.withDefaults().dsn())
	if err != nil {
		t.Fatal(err)
	}
	if u.Query().Has("sslmode") {
		t.Error("without SSLMode, sslmode must not be sent so pgx uses its default")
	}
}

func TestDefaults(t *testing.T) {
	cfg := Config{}.withDefaults()
	if cfg.Port != 5432 || cfg.MaxOpenConns != 25 || cfg.MaxIdleConns != 25 ||
		cfg.ConnMaxLifetime != 30*time.Minute || cfg.ConnMaxIdleTime != 5*time.Minute ||
		cfg.SlowQueryThreshold != 200*time.Millisecond {
		t.Errorf("defaults = %+v", cfg)
	}

	custom := Config{MaxOpenConns: 10}.withDefaults()
	if custom.MaxOpenConns != 10 || custom.MaxIdleConns != 10 {
		t.Errorf("idle conns must follow open conns: %+v", custom)
	}
}

func TestLoggedConfigHidesPassword(t *testing.T) {
	core, logs := observer.New(zapcore.DebugLevel)
	cfg := Config{Host: "db", User: "app", Password: "real-secret", Name: "md"}
	zap.New(core).Info("config", zap.Any("database", cfg))

	logged := fmt.Sprint(logs.All()[0].ContextMap())
	if strings.Contains(logged, "real-secret") || !strings.Contains(logged, "***") {
		t.Errorf("the password was not hidden: %s", logged)
	}
}

func TestConnectFailsWhenDatabaseIsDown(t *testing.T) {
	cfg := Config{Host: "127.0.0.1", Port: 1, User: "u", Name: "n", SSLMode: "disable"}
	_, err := Connect(context.Background(), cfg, zap.NewNop())
	if !apperror.IsKind(err, apperror.KindUnavailable) {
		t.Errorf("want an Unavailable error, got %v", err)
	}
}

// connectTestDB conecta a la base de MORAVIA_CONTROL_TEST_DB_URL
// (p. ej. postgres://postgres:postgres@localhost:5441/postgres?sslmode=disable)
// o salta la prueba si no está definida.
func connectTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	value := os.Getenv("MORAVIA_CONTROL_TEST_DB_URL")
	if value == "" {
		t.Skip("MORAVIA_CONTROL_TEST_DB_URL is not set")
	}
	u, err := url.Parse(value)
	if err != nil {
		t.Fatalf("invalid MORAVIA_CONTROL_TEST_DB_URL: %v", err)
	}
	port, _ := strconv.Atoi(u.Port())
	password, _ := u.User.Password()
	cfg := Config{
		Host:     u.Hostname(),
		Port:     port,
		User:     u.User.Username(),
		Password: password,
		Name:     strings.TrimPrefix(u.Path, "/"),
		SSLMode:  u.Query().Get("sslmode"),
	}

	db, err := Connect(context.Background(), cfg, zaptest.NewLogger(t))
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { _ = Close(db) })
	return db
}

type testRow struct {
	ID   int
	Name string
}

func (testRow) TableName() string { return "database_test_rows" }

func createTestTable(t *testing.T, db *gorm.DB) {
	t.Helper()
	stmts := []string{
		`DROP TABLE IF EXISTS database_test_rows`,
		`CREATE TABLE database_test_rows (
			id   INT PRIMARY KEY,
			name TEXT NOT NULL CONSTRAINT uq_database_test_rows_name UNIQUE
		)`,
	}
	for _, stmt := range stmts {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatalf("prepare table: %v", err)
		}
	}
	t.Cleanup(func() { db.Exec(`DROP TABLE IF EXISTS database_test_rows`) })
}

func countRows(t *testing.T, db *gorm.DB) int64 {
	t.Helper()
	var total int64
	if err := db.Model(&testRow{}).Count(&total).Error; err != nil {
		t.Fatalf("count rows: %v", err)
	}
	return total
}

func TestConnectAndPing(t *testing.T) {
	db := connectTestDB(t)
	if err := Ping(context.Background(), db); err != nil {
		t.Errorf("Ping: %v", err)
	}
}

// TestTimestampsAreReadInUTC: la misma fecha sale igual al crear (Go) y al
// leer (la base), sin importar la zona horaria del equipo.
func TestTimestampsAreReadInUTC(t *testing.T) {
	db := connectTestDB(t)
	var got time.Time
	if err := db.Raw(`SELECT '2026-11-07 10:30:00.123456-05'::timestamptz`).Scan(&got).Error; err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 11, 7, 15, 30, 0, 123456000, time.UTC)
	if got.Location() != time.UTC || !got.Equal(want) || got.Format(time.RFC3339Nano) != "2026-11-07T15:30:00.123456Z" {
		t.Errorf("got %s (%s), want %s in UTC", got, got.Location(), want)
	}
}

func TestNow(t *testing.T) {
	now := Now()
	if now.Location() != time.UTC || now.Nanosecond()%1000 != 0 {
		t.Errorf("Now() = %s: must be UTC with microsecond precision", now.Format(time.RFC3339Nano))
	}
}
