// Package migrations contiene las migraciones SQL de la base de datos y las
// aplica con goose. Los archivos .sql se incluyen en el binario.
//
// Reglas: numeración secuencial (00001_, 00002_...), cada migración con su
// parte Up y Down, y nunca se edita una migración ya aplicada: los cambios van
// en una migración nueva.
package migrations

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	"moravia-control/pkg/apperror"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
	"go.uber.org/zap"
)

//go:embed *.sql
var files embed.FS

var (
	fileNamePattern = regexp.MustCompile(`^(\d{5})_([a-z0-9]+(?:_[a-z0-9]+)*)\.sql$`)
	namePattern     = regexp.MustCompile(`^[a-z0-9]+(?:_[a-z0-9]+)*$`)
)

const template = `-- +goose Up


-- +goose Down

`

// ErrNoAppliedMigrations indica que no hay nada que revertir.
var ErrNoAppliedMigrations = apperror.Invalid("NO_APPLIED_MIGRATIONS", "No applied migrations to revert")

// MigrationStatus describe una migración y si está aplicada en la base.
type MigrationStatus struct {
	Version   int64
	File      string
	Applied   bool
	AppliedAt time.Time
}

// Up aplica las migraciones pendientes, cada una en su transacción. Toma un
// bloqueo en la base para que dos procesos no migren a la vez.
func Up(ctx context.Context, db *sql.DB, logger *zap.Logger) error {
	return up(ctx, db, files, logger.Named("migrations"))
}

// Down revierte la última migración aplicada.
func Down(ctx context.Context, db *sql.DB, logger *zap.Logger) error {
	return down(ctx, db, files, logger.Named("migrations"))
}

// Status devuelve cada migración, en orden, y si está aplicada.
func Status(ctx context.Context, db *sql.DB) ([]MigrationStatus, error) {
	return status(ctx, db, files)
}

func newProvider(db *sql.DB, fsys fs.FS) (*goose.Provider, error) {
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return nil, apperror.Internal("create migration lock", err)
	}
	p, err := goose.NewProvider(goose.DialectPostgres, db, fsys, goose.WithSessionLocker(locker))
	if err != nil {
		return nil, apperror.Internal("prepare migrations", err)
	}
	return p, nil
}

func up(ctx context.Context, db *sql.DB, fsys fs.FS, logger *zap.Logger) error {
	p, err := newProvider(db, fsys)
	if err != nil {
		return err
	}

	results, err := p.Up(ctx)
	var partial *goose.PartialError
	if errors.As(err, &partial) {
		logResults(logger, "migration applied", partial.Applied)
		return apperror.Internal("apply migration "+fileName(partial.Failed.Source), partial.Err)
	}
	if err != nil {
		return apperror.Internal("apply migrations", err)
	}

	logResults(logger, "migration applied", results)
	if len(results) == 0 {
		logger.Info("database is up to date")
	}
	return nil
}

func down(ctx context.Context, db *sql.DB, fsys fs.FS, logger *zap.Logger) error {
	p, err := newProvider(db, fsys)
	if err != nil {
		return err
	}
	result, err := p.Down(ctx)
	if errors.Is(err, goose.ErrNoNextVersion) {
		return ErrNoAppliedMigrations
	}
	if err != nil {
		return apperror.Internal("revert last migration", err)
	}
	logResults(logger, "migration reverted", []*goose.MigrationResult{result})
	return nil
}

func status(ctx context.Context, db *sql.DB, fsys fs.FS) ([]MigrationStatus, error) {
	p, err := newProvider(db, fsys)
	if err != nil {
		return nil, err
	}
	list, err := p.Status(ctx)
	if err != nil {
		return nil, apperror.Internal("get migration status", err)
	}
	statuses := make([]MigrationStatus, len(list))
	for i, e := range list {
		statuses[i] = MigrationStatus{
			Version:   e.Source.Version,
			File:      fileName(e.Source),
			Applied:   e.State == goose.StateApplied,
			AppliedAt: e.AppliedAt,
		}
	}
	return statuses, nil
}

func logResults(logger *zap.Logger, msg string, results []*goose.MigrationResult) {
	for _, r := range results {
		logger.Info(msg,
			zap.Int64("version", r.Source.Version),
			zap.String("file", fileName(r.Source)),
			zap.Duration("duration", r.Duration),
		)
	}
}

func fileName(src *goose.Source) string {
	if src == nil {
		return ""
	}
	return filepath.Base(src.Path)
}

// Create crea en dir el archivo de la siguiente migración con la plantilla
// Up/Down y devuelve su ruta. name va en snake_case: create_routes.
func Create(dir, name string) (string, error) {
	if !namePattern.MatchString(name) {
		return "", apperror.Invalid("INVALID_MIGRATION_NAME",
			fmt.Sprintf("%q is not valid: use lowercase letters, digits and underscores (e.g. create_routes)", name))
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", apperror.Invalid("MIGRATIONS_DIR_NOT_FOUND",
			fmt.Sprintf("folder %q not found: run the command from the project root", dir)).Wrap(err)
	}

	var latest int64
	for _, entry := range entries {
		if parts := fileNamePattern.FindStringSubmatch(entry.Name()); parts != nil {
			version, _ := strconv.ParseInt(parts[1], 10, 64)
			latest = max(latest, version)
		}
	}

	path := filepath.Join(dir, fmt.Sprintf("%05d_%s.sql", latest+1, name))
	if err := os.WriteFile(path, []byte(template), 0o644); err != nil {
		return "", apperror.Internal("create migration file", err)
	}
	return path, nil
}
