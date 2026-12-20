package database

import (
	"context"
	"net"
	"net/url"
	"strconv"
	"time"

	"moravia-control/pkg/apperror"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/stdlib"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

const pingTimeout = 5 * time.Second

// Config de la conexión; la llena el paquete config. Los campos del pool en
// cero toman los valores por defecto.
type Config struct {
	Host     string
	Port     int // 5432
	User     string
	Password string
	Name     string
	SSLMode  string // disable en local; verify-full en producción. Vacío usa el valor de pgx (prefer)

	MaxOpenConns       int           // 25
	MaxIdleConns       int           // igual a las abiertas, para no reabrir conexiones con carga
	ConnMaxLifetime    time.Duration // 30m
	ConnMaxIdleTime    time.Duration // 5m
	SlowQueryThreshold time.Duration // 200ms: las más lentas se registran como advertencia
	LogAllQueries      bool          // solo en desarrollo: registra cada consulta con sus valores
}

// MarshalLogObject permite registrar la configuración sin exponer la clave,
// tanto con zap.Object como con zap.Any.
func (c Config) MarshalLogObject(enc zapcore.ObjectEncoder) error {
	enc.AddString("host", c.Host)
	enc.AddInt("port", c.Port)
	enc.AddString("user", c.User)
	if c.Password != "" {
		enc.AddString("password", "***")
	}
	enc.AddString("name", c.Name)
	enc.AddString("ssl_mode", c.SSLMode)
	enc.AddInt("max_open_conns", c.MaxOpenConns)
	enc.AddInt("max_idle_conns", c.MaxIdleConns)
	enc.AddDuration("conn_max_lifetime", c.ConnMaxLifetime)
	enc.AddDuration("conn_max_idle_time", c.ConnMaxIdleTime)
	enc.AddDuration("slow_query_threshold", c.SlowQueryThreshold)
	enc.AddBool("log_all_queries", c.LogAllQueries)
	return nil
}

func (c Config) withDefaults() Config {
	if c.Port == 0 {
		c.Port = 5432
	}
	if c.MaxOpenConns == 0 {
		c.MaxOpenConns = 25
	}
	if c.MaxIdleConns == 0 {
		c.MaxIdleConns = c.MaxOpenConns
	}
	if c.ConnMaxLifetime == 0 {
		c.ConnMaxLifetime = 30 * time.Minute
	}
	if c.ConnMaxIdleTime == 0 {
		c.ConnMaxIdleTime = 5 * time.Minute
	}
	if c.SlowQueryThreshold == 0 {
		c.SlowQueryThreshold = 200 * time.Millisecond
	}
	return c
}

// dsn arma la URL de conexión; url.UserPassword escapa usuario y clave.
func (c Config) dsn() string {
	params := url.Values{
		"TimeZone":         {"UTC"},
		"connect_timeout":  {"5"},
		"application_name": {"moravia-control"}, // identifica a la app en pg_stat_activity
	}
	if c.SSLMode != "" {
		params.Set("sslmode", c.SSLMode)
	}
	return (&url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(c.User, c.Password),
		Host:     net.JoinHostPort(c.Host, strconv.Itoa(c.Port)),
		Path:     c.Name,
		RawQuery: params.Encode(),
	}).String()
}

// Connect abre el pool y verifica que la base responda antes de devolverlo.
func Connect(ctx context.Context, cfg Config, logger *zap.Logger) (*gorm.DB, error) {
	cfg = cfg.withDefaults()

	connConfig, err := pgx.ParseConfig(cfg.dsn())
	if err != nil {
		return nil, apperror.Internal("parse database config", err)
	}
	pool := stdlib.OpenDB(*connConfig, stdlib.OptionAfterConnect(utcTimestamps))

	db, err := gorm.Open(postgres.New(postgres.Config{Conn: pool}), &gorm.Config{
		Logger:                 newGormLogger(logger, cfg),
		NowFunc:                func() time.Time { return time.Now().UTC() },
		SkipDefaultTransaction: true, // las escrituras simples ya son atómicas; las compuestas usan InTransaction
		DisableAutomaticPing:   true, // se verifica abajo, con tiempo límite
	})
	if err != nil {
		_ = pool.Close()
		return nil, apperror.Internal("open database connection", err)
	}

	pool.SetMaxOpenConns(cfg.MaxOpenConns)
	pool.SetMaxIdleConns(cfg.MaxIdleConns)
	pool.SetConnMaxLifetime(cfg.ConnMaxLifetime)
	pool.SetConnMaxIdleTime(cfg.ConnMaxIdleTime)

	if err := Ping(ctx, db); err != nil {
		_ = pool.Close()
		return nil, err
	}
	return db, nil
}

// utcTimestamps hace que las columnas TIMESTAMPTZ se lean en UTC. Sin esto pgx
// las devuelve en la zona horaria del equipo, y la misma fecha saldría "…Z" al
// crear un registro y "…-05:00" al leerlo. Las respuestas de la API van
// siempre en UTC.
func utcTimestamps(_ context.Context, conn *pgx.Conn) error {
	conn.TypeMap().RegisterType(&pgtype.Type{
		Name:  "timestamptz",
		OID:   pgtype.TimestamptzOID,
		Codec: &pgtype.TimestamptzCodec{ScanLocation: time.UTC},
	})
	return nil
}

// Now es la hora actual en UTC con la precisión de PostgreSQL (microsegundos):
// el valor guardado es igual al que queda en memoria, y una fecha recién
// creada compara igual a la que se lee después.
func Now() time.Time {
	return time.Now().UTC().Truncate(time.Microsecond)
}

// Ping comprueba que la base responda dentro del tiempo límite. Lo usan el
// arranque y el endpoint de salud.
func Ping(ctx context.Context, db *gorm.DB) error {
	sqlDB, err := db.DB()
	if err != nil {
		return apperror.Internal("get connection pool", err)
	}
	ctx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	if err := sqlDB.PingContext(ctx); err != nil {
		return apperror.Unavailable("DATABASE_UNAVAILABLE", "Database is not responding").Wrap(err)
	}
	return nil
}

// Close libera las conexiones del pool; se llama en el apagado ordenado.
func Close(db *gorm.DB) error {
	sqlDB, err := db.DB()
	if err != nil {
		return apperror.Internal("get connection pool", err)
	}
	if err := sqlDB.Close(); err != nil {
		return apperror.Internal("close connection pool", err)
	}
	return nil
}
