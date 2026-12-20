package logging

import (
	"context"
	"fmt"
	"os"
	"time"

	"moravia-control/pkg/apperror"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

const (
	FormatJSON    = "json"
	FormatConsole = "console"
)

// Muestreo en JSON: por cada mensaje repetido se registran los primeros 100 de
// cada segundo y después 1 de cada 100.
const (
	samplingFirst      = 100
	samplingThereafter = 100
	samplingTick       = time.Second
)

// Config del logger; la llena el paquete config.
type Config struct {
	Level       string // debug | info | warn | error. Vacío: info
	Format      string // json | console. Vacío: json
	Service     string // se agrega a cada línea en JSON
	Version     string // se agrega a cada línea en JSON
	Environment string // se agrega a cada línea en JSON
}

// MarshalLogObject permite registrar la configuración con zap.Object o zap.Any.
// Servicio, versión y entorno ya van en cada línea en JSON.
func (c Config) MarshalLogObject(enc zapcore.ObjectEncoder) error {
	enc.AddString("level", c.Level)
	enc.AddString("format", c.Format)
	return nil
}

// New crea el logger raíz de la aplicación. app lo registra además como
// global (zap.ReplaceGlobals) para que From tenga un respaldo.
func New(cfg Config) (*zap.Logger, error) {
	return newLogger(cfg, zapcore.Lock(stdoutSyncer{os.Stdout}))
}

func newLogger(cfg Config, out zapcore.WriteSyncer) (*zap.Logger, error) {
	level := zapcore.InfoLevel
	if cfg.Level != "" {
		var err error
		if level, err = zapcore.ParseLevel(cfg.Level); err != nil {
			return nil, apperror.Invalid("INVALID_CONFIG",
				fmt.Sprintf("invalid log level %q: use debug, info, warn or error", cfg.Level))
		}
	}

	var core zapcore.Core
	switch cfg.Format {
	case "", FormatJSON:
		core = zapcore.NewCore(jsonEncoder(), out, level)
		core = zapcore.NewSamplerWithOptions(core, samplingTick, samplingFirst, samplingThereafter)
		core = core.With(serviceFields(cfg))
	case FormatConsole:
		core = zapcore.NewCore(consoleEncoder(), out, level)
	default:
		return nil, apperror.Invalid("INVALID_CONFIG",
			fmt.Sprintf("invalid log format %q: use json or console", cfg.Format))
	}

	return zap.New(core, zap.AddCaller(), zap.ErrorOutput(zapcore.Lock(os.Stderr))), nil
}

// Close vacía lo pendiente al apagar la aplicación.
func Close(logger *zap.Logger) error {
	return logger.Sync()
}

func jsonEncoder() zapcore.Encoder {
	cfg := zap.NewProductionEncoderConfig()
	cfg.EncodeTime = utcTimeEncoder("2006-01-02T15:04:05.000Z07:00")
	cfg.EncodeDuration = millisDurationEncoder
	return zapcore.NewJSONEncoder(cfg)
}

// millisDurationEncoder registra las duraciones como milisegundos con
// decimales (1.5), numéricas para poder sumarlas y filtrarlas. El
// MillisDurationEncoder de zap las trunca a enteros y una consulta de 0.3 ms
// quedaría en 0.
func millisDurationEncoder(d time.Duration, enc zapcore.PrimitiveArrayEncoder) {
	enc.AppendFloat64(float64(d) / float64(time.Millisecond))
}

func consoleEncoder() zapcore.Encoder {
	cfg := zap.NewDevelopmentEncoderConfig()
	cfg.EncodeLevel = zapcore.CapitalColorLevelEncoder
	cfg.EncodeTime = utcTimeEncoder("15:04:05.000")
	return zapcore.NewConsoleEncoder(cfg)
}

// utcTimeEncoder registra la hora en UTC sin depender de la zona del servidor.
func utcTimeEncoder(layout string) zapcore.TimeEncoder {
	return func(t time.Time, enc zapcore.PrimitiveArrayEncoder) {
		enc.AppendString(t.UTC().Format(layout))
	}
}

func serviceFields(cfg Config) []zapcore.Field {
	var fields []zapcore.Field
	for _, field := range [...]struct{ key, value string }{
		{"service", cfg.Service},
		{"version", cfg.Version},
		{"environment", cfg.Environment},
	} {
		if field.value != "" {
			fields = append(fields, zap.String(field.key, field.value))
		}
	}
	return fields
}

// stdoutSyncer evita el error que devuelve Sync sobre stdout cuando es una
// terminal o un pipe. Las escrituras a stdout no quedan en ningún buffer de Go,
// así que no hay nada que vaciar.
type stdoutSyncer struct {
	*os.File
}

func (stdoutSyncer) Sync() error { return nil }

type loggerKey struct{}

// ToContext guarda logger en ctx. Lo usa el middleware del servidor con un
// logger que ya trae request_id y sin nombre de componente: cada componente
// agrega el suyo con Named.
func ToContext(ctx context.Context, logger *zap.Logger) context.Context {
	return context.WithValue(ctx, loggerKey{}, logger)
}

// Lookup devuelve el logger guardado en ctx, si hay uno.
func Lookup(ctx context.Context) (*zap.Logger, bool) {
	logger, ok := ctx.Value(loggerKey{}).(*zap.Logger)
	return logger, ok
}

// From devuelve el logger de ctx o, si no hay, el global.
//
//	logging.From(ctx).Info("sale confirmed", zap.String("sale_id", id))
func From(ctx context.Context) *zap.Logger {
	if logger, ok := Lookup(ctx); ok {
		return logger
	}
	return zap.L()
}
