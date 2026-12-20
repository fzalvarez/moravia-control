// Package testutil reúne ayudas para los tests. Solo lo importan archivos
// _test.go, así que no forma parte del binario.
package testutil

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand/v2"
	"net/url"
	"os"
	"strconv"
	"testing"

	"moravia-control/internal/platform/database"
	"moravia-control/migrations"

	_ "github.com/jackc/pgx/v5/stdlib" // driver "pgx" para database/sql
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest"
	"gorm.io/gorm"
)

// EnvTestDB es la variable con la URL del Postgres de pruebas, p. ej.
// postgres://postgres:test@localhost:5441/postgres?sslmode=disable
const EnvTestDB = "MORAVIA_CONTROL_TEST_DB_URL"

// EmptyDB crea una base de datos propia para el test, vacía (sin migraciones),
// y la elimina al terminar. Devuelve cómo conectarse a ella. La base de
// EnvTestDB solo se usa para crearla: nunca se escribe en ella, porque puede
// ser compartida con otras pruebas. Salta el test si EnvTestDB
// no está definida.
func EmptyDB(t testing.TB) database.Config {
	t.Helper()
	value := os.Getenv(EnvTestDB)
	if value == "" {
		t.Skip(EnvTestDB + " is not set")
	}
	u, err := url.Parse(value)
	if err != nil {
		t.Fatalf("invalid %s: %v", EnvTestDB, err)
	}

	admin, err := sql.Open("pgx", value)
	if err != nil {
		t.Fatal(err)
	}
	// Aleatorio: en Windows el reloj tiene poca resolución y dos paquetes que
	// corren en paralelo podrían obtener el mismo nombre a partir de la hora.
	dbName := fmt.Sprintf("mdc_test_%016x", rand.Uint64())
	if _, err := admin.Exec("CREATE DATABASE " + dbName); err != nil {
		admin.Close()
		t.Fatalf("create the test database: %v", err)
	}
	// Se registra primero, así corre al final: después de cerrar las
	// conexiones que abra el test. FORCE corta las que queden.
	t.Cleanup(func() {
		_, _ = admin.Exec("DROP DATABASE " + dbName + " WITH (FORCE)")
		admin.Close()
	})

	port, _ := strconv.Atoi(u.Port())
	password, _ := u.User.Password()
	return database.Config{
		Host:     u.Hostname(),
		Port:     port,
		User:     u.User.Username(),
		Password: password,
		Name:     dbName,
		SSLMode:  u.Query().Get("sslmode"),
	}
}

// DB crea una base de datos propia para el test, con todas las migraciones
// aplicadas, y la elimina al terminar. Así los tests de distintos paquetes no
// chocan entre sí. Salta el test si EnvTestDB no está definida.
func DB(t testing.TB) *gorm.DB {
	t.Helper()
	cfg := EmptyDB(t)
	ctx := context.Background()
	db, err := database.Connect(ctx, cfg, zaptest.NewLogger(t))
	if err != nil {
		t.Fatalf("connect to the test database: %v", err)
	}
	t.Cleanup(func() { _ = database.Close(db) })

	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := migrations.Up(ctx, sqlDB, zap.NewNop()); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	return db
}
