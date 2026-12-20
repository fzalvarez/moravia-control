package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"moravia-control/internal/platform/database"
	"moravia-control/internal/platform/security"
	"moravia-control/internal/platform/server"
	"moravia-control/internal/testutil"

	"github.com/google/uuid"
	"go.uber.org/zap"
)

// TestRegisterModules arma todos los módulos como en el arranque: Gin falla al
// registrar dos rutas que chocan. Después verifica que las rutas de cada
// módulo existen y que las de /api/v1 piden sesión.
func TestRegisterModules(t *testing.T) {
	db := testutil.DB(t)
	srv, err := server.New(server.Config{}, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	mods := registerModules(srv, Dependencies{
		DB:           db,
		Transactions: database.NewTransactions(db),
		Auth:         security.Config{TokenSecret: testTokenSecret},
	})
	if len(mods.tasks) != 1 || mods.identity == nil {
		t.Errorf("want the session cleanup task and identity, got %d tasks", len(mods.tasks))
	}

	for _, path := range []string{
		"/api/v1/me", "/api/v1/permissions", "/api/v1/roles", "/api/v1/users",
		"/api/v1/users/" + uuid.NewString() + "/history",
		"/api/v1/customers", "/api/v1/customers/" + uuid.NewString() + "/history",
	} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		var body struct{ Code string }
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if rec.Code != http.StatusUnauthorized || body.Code != "UNAUTHENTICATED" {
			t.Errorf("GET %s without a session: status=%d code=%s", path, rec.Code, body.Code)
		}
	}

	// El login es público: responde aunque no haya sesión.
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"username": "nadie", "password": "Incorrecta1"}`)))
	if rec.Code != http.StatusUnauthorized || strings.Contains(rec.Body.String(), "ROUTE_NOT_FOUND") {
		t.Errorf("POST /auth/login: status=%d body=%s", rec.Code, rec.Body.String())
	}
}
