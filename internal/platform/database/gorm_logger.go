package database

import (
	"context"
	"errors"
	"fmt"
	"time"

	"moravia-control/internal/platform/logging"

	"go.uber.org/zap"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

const component = "database"

var (
	_ gormlogger.Interface = (*gormLogger)(nil)
	_ gorm.ParamsFilter    = (*gormLogger)(nil)
)

// gormLogger envía los mensajes de GORM a zap:
//
//   - errores de SQL, salvo "no encontrado": advertencia con la consulta; la
//     severidad final la decide quien maneja el error.
//   - consultas más lentas que el umbral: advertencia.
//   - todas las consultas: debug, solo con LogAllQueries.
//
// Si el context trae el logger de la petición, lo usa, así el registro lleva
// request_id. Sin LogAllQueries las consultas se registran con marcadores
// ($1, $2...) en vez de valores, para no exponer datos personales.
type gormLogger struct {
	logger        *zap.Logger
	level         gormlogger.LogLevel
	slowThreshold time.Duration
	logAll        bool
}

func newGormLogger(logger *zap.Logger, cfg Config) *gormLogger {
	level := gormlogger.Warn
	if cfg.LogAllQueries {
		level = gormlogger.Info
	}
	return &gormLogger{
		logger:        logger.Named(component),
		level:         level,
		slowThreshold: cfg.SlowQueryThreshold,
		logAll:        cfg.LogAllQueries,
	}
}

// loggerFor devuelve el logger de la petición si ctx trae uno, o el de database.
func (l *gormLogger) loggerFor(ctx context.Context) *zap.Logger {
	if logger, ok := logging.Lookup(ctx); ok {
		return logger.Named(component)
	}
	return l.logger
}

func (l *gormLogger) LogMode(level gormlogger.LogLevel) gormlogger.Interface {
	clone := *l
	clone.level = level
	return &clone
}

func (l *gormLogger) Info(ctx context.Context, msg string, data ...any) {
	if l.level >= gormlogger.Info {
		l.loggerFor(ctx).Info(fmt.Sprintf(msg, data...))
	}
}

func (l *gormLogger) Warn(ctx context.Context, msg string, data ...any) {
	if l.level >= gormlogger.Warn {
		l.loggerFor(ctx).Warn(fmt.Sprintf(msg, data...))
	}
}

func (l *gormLogger) Error(ctx context.Context, msg string, data ...any) {
	if l.level >= gormlogger.Error {
		l.loggerFor(ctx).Error(fmt.Sprintf(msg, data...))
	}
}

func (l *gormLogger) Trace(ctx context.Context, start time.Time, query func() (string, int64), err error) {
	if l.level <= gormlogger.Silent {
		return
	}
	elapsed := time.Since(start)
	switch {
	case err != nil && !errors.Is(err, gorm.ErrRecordNotFound) && l.level >= gormlogger.Error:
		l.loggerFor(ctx).Warn("query failed", append(queryFields(query, elapsed), zap.Error(err))...)
	case l.slowThreshold > 0 && elapsed > l.slowThreshold && l.level >= gormlogger.Warn:
		l.loggerFor(ctx).Warn("slow query", queryFields(query, elapsed)...)
	case l.level >= gormlogger.Info:
		l.loggerFor(ctx).Debug("query", queryFields(query, elapsed)...)
	}
}

// ParamsFilter lo llama GORM antes de armar el texto de la consulta que se
// registra; no afecta la consulta que se ejecuta.
func (l *gormLogger) ParamsFilter(_ context.Context, sql string, params ...any) (string, []any) {
	if l.logAll {
		return sql, params
	}
	return sql, nil
}

func queryFields(query func() (string, int64), elapsed time.Duration) []zap.Field {
	sql, rows := query()
	return []zap.Field{
		zap.String("sql", sql),
		zap.Int64("rows", rows),
		zap.Duration("duration", elapsed),
	}
}
