// Comando migrate aplica, revierte y crea migraciones de la base de datos. Se
// ejecuta desde la raíz del proyecto y usa la misma configuración (.env) que la
// aplicación.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"text/tabwriter"

	"moravia-control/internal/app"
	"moravia-control/internal/platform/config"
	"moravia-control/internal/platform/database"
	"moravia-control/internal/platform/logging"
	"moravia-control/migrations"
)

const migrationsDir = "migrations"

const usage = `usage: go run ./cmd/migrate <command>

commands:
  up             apply pending migrations
  down           revert the last applied migration
  status         show which migrations are applied
  create <name>  create the next migration (snake_case name, e.g. create_routes)`

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

// run devuelve el código de salida: 0 si terminó bien, 1 si falló y 2 si
// el comando está mal escrito.
func run(ctx context.Context, args []string, out, errOut io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(errOut, usage)
		return 2
	}

	cmd := args[0]
	switch {
	case cmd == "create" && len(args) == 2:
		path, err := migrations.Create(migrationsDir, args[1])
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		fmt.Fprintln(out, "migration created:", path)
		return 0
	case (cmd == "up" || cmd == "down" || cmd == "status") && len(args) == 1:
		return withDatabase(ctx, cmd, out, errOut)
	default:
		fmt.Fprintln(errOut, usage)
		return 2
	}
}

func withDatabase(ctx context.Context, cmd string, out, errOut io.Writer) int {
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

	db, err := database.Connect(ctx, cfg.Database, logger)
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}
	defer func() { _ = database.Close(db) }()
	sqlDB, err := db.DB()
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}

	switch cmd {
	case "up":
		err = app.Migrate(ctx, db, logger)
	case "down":
		err = migrations.Down(ctx, sqlDB, logger)
	case "status":
		var statuses []migrations.MigrationStatus
		if statuses, err = migrations.Status(ctx, sqlDB); err == nil {
			printStatus(out, statuses)
		}
	}
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}
	return 0
}

func printStatus(out io.Writer, statuses []migrations.MigrationStatus) {
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "VERSION\tSTATUS\tAPPLIED AT\tFILE")
	for _, s := range statuses {
		status, appliedAt := "pending", "-"
		if s.Applied {
			status, appliedAt = "applied", s.AppliedAt.UTC().Format("2006-01-02 15:04:05 UTC")
		}
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\n", s.Version, status, appliedAt, s.File)
	}
	_ = tw.Flush()
}
