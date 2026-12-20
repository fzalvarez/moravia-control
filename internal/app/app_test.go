package app

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"moravia-control/internal/testutil"
)

// configPrefixes son los prefijos de las variables que lee la configuración.
var configPrefixes = []string{"APP_", "LOG_", "DB_", "SERVER_", "AUTH_", "ADMIN_"}

// setTestEnv deja como entorno solo las variables de la prueba y trabaja en un
// directorio sin .env. Vacía todas las demás de la configuración: si quien
// corre las pruebas cargó el .env de moravia-control en la consola, ADMIN_PASSWORD
// crearía un administrador.
func setTestEnv(t *testing.T, vars map[string]string) {
	t.Helper()
	t.Chdir(t.TempDir())
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if slices.ContainsFunc(configPrefixes, func(prefix string) bool { return strings.HasPrefix(name, prefix) }) {
			t.Setenv(name, "") // vacía cuenta como no definida
		}
	}
	for name, value := range vars {
		t.Setenv(name, value)
	}
}

// testTokenSecret es un secreto de prueba con el largo mínimo.
const testTokenSecret = "0123456789abcdef0123456789abcdef"

func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

func TestInvalidConfigExitsWithError(t *testing.T) {
	setTestEnv(t, nil)
	var out bytes.Buffer

	if code := run(context.Background(), &out); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(out.String(), "INVALID_CONFIG") || !strings.Contains(out.String(), "APP_ENV") {
		t.Errorf("the configuration error must go to stderr, got %q", out.String())
	}
}

func TestUnreachableDatabaseExitsWithError(t *testing.T) {
	setTestEnv(t, map[string]string{
		"APP_ENV": "development", "DB_HOST": "127.0.0.1", "DB_PORT": "1",
		"DB_USER": "u", "DB_PASSWORD": "p", "DB_NAME": "n", "LOG_LEVEL": "error",
		"AUTH_TOKEN_SECRET": testTokenSecret,
	})
	var out bytes.Buffer

	if code := run(context.Background(), &out); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if out.Len() != 0 {
		t.Errorf("once the logger exists, the error goes to the log and not to stderr: %q", out.String())
	}
}

// TestStartsAndShutsDownGracefully arranca la aplicación sobre una base vacía
// propia: al iniciar aplica las migraciones, queda lista y se apaga sin errores.
func TestStartsAndShutsDownGracefully(t *testing.T) {
	db := testutil.EmptyDB(t)
	port := freePort(t)
	setTestEnv(t, map[string]string{
		"APP_ENV":             "development",
		"DB_HOST":             db.Host,
		"DB_PORT":             strconv.Itoa(db.Port),
		"DB_USER":             db.User,
		"DB_PASSWORD":         db.Password,
		"DB_NAME":             db.Name,
		"DB_SSL_MODE":         db.SSLMode,
		"DB_MIGRATE_ON_START": "true",
		"SERVER_PORT":         strconv.Itoa(port),
		"LOG_LEVEL":           "error",
		"AUTH_TOKEN_SECRET":   testTokenSecret,
	})

	ctx, shutdown := context.WithCancel(context.Background())
	code := make(chan int, 1)
	go func() { code <- run(ctx, os.Stderr) }()

	addr := "http://127.0.0.1:" + strconv.Itoa(port) + "/health/ready"
	ready := false
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		resp, err := http.Get(addr)
		if err != nil {
			continue
		}
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			ready = true
			break
		}
	}
	if !ready {
		t.Fatal("the application was not ready within 10 seconds")
	}

	shutdown()
	select {
	case c := <-code:
		if c != 0 {
			t.Errorf("exit code = %d, want 0", c)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the application did not shut down")
	}
}
