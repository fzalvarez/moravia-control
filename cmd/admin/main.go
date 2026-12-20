// Comando admin crea un administrador de moravia-control: otro más, o uno nuevo si
// nadie puede entrar. El primero lo crea la aplicación al arrancar, con
// ADMIN_PASSWORD (ver .env.example). Se ejecuta desde la raíz del proyecto, en
// el servidor, con la misma configuración (.env) que la aplicación:
//
//	go run ./cmd/admin -username ana.torres -first-name Ana -last-name Torres -email ana@empresa.com
//
// La contraseña se lee de la variable ADMIN_PASSWORD o, si no está definida,
// de la entrada estándar. Nunca va en los argumentos: quedaría en el historial
// de la terminal.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"moravia-control/internal/app"
	"moravia-control/internal/modules/identity"
	"moravia-control/internal/platform/config"
	"moravia-control/internal/platform/database"
	"moravia-control/internal/platform/logging"
	"moravia-control/internal/platform/security"
	"moravia-control/pkg/apperror"
)

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// run devuelve el código de salida: 0 si creó el administrador, 1 si falló y
// 2 si el comando está mal escrito.
func run(ctx context.Context, args []string, in io.Reader, out, errOut io.Writer) int {
	flags := flag.NewFlagSet("admin", flag.ContinueOnError)
	flags.SetOutput(errOut)
	username := flags.String("username", "", "nombre de usuario (obligatorio)")
	firstName := flags.String("first-name", "", "nombre (obligatorio)")
	lastName := flags.String("last-name", "", "apellido (obligatorio)")
	email := flags.String("email", "", "correo (opcional)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *username == "" || *firstName == "" || *lastName == "" {
		fmt.Fprintln(errOut, "usage: go run ./cmd/admin -username <username> -first-name <nombre> -last-name <apellido> [-email <correo>]")
		return 2
	}

	password, err := readPassword(in, out)
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}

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
	if err := app.Migrate(ctx, db, logger); err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}

	identities := identity.New(identity.Dependencies{
		DB:           db,
		Transactions: database.NewTransactions(db),
		Tokens:       security.NewTokens(cfg.Auth),
		Auth:         cfg.Auth,
		Catalog:      identity.Permissions,
	})
	created, err := identities.CreateAdministrator(ctx, identity.AdministratorInput{
		FirstName: *firstName, LastName: *lastName, Username: *username, Email: *email, Password: password,
	})
	if err != nil {
		fmt.Fprintln(errOut, describe(err))
		return 1
	}
	fmt.Fprintf(out, "administrator created: %s\n", created)
	return 0
}

// hints explica las reglas que puede romper un administrador nuevo.
var hints = map[string]string{
	"password:password":   "8 to 72 characters with at least one letter and one digit (in PowerShell, quote it with single quotes: a $ inside double quotes is a variable)",
	"username:username":   "3 to 50 lowercase letters, digits, '.', '-' or '_'",
	"first_name:required": "it cannot be blank",
	"last_name:required":  "it cannot be blank",
}

// describe devuelve el error con cada campo que no pasó la validación y, si
// se conoce, la regla que debe cumplir.
func describe(err error) string {
	text := err.Error()
	e, ok := apperror.As(err)
	if !ok {
		return text
	}
	fields, _ := e.Details().([]apperror.InvalidField)
	for _, f := range fields {
		text += "\n  - " + f.Field + " (" + f.Rule + ")"
		if hint := hints[f.Field+":"+f.Rule]; hint != "" {
			text += ": " + hint
		}
	}
	return text
}

// readPassword lee la contraseña de ADMIN_PASSWORD o de la primera línea de la
// entrada estándar.
func readPassword(in io.Reader, out io.Writer) (string, error) {
	if password := os.Getenv("ADMIN_PASSWORD"); password != "" {
		return password, nil
	}
	fmt.Fprint(out, "password: ")
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && err != io.EOF {
		return "", err
	}
	password := strings.TrimRight(line, "\r\n")
	if password == "" {
		return "", fmt.Errorf("the password is required (ADMIN_PASSWORD or standard input)")
	}
	return password, nil
}
