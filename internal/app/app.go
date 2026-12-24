package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"sync"

	"moravia-control/internal/platform/config"
	"moravia-control/internal/platform/database"
	"moravia-control/internal/platform/logging"
	"moravia-control/internal/platform/security"
	"moravia-control/internal/platform/server"
	"moravia-control/migrations"
	"moravia-control/pkg/apperror"

	"go.uber.org/zap"
	"gorm.io/gorm"
)

// Dependencies es lo que la plataforma entrega a los módulos al construirlos.
type Dependencies struct {
	DB           *gorm.DB
	Transactions *database.Transactions
	Auth         security.Config
	Moravia      config.MoraviaConfig
}

// Run arma la aplicación y la mantiene corriendo hasta que ctx se cancele.
// Devuelve el código de salida del proceso: 0 si terminó bien, 1 si falló.
//
// Los errores anteriores a crear el logger van a stderr en texto plano; desde
// que existe el logger, las fallas quedan en el log.
func Run(ctx context.Context) int {
	return run(ctx, os.Stderr)
}

func run(ctx context.Context, errOut io.Writer) int {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}

	logger, err := logging.New(cfg.Logging)
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}
	defer func() { _ = logging.Close(logger) }()
	zap.ReplaceGlobals(logger)
	logger.Info("starting moravia-control", zap.Object("config", cfg))

	db, err := database.Connect(ctx, cfg.Database, logger)
	if err != nil {
		logger.Error("failed to connect to database", apperror.LogField(err))
		return 1
	}
	defer func() { _ = database.Close(db) }()

	if cfg.MigrateOnStart {
		if err := Migrate(ctx, db, logger); err != nil {
			logger.Error("failed to apply migrations", apperror.LogField(err))
			return 1
		}
	}

	srv, err := server.New(cfg.Server, logger)
	if err != nil {
		logger.Error("failed to create server", apperror.LogField(err))
		return 1
	}
	srv.AddHealthCheck("database", func(ctx context.Context) error {
		return database.Ping(ctx, db)
	})

	mods := registerModules(srv, Dependencies{
		DB:           db,
		Transactions: database.NewTransactions(db),
		Auth:         cfg.Auth,
		Moravia:      cfg.Moravia,
	})

	// El primer administrador, antes de atender peticiones.
	if err := ensureAdministrator(ctx, mods.identity, cfg.Admin, cfg.Environment == config.EnvProduction, logger); err != nil {
		fields := []zap.Field{apperror.LogField(err)}
		if fixes := adminFixes(err); len(fixes) > 0 {
			fields = append(fields, zap.Strings("fix", fixes))
		}
		logger.Error("failed to create the initial administrator", fields...)
		return 1
	}

	// Tareas en segundo plano: se detienen y se esperan antes de cerrar la base.
	tasksCtx, stopTasks := context.WithCancel(ctx)
	var tasks sync.WaitGroup
	for _, task := range mods.tasks {
		tasks.Go(func() { task(tasksCtx) })
	}
	defer func() {
		stopTasks()
		tasks.Wait()
	}()

	if err := srv.Run(ctx); err != nil {
		logger.Error("server stopped with error", apperror.LogField(err))
		return 1
	}
	logger.Info("moravia-control stopped")
	return 0
}

// Migrate aplica las migraciones pendientes. Lo usan el arranque en
// desarrollo y el comando migrate up.
func Migrate(ctx context.Context, db *gorm.DB, logger *zap.Logger) error {
	sqlDB, err := db.DB()
	if err != nil {
		return apperror.Internal("get connection pool", err)
	}
	return migrations.Up(ctx, sqlDB, logger)
}
